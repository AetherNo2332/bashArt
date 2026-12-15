# `text/request_compatibility.go`

> 域：provider · 角色：上游错误归类（协议回退判定 + Agent 兼容重试判定）· 迁移判断：明确退役（回退判定）/ 改判修订（兼容重试依据）· 代码量：约 55 行

## 1. 角色（承担什么）

三个纯谓词函数，把上游错误映射成“是否走兼容动作”：
1. `ShouldFallbackTextToChat` — 旧 `RunLegacyTextTask`（`task.go:35-45`）里 Responses → Chat Completions 自动降级的触发条件；
2. `IsAgentParallelToolCallsCompatibilityError` / `IsAgentToolChoiceCompatibilityError` — `task_agent.go` 的 strict/tool_choice 自动重试链（`task_agent.go:103-135`）判断“错误是否在抱怨 parallel_tool_calls / tool_choice / thinking mode”。

## 2. 业务逻辑（可验证的事实）

- ✅ **`ShouldFallbackTextToChat`**（`:10-23`）：仅当错误链里能 `errors.As` 出 `generation.HTTPError`，且 `StatusCode` ∈ **`404 Not Found`、`405 Method Not Allowed`、`501 Not Implemented`** 时返回 true；否则 false。注释明确取舍：502/503/504 是瞬时故障，换协议修不好，还会把真实上游故障伪装成“能力缺失后的第二次失败”（`:15-16`）。
- ⚠️ **触发链已退役**：该谓词唯一生产调用点是 `task.go:37` 的 `RunLegacyTextTask`。PR13 要求统一 `chat-completion`/`openai-response`/`claude-api` 三协议、**严禁复刻旧 `provider/text/task.go` 硬编码回退链**（`PR13 greenfield/04-slice2-w1bc-spec.md:70`、`distilled/02-task-generation-models.md:78`）。所以本文件的回退判定标 🛠️，不得在绿地恢复。
- ✅ `IsAgentParallelToolCallsCompatibilityError`（`:25-39`）：nil → false；取 `strings.ToLower(err.Error())`，若能 `errors.As` 出 `generation.PayloadError` 再拼小写 `Raw()`，若 `generation.HTTPError` 再拼小写 `Body`；只要包含 `"parallel_tool_calls"`、`"parallel tool calls"`、`"parallel_tool_call"` 之一即为 true。
- ✅ `IsAgentToolChoiceCompatibilityError`（`:41-55`）：同样的三段拼接；命中 `"tool_choice"`、`"tool choice"`、`"tool-choice"`、**`"thinking mode"`** 之一即为 true。生产调用点：`task_agent.go:111,117`（chat-completion 改 `auto`/删 `tool_choice`）、`task_agent.go:123`（claude-api 强制改 auto）。
- ❓ `IsAgentParallelToolCallsCompatibilityError` 在快照的**非测试代码中无调用点**（`rg` 全仓），可能是旧版重试步骤残留或仅测试引用；编码前应确认它是否还需要存在（现在 `parallel_tool_calls` 恒为 true，见 `agent.go:250,283`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`task.go:37`（`ShouldFallbackTextToChat`）；`task_agent.go:111,117,123`（`IsAgentToolChoiceCompatibilityError`）。
- 下游：只依赖 `generation.HTTPError` / `generation.PayloadError` 的错误形状与 `net/http` 状态码；无 IO。
- 跨域边：`provider/text → generation`（错误类型）；`provider/text → transport`（`HTTPError.Body` 来自出站层）；无独立跨域数据。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例（重）：**靠英文子串匹配错误文本来决定是否重发请求**（`:38,54`）：上游错误文案一改（或本地化）就误判；`"thinking mode"` 这样的宽泛子串会把无关的思考参数错误也当作 tool_choice 兼容问题，进而在 `task_agent.go` 里自动删/改 `tool_choice`，**静默改变工具约束**。这是典型的“协议适配器猜测业务意图”。
- 反例：`ShouldFallbackTextToChat` 本身写得克制（只对 404/405/501 回退、明确不把 5xx 瞬时故障当能力缺失），但它是“换协议再试一次”这条被否决路径的开关；PR13 已改判，此设计再精细也不能复刻。教训可保留为**错误语义分类**（路径不存在 vs 瞬时故障）的定义，而非重试。
- 可复用内核：把错误分成“能力/路径不匹配”与“瞬时故障”的区分意识；`HTTPError`/`PayloadError` 两种错误载体的区分（HTTP 状态 vs 200 体内业务错误）。

## 5. 绿地重写落点（What if rewriting）

- 落点：删掉 `ShouldFallbackTextToChat` 与整个旧回退链；错误分类归 `capability/provider/transport` 或 `capability/protocol` 的 typed error（如 `ErrInterfaceNotFound`/`ErrUnsupportedOption`/`ErrTransient`），由 `capability/task`/`generation` 的显式兼容策略决定“报错还是按能力降级”。
- 必须改变：用类型化错误码 + 上游原始状态/字段（如解析出的 error code / parameter 名）判定，不再扫 `err.Error()` 文本；若确需兼容降级（strict/tool_choice），必须是**显式、可观测、单次**的策略，并记录降级原因，而不是隐藏重试。
- 保留：404/405/501 与 5xx 的语义区分；200 体内 `code != 0`/`error.message` 也要归类为 Provider 错误。
- 最小测试点：`HTTPError` 各状态码；带 `PayloadError`/`HTTPError.Body` 的错误识别；文案不含关键字/本地化时不得误判；`ShouldFallbackTextToChat` 在绿地不存在（或仅测试其删除）。

## 6. 证据

- `backend/internal/provider/text/request_compatibility.go:10-23` — `ShouldFallbackTextToChat` 的 404/405/501 白名单与注释。
- `backend/internal/provider/text/request_compatibility.go:25-55` — 两个 Agent 兼容错误判定与关键字表。
- `backend/internal/provider/text/task.go:35-45` — 回退唯一生产调用点；`task_agent.go:103-135` — 重试链三个使用点。
- `PR13 docs/greenfield/04-slice2-w1bc-spec.md:70`、`PR13 docs/distilled/02-task-generation-models.md:77-78` — 严禁复刻旧硬编码回退链。
