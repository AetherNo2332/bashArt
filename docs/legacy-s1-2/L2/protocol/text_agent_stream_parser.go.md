# `protocol/text_agent_stream_parser.go`

> 域：protocol · 角色：文本线 SSE 流式状态机（Chat/Responses/Claude 三线） · 迁移判断：保留并重写 · 代码量：约 584 行

## 1. 角色（承担什么）

一个纯内存状态机：消费上游 SSE 字节流，按 Chat Completions / OpenAI Responses / Claude Messages 三种线解析文本增量、思考增量、工具调用参数与终止事实，最终产出旧的 agent 结果 JSON（text/toolCalls/reasoning/reasoningBlocks/stopReason…）。它只做解析，不做网络与计费。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`TextAgentStreamOptions{Wire, EmitText, EmitReasoning, ValidatePayload, ParseCompleted}`——宿主可注入“错误载荷校验”和“completed 事件 → 结果”的转换；未注入 `ValidatePayload` 时用默认：顶层 `code` 为数字且非 0 取 `msg`（缺省“请求失败”）为错误；`error.message` 非空为错误（`text_agent_stream_parser.go:15-23, 134-144`）。
- ✅ 沿用：`Consume(mimeType, chunk)`：仅当 mime 含 `event-stream`、chunk 非空、未出错时追加 buffer 并消费帧；`Flush` 处理末尾未以空行结束的帧；帧边界 `\r?\n\r?\n`（`text_agent_stream_parser.go:13, 59-89`）。
- ✅ 沿用：帧内解析：`event:` 取事件名；`data:` 多行用 `\n` 拼接；`[DONE]` 记 `streamDoneSeen`；空 data 忽略；JSON 解析失败→错误“Agent 流式事件解析失败”；然后按 wire 分派 Chat（默认）/Responses/Claude（`text_agent_stream_parser.go:91-132`）。
- ✅ 沿用 Chat：遍历 `choices[]`：`delta.content`（字符串或 `[{text}]` 数组）→文本；`reasoning_content|reasoning|reasoning_text` → 思考；`delta.tool_calls[]`：index 缺省用数组下标；id 非空更新并记映射；`function.name` **追加**、`function.arguments` **追加**；`finish_reason` 非空记 stopReason 并置 `terminalEventSeen`（`text_agent_stream_parser.go:193-223, 494-508`）。
- ✅ 沿用 Responses：事件类型取 `event:` 或 payload.type；`response.output_text.delta`/`output_text.delta`→文本；`response.reasoning*.delta`→思考；`response.output_item.added` 且 item.type=function_call→按 `output_index` 建 tool call（id 取 call_id 或 id）；`response.function_call_arguments.delta` 追加、`.done` 覆盖；`response.completed` 保存 `response`（供 ParseCompleted），`incomplete/failed` 取 status：`failed/cancelled/canceled` 报错“上游返回 <status>，这一步没有完成”，否则置 terminal+done，并算 stopReason（incomplete 取 `incomplete_details.reason`，缺省 incomplete）（`text_agent_stream_parser.go:146-191, 510-532`）。
- ✅ 沿用 Claude：`content_block_start`：text→文本；thinking→文本+签名，记 thinking 块；redacted_thinking→记 data；tool_use→input(JSON 对象) 转 arguments（`{}` 视为空）；`content_block_delta`：text_delta→文本；thinking_delta→思考并累加块；signature_delta→累加签名；input_json_delta→追加 partial_json；`message_delta` 的 stop_reason→stopReason+terminal；`message_stop`→streamDoneSeen；`error`→错误（message 缺省“Claude 上游返回失败”）（`text_agent_stream_parser.go:225-308`）。
- ✅ 沿用：结果：有 `p.err` 直接返回；**没有 terminalEventSeen 且没有 streamDoneSeen** → 报“上游流式响应提前中断：未收到结束标记”；有 `completed` 时必须有 `ParseCompleted`（否则“Agent 完成事件解析器未配置”），解析失败或非 JSON 报错，合并已流出的 text/reasoning/stop；否则组装 `{mode:"text",text,toolCalls}`（可带 `reasoningBlocks`、`reasoning`、`reasoningWire`）；text 为空且无 toolCalls → 报“画布 Agent 接口没有返回内容”；工具调用按 index 排序，要求 id 与 name 都非空（缺失的跳过），arguments 空→`"{}"`，否则**必须能解析为完整 JSON**（否则报“Agent 工具参数不是完整 JSON”），输出 `{id,type:"function",function:{name,arguments}}`（`text_agent_stream_parser.go:348-451`）。
- ✅ 沿用：终止事实：`stopReason` 文本+`stopReasonKind`（stop→stop；tool_calls/function_call/tool_use→tool_calls；length/max_tokens/max_output_tokens→length；model_context_window_exceeded→context_limit；pause_turn→pause；refusal→refusal；content_filter→content_filter；incomplete→incomplete_unknown；其它/空→unknown）；并写 `terminalEventSeen`/`stopReasonPresent`/`streamDoneSeen`（`text_agent_stream_parser.go:534-583`）。
- ✅ 沿用：`reasoningWire`：结果含 reasoning 或 reasoningBlocks 时写 wire 名（`text_agent_stream_parser.go:552-559`）。
- ❓ `Consume` 只在 mime 含 `event-stream` 时解析；非 SSE 的 JSON 响应不在此处理（由 `ParseAgent`/`ParseCompleted` 路径负责）。
- ❓ 流式错误默认只认 `code` 数字非 0 与 `error.message`；上游用 `status=failed`/字符串 code 的错误事件需靠 `ValidatePayload` 注入（宿主侧），否则可能被当普通事件忽略。

## 3. 连接（谁用它 / 它用什么）

- 上游：`provider/text`（旧仓 `provider/text/stream.go`、`task_stream.go`、`task_declarative_agent.go` 等 import protocol 并使用 `TextAgentStreamParser`）；`generation` 的流式执行路径通过 `provider/text` 间接使用；旧 `text_agent_stream_parser_test.go` 4 个 Test 直接验证。
- 下游：`encoding/json`、`errors`、`fmt`、`math`、`regexp`、`sort`、`strings`；`TextAgentStreamOptions` 的回调用宿主注入，不 import 宿主。
- 跨域边：`provider/text → protocol`（旧）；`task`/文本回放依赖其输出的 agent JSON 合同（`provider/text/replay.go` 等，旧）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：三条线的增量/工具参数/思考块/签名解析规则非常具体（签名不归一、思考块顺序、tool arguments 必须完整 JSON、`[DONE]` 与终止事件双判、提前中断报错），是线上打磨的流式精度；应保留为 `capability/provider/text` 的流式状态机。
- 归属：文本流式解析属于 `provider/text`（PR13 04 §1.3 把 text 三线统一到 `capability/provider/text`），旧仓放 protocol 导致“协议翻译包”承担 584 行 SSE 业务；绿地 `foundation/sseframe` 只做 SSE 编码与游标（`sseframe.go:1-3`），不是 provider 流解析，不能用错落点。
- 设计：状态机集中在一个 struct，几乎所有方法都在改字段（`buffer/text/reasoning/toolCalls/...`）；对三线用 `switch wire` 分派。可读但不易单测分支（好在已有 4 个测试覆盖三线与截断）。绿地宜按 wire 拆三个解析器 + 共用终止判定。
- 未决：Chat 的 `name` 是“追加”语义（分片 name），Claude tool_use 的 input 可能是对象/字符串；`response.completed` 的 completed 结果与流式 text 合并规则（text 覆盖 completed 的 text）需明确；`completedResult` 的 `ParseCompleted` 回调是宿主强耦合点，绿地可用合约类型替代回调。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider/text`（各 wire 的 stream/internal 解析器）+ `foundation/sseframe` 只做帧编码（若需要复用帧边界解析可放 provider/text 内部）；不再放 `capability/protocol`。
- 保留：三线事件映射；工具调用按 index/id 归并与参数拼接；参数必须完整 JSON；终止双判（terminalEvent 或 `[DONE]`）与提前中断报错；思考块/签名保真；stopReason 归一表；`text==\"\" && no toolcalls` 报错；reasoningWire 标记。
- 改变：用 host 注入的 `ValidatePayload`/`ParseCompleted` 可保留为函数字段，但改窄接口/类型；错误分类用哨兵；未知错误事件（如 Claude `error` 已处理、Chat 业务 code）纳入默认或要求显式校验；拆三线实现便于 table-driven。
- 最小测试点：三线文本/思考/工具增量；分片 arguments 拼接与不完整 JSON 拒绝；`[DONE]` vs 终止事件 vs 提前断流；Responses completed 走 ParseCompleted；Claude thinking 块顺序与 signature；空结果报错；错误 payload 两种形态。

## 6. 证据

- `backend/internal/protocol/text_agent_stream_parser.go:15-57` — 选项与状态。
- `backend/internal/protocol/text_agent_stream_parser.go:59-145` — 帧消费与默认错误。
- `backend/internal/protocol/text_agent_stream_parser.go:146-308` — 三线事件处理。
- `backend/internal/protocol/text_agent_stream_parser.go:348-451` — 结果校验与工具调用。
- `backend/internal/protocol/text_agent_stream_parser.go:510-583` — 状态归一/终止事实。
- `backend/internal/protocol/text_agent_stream_parser_test.go` — 4 个测试。
- `backend/internal/provider/text/stream.go:13` 等 — 旧仓 provider/text 引用 protocol 流解析。
- 绿地对照：`foundation/sseframe/sseframe.go:1-3`（只做字节布局/游标，不做 provider 语义）。
