# `text/task_agent.go`

> 域：provider · 角色：Agent 工具任务执行（canonical 展开、协议选择、兼容重试链） · 迁移判断：明确退役（兼容重试链）/ 保留并重写（canonical 展开与请求） · 代码量：约 135 行

## 1. 角色（承担什么）

`RunAgentToolTask` 是画布 Agent/工具调用的文本执行入口：把协议中立的 `AgentRequests.Canonical` 展开为各 wire 请求，选择 Chat/Responses/Claude 路径（或声明式 adapter），补模型、输出上限、strict tools、thinking、tool_choice，然后执行；`RetryAgentToolCompatibility` 在上游拒绝时做多级自动降级重试。

## 2. 业务逻辑（可验证的事实）

- ✅ canonical 展开（`task_agent.go:12-34`）：仅当 `AgentRequests.Canonical != nil`：
  - `wire := ThinkingWire(ctx, InterfaceType, true)`；若 Claude wire 且 `ClaudeToolLoopMissingThinking(canonical)`：仅当 `EffectiveConfig` 的 `Intensity.Kind == IntensityBudget` 且 `LevelsContain(config.Levels, LevelOff)` 时把 `ThinkingLevel` 置 `LevelOff`——注释明确：只有旧式预算思考要求工具续轮保留思考块，adaptive 可合法跳过，不能据此降档（`task_agent.go:16-23`）。
  - `ResolvePlan(input, wire)` 成功时：`Canonical.PassReasoning = plan.Level != LevelOff`（Omitted/auto 用供应商默认，保留 same-wire reasoning；只有显式 off 才禁止回传，`task_agent.go:24-28`）。
  - `ExpandCanonicalAgentRequest(canonical, config, declarative)` 失败即返错 → 替换 `input.AgentRequests`（`task_agent.go:29-33`）。
- ✅ 协议选择（`task_agent.go:35-61`）：有声明式 agent adapter → `RunDeclarativeAgentTask`；否则缺 `AgentRequests` 报“画布 Agent 工具请求缺少协议参数”；默认 Chat `/chat/completions`；`openai-response` → Responses `/responses`；`claude-api` → `/messages`（`Claude` 子请求非 nil 才替换）；请求仍 nil 报同错；Claude 请求缺 `Claude` 字段时用 `ClaudeAgentBody(body)` 从 chat 形状转换。
- ✅ 请求修饰（`task_agent.go:62-68`）：`body["model"]=Config.Model`；输出上限 `AgentStepOutputLimit(input)`（`AgentOutputTokens` = `CloudAgentOutputTokens(MaxOutputTokens, TextOptions.MaxOutputTokens, CapabilityMaxOutputTokens)`，>0 才写，字段由 `OutputLimitField(protocol)` 定）；`Host.ApplyStrictTools`；`ApplyAgentThinking`（先以 `AgentOutputTokens` 覆盖 `input.MaxOutputTokens` 再 `ApplyThinking`，`task_agent.go:96-101`）；`NormalizeAgentToolChoice`。
- ✅ 执行 `PostAgentRequest`：`StreamText` → `PostStreamingAgent`；否则删除 `stream` 键、`Host.PostJSON`、`ParseAgentToolPayload`（`task_agent.go:82-92`）。
- 🛠️ **自动兼容重试链**（`RetryAgentToolCompatibility`，`task_agent.go:103-135`），绿地不应照搬：
  1. strict tools 兼容错误：克隆 body → 剥离 `strict` → `Host.RememberStrictToolsRejected(channelID, channelModelKey)` → 重发一次（`105-110`）；
  2. chat-completion 且 `IsAgentToolChoiceCompatibilityError`：若 `tool_choice` 不是 auto → 改 `"auto"` 重发；仍失败 → 删掉 `tool_choice` 再重发（`111-122`）；
  3. claude-api 且同类错误：若 `tool_choice.type != "auto"` → 改 `{"type":"auto"}` 重发（注释称 Claude Opus 5.5 / Sonnet 5.5 等不支持强制 tool_choice，`123-130`）。
  - 这些步骤串行叠加：一次任务最多可对上游发出多次请求（先 strict 重试，再 tool_choice auto，再删除 tool_choice 等）；每次重试都无幂等键/计费提示。
- ❓ `NormalizeAgentToolChoice`、`IsAgentToolChoiceCompatibilityError`、`IsAutoAgentToolChoice`、`ClaudeToolLoopMissingThinking`、`ExpandCanonicalAgentRequest`、`ResolvePlan` 的实现分别在 wire/agent/compatibility 文件；严格错误文本匹配条件未在此证明。

## 3. 连接（谁用它 / 它用什么）

- 上游：`dispatch.go:28`（agent 优先路径）与旧 bootstrap 的 agent 执行入口；`task_declarative_agent.go:35-36` 走声明式分支。
- 下游：`generation`（`AgentRequests`、`AgentProtocolAdapterForContext`、`ResolvePlan`、`ExpandCanonicalAgentRequest`、`EffectiveConfig`）、`model`（`ChannelInterfaceClaudeAPI`/`OpenAIResponse`）、`protocol`（`TextWireClaude`、`AgentAdapter`）、`agent_payload.go`/`agent.go`（`ParseAgentToolPayload`、`ClaudeAgentBody`、`NormalizeAgentToolChoice`）、`Host`（PostJSON/PostStream、strict 兼容、remember）。
- 跨域边：`bootstrap → provider/text`（Agent 文本执行）；`provider/text ↔ generation`（canonical 请求与 plan 解析）；`provider/text → model`。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：canonical 展开时“先路由/配置完成再展开上游协议，防供应商请求体污染任务记录、避免切模型复用错误协议”（注释 `12-13`）；Claude 旧式预算思考 vs adaptive 的降档边界；`PassReasoning` 只在显式 off 时禁用。这些是线上打磨过的 Agent 续轮语义。
- 反例（重）：`RetryAgentToolCompatibility` 是一个把 strict、tool_choice、协议差异全部揉在一起的隐藏重试状态机；`RememberStrictToolsRejected` 产生进程内可变学习状态，多实例不一致；自动删 `tool_choice` 会**静默改变工具调用约束**（与 strict 同理），可能让模型自行选择工具或拒绝调用，业务上不可见。
- 反例：默认协议是 Chat，未知 InterfaceType 不报错；Claude 分支依赖 `ClaudeAgentBody` 形状转换的隐式约定；`protocol` 别名（字符串 `"claude-api"`）与 `protocol` 包常量混用。
- 反例：请求体用无类型 map + `CloneStringAnyMap` 复制，`body` 在重试中可被多次浅拷贝修改；同一函数内读 `input.TextOptions.StrictTools` 并依赖 `Host` 判定。

## 5. 绿地重写落点（What if rewriting）

- 落点：canonical 展开与 plan 解析属 `capability/task`（Agent 执行用例）或 `capability/generation` 的 agent 协议子包；`capability/provider/text` 的 Agent adapter 只做 `BuildCreate`/`ParseCreate`（含工具调用结果）与 `AgentCapability` 检测。
- 必须改变：删除自动兼容重试与进程内记忆；“strict/tool_choice 不支持”作为显式能力/兼容策略，由任务在提交前或首次失败时返回可归因错误；协议解析走 `protocol.Registry`，未知 wire 报错；请求修饰与结果解析逻辑用强类型 DTO。PR13 要求 `protocol`/`provider` 统一传输形状但不得吞掉领域差异化失败语义（`greenfield/05-gen2-impact-and-legacy-distillation.md:28`）。
- 最小测试点：canonical 展开（预算/adaptive/显式 off 三态 `PassReasoning`）；三协议请求字段（model、输出上限、thinking、tool_choice）；`tool_choice`/strict 兼容失败返回错误而非重发；无 `AgentRequests` 报错。

## 6. 证据

- `backend/internal/provider/text/task_agent.go:11-69` — 入口、canonical 展开、协议选择与修饰。
- `backend/internal/provider/text/task_agent.go:71-101` — 输出上限与 thinking 覆盖。
- `backend/internal/provider/text/task_agent.go:103-135` — 完整兼容重试链与 Claude 模型注释。
- `backend/internal/provider/text/dispatch.go:23-29` — agent 优先分派。
