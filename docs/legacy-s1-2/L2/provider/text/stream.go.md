# `text/stream.go`

> 域：provider · 角色：SSE 文本流解析、正文/推理提取、错误载荷识别与通用 map 助手（兼 protocol Agent 流解析器的门面）· 迁移判断：收敛合并（拆入 protocol 适配器）/ 明确退役（旧整包 SSE 解析）· 代码量：约 428 行

## 1. 角色（承担什么）

provider/text 的**文本流/响应解析公共层**，一个文件混了五件事：
1. `ParseTextEventStream`：把**完整** SSE 响应体合并成正文（“非增量读取的文本任务”）；
2. `StreamingTextDeltaParser` / `StreamingTextDelta`：增量推进的 SSE 帧解析与按协议取正文 delta（跨 chunk 半帧留在缓冲）；
3. 非流式响应/错误的提取：`ValidatePayload`、`ExtractTextPayload`、`ExtractResponseText`、`ExtractChatCompletionText`、`ExtractResponseReasoning`；
4. 通用助手：`FirstRawString`/`FirstNonEmpty`/`InterfaceSlice`/`CloneStringAnyMap`/`stringField`/`AttachPiUsage`；
5. `AgentStreamParser`：对 `protocol.TextAgentStreamParser` 的薄包装（真正的 Agent 事件状态机在 protocol 包）。

## 2. 业务逻辑（可验证的事实）

- ✅ **整包 SSE 解析** `ParseTextEventStream(data, protocolID)`（`:18-95`）：`bufio.Scanner` 初始缓冲 64KB、上限 `len(data)+1`；按行 `event:`/`data:`（多行 data 以 `\n` 连接后 TrimSpace）；空行/结尾触发 flush；空数据或 `[DONE]` 跳过；JSON 失败 → “流式文本事件解析失败：%w”；`event: error` 先 `ValidatePayload` 再报“上游流式文本请求失败”；**每个事件都** `ValidatePayload`；取正文：`responses` → `payload.delta` 原文；`claude-api` → `delta.type=="text_delta"` 时的 `delta.text`；其余按 Chat → 全部 `choices[].delta.content`（`StreamContentText` 支持 string 或 `[{text}]` 数组）。结果为空 → “流式文本接口没有返回内容”。
- ✅ **增量文本解析器**（`:114-180`）：`Consume(mimeType, chunk)` 仅当 mime **包含 `event-stream`**（忽略大小写）且 chunk 非空、`emit` 非 nil 时才累积；用正则 `\r?\n\r?\n` 找帧边界（`:16`），半帧留在 buffer；`Flush()` 处理末尾无空行的帧。`consumeFrame`：解析 event/data 行，空/`[DONE]` 跳过，**JSON 解析失败静默 return**，`StreamingTextDelta` 非空才 emit。**与整包解析器不一致：不调 `ValidatePayload`、不处理 `event: error`、坏帧被吞**。
- ✅ **按协议取 delta** `StreamingTextDelta`（`:182-206`）：`responses` 先取 `eventName` 否则 `payload.type`，仅当为 `response.output_text.delta`/`output_text.delta`/空/`message` 时返回 `payload.delta`；`claude-api` 仅 `delta.type=="text_delta"` → `delta.text`；其余 Chat 聚合所有 `choices[].delta.content`。协议识别是裸字符串，default=Chat。
- ✅ **错误载荷识别** `ValidatePayload`（`:208-220`）：`code` 为 float64 且 `!= 0` → `generation.NewPayloadError(msg 或 "请求失败")`；或 `error.message` 非空 → `PayloadError`；否则 nil。即把“HTTP 200 体内夹带的业务错误”统一成 typed 错误。
- ✅ **非流式正文提取**（`:222-293`）：`claude-api` 拼 `content[].type=="text"`；`responses` 取 `output_text`，空则 `ExtractResponseText`（`output[]` 中 `type=="message"` 的 `content[].text` 无分隔拼接）；Chat 调 `ExtractChatCompletionText`（先解包 `payload.data`，拼 `choices[].message.content` 与 `choices[].text`）。`ExtractResponseReasoning`（`:295-313`）：`output[]` 中 `type=="reasoning"` 的 `summary` 与 `content` 分片 `text` 去空白非空后以 `"\n"` 拼接。
- ✅ **空白语义**：`FirstRawString` 返回第一个非空串且**保留首尾空白**（流式 token 开头的空格如 `" user"` 不能被 trim，`:315-324`）；`FirstNonEmpty` 则 trim 后返回非空（`:326-334`）。`AttachPiUsage`：仅当 usage 非空才写 `result["usage"]`，空表示上游没报、保持未知（`:356-361`）；`CloneStringAnyMap` 是浅拷贝（`:342-349`）。
- ✅ **Agent 流门面**（`:363-428`）：`AgentStreamOptions{Wire, EmitText, EmitReasoning, ValidatePayload func(json.RawMessage) error, ParseCompleted func(json.RawMessage)(json.RawMessage,error)}`；`NewAgentStreamParser` 直接构造 `protocol.NewTextAgentStreamParser`（参数一一透传），`Consume`/`Flush` 委托，`Result()` 把 protocol 返回的合并 raw 解成 `map`；`DecodeRawPayload` 同理。真实 SSE + 供应商事件状态机（含 error/completed 分类）在 `protocol/text_agent_stream_parser.go`。
- ❓ 旧整包/增量解析 API（`ParseTextEventStream`、`NewStreamingTextDeltaParser`、`StreamingTextDelta`、`ExtractTextPayload`、`StreamContentText`、`FirstRawString` 等）在快照**非测试代码中没有任何跨文件调用**（`rg` 仅见本文件与 `agent_payload.go` 用 `ExtractResponseReasoning`、`agent.go` 用 `ExtractResponseText`）；可能只被测试或旧装配保留，是否已废弃需与 `stream_test.go` 对照确认。

## 3. 连接（谁用它 / 它用什么）

- 上游：`runner.go:46-56` 用 `NewAgentStreamParser` 并把 `ValidatePayload` 注入 `protocol` 解析器；`task_stream.go:50-70` 的 `PostStreamingAgent` 消费该 parser；`agent.go:97-100`、`agent_payload.go` 调 `ExtractResponseText`/`ExtractResponseReasoning`/`ValidatePayload`/`AttachPiUsage`；`task_stream.go:76`、`task_result.go:25`、`task_declarative_agent.go:86,106` 用 `AttachPiUsage`。
- 下游：`generation`（`HTTPError`/`PayloadError` 构造）、`protocol`（`TextAgentStreamParser`）；标准库 `bufio`/`encoding/json`/`regexp`。
- 跨域边：`provider/text → protocol`（Agent SSE 事件解析已迁 protocol）；`task_stream → provider/text`（流式执行结果）；`provider/text → generation`（typed 错误/usage）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：`FirstRawString` 与 `FirstNonEmpty` 的空白语义区分、`code!=0`/`error.message` 的 200 体内错误识别、Responses reasoning 取 `summary+content` 以换行拼、`succeeded` 才给最终正文之外的 `output_text` 优先回退——都是线上协议细节，应保留为 **protocol 适配器的 typed 解析**。
- 反例（重）：**同一种“按协议取 delta”的逻辑写了两遍**（整包 `ParseTextEventStream` 与增量 `StreamingTextDelta`），且行为已漂移：整包版校验载荷、识别 error 事件、坏 JSON 报错；增量版吞坏帧、忽略 error 事件。流式错误可能被静默当成“没有内容”。绿地应只有一份 per-protocol 事件解析器（在 protocol），整包读取由同一解析器驱动。
- 反例：协议分派靠 `protocolID` 裸字符串且 **default 回落 Chat**（`:50-63,184-205,223-243`），`"responses"`/`"claude-api"` 而非 protocol 常量；与 `task.go` 回退链、`agent_payload.go` 的 default 同源。
- 反例：428 行文件同时承担遗留整包解析、增量解析、非流式提取、12 个通用 map 助手与 Agent 门面；导出面极大（`FirstRawString`/`CloneStringAnyMap`/`stringField` 等被同包跨文件使用，却都是导出的）。真正的 Agent 状态机已经在 protocol，此处只剩转发——典型“迁移到一半的桥”。

## 5. 绿地重写落点（What if rewriting）

- 落点：SSE 帧解析 + 各协议 delta/正文/推理提取归 `capability/protocol`（按 adapter 的流式 facet，或 `protocol/internal/sse` 纯解析 + per-protocol 事件 mapper）；`capability/provider/text` 只保留调用 adapter 的 runner，不再自带 SSE 解析与 map 助手。
- 必须改变：删掉整包 SSE 解析器或让它复用同一协议事件解析器；错误事件/坏帧必须走统一 typed error（不得静默吞）；协议枚举化、未知 fail-closed；通用 `map[string]interface{}` 助手不跨文件导出，改 typed DTO。
- 要保留的语义：帧边界 `\r?\n\r?\n`、跨 chunk 半帧、`event:`+多行 `data:`、`[DONE]`、`event: error`、200 体内业务错误、`FirstRawString` 不 trim、Responses reasoning 拼 `\n`、`AttachPiUsage` 空即未知。
- 最小测试点：同一组 SSE 样本在整包与增量两条路径输出一致；跨 chunk 半帧与 `\r\n\r\n`；`[DONE]`/空事件/坏 JSON/error 事件；三协议 delta 与正文提取；`code!=0` 与 `error.message`；token 开头空格保留。

## 6. 证据

- `backend/internal/provider/text/stream.go:16-95` — SSE 帧边界、整包解析与错误处理。
- `backend/internal/provider/text/stream.go:97-206` — 内容/增量解析器与 per-protocol delta 表。
- `backend/internal/provider/text/stream.go:208-313` — `ValidatePayload`、非流式正文与 reasoning 提取。
- `backend/internal/provider/text/stream.go:315-428` — 空白语义、usage、Agent 流门面。
- `backend/internal/protocol/text_agent_stream_parser.go:116` — 真正的 Agent 流状态机与注入的 `ValidatePayload`。
- `backend/internal/provider/text/runner.go:46-56`、`task_stream.go:50-77` — 调用点。
