# `text/generation_streaming.go`

> 域：provider · 角色：把文本生成流式开关绑定到增量持久化（replay / agent 流）· 迁移判断：保留并重写（回放语义）· 代码量：约 75 行

## 1. 角色（承担什么）

`ConfigureGenerationStreaming` 是文本流式输出的**装配判定器**：读生成输入上的 `TextStreamingOptions`（是否启用、mode、agent 与否、requested/supported），决定是否开启文本流式，并按所选回放路径检查持久化端口是否可用，然后为 `output`（以及 agent 模式的 `reasoning`）建 `Publisher` 并把 `Publish` 回调挂到该输入对象上。它不产生协议增量，只负责“要不要落增量、落到哪条路径”。

## 2. 业务逻辑（可验证的事实）

- ✅ **不启用即无副作用的 no-op**（`:27-34`）：`input == nil` 返回 `(nil,nil)`；`options` 不 Present、或 `Mode != "text"`、或 `taskType` 不以 `"canvas_text"` 为前缀 → 返回 `(nil,nil)`，不改写输入对象。
- ✅ **开关注入**：`Requested` 为 nil 视为 true，`Supported` 为 nil 视为 true；先 `input.SetTextStreaming(requested && supported)`；若任一为 false → 返回 `(nil,nil)`（不报错、不注册持久化）（`:35-40`）。
- ✅ **可用性按所选路径分别校验**（`:41-47`）：`options.Agent` 为真需 `AgentAvailable` 且 `AppendAgent != nil`；否则需 `ReplayAvailable` 且 `AppendTask != nil`。不满足时优先返回注入的 `Unavailable`（bootstrap 传 `taskapp.ErrReplayUnavailable`），否则 `generation.ErrExecutionUnavailable`。注释：未激活的流不需要持久化后端。
- ✅ **任务归属**：`generation.ExecutionFromContext(ctx)` 取执行元数据，忽略后两个返回值；持久化以 `(userID, metadata.TaskID)` 为键（`:48,52,54,57`）。即流式增量只写“当前上下文中的任务”，不信任入参里的其它 ID。
- ✅ **两类流**：`output` 永远建 publisher，kind 为 `"assistant_delta"`；仅 `agent == true` 时额外建 `reasoning` publisher（kind `"reasoning_delta"`）并把 `onReasoning` 回调挂上，非 agent 模式 reasoning 回调为 nil（`:61-68`）。
- ✅ 持久化回调按 `agent` 走不同端口：agent → `AppendAgent(userID, taskID, kind, delta)`（kind 区分 assistant/reasoning）；非 agent → `AppendTask(userID, taskID, delta)`（无 kind）。`Warn` 仅当注入非 nil 时调用（`:50-59`）。
- ✅ 返回 `cleanup`：先 `reasoning.Close()`（若有）再 `output.Close()`，关闭即刷出缓冲并停止后续写入（`:69-74`）；调用方（generation 引擎）负责执行 cleanup。

## 3. 连接（谁用它 / 它用什么）

- 上游：`generation/engine.go:111` 经 `TextStreamingConfigurer` 端口；实际装配在 `bootstrap/generation_runtime.go:297-314`（`Host.configureGenerationTextStreaming`）：`ReplayAvailable` 看 `TextReplayApplication != nil`，`AgentAvailable` 看 `repo != nil`，`AppendTask` → `AppendTaskTextDelta`，`AppendAgent` → `agentstream.Append(piStore.StreamStore{...})`，`Warn` → 任务日志 warn“文本流持久化已降级”。
- 下游：`publisher.go`（`NewPublisher`）、`generation`（`TextStreamingOptions`、`ExecutionFromContext`、`ErrExecutionUnavailable`）；`GenerationStreamInput` 由 `*generation.Input` 实现（`TextStreamingOptions`/`SetTextStreaming`/`SetTextStreamCallbacks`）。
- 跨域边：`generation → provider/text`（流式端口实现）；`provider/text → task`（`TextReplayApplication`/任务增量表/agent 流存储，均由 bootstrap 闭包注入，不直接 import）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：把“流式是否开启”与“持久化是否可用”分开处理——用户不要求/不支持就不报错；要求了但对应回放通道不可用才报 `ErrReplayUnavailable`；agent 与非 agent 两条存储路径（kind 字段 vs 纯 delta）是真实业务差异，应保留。
- 反例（边界）：流式持久化仍是 provider/text 的职责（`ConfigureGenerationStreaming` 与 `Publisher` 都在此包），它调的是任务/会话流存储的端口；绿地应把“增量持久化/批处理/回放”归 `capability/task`（文本回放）或 agent 会话运行时，provider 只输出增量事件（output/reasoning）。
- 反例：依赖用闭包字段 + 两个布尔 `ReplayAvailable`/`AgentAvailable` 表达“端口是否可用”，与 nil 检查重复，容易不一致；`options.Agent` 一个布尔在同一函数里分叉出两种 kind、两个端口、两个 publisher，分支面较多。
- 反例：`Warn` 只记日志，持久化失败后静默降级为“无回放”；`Publisher` 的失败不回流到 generation，是否符合“回放是恢复辅助”的产品语义需显式记录（见 `publisher.go.md`）。

## 5. 绿地重写落点（What if rewriting）

- 落点：流式回调注册可留在 `capability/provider/text`（只接受 output/reasoning 两个 typed 事件 sink）；**批处理与持久化**（`Publisher`）迁至 `capability/task` 的文本回放子包或 agent 流模块；`ConfigureGenerationStreaming` 的开关判定若仍归 provider，应改为显式的 `StreamingPlan` 纯函数返回“关闭/仅正文/正文+推理”枚举。
- 必须改变：用类型/接口存在性代替布尔可用性 + nil 检查；把两种存储路径封成两个端口实现（task 回放 / agent 流），不在一个函数里按 `agent` 布尔分叉；持久化降级要有可观测计数，而不是仅 warn。
- 要保留的语义：`canvas_text` 前缀 + `mode=="text"` 的限制、requested/supported 默认 true、按路径可用性报错、按上下文 TaskID 归属、cleanup 关闭顺序、reasoning 仅 agent 模式。
- 最小测试点：`canvas_text` 前缀/非 text 模式/no-op；requested=false、supported=false、nil 默认；agent 缺 `AppendAgent` 时返回注入的 `Unavailable`；cleanup 后不再持久化；reasoning 仅在 agent 模式注册。

## 6. 证据

- `backend/internal/provider/text/generation_streaming.go:10-25` — `GenerationStreamingPorts` 与 `GenerationStreamInput`。
- `backend/internal/provider/text/generation_streaming.go:27-47` — 启用条件与路径可用性判定。
- `backend/internal/provider/text/generation_streaming.go:48-74` — TaskID 归属、双 publisher 与 cleanup。
- `backend/cmd/server/bootstrap/generation_runtime.go:297-314` — 生产装配与 `ErrReplayUnavailable`。
- `backend/internal/generation/engine.go:111` — 引擎调用点。
