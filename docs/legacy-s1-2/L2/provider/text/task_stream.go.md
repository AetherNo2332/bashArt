# `text/task_stream.go`

> 域：provider · 角色：文本请求执行（非流式 / 流式）与 SSE 结果组装 · 迁移判断：保留并重写 · 代码量：约 99 行

## 1. 角色（承担什么）

文本响应入口的统一执行层：`RequestTextProvider` 根据 `stream` 选择 JSON 或流式；流式路径与 agent 共用 SSE 解析器；还包含声明式路径的 `ExecuteTextWireStream`（含 chat `stream_options` 被拒时的一次重试）与错误判定。

## 2. 业务逻辑（可验证的事实）

- ✅ 非流式：`Host.PostJSON` 拿 map → `ParseAgentToolPayload(payload, protocol)` → 取 `text`/`reasoning`/`usage`；**`text == ""` 直接报错**“文本接口没有返回内容”（`task_stream.go:13-30`）。
- ✅ 流式：`PostStreamingTextResult` 委托 `PostStreamingAgent`（与 Agent 共用同一套 SSE 解析，理由是正文/推理摘要/供应商错误语义一致）；`text == ""` 报错“流式文本接口没有返回内容”（`task_stream.go:37-48`）。
- ✅ `PostStreamingAgent`：强制 `body["stream"]=true`；`chat-completion` 必须能加流式 usage（`EnsureChatCompletionStreamUsage`，失败即返错）；`Host.PostStream(..., parser.Consume)`；若 `Content-Type` 不含 `event-stream`（忽略大小写）→ 按 JSON 解析并 `ParseAgentToolPayload`；否则 `parser.Flush()` → `parser.Result()`，成功时 `AttachPiUsage(result, r.ProviderPiUsageFromBody(data, protocol))`（`task_stream.go:50-79`）。
- ✅ 声明式流兼容：`ExecuteTextWireStream` 先 `Host.ExecuteStream`；仅当 `wire == protocol.TextWireChatCompletion` 且错误被 `StreamUsageOptionRejected` 判定为“上游拒绝 stream_options”时，`delete(body,"stream_options")`、新建 parser 再执行一次（`task_stream.go:81-91`）。
- ✅ `StreamUsageOptionRejected(err)`：必须能 `errors.As` 到 `generation.HTTPError`，再以 `StatusCode` + `[]byte(Body)` 交给 `StreamUsageOptionRejectedResponse` 判定（`task_stream.go:93-99`）。
- ❓ `StreamUsageOptionRejectedResponse` 的具体状态码/错误文本白名单在 `request_compatibility.go`，需核；该重试是“自动降级关闭 usage 统计”，会改变后续 usage 记账，属于兼容性取舍。
- ❓ `PostStreamingText` 仅返回 `.Text`，丢掉 reasoning/usage，仅旧调用方使用；新路径走 `PostStreamingTextResult`。

## 3. 连接（谁用它 / 它用什么）

- 上游：`task.go:35,57,78,107` 调 `RequestTextProvider`；`task_agent.go` 等调用 `PostStreamingAgent` / `PostStreamingTextResult`；`task_create.go:47` 调 `ExecuteTextWireStream`。
- 下游：`runner.go` 的 `Host.PostJSON`/`PostStream`/`ExecuteStream`；`agent.go` 的 `AgentStreamParser`/`ParseAgentToolPayload`；`wire_usage.go` 的 `AttachPiUsage`/`ProviderPiUsageFromBody`；`wire.go` 的 `EnsureChatCompletionStreamUsage`。
- 跨域边：`provider/text → generation.HTTPError`（错误类型）与 `protocol`（`TextWireChatCompletion`）；上游 HTTP 由 bootstrap 的 Host 实现，说明文本包只在接口上“无网络”。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：非流式/流式必须同一解析语义；`text==""` 视为失败（防止空结果静默成功）；非 SSE 响应按 JSON 兜底；流式结果补 usage 投影。
- 反例：自动兼容重试藏在传输层：`stream_options` 被拒就删掉再试、strict tools 被拒就剥离再试——重试次数、可观测性与计费影响都不可见；PR13 要求适配器统一传输形状但**不得吞掉领域差异化失败语义**（`greenfield/05-gen2-impact-and-legacy-distillation.md:28`）。返回错误还是降级应由显式能力/策略决定。
- 反例：`TextResult` 由无类型 map 字段取值（`stringField(parsed,...)`）；错误判定通过 `generation.HTTPError` 字符串 body 匹配。
- 反例：流式与非流式对“非 SSE 响应”的处理不一致（流式错误信息为“Agent 接口返回格式无效”）。

## 5. 绿地重写落点（What if rewriting）

- 落点：执行循环归 `capability/task` 文本执行用例或 `capability/provider` 的传输执行子包；SSE 帧解析放 `foundation/sseframe`（distilled 已点名），协议 `ParseCreate`/流式解析在 `capability/provider/text` 各协议适配器。`text` 子包只消费注入的 `Fetch`/流回调。
- 必须改变：删除自动 `stream_options` 重试与 strict 重试（或改成显式 compat 档位并在开始前决定）；`text==""` 改为 typed `ErrEmptyText`；HTTP 错误分类用类型化错误而非 body 文本匹配。
- 最小测试点：非流式空文本报错；流式 SSE 与 JSON 两种 content-type；usage 补挂；`stream_options` 被拒时不再自动重试（或按显式策略可测）；parser 在 Flush 后输出完整文本。

## 6. 证据

- `backend/internal/provider/text/task_stream.go:13-30` — 非流式请求与空文本校验。
- `backend/internal/provider/text/task_stream.go:37-79` — 流式委托、`stream=true`、chat usage 选项、SSE/JSON 分支、usage 补挂。
- `backend/internal/provider/text/task_stream.go:81-99` — `stream_options` 兼容重试与错误判定。
