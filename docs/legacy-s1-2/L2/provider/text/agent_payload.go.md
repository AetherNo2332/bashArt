# `text/agent_payload.go`

> 域：provider · 角色：Agent 非流式响应解析 + 工具选择归一化 · 迁移判断：保留并重写（解析内核）/ 收敛合并（兼容改写）· 代码量：约 164 行

## 1. 角色（承担什么）

`ParseAgentPayload` 把完整（非流式）的上游响应按协议解析成统一 Agent 结果 `{mode:"text", text, reasoning?, reasoningBlocks?, toolCalls, ...}`；`NormalizeAgentToolChoice` 在发首个请求前按协议/思考开启状态改写 `tools`/`tool_choice`。停止原因的“语义分类”不在此处，由调用方通过 `StopReasonHooks` 注入（`:10-17`）。

## 2. 业务逻辑（可验证的事实）

- ✅ 统一入口：先 `ValidatePayload(payload)`；初始化 `mode=text`、空 `text`、空 `toolCalls`；用 `AttachPiUsage(result, ProjectPiUsage([]payload, protocolID))` 归因 usage（`:20-25`）。
- ✅ 协议分派：`protocolID == "responses"` → Responses；`== "claude-api"` → Claude；**其余一律按 Chat 解析**（`:26-32`）。未知协议不会报错——兼容性反例。
- ✅ Claude 解析（`:35-69`）：遍历 `content[]`：
  - `text` 累加正文；`thinking` 把 `thinking`/`text` 累加到 `reasoning` 并记入 `reasoningBlocks`（保留 `thinking` 与 `signature`）；`redacted_thinking` 保留 `data`；
  - `tool_use` 把 `input` `json.Marshal` 成字符串 `arguments`，得到 `{id,type:"function",function:{name,arguments}}`；
  - `MarkReasoningWire(result, protocolID)`；**正文为空且无工具调用**时报错“Claude Agent 接口没有返回内容”（`:62-64`）；
  - `stop_reason` 经 `hooks.ApplyStopReason`，`ApplyStopFacts(result, true, raw非空, true)`（非流式即终态）。
- ✅ Chat 解析（`:71-94`）：`choices` 为空报错“画布 Agent 接口没有返回 choices”；**只看 `choices[0]`**；`message.content` 为正文；reasoning 取 `reasoning_content` 优先、`reasoning` 次之；`tool_calls` 映射为 id/name/arguments**字符串**；`finish_reason` 走 hooks；`MarkReasoningWire`。注意 Chat 分支没有空内容报错，且忽略后续 choices。
- ✅ Responses 解析（`:96-121`）：正文取 `output_text` 优先、否则 `ExtractResponseText`；reasoning 取 `ExtractResponseReasoning`；仅 `output[]` 中 `type=="function_call"` 的项成为工具调用，`id` 取 `call_id` 优先、否则 `id`；`status` 经 `hooks.ResponsesStatusFailed` 为真则报错“上游返回 %s，这一步没有完成”（`:111-114`）——`failed/cancelled` 按解析失败而非“内容不完整”；最后 `ResponsesStopReason("", payload)` + `ApplyStopFacts(..., true, raw非空, true)`。
- ✅ `NormalizeAgentToolChoice`（`:132-149`）：
  - 三协议中若 `tools` 为空（按 map 列表计数）→ **删除 `tools` 与 `tool_choice`**，避免部分上游拒绝空工具数组（`:133-139`）；
  - `chat-completion` 且（thinking 开启 或 `tool_choice` 恰为字符串 `"auto"`）→ **删除 `tool_choice`**（注释：Chat 有工具时默认自动选择，显式 auto 反而降低兼容性；推理端点不认强制选择）（`:140-142`）；
  - `claude-api` 且 thinking 开启：`tool_choice` 非 auto/none 时强制改成 `{"type":"auto"}`（思考下只接受 auto/none，强制会 400）（`:143-148`）。
- ❓ `hooks` 各函数字段未判空，调用方必须提供四个回调，否则 panic；`ApplyStopFacts` 的 `terminalEventSeen/stopReasonPresent/streamDoneSeen` 语义由 cloud agent 运行时定义（`:12-17`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`runner.go:38`（`ParseAgentToolPayload` → `ParseAgentPayload(..., r.Host.StopReasons)`）；`NormalizeAgentToolChoice` 由 `task_agent.go:66`、`task_declarative_agent.go:39` 在发请求前调用。
- 下游：同包 `ValidatePayload`、`AttachPiUsage`/`ProjectPiUsage`、`InterfaceSlice`、`stringField`、`MarkReasoningWire`、`ExtractResponseText`、`ExtractResponseReasoning`（wire*.go）；`generation` 的停止原因与 usage 语义由 `StopReasonHooks` 反向注入。
- 跨域边：`provider/text → generation`（usage 归因/停止原因语义）；读到的是 Agent 运行时会话层语义，不是计费裁决。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：三协议响应到统一 Agent 结果的字段映射（含 reasoning 块签名、redacted_thinking、`call_id` 回退、Responses `failed/cancelled` 视为失败）是线上精度，应保留为 typed parser。
- 反例：`StopReasonHooks` 用四个函数字段把会话运行时的停止原因语义反灌进“纯解析”文件，依赖调用方全部非空；协议识别靠裸字符串且 **default 落到 Chat**；`NormalizeAgentToolChoice` 把“兼容性修补”（删 tools、删 tool_choice、强制 auto）藏在请求构造后，属于与 `RetryAgentToolCompatibility` 同类的静默改写，业务不可见。
- 反例：结果用 `map[string]interface{}` 承载，字段名（`reasoningBlocks`、`toolCalls`、`reasoning`）由字符串约定；Chat 分支只取首 choice、无空内容校验，与 Claude 分支的严格性不一致。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider/text/` 各协议 `ParseCreate` 的 Agent 结果解析（`AgentCapability` 的输出），结果改为强类型 `AgentResult`；停止原因分类留在 `capability/task` 或 `generation` 的 agent 用例，通过枚举/字段回传，不用钩子反注入。
- 必须改变：未知协议 fail-closed；工具数组为空/`auto` 的“删字段”兼容策略要么删除，要么作为显式能力协商在请求构造阶段处理并记录；把 Responses `failed/cancelled` 的失败语义保留为 typed error。
- 最小测试点：三协议正常/空内容/仅工具调用/多 choice 的解析；thinking 块签名往返；`NormalizeAgentToolChoice` 的 4 条分支表驱动；未知 protocolID 报错。

## 6. 证据

- `backend/internal/provider/text/agent_payload.go:10-33` — `StopReasonHooks` 定义与协议分派。
- `backend/internal/provider/text/agent_payload.go:35-121` — Claude/Chat/Responses 三种响应解析与失败判定。
- `backend/internal/provider/text/agent_payload.go:128-149` — `NormalizeAgentToolChoice` 的四条改写规则。
- `backend/internal/provider/text/runner.go:38`、`task_agent.go:66`、`task_declarative_agent.go:39` — 调用点。
