# `text/task_create.go`

> 域：provider · 角色：声明式文本请求创建执行（思考参数注入 + 流式解析） · 迁移判断：保留并重写 · 代码量：约 64 行

## 1. 角色（承担什么）

`ExecuteProtocolCreateRequest`：接收已由 `protocol` 侧构造的 `RequestSpec`，为声明式文本请求注入 thinking 参数，并按 `Mode=="text"` 决定 wire；普通非流式直接执行，流式则用 `AgentStreamParser` 消费并返回 `protocol.Result`。是“协议构造”与“传输执行”的接缝。

## 2. 业务逻辑（可验证的事实）

- ✅ wire/thinking 解析：仅当 `input.Mode == "text"` 时 `wire = DeclaredTextWire(ctx, InterfaceType)`、`thinkingWire = ThinkingWire(ctx, InterfaceType, false)`；否则都为空（`task_create.go:12-19`）。
- ✅ `wire == ""`（插件自定义线格式，如 Gemini generateContent）：只补 `ApplyThinking(body, input, thinkingWire)`（当 thinkingWire 非空且 body 是 JSON 对象），随后 `Host.ExecuteProtocol(ctx, config, spec)` 并返回 `(data, nil, err)`——响应解析由插件负责（`task_create.go:20-30`）。
- ✅ 文本 wire 非空但 `spec.Body` 不是 JSON 对象 → 报错“声明式文本请求体必须是 JSON 对象”（`task_create.go:31-34`）。
- ✅ 非流式：注入 thinking → `Host.ExecuteProtocol` → 返回 `(data, nil, err)`（`task_create.go:37-40`）。
- ✅ 流式：`body["stream"]=true`；`chat-completion` 追加 `EnsureChatCompletionStreamUsage`（失败即返错）；`ExecuteTextWireStream`（见 `task_stream.go`）拿 parser；若 `err != nil` 或 content-type 不是 `event-stream`，返回 `(data, nil, err)`；否则 `Flush` → `Result` → 取 `text`，空则报错“流式文本接口没有返回内容”；最终返回 `protocol.Result{Text, Reasoning, Usage}`（`task_create.go:41-63`）。
- ❓ 流式返回 `(data, nil, err)` 时，调用方是否按 JSON 再解析同一份 `data` 决定最终结果；该约定在 task/worker 侧，需核。
- ❓ `DeclaredTextWire` / `ThinkingWire` 对协议与插件注册的判定在 `wire_context.go`；`Mode != "text"`（如 agent）在这里不注入 thinking，由别处处理。

## 3. 连接（谁用它 / 它用什么）

- 上游：旧的声明式文本创建执行路径调用 `ExecuteProtocolCreateRequest`（`grep ExecuteProtocolCreateRequest` 可见调用方在 bootstrap/task 执行侧）；`task_agent.go` 有类似的 inline 路径。
- 下游：`wire_context.go`（`DeclaredTextWire`/`ThinkingWire`）、`wire.go`（`ApplyThinking`、`EnsureChatCompletionStreamUsage`、`bodyObject`）、`task_stream.go`（`ExecuteTextWireStream`）、`runner.go` 的 `Host.ExecuteProtocol`、`protocol.RequestSpec`/`protocol.Result`。
- 跨域边：`task → provider/text`（声明式创建执行，接 `protocol` 的 `RequestSpec`）；`provider/text → protocol`（wire 常量与结果类型）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：`wire==""` 时只补 thinking 不接管响应、流式空文本即失败、非 JSON 对象显式报错——都是边界精度。
- 反例：与 `task_agent.go` 存在两套几乎平行的“可能流式、可能非流式、解析 SSE/JSON”的创建执行路径，只是入口（`RequestSpec` vs 内联 body）；容易行为漂移（如错误文案分别为“Agent 接口返回格式无效”与“流式文本接口没有返回内容”）。
- 反例：返回 `(data, *Result, error)` 三元组，其中 `Result` 仅在 SSE 分支有值、否则 nil，由调用方猜测；兼容重试（`stream_options`）隐藏在 `ExecuteTextWireStream`。
- 反例：依赖 `generation.Input` 的字段与 `protocol` 的 `RequestSpec` 同时存在，两侧形状并存。

## 5. 绿地重写落点（What if rewriting）

- 落点：作为 `protocol.Adapter` 的 `RequestAwareCreateParser`/`ParseCreate` 流程的一部分，归 `capability/provider/text` 的对应协议适配器；执行结果统一为强类型 `CreateOutcome`（body/data + 已解析 Result），不返回三元组。
- 必须改变：流式/非流式由协议适配器与 task 执行器各负其责；取消自动兼容重试；`Mode != "text"` 的 thinking 归属显式声明。
- 最小测试点：三 wire 的声明式 body 注入 thinking 前后一致；插件 wire 不改 body 只补 thinking；非对象 body 报 typed error；SSE 空文本报错。

## 6. 证据

- `backend/internal/provider/text/task_create.go:11-64` — 全部入口与分支。
- `backend/internal/provider/text/wire_context.go` — `DeclaredTextWire` / `ThinkingWire`。
- `backend/internal/provider/text/task_stream.go:81-99` — 被调用的 `ExecuteTextWireStream` 与兼容重试。
