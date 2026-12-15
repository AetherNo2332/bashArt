# `text/task_declarative_agent.go`

> 域：provider · 角色：声明式 Agent 适配器路径（BuildAgent → 执行 → ParseAgent） · 迁移判断：保留并重写 · 代码量：约 129 行

## 1. 角色（承担什么）

当 `AgentProtocolAdapterForContext` 命中（插件/声明式协议，如 Gemini generateContent）时走这里：把各 wire 的 canonical 请求交给 `protocol.AgentAdapter.BuildAgent` 构造 `RequestSpec`，对已知 wire（chat/responses/claude）补输出上限/strict/thinking/tool_choice 并流式解析；对未知 wire 只补 thinking，由插件自行映射；最后把结果统一成任务结果 map。

## 2. 业务逻辑（可验证的事实）

- ✅ 已知 wire 判定：`wire := DeclaredAgentWire(ctx, InterfaceType)`，`knownWire := wire != ""`；`AgentRequests == nil` 报“画布 Agent 工具请求缺少协议参数”（`task_declarative_agent.go:16-20`）。
- ✅ 传给 adapter 的请求 map 同时带 `chatCompletion`/`responses`/`claude`/`gemini` 四键；`adapter.BuildAgent(AgentRequestContext{BaseURL, Model, Request})` 错误直接返回（`task_declarative_agent.go:21-30`）。
- ✅ 已知 wire：`spec.Body` 必须是 JSON 对象否则报“声明式 Agent 请求体必须是 JSON 对象”；依次 `ApplyAgentOutputLimit`、`Host.ApplyStrictTools`、`ApplyAgentThinking`、`NormalizeAgentToolChoice`；写回 `spec.Body`；若 `StreamText` → `streamDeclarativeAgent` 直接返回（`task_declarative_agent.go:31-44`）。
- ✅ 未知 wire（插件自定义线格式）：若 `ThinkingWire(ctx, InterfaceType, true)` 非空则只在 body 为 JSON 对象时 `ApplyAgentThinking`；不补 strict/tool_choice（`task_declarative_agent.go:45-51`）。
- ✅ 执行：`Host.ExecuteCachedAgent(ctx, input, spec)`。已知 wire → `json.Unmarshal` 失败报“Agent 接口返回格式无效” → `ParseAgentToolPayload(payload, wire)`（保留 stop reasons 与 usage，注释强调原生 compaction 不能把截断摘要当完整，`52-64`）；未知 wire → `parseDeclarativeAgent(ctx, adapter, body)`（`65`）。
- ✅ 流式 `streamDeclarativeAgent`：`body["stream"]=true`；chat 强制 `EnsureChatCompletionStreamUsage`；`ExecuteTextWireStream`；`event-stream`（忽略大小写）→ Flush/Result，成功则 `AttachPiUsage(result, ProviderPiUsageFromBody(data, wire))`；否则 JSON 解析 + `ParseAgentToolPayload`（`68-95`）。
- ✅ `parseDeclarativeAgent` 结果映射：`{mode:"text", text, toolCalls:[]}`；`reasoning` 仅非空时写；`AttachPiUsage(ProjectManifestUsage(parsed.Usage))`；toolCall → `{id, type:"function", function:{name, arguments}}`，`ThoughtSignature` 存在时写 `thoughtSignature`；**`text` trim 为空且无 toolCalls → 报“声明式 Agent 接口没有返回内容”**（`97-124`）。
- ✅ `bodyObject` 仅做 `map[string]any` 类型断言，失败返回 nil（`126-129`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`task_agent.go:35-37` 命中声明式 adapter 后调用。`RunDeclarativeAgentTask` 是 `Runner` 方法，经 `Runner.Host` 执行。
- 下游：`generation.AgentProtocolAdapterForContext`、`protocol.AgentAdapter`（`BuildAgent`、`ParseAgent`）、`wire_context.go`（`DeclaredAgentWire`/`ThinkingWire`）、`task_agent.go`（`ApplyAgentOutputLimit`/`ApplyAgentThinking`）、`task_stream.go`（`ExecuteTextWireStream`）、`agent.go`/`wire.go`（`ParseAgentPayload`、`NormalizeAgentToolChoice`、`AttachPiUsage`）。
- 跨域边：`provider/text → protocol`（Agent adapter facet 的执行与结果解析）；`provider/text ↔ generation`（canonical AgentRequests 类型）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：已知 wire 与自定义 wire 的分工（自定义线格式由插件映射、宿主只补思考）；非流式也保留 stop reasons/usage；`text` 与 toolCalls 都为空才判失败；`thoughtSignature` 透传。
- 反例：`RunDeclarativeAgentTask` 与 `RunAgentToolTask` 的“已知三协议”分支、`task_create.go` 的流式分支高度重复（body 校验、strict/thinking/tool_choice、SSE/JSON 两态、空文本报错）；后续新增协议需要同步改多处。
- 反例：Adapter 接口是 `AgentAdapter`（`BuildAgent`/`ParseAgent`），而普通文本走 `protocol.Adapter`（`BuildCreate`/`ParseCreate`）——两条接口体系并存，统一注册表之前形状割裂。
- 反例：结果 map 的 `toolCalls` 字段名、`thoughtSignature` 等 wire 语义直接嵌进任务结果 map，无类型。

## 5. 绿地重写落点（What if rewriting）

- 落点：在 `capability/provider/text`（或 `capability/protocol` 的 Agent facet）实现 `AgentAdapter` 的 `BuildAgent`/`ParseAgent`；执行与流解析归 task 侧；共用 body 校验/流两态解析抽到 `internal` 或 `protocol` 的中性执行器。
- 必须改变：已知 wire 与自定义 wire 的判断不再靠字符串空值；结果用 typed `AgentResult`；与 `task_create.go` 合并同一条“构造 → 执行 → 解析”管线；不自动重试（本文件目前无重试，继承 `task_agent.go` 的兼容链需删除）。
- 最小测试点：已知 wire 三协议与未知 wire 两种路径；空 text+calls 失败；reasoning/usage/thoughtSignature 透传；SSE 与 JSON 两态；可验证 `ParseAgent` 的 toolCalls 字段映射。

## 6. 证据

- `backend/internal/provider/text/task_declarative_agent.go:13-66` — 入口、BuildAgent、已知/未知 wire 分支与结果解析。
- `backend/internal/provider/text/task_declarative_agent.go:68-95` — 流式路径。
- `backend/internal/provider/text/task_declarative_agent.go:97-129` — 结果映射与空结果报错。
- `backend/internal/provider/text/task_agent.go:35-37` — 唯一调用入口。
