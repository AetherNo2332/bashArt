# `text_streaming.go`

> 域：generation · 角色：文本流式选项的只读视图与回调设置 · 迁移判断：收敛合并 · 代码量：约 26 行（非空）

## 1. 角色（承担什么）

`TextStreamingOptions{Present, Agent, Mode, Requested, Supported}` 只暴露文本流发布策略需要的事实（不泄露 canonical 请求与任意 input map）；`Input.TextStreamingOptions()` 从输入构造；`SetTextStreaming/SetTextStreamCallbacks` 设置流式开关与回调（`:1-30`）。

## 2. 业务逻辑（可验证的事实）

- ✅ `Present` 恒 true（输入存在）；`Agent = AgentRequests != nil`；`Mode`；`Requested = TextOptions.Stream`（三态指针）；`Supported` 取 `Config.CapabilityConfig.Text.Streaming`（可空）（`text_streaming.go:12-21`）。
- ✅ `SetTextStreaming(enabled)` 写 `StreamText`；`SetTextStreamCallbacks(output, reasoning)`：reasoning 非 nil 才写 `OnReasoningDelta`（`:23-30`）。
- ✅ 实际的“是否流式”判定在 `provider/text` 的流发布策略里消费这些事实；本文件不做决策。
- ❓ `Present` 字段恒 true 意义不明（可能为旧版“是否显式传 textOptions”的残留）；绿地用显式可选结构。

## 3. 连接（谁用它 / 它用什么）

- 上游：`provider/text`（流式策略，如 `generation_streaming.go`）、`engine.execute` 配置流式、`task` 文本流持久化/SSE。
- 下游：`Input` 字段（`StreamText/OnTextDelta/OnReasoningDelta`）。
- 跨域边：text 流式开关/回调 → provider 流式执行 → task `task_text_deltas`/SSE（保留 `24h/7d`、单 delta 64KB、1000 条重放等由 task/eventbus 决定，不属 generation）；绿地 `capability/generation` 不需要本文件，归 `capability/provider/text` 与 `capability/task`。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：把“发布策略所需事实”与完整 `Input`（含工具请求等敏感/大字段）隔离，避免流发布器拿到不该看的字段——最小暴露面思路。
- 反例：能力声明与 `AgentRequests` 被塞在同一个 `Input` 且回调挂在输入结构体（`OnTextDelta func` 不可序列化），使同一类型既做输入合同又做运行时回调载体；绿地拆 request 与 streaming sink。
- 反例：`Present` 恒 true 的字段是历史残留；绿地清掉。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider/text`（`StreamOptions`/`StreamSink`）与 `capability/task`（`task_text_deltas` 持久化/SSE 游标）；generation 不保留。
- 保留：Requested/Supported 的三态语义（未指定/显式开/显式关 vs 模型支持）；只暴露必要事实。
- 改变：回调/开关不挂在输入结构体；流式策略归 provider，持久化/重放归 task/eventbus。
- 最小测试：未指定→按模型默认；显式 false 不流；模型不支持时请求流式的行为（拒绝或降级，按 provider 策略）；reasoning 回调仅在非 nil 时设置。

## 6. 证据

- `backend/internal/generation/text_streaming.go:5-30` — 全部逻辑。
- 相关：PR13 `docs/distilled/02-task-generation-models.md` §二.5“SSE 游标与重放”（属 task/eventbus）。
