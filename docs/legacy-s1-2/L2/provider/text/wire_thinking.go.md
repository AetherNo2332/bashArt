# `text/wire_thinking.go`

> 域：provider · 角色：思考参数写入请求体 + 思考块同协议回传状态 · 迁移判断：保留并重写（拆为 thinking 策略子包）/ 收敛合并（回传语义归 agent 会话）· 代码量：约 268 行

## 1. 角色（承担什么）

把已解析的思考计划（`Plan`：开关方式 + 强度方式 + 档位）按协议写进上游请求体（effort / budget / Gemini thinkingLevel / 模型名后缀 / 关闭写法 / Responses `reasoning.summary`），并在 Claude 上移除不再被 Messages API 接受的采样参数、保证 `max_tokens > budget`。另一半是 **Agent 思考内容的同协议回传**：`MarkReasoningWire`、`ReasoningPassback`、`CanonicalAssistantReasoning`、`AttachCanonicalAgentReasoning`、`ClaudeToolLoopMissingThinking`。

## 2. 业务逻辑（可验证的事实）

- ✅ `ApplyThinking(body, input, wire)`（`:13-25`）：`wire == claude-api` 时**无条件删除** `temperature`/`top_p`/`top_k`（即使不写思考参数；注释：Messages API 不再接受采样控制）。随后 `ResolvePlan(input, wire)`；出错或 `Level==""` 或 `Config==nil` → 返回 false（不写参数、不报错）；否则 `WriteThinking(...)`。
- ✅ `WriteThinking`（`:28-81`）：`Level==off` → `writeDisabled` 并返回 false；开启时：
  - `SwitchEnableFlag` → `enable_thinking=true`；`SwitchThinkingType` → `thinking={type: OnValue 或 "enabled"}`（`:35-40`）；
  - `IntensityEffort`：取 `EffortField(Field, wire)`，字段不允许 → 返回 false；写 `Values[level]` 或档位名本身；Claude 再置 `thinking={type:"adaptive"}`（`:42-50`）；
  - `IntensityBudget`：取 `BudgetField`，不允许 → false；`budget = BudgetFor(config, level, OutputLimit(body, wire, maxOutputTokens))`；Claude → `thinking={type:"enabled",budget_tokens:budget}` 并 `ensureClaudeMaxTokens`；其它 → 写预算字段（`:51-62`）；
  - `IntensityGeminiLevel` → `generationConfig.thinkingConfig.thinkingLevel = Values[level] 或 level`（`:63-64`）；
  - `IntensityModelSuffix` → 若 body 的 `model` 非空且未带后缀，追加 `Values[level]`（`:65-71`）；
  - `wire == responses` → 确保 `reasoning.summary = "auto"`（已有 map 则补键，否则新建）（`:73-79`）；返回 true。
- ✅ **预算/上限公式**（`:84-133`）：`OutputLimit` 依次取 body 的 `max_tokens`/`max_output_tokens`/`max_completion_tokens` 首个正值，Gemini 再看 `generationConfig.maxOutputTokens`，其次入参 `maxOutputTokens`，都无 → `BudgetFallbackLimit = 16384`。`BudgetFor`：显式 `Budgets[level]`（>0）优先；否则按 `budgetRatios`（minimal .1 / low .2 / medium .4 / high .6 / max .8，未知档按 medium）乘 limit，且不低于 `BudgetFloor = 1024`。`ensureClaudeMaxTokens`：`required = budget + 1024`；`max_tokens` 已 > budget 则不动；若 `maxOutputTokens>0 && required>maxOutputTokens` 则压到 `maxOutputTokens`；仍 `<= budget` 则取 `budget+1`；写回 `max_tokens`。（保证思考预算之外至少留 1024 给正文/工具参数。）
- ✅ **关闭写法** `writeDisabled`（`:253-268`）：`effort-none` → effort 字段写 `"none"`；`enable-flag` → `enable_thinking=false`；`thinking-type` → `thinking.type="disabled"`；`budget-zero` → 预算字段写 0。
- ✅ **点路径写入** `setField(body, "a.b.c", v)` 逐段创建/进入 `map[string]any`；`IntFromAny` 接受 int/int64/float64（`:135-160`）。
- ✅ **同协议回传**（`:169-231`）：`MarkReasoningWire` 在结果有 `reasoning` 或 `reasoningBlocks` 时记 `reasoningWire=wire`——思考签名/`reasoning_content` 只能回传同一协议，**运行中换模型必须丢弃**（`:169-170`）。`ReasoningPassback{Wire, Blocks}` 供 Pi 运行时经 `thinkingSignature` 往返；`DecodeReasoningPassback` 要求 trim 后以 `{` 开头、可解析且 `Wire != ""`。`CanonicalAssistantReasoning`：Claude 且 blocks 非空 → 写 `reasoning_blocks`+`reasoning_wire`；Chat 且 reasoning 非空 → 写 `reasoning_content`+`reasoning_wire`；其它 wire 不写。`AttachCanonicalAgentReasoning(converted, message, claude)`：Claude 只回传 `reasoning_wire==claude` 的 `reasoning_blocks`；非 Claude 只回传 `reasoning_wire==chat-completion` 的 `reasoning_content`——**跨协议一律丢弃**。
- ✅ **Claude 工具循环缺思考检测** `ClaudeToolLoopMissingThinking`（`:233-251`）：从最后一条消息往前扫：遇 `role==user` → false；遇 `type==function_call` → true（停在无思考块的工具循环里）；遇带 `tool_calls` 的 assistant → 当 `reasoning_wire != claude` 或 `reasoning_blocks` 为空时 true，否则 false；其它 assistant 跳过。供 `task_agent.go:17-23` 判断旧式预算思考是否必须降为 off。
- ❓ 写入失败（字段不被该 wire 支持 / plan 解析失败）统一返回 false 且**不报错**，依赖保存期 `validateWire` 已拦住非法组合；若运行期配置漂移会静默不写思考参数。`Project…`/`Decode…` 等部分导出符号在快照非测试代码中无调用点（如 `DecodeReasoningPassback` 仅定义处出现），可能由 Pi 运行时/bridge 或测试使用。

## 3. 连接（谁用它 / 它用什么）

- 上游：`task.go:33,55,76,103`（三协议 `ApplyThinking`）；`task_agent.go:16-28`（`ThinkingWire`、`ClaudeToolLoopMissingThinking`、`EffectiveConfig`、`ResolvePlan`）、`:96-101`（`ApplyThinking`）；`task_create.go:24,35`；`task_declarative_agent.go:45`（`ThinkingWire`）；`agent_payload.go`/`agent.go` 调用 `MarkReasoningWire`/`AttachCanonicalAgentReasoning`。
- 下游：`wire.go`（`Plan`/`ResolvePlan`/`Config`/`BudgetFloor`/`EffortField`/`BudgetField`、`ValidateLevelRequest`）、`protocol`（`TextWire*`）、`generation`（`Input`、`CanonicalAgentRequest`、`CanonicalAgentToolCalls`）、`agent.go`/`agent_claude.go` 的 canonical 构造。
- 跨域边：`provider/text → protocol/generation`；思考回传字段（`reasoning_blocks`/`reasoning_content`/`reasoning_wire`）是 provider/text 与 agent 运行时（Pi checkpoint）之间的隐式契约，应记入连接图。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：产品级思考语义很完整——统一档位、开关与强度正交、按 wire 的字段白名单、预算比例与 1024 地板、`max_tokens > budget` 的保底、Claude 去采样参数、Responses 的 `summary:auto`、**思考块只可同协议回传**（换模型丢弃）、Claude 预算思考必须带块的工具循环约束。这些都是线上打磨出的业务规则，必须保留。
- 反例（归属/形状）：本文件把三件事揉在一起——产品思考策略（档位/预算/上限）、四协议字段写入（点路径 map 补丁）、Agent 会话回传状态（`reasoning_wire`、passback JSON 解码）。绿地在 `capability/provider/text/thinking/internal` 放纯策略与 per-wire patcher，回传语义交 `capability/task` 的 Agent 会话状态。
- 反例：用字符串点路径（`"output_config.effort"`、`"thinking.budget_tokens"`）在无类型 map 上补丁，`setField` 遇非 map 中间节点会**静默覆盖**；Claude 分支里 `thinking` 对象与 effort/budget 两处互相覆盖；`WriteThinking` 对不支持的字段返回 false 而不告知原因；`LegacyConfig` 的默认思考行为（旧模型）靠 `wire` 字符串决定，属隐式兼容默认。
- 反例：回传靠三个约定键（`reasoning_wire`、`reasoning_blocks`、`reasoning_content`）在 `map[string]interface{}` 上读写，键名跨 `agent.go`/`agent_payload.go`/本文件散布，无类型约束；`ReasoningPassback` JSON 嵌入 Pi 的 `thinkingSignature` 再解码，属桥接实现。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider/text` 内按协议分包的 **thinking patcher**（输入 typed 请求 + `ThinkingPlan` 枚举，输出 typed 字段赋值，不再点路径字符串）；思考能力校验/预设归 `capability/channeladmin` 或 `generation` 的能力声明（`wire.go` 的配置部分）；Agent 思考回传改为 `capability/task` Agent 会话消息上的 typed 字段（`ReasoningPassback{Wire, Blocks}` 作为消息结构的一部分，而不是塞进 map 键/Pi 签名字符串）。
- 必须改变：非法字段/不支持组合显式报错（fail-closed），不静默跳过；键名集中为类型；回传校验与丢弃策略写成会话状态机的一条显式规则；`IntentDeep` 等意图解析留在产品层。
- 要保留的语义：开关方式 × 强度方式组合、预算最小 1024 与比例 0.1/0.2/0.4/0.6/0.8、`max_tokens` 必须大于预算且留 1024、Claude 删除采样参数与 `adaptive`/`enabled` 两种形态、Responses `reasoning.summary=auto`、模型名后缀、Gemini 不能后缀、同协议回传/换模型丢弃、Claude 工具循环缺块检测。
- 最小测试点：四 wire × 四开关 × 五强度的写入矩阵；关/开各档位预算；`ensureClaudeMaxTokens` 三边界（已有值/超上限/required<=budget）；`setField` 嵌套与冲突；`MarkReasoningWire` 空结果；`AttachCanonicalAgentReasoning` 的 claude/chat/跨协议丢弃；`ClaudeToolLoopMissingThinking` 的 user/function_call/assistant 扫描顺序。

## 6. 证据

- `backend/internal/provider/text/wire_thinking.go:13-81` — `ApplyThinking`/`WriteThinking` 与四类强度写法。
- `backend/internal/provider/text/wire_thinking.go:84-167` — 上限、预算、`ensureClaudeMaxTokens`、点路径写入。
- `backend/internal/provider/text/wire_thinking.go:169-251` — 同协议回传、passback、canonical 附加、工具循环缺块检测。
- `backend/internal/provider/text/wire_thinking.go:253-268` — `writeDisabled` 四种关闭写法。
- `backend/internal/provider/text/task_agent.go:16-28`、`task.go:33,55,76,103` — 调用点。
