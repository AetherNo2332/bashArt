# `text/task.go`

> 域：provider · 角色：文本任务协议分派与三协议请求构造（旧回退链所在） · 迁移判断：明确退役（回退链）/ 保留并重写（三协议构造） · 代码量：约 112 行

## 1. 角色（承担什么）

文本任务执行入口：`RunTextTask` 先看有没有声明式插件适配器，否则按 `InterfaceType` 硬编码分派到 `chat-completion` / `openai-response` / `claude-api` 三条 `Runner` 路径，**default 分支落到旧的 `RunLegacyTextTask`**。同时承担三协议的请求体构造（消息、系统提示、图片/视频内容块、thinking、输出上限）。

## 2. 业务逻辑（可验证的事实）

- ✅ 声明式适配器优先：若 `generation.DeclarativeProtocolAdapterForContext(ctx, input.Config.InterfaceType)` 存在，直接 `Host.DeclarativeTask(ctx, input)`（`task.go:13-15`）。
- ✅ 三协议分派：`"chat-completion"`、`"openai-response"`、`model.ChannelInterfaceClaudeAPI` 分别进入 `RunChatCompletionsTextTask` / `RunResponsesTextTask` / `RunClaudeTextTask`；**其余任何值走 `RunLegacyTextTask`**（`task.go:16-24`）。
- 🛠️ **遗留硬编码回退链（PR13 明确要求删除）**：
  - 未知 `InterfaceType` 默认按 Responses API 调 `/responses`（`RunLegacyTextTask`，`task.go:27-47`）；
  - 失败时 `ShouldFallbackTextToChat(err)` 为真则**再试 Chat Completions**，两条都失败时拼错误 `文本接口请求失败：Responses API %v；Chat Completions %v`（`task.go:35-45`）；
  - 所以一次请求可能命中两个上游端点、两次计费/日志；且失败归因被合并。PR13 要求统一 `chat-completion`/`openai-response`/`claude-api`，经 `protocol.Registry` 单轴装配，**严禁复刻此回退链**（`PR13 greenfield/04-slice2-w1bc-spec.md:70`、`distilled/02-task-generation-models.md:77-78`）。
- ✅ Chat Completions 请求：`system` 仅当 `TrimSpace(SystemPrompt) != ""` 时作为首条消息；接 `ValidatedTextHistory`；末条 user 用 `TextChatContent`（纯文本为 string，带图/视频为 content block 数组）；`max_tokens` 取 `MaxOutputTokens`（>0 才写）；thinking wire = `"chat-completion"`；POST `/chat/completions`（`task.go:64-83`）。
- ✅ Responses 请求：`input` 由 `TextResponseInput` 构造；`max_output_tokens`；thinking wire = `"responses"`；POST `/responses`（`task.go:49-62`）。
- ✅ Claude 请求：**存在 `ReferenceVideos` 直接报错**“Claude API 当前不支持视频参考输入”（`task.go:86-88`）；`max_tokens` 缺省 **4096**（`input.MaxOutputTokens <= 0` 时，`task.go:98-101`）；`system` 为顶层字段；thinking wire = `"claude-api"`；POST `/messages`（`task.go:85-112`）。
- ❓ `ShouldFallbackTextToChat` 的触发条件（哪些错误码/状态才回退、是否含 4xx）在 `request_compatibility.go` 等同包文件，未在 `task.go` 证明；无论条件如何，回退本身按 PR13 退役。

## 3. 连接（谁用它 / 它用什么）

- 上游：`dispatch.go:41` 的 `DispatchTask` → `RunTextTask`；声明式文本走 `task_create.go` 另一条路径。旧 bootstrap 装配 `Runner.Host` 提供传输与图片/视频 URL 回调。
- 下游：`wire.go`（`ApplyThinking`、`EnsureChatCompletionStreamUsage` 等）、`task_content.go`（内容块）、`task_stream.go`（`RequestTextProvider`）、`request_compatibility.go`（回退判定）、`runner.go` 的 `Host.PostJSON`/`PostStream`/`DeclarativeTask`。
- 跨域边：`task → provider/text`（`Input`/`Mode`/`InterfaceType` 驱动协议选择）；`provider/text → generation`（`Input`、`DeclarativeProtocolAdapterForContext`）；`provider/text → model`（`ChannelInterfaceClaudeAPI`）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例（最重）：`RunLegacyTextTask` 的硬编码“Responses 失败自动降级 Chat Completions”把协议选择、兼容性与失败裁定混在适配器里；未知 `InterfaceType` 不是报错而是猜测。旧仓 `distilled/02` 已把它列为需删除项；绿地必须让协议选择显式、未知协议 fail-closed。
- 反例：协议差异（system 放 messages vs 顶层、`max_tokens` 默认 4096、`/responses` 用 input 而非 messages）以 if/switch 堆在一个文件；Claude 不支持视频却是硬编码错误字符串，而非能力声明。
- 可复用内核：三协议请求体字段映射本体（system 处理、历史消息过滤、内容块形状、Claude 默认 4096、chat 用 `max_tokens` / responses 用 `max_output_tokens`）是线上精度，应保留为表驱动/子包实现，但由 `protocol.Adapter` 的 `BuildCreate` 承接。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider/text/` 按协议拆子包/文件，实现 `protocol.Adapter`（`BuildCreate`/`ParseCreate`）；`capability/protocol` 注册表 `Resolve(InterfaceType)` 显式解析，无 `LegacyAliases` 之外的兜底；task 只调注册表返回的 adapter。
- 必须改变：删除 `RunLegacyTextTask` 与自动回退；未知协议返回显式错误；Claude 不支持视频由能力 facet/适配器校验并返回 typed error；三协议共用构造帮助函数放 `text/internal`（禁 sibling 具名类型、禁 `net/http`）。
- 最小测试点：表驱动验证 chat/responses/claude 请求体（system 空/非空、带图/视频、MaxOutputTokens 0/正值、reasoning 选项）；未知 `InterfaceType` 与 Responses 失败均**不**触发 Chat 回退，只返回单次错误。

## 6. 证据

- `backend/internal/provider/text/task.go:12-25` — 声明式优先 + 三协议 switch + default 回退入口。
- `backend/internal/provider/text/task.go:27-47` — `RunLegacyTextTask` 的 `/responses` → Chat 回退与合并错误。
- `backend/internal/provider/text/task.go:64-112` — Chat/Responses/Claude 请求体构造与默认值。
- `backend/internal/provider/text/request_compatibility.go` — `ShouldFallbackTextToChat` 定义处（待核）。
- `PR13 docs/greenfield/04-slice2-w1bc-spec.md:64-71`、`PR13 docs/distilled/02-task-generation-models.md:77-78` — 删除硬编码回退链、统一三协议的裁决。
