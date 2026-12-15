# `text/agent_claude.go`

> 域：provider · 角色：Chat 形状请求 → Claude Messages 请求体转换器 · 迁移判断：收敛合并（并入 `protocol` 的 claude-api 适配器）· 代码量：约 131 行

## 1. 角色（承担什么）

把“Chat Completions 形状”的 Agent 请求（messages / tools / tool_choice，含 `tool_calls` 与 `reasoning_blocks`）翻译成 Claude Messages API 的请求体：合并 system、把工具调用与结果改写为 Claude content block、转换工具定义并加 prompt cache 标记。它不发起请求、不校验业务，属于纯协议翻译层，被 `agent.go` 的 canonical 展开与 `task_agent.go:60` 的兜底路径调用。

## 2. 业务逻辑（可验证的事实）

- ✅ 默认 `max_tokens = 4096`（`agent_claude.go:11`）；调用方（`task_agent.go`）随后按输出上限覆盖。
- ✅ system 消息不放在 messages：逐条 `TrimSpace` 后以 `"\n\n"` 合并成单个 text block，并附 `cache_control: {"type":"ephemeral"}`；空内容跳过（`:18-23,51-56`）。
- ✅ `role:"tool"` 消息 → `role:"user"` 消息，内容为单个 `tool_result` block：`tool_use_id` 取 `tool_call_id`，`content` 为原文字符串（`:24-29`）。
- ✅ 角色映射：`assistant` 保持，其余（user 等）一律 `user`（`:83-88`）。
- ✅ 带 `tool_calls` 的 assistant 消息：content 被替换为 block 数组，顺序固定为 **`reasoning_blocks` 在前、`tool_use` 在后**；`tool_use.id` 取 `tool_calls[].id`、`name` 取 `function.name`、`input` 取 `ClaudeToolInput(function.arguments)`（`:35-48`）。注释明确思考块必须原样带回签名，依赖 `wire_thinking.go` 的 `AttachCanonicalAgentReasoning` 产出（`:37`）。
- ⚠️ 同一分支里 assistant 原 `content`（文本）被丢弃，只保留 reasoning 块与 tool_use；若模型同一轮既有正文又有工具调用，正文不会进入历史（`:31-48`）。
- ✅ `ClaudeToolInput`：字符串先 `json.Unmarshal`，成功且非 nil 用解析值；否则原值（非 nil）直传；nil 回落为 `{}`（`:90-102`）——**无效 JSON 参数被静默换成空对象**，请求仍“合法”。
- ✅ tools：只保留带 `function` 的项 → `{name, description, input_schema: function.parameters}`；最后一个工具附 `cache_control: {"type":"ephemeral"}`（`:58-75`）。system + 最后一个工具共两处 ephemeral 缓存锚点。
- ✅ `tool_choice` → `ClaudeToolChoice`：字符串 `required`→`{"type":"any"}`；`none`→`{"type":"auto"}`；其它字符串→auto；map 里有 `function.name` 或 `name`→`{"type":"tool","name":...}`；其余回落 auto（`:104-125`）。`none` 被映射成 auto，与“禁用工具”语义不符，靠调用方避免产生（`agent.go` 的 canonical 校验只允许 `auto`/`required`/具名）。
- ✅ `IsAutoAgentToolChoice`：字符串且大小写不敏感等于 `"auto"`（`:127-131`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`agent.go:170,179`（canonical Claude 请求由 `CanonicalAgentChatBody(..., true)` 再转一次）；`task_agent.go:60`（Claude 子请求缺失时兜底转换）。
- 下游：只依赖标准库与同包 `stringField`，以及调用方提供已带 `reasoning_blocks` 的请求 map；无网络/DB。
- 跨域边：`provider/text → protocol(claude-api 线格式)`；无跨域业务数据依赖。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：Claude 协议的三处线上精度——system 合并 + 缓存标记、思考块必须位于本轮内容最前并保留签名、tool_result 归属 user 消息；这些是真实中转/Claude 端打磨出来的形状（`:37,51-56,71-73`）。
- 反例：`none → auto` 的 tool_choice 映射（`:111-112`）会静默放宽约束；invalid JSON 的 arguments 被 `{}` 掩盖（`:94-101`）；assistant 文本在带 tool_calls 时被丢弃（`:35-48`）。三者都是“让请求别 400”的防御式改写，把错误推到模型行为层。
- 反例：用无类型 `map[string]interface{}` 做形状转换，并依赖 `reasoning_blocks` 这个隐式键；协议翻译、canonical 语义与调用方兜底混在同一个导出函数里，没有“参数错误”这一显式失败面。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider/text/`（claude-api 的 `protocol.Adapter`，或 `capability/protocol` 内部纯翻译子包）中的**单一 BuildCreate 实现**；不再由三处调用各自转换。
- 保留的语义：system 合并与缓存锚点、thinking 块顺序与签名回传、tool_result→user、tool_use 参数对象化、`max_tokens` 默认 4096。
- 必须改变：参数非法/文本丢失/`none` 约束应显式报错或结构化保留，不做静默降级；用强类型 DTO 表达 canonical 与 wire；`tool_choice` 用枚举而不是字符串 switch。
- 最小测试点：带 tool_calls+reasoning_blocks 的 assistant 消息块顺序；system 多条合并与缓存字段；`required`/具名/非法 tool_choice；无效 arguments 的行为；多轮 tool 结果回放。

## 6. 证据

- `backend/internal/provider/text/agent_claude.go:10-81` — `ClaudeAgentBody` 全流程（system、tool、tool_calls、tools、choice）。
- `backend/internal/provider/text/agent_claude.go:90-125` — `ClaudeToolInput` 与 `ClaudeToolChoice` 的兜底映射。
- `backend/internal/provider/text/agent.go:167-179` — 声明式/非声明式 Claude 请求的构造点。
- `backend/internal/provider/text/task_agent.go:55-61` — Claude 子请求缺失时的兜底调用。
