# `text/agent.go`

> 域：provider · 角色：协议中立 Agent 请求的校验与多线格式展开（Chat / Responses / Claude / Gemini）· 迁移判断：保留并重写（canonical→wire 翻译）/ 收敛合并（并入 protocol 适配器）· 代码量：约 571 行

## 1. 角色（承担什么）

画布 Agent 的“canonical 请求 → 各协议请求体”展开器：校验协议中立的 `generation.CanonicalAgentRequest`（消息、角色、工具调用、内容块、tool_choice），把系统提示并入会话，把 `@[tool:...]` 令牌还原为可读文字，然后按 `config.InterfaceType` 或声明式模式一次性生成 Chat Completions / Responses / Claude / Gemini 四种 wire 请求体。它是 provider/text 中最大的纯翻译文件，无 IO。

## 2. 业务逻辑（可验证的事实）

- ✅ **工具提及还原**（`:15-38`）：正则 `@\[tool:(\w+):(\d+):([^:\]]+):([^\]]+)\]` 匹配令牌，仅对第 3 段 label 做 `url.PathUnescape`，再把控制字符与 `% : ] " \` 重新 `%XX` 转义。动机（注释）：部分 Claude 中转（Kiro）会把百分号编码的中文标签误判为非法工具参数名而整单 400；令牌结构与 JSON 转义必须保持可解析。`ReadableMessages` 对每条消息的字符串 content 或 content 数组中 `type=="text"` 的 `text` 应用该函数（复制新 map，不改原请求）（`:41-71`）。
- ✅ **展开前校验**（`:74-90`）：`Messages` 为空 → “画布 Agent 请求缺少会话内容”；随后 messaging/tools/tool_choice 三项校验失败即返回，不做部分展开。
  - 消息：`type=="function_call"` 必须 `call_id` 与 `name` 非空且 `arguments` 为字符串；其余 `type` 非空即非法；`role` 仅 `system|user|assistant|tool`，`tool` 必须字符串 `tool_call_id` 与字符串 content；内容经 `ValidateCanonicalAgentContent`（`:92-123`）。
  - 工具：每项 `function.name` 非空（`:125-133`）。
  - tool_choice：仅字符串 `"auto"`/`"required"`，或 map `{type:"function", name!=""}`；其它（含 nil、`"none"`）报错“画布 Agent 请求缺少工具选择”（`:135-149`）。
- ✅ **系统提示并入**：`withCanonicalSystemPrompt` 先 trim；若已有同 role 且正文完全相同的 system 消息则跳过，否则前置一条 `{role:"system",content:prompt}`（`:152-163`）。
- ✅ **协议目标选择**（`:165-184`）：`declarative=true` → 同时产出 Chat、Responses、Claude（`ClaudeAgentBody(CanonicalAgentChatBody(req,true))` 再补 `model`）、Gemini 四份；`declarative=false` → `openai-response` 出 Responses，`claude-api` 出 Claude，**其余（含未知）出 Chat**。即非声明式路径不是显式枚举，未知 InterfaceType 默认 Chat。
- ✅ **Chat/Claude 会话构造**（`:187-255`）：相邻的 `type=="function_call"` 条目合并为一条 `role:assistant, content:nil, tool_calls:[...]`；Claude 下 `arguments` 从 JSON 字符串反序列化为对象；普通消息按 `role` 复制，内容经 `canonicalAgentContent(content, "chat"|"claude")`；`message.tool_calls` 统一补 `type:"function"` 并（Claude）把 `function.arguments` 对象化；Claude 的 system 内容拍平成纯文本；`PassReasoning && role=="assistant"` 时调用 `AttachCanonicalAgentReasoning(converted, message, claude)` 回传思考块；tool 消息带 `tool_call_id`。tools 原样复制；具名 tool_choice `{type:function,name}` 改写成 Chat 形状 `{type:"function",function:{name}}`。
- ✅ 所有 chat 类请求体固定写 **`parallel_tool_calls: true`**（注释：实测模型会一轮规划多个独立工具调用，执行侧按数组逐个执行；写死 false 会把 Agent 步数放大数倍）；`prompt_cache_key` 仅非 Claude 且非空时写入（`:247-253`）。
- ✅ **Responses 构造**（`:258-288`）：function_call 直出同名字段；`role:"tool"` → `{type:"function_call_output", call_id, output:content}`；其余消息转 `{role,content}` 并把 `tool_calls` 展开成紧随其后的 `function_call` 项；工具定义 = 克隆 function + `type:"function"`；顶层 `input/tools/tool_choice/parallel_tool_calls`，`prompt_cache_key` 可写。
- ✅ **Gemini 构造**（`:291-364`）：`role` 映射 user/model；function_call → `functionCall{id,name,args}`（`thoughtSignature` 透传），记录 id→name 供工具结果回填；system 收集后合并为 `systemInstruction`；tool → `functionResponse{id,name,response:{result:jsonValue}}`；相邻 function_call 或相邻 tool 结果合并进上一 turn 的 `parts`（并行调用同轮）；assistant 的 content 为空时 parts 置空，仍追加其 tool_calls 的 functionCall；`tools[0].functionDeclarations` 删除 `strict` 字段；`toolConfig.functionCallingConfig`：默认 `AUTO`，具名 → `ANY`+`allowedFunctionNames`，`required` → `ANY`。
- ✅ **内容块与媒体改写**（`:366-471`）：text → chat `{type:text,text}`、responses `input_text`、gemini `{text}`；`image_url` 的 mime 默认 `image/png`；data URL 需 `;base64,` 且 mime/data 非空才内联，否则按远程 URL 处理：
  - responses：图片 → `input_image{image_url}`（data URL 与远程都直传）；`file_url` → `input_file{filename, file_data|file_url}`；
  - claude：内联 → `image`（PDF 文件为 `document`）`source{type:base64,media_type,data}`；远程图片 → `image` + `source{type:url,url}`；其余远程文件 → text `"name: url"`；
  - gemini：内联 → `inlineData{mimeType,data}`；否则 `fileData{fileUri,mimeType}`；
  - chat：`image_url` 原样保留；`file_url` → `{type:"file",file:{filename,file_data|file_url}}`。
- ✅ `ValidateCanonicalAgentContent`（`:474-502`）：允许字符串或 part 数组；part 仅 `text`（text 必须 string）、`image_url`、`file_url`；素材 `url` 非空；`file_url` 还需 `name` 与 `mimeType` 非空。
- ✅ 辅助：`canonicalAgentJSONValue` 字符串尽可能 JSON 解析否则原值；`CanonicalAgentToolCalls` 用 marshal/unmarshal 统一成 map 列表（失败返 nil）；`canonicalAgentJSONObject` 非对象回落 `{}`；`CanonicalAgentText` 把 text、图片 URL、`"name: url"` 以 `\n` 拼接（`:504-553`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`task_agent.go:29` 在解析 thinking plan 后调用 `ExpandCanonicalAgentRequest(input.AgentRequests.Canonical, input.Config, declarative)`；`task_declarative_agent.go` 对声明式 adapter 使用同一展开。
- 下游：`generation.CanonicalAgentRequest` / `generation.Config` / `generation.AgentToolRequests`（输出 DTO 定义在 generation）；`model.ChannelInterfaceOpenAIResponse` / `ChannelInterfaceClaudeAPI`；同包 `ClaudeAgentBody`、`AttachCanonicalAgentReasoning`（wire_thinking.go）、`CloneStringAnyMap`、`stringField`、`InterfaceSlice`。
- 跨域边：`provider/text → generation`（canonical 请求/配置与四线请求 DTO 形状由 generation 拥有）；`provider/text → model`（接口类型枚举）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：canonical 语义与业务精度——工具提及 token 的“可读但不破坏结构”编码、并行工具调用固定开启、Claude 思考块回传、Gemini `thoughtSignature` 透传、并行 functionCall/结果同轮合并、按协议的内容块形状。这些是线上踩坑换来的映射，必须保留为表驱动/typed 子模块。
- 反例（重）：**一个 571 行文件混了四件事**——canonical 校验、Chat/Responses/Claude/Gemini 四套 wire 展开、媒体 data URL 改写、工具提及文本转义；任何协议变更都改这里，职责严重过载。应拆为 per-protocol builder + 纯校验函数。
- 反例：未知 `InterfaceType` 默认 Chat（`:180-182`），与 `task.go` 的旧回退链、`agent_payload.go` 的 default 解析同源：协议选择靠“兜底猜”，不是显式 `protocol.Registry.Resolve`。
- 反例：`CanonicalAgentText` 把图片/文件压成 URL 文本，System 合并只按整串相等判重；Gemini 静默删除 `strict`（能力差异未显式声明）；`canonicalAgentJSONObject` 对非法 arguments 回落 `{}`；`map[string]interface{}` 与 JSON 往返贯穿全文件，校验与构造之间靠约定而非类型。
- 反例：`declarative=true` 一次构造四份体，其中 Claude 里 `model` 单独补写（`:167-173`），而其它三份的 model 由调用方后补——同一函数的赋值责任不一致。

## 5. 绿地重写落点（What if rewriting）

- 落点：canonical 校验与“中立→协议”展开属于 `capability/protocol` 的纯内核或 `capability/provider/text/` 的 adapter 内部（依 `protocol.Adapter.BuildCreate` 分协议），不要放在 `generation` 的请求类型里做翻译；`capability/task` 只保留 Agent 会话语义（消息/工具结果/plan）。
- 必须改变：按协议拆文件/子包并用强类型 DTO；未知协议由注册表报错；素材/文本块/工具提及的规则以纯函数放在 `<sub>/internal` 并配表驱动测试；Gemini 的 `strict` 等能力差异走能力 facet，不静默删除。
- 要保留的语义：`@[tool:...]` 可读化且可逆、`parallel_tool_calls:true`、思考块顺序与签名、四种媒体映射、系统提示去重前置、tool_choice 三态。
- 最小测试点：非法消息/工具/choice 全部拒绝；system 去重；连续 function_call 合并；四协议各自内容块与工具转换；工具提及含中文/控制字符/百分号；媒体 data URL 与远程 URL 双路径；`PassReasoning` 开关。

## 6. 证据

- `backend/internal/provider/text/agent.go:15-71` — 工具提及正则与 `ReadableMessages`。
- `backend/internal/provider/text/agent.go:74-184` — 校验、系统提示合并与协议目标选择。
- `backend/internal/provider/text/agent.go:187-364` — Chat/Claude 会话、Responses、Gemini 三套构造与 `parallel_tool_calls`。
- `backend/internal/provider/text/agent.go:366-502` — 内容块/媒体映射与内容校验。
- `backend/internal/provider/text/task_agent.go:29` — canonical 展开调用点。
