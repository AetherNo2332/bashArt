# Agent reasoning 与 permission mode：侦查与设计稿（2026-12-24）

> 状态：**部分已裁决并落地 reasoning P1 + B1–B3**（2026-12-24，见 §9/§10）；permission mode 仍是待裁决设计稿。
> 基线：`verify_pr_alignment` @ `b84e39ce3`（工作树干净）。
> 范围：Agent loop 的 reasoning（thinking level）与 permission mode（执行权限）。
> 不是这份文档的目标：重写 approval 凭证签名/校验本身；重做模型目录或 skills；改动 `by_policy` 以外的授权（authz）规则。

## 0. 结论先行

| 议题 | Pi SDK 0.87.1 能到哪 | bashart 现状 | 判断 |
| --- | --- | --- | --- |
| reasoning | **有完整 thinking-level 设施**：ThinkingLevel 词表、模型 `reasoning` gate、`thinkingLevelMap`、session `thinkingLevel`/`setThinkingLevel`、loop 把等级作为 `reasoning` 传给 stream 函数、thinking 流事件、`Usage.reasoning` | **整条桥都没有**：web 只有 store state；wire / Snapshot / stream / Go model-step / protocol adapter 均无字段；Pi model 注册写死 `reasoning: false` | SDK 的"驱动层"够用；工作量全在 bashart 自己的 桥（Node stream → Go model-step → provider adapter → 回程）|
| permission mode | **没有任何 permission mode / approval 机制**。只有进程内的 `AgentOptions.beforeToolCall` 与扩展 `tool_call` 钩子（可 block / 改 input），无持久状态、无凭证 | Node `LocalToolRuntime.needsApproval` + Go `checkAgentWorkerToolApproval` 的逐调用审批；`by_policy` 与 `always` 同效；无 mode 字段 | 只能在 bashart 的 approval 体系上设计；Pi 钩子不能当权威门禁 |

## 1. 复核：agent P1 polish 的四个断口（上下文）

在讨论两条新链路前，先把上一轮"Agent P1 polish"四条的真实状态固定下来（均未改代码）：

| 项 | 事实 | 结论 |
| --- | --- | --- |
| 浏览器 `capabilities` 端点 | 不存在。web `agent-capability-ports.ts:102,620` 写死 `{ available:false, permissionModes:[], skills:[], writeTools:[] }`；Node management 无该路由；Go `/internal/platform/agent/v1/profile` 要 service token + delegation，浏览器不能直接调 | 缺一份"浏览器 capability 投影"的服务端合同 |
| `reasoningLevel` / `permissionMode` dropped on send | web 有 store/UI 状态，但 `AgentSelection` 只带 `reasoningLevel`（`types.ts:317`）且三个 `buildRequest` 都不写；`AgentRunRequest` 无这两个字段；wire `AgentSendRequest` 与 Node `SendWire` 都没有 | **不是适配器漏传，是下游从未存在**（本文 §4/§5 两条设计） |
| `listModels` 的 `toolCalling:false, vision:false` | `agent-capability-ports.ts:405-421` 硬编码；`/api/models` 只回 `LogicalModel`（无 capability spec）；后端 `capability_spec_json` 词汇里也没有 toolCalling/vision；且 `ModelOption.requirements` 目前没有 UI 消费者 | 缺能力数据源，且当前无功能后果；不在本文展开 |
| `decideApproval` 忽略 `reason` | 审批卡有"拒绝理由"输入并传给 hook；适配器签名是 `_reason`（`agent-capability-ports.ts:681-690`）；capability 层只发 `decision`+`idempotency_key`（`capabilities/agent/adapter.ts:255-262`）；Go `serveApprovalDecide` 只 decode 这两个（`agentgateway/approval.go:201-204`）；Node `handleDecideApproval` 同样只读两个（`management/handler.ts:772-777`）；approval store / `ApprovalClaims` 无 reason 字段 | 第一跳就丢；要改是 Go gateway→Node handler→service→store/claims 全链 |

---

## 2. Pi SDK 0.87.1 支持面

依赖版本（`agent/package.json`）：`@earendil-works/pi-agent-core`、`pi-ai`、`pi-coding-agent` 均 **0.87.1**。

### 2.1 reasoning：Pi 有完整的"思考等级"设施

| Pi 能力 | 证据（`agent/node_modules/@earendil-works/...`） |
| --- | --- |
| 等级词表 `ThinkingLevel = "minimal" \| "low" \| "medium" \| "high" \| "xhigh" \| "max"`；`ModelThinkingLevel` 再多一个 `"off"` | `pi-ai/dist/types.d.ts:24` |
| `Model.reasoning: boolean`；`thinkingLevelMap?: Partial<Record<ModelThinkingLevel, string \| null>>`（缺省用 provider 默认，`null` 标记该级不支持） | `pi-ai/dist/types.d.ts:807-817` |
| `getSupportedThinkingLevels(model)`：`reasoning:false` 时只返回 `["off"]`；`xhigh`/`max` 必须显式在 map 里才出现；`clampThinkingLevel(model, level)` 会把不支持的值收敛到可用档 | `pi-ai/dist/models.js:554-580` |
| `AgentSession.thinkingLevel` getter、`setThinkingLevel(level)`、`createAgentSession({ thinkingLevel })`；会话用 `appendThinkingLevelChange` 记录变更 | `pi-coding-agent/dist/core/agent-session.d.ts:324,535`；`agent-session.js:1792`；`sdk.d.ts` |
| Agent loop 把 `config.reasoning` 放进传给 stream 函数的 options：`streamFunction(config.model, llmContext, { ...config, apiKey, signal })` | `pi-agent-core/dist/agent-loop.js:271-275`；`Agent.createLoopConfig` 里 `reasoning: thinkingLevel === "off" ? undefined : thinkingLevel` |
| 自定义 stream 函数能拿到 `SimpleStreamOptions.reasoning?: ThinkingLevel` | `pi-ai/dist/types.d.ts:227`；`StreamFn` 签名在 `pi-agent-core/dist/types.d.ts:17` |
| `thinkingBudgets`（minimal/low/medium/high token 预算）可从 AgentOptions 传入 | `pi-ai/dist/types.d.ts:34`；`AgentOptions.thinkingBudgets` |
| 流事件有 `thinking_start` / `thinking_delta` / `thinking_end`；`AssistantMessage.content` 支持 `ThinkingContent`（含 `thinkingSignature`）；`Usage.reasoning?: number`（是 output 的子集） | `pi-ai/dist/types.d.ts` `StreamEvent` / `ThinkingContent` / `Usage` |
| pi-ai 自带 provider 已实现各家的 reasoning 参数映射（openai-completions 的 `reasoning_effort`、anthropic 的 thinking 等） | `pi-ai/dist/api/*.js` 里 `thinkingLevelMap` / `reasoningEffort` |

**边界**：bashart **没有用** Pi 的 provider —— `openRealPiSession` 注册自己 provider 并通过 `streamSimple` 走 Go 的 model-step 桥（`pi-session.ts:148-218`）。所以上表的"Pi driver"能白拿，但**模型能力、wire、Go model-step、protocol adapter 都得自己接**。

### 2.2 permission：Pi 没有 permission mode / approval 体系

- Pi 安全文档（`pi-coding-agent/docs/security.md`）明说："it does not ask for approval before every tool call"；安全边界在 OS 隔离，不在审批。
- 只有两个**进程内**的拦截点，都可 block：
  - `AgentOptions.beforeToolCall(context, signal)` 返回 `BeforeToolCallResult { block?, reason?, terminate? }`；`afterToolCall` 可改结果（`pi-agent-core/dist/types.d.ts:44-52,275`）。
  - 扩展 `tool_call` 事件：`event.input` 可原地改，`ToolCallEventResult { block?, reason?, terminate? }`（`pi-coding-agent/dist/core/extensions/types.d.ts:744-790,887-895`）。
- 两者都**不持久、无凭证、无审计**，只是 Node 进程内的钩子。bashart 用 `noTools:"all"` + 只注册 customTools（`pi-session.ts:213-215`）：所有工具都是 `ToolDefinition.execute` → `ToolTurnCoordinator` → 我们的 approval 体系。
- **所以 permission mode 的权威判断不能下放给 Pi 钩子**；Pi 最多用来显示状态，或对个别调用做 UX 性短路。

---

## 3. bashart 现状断点

### 3.1 reasoning 链路逐层（自上而下全断）

| 层 | 现状 | 证据 |
| --- | --- | --- |
| web 状态 | `reasoningLevel` 在 `store-conversation.ts:72-73`，下拉选项在 `reasoning-options.ts`，类型是 `'low' \| 'balanced' \| 'high'`（与 Pi 词表不一致） | `web/src/features/agent/model/reasoning-options.ts:9`；`ui/agent-controls.tsx:73-86` |
| web request | `AgentSelection.reasoningLevel?: string`（`types.ts:317`）有，但 `buildCanvasRequest`/`buildDramaRequest`/`buildPlatformRequest` 都不写；`AgentRunRequest`（`types.ts:320-332`）没有该字段 | `web/src/features/agent/model/types.ts:310-332`；`model/adapters/*.ts` |
| HTTP wire | `AgentSendRequest` 无 reasoning | `web/src/capabilities/agent/contracts.ts:14-24` |
| Node send | `SendWire`/`handleSend` 只读 scope/session_id/idempotency_key/text/selections/model_id/skill_ids/budget_microcredits/queue_mode | `agent/src/management/handler.ts:263-273,294-304` |
| Node 持久化 | `agent_messages` 有 model_id/skill_ids_json 等，没有 reasoning 列 | `agent/migrations/0001_baseline.ts:44`；`agent/src/store/types.ts:67-85` |
| Snapshot | `Snapshot`（`frames.ts:126-141`）无字段；`buildInitialSnapshot` 的 `snapshot` 组装（`agentcore/snapshot.ts:276-289`）无字段 | `agent/src/agentcore/snapshot.ts:276-289` |
| Node Pi | `openRealPiSession` 注册 model 时写死 **`reasoning: false`**（`pi-session.ts:166`）；`createAgentSession` 没传 `thinkingLevel` | `agent/src/worker/pi-session.ts:166,205-216` |
| Node stream | `streamSimple(model, transcript, callOptions)` 忽略 `callOptions.reasoning`；`ModelRequest = { messages, max_output_tokens: maxTokens }` 只有 system/tools/max_output_tokens/messages | `agent/src/worker/model.ts:287-316`；`agent/src/frames.ts:50-55` |
| Go model-step | `modelStepRequestObject` 无 reasoning；`agentWorkerModelStepInput`/`ModelRequest` 无；text protocol adapter 的 `BuildAgent` 不读、不映射任何 reasoning 参数 | `backend/assembly/agent_billing.go:237-245,341-416`；`backend/capability/provider/text/internal/agent.go:321+` |
| 回程 | `agentWorkerModelStepOutput` 只有 text/tool_calls/usage/stop_reason（注释说 reasoning 故意不读不存）；`storedModelStepResult` 无；`partsFromPiContent` 把 thinking 块直接 `continue` 丢弃 | `backend/assembly/agentworker_modelstep_types.go:38-45`；`agent_billing.go:339-341`；`agent/src/worker/model.ts:123-126` |
| usage | Go `agentWorkerModelUsage` 只有 input/output/cached/cache_write；Node `piUsage` 只映射这四个 | `agentworker_modelstep_types.go:13-18`；`worker/model.ts:76-97` |

### 3.2 permission / approval 现状

- **没有 mode 字段**：web store 有 `permissionMode`（`store-conversation.ts:73` 默认 `request_approval`）、UI 有切换按钮，但 `AgentSelection` / `AgentRunRequest` / wire / Snapshot / Go 全无；`capabilities.permissionModes` 写死 `[]` → 全禁用。
- Node 判定：`LocalToolRuntime.needsApproval(spec) = spec.write === true || spec.approval !== "none"`（`scheduler/tool-runtime.ts:177-179`）。
- 需要审批时：`toolBatch` 的 `classify` 建持久 approval 行（确定性 approvalId = `apr_<sha...>`，operationId = `${batchId}:${index}`，binding digest 绑 run/operation/call/scope/definition/tool version/args digest）（`tool-runtime.ts:284-354`）；`toolAdvance` 待批时暂停，`worker/tools.ts:427-444` 每 `approvalPollMs`（500ms）轮询 `toolAdvance` 并续租约；获批后 `consumeApproval` 拿 Go 签的 credential（`tool-runtime.ts:571-596`）→ `tools/invoke` 带 `approval.credential`。
- Go 权威门：`checkAgentWorkerToolApproval` 里 `required := spec.Write || spec.Approval != toolapi.ApprovalNone`（`assembly/agentworker_tools.go:536`），注释明确 "There is no by_policy auto-allow and no fallback to Node's own approved flag"（`:334-337`）；验签并逐项比对 owner/run/operation/tool/version/call_digest/target/definition（`:531-559`）。
- **`by_policy` 与 `always` 同效**：没有任何策略实现。
- 历史：旧 Go `RunDefinition.PermissionMode` 只是冻结结构里的一个字段（证据：`docs/superpowers/plans/2026-12-17-s4-agent-ledger.md:111`；旧提交 `1de37eb76` 的 `agentprofiles/api/types.go:27,50` 与 `profile.go:153`），全仓 grep 不到任何执行分支；`docs/superpowers/plans/2026-12-17-parallel-delivery-ledger.md:141` 写明 "by_policy 暂无生产策略实现（nil 策略→显式审批）"。**没有可复刻的历史实现。**

---

## 4. reasoning 设计

### 4.1 原则

1. **run 级冻结**：等级跟 `model_id` 同级，在 run 的 Snapshot 里冻结；重试 / 恢复 / 功率重放必须用同值，并进 model-step 的 request fingerprint。
2. **能力驱动**：等级选项与"模型是否支持 reasoning"来自既有声明源（`logicalmodel` 的模型能力），不在前端/Node 另写模型→等级表。
3. **默认关闭**：缺省 `off`；无能力数据的模型 `reasoning:false`（现状）→ 只有 `off`，行为不变。
4. 不把 reasoning 文本当 content 或工具参数；它是独立的 thinking block。

### 4.2 贯穿链

```
web selection.reasoningLevel (已有 state/UI)
  → AgentRunRequest.reasoningLevel
  → AgentSendRequest.reasoning_level
  → Node SendWire → agent_messages.reasoning_level（或 message JSON）
  → buildInitialSnapshot: Snapshot.reasoning_level（冻结）
  → openRealPiSession: model.reasoning + thinkingLevelMap + createAgentSession({ thinkingLevel })
  → Agent loop config.reasoning → streamSimple 的 callOptions.reasoning
  → ModelRequest.reasoning
  → Go modelStepRequestObject.reasoning → protocol adapter → provider 字段
  → provider 响应 → thinking 块 / usage.reasoning → ModelStepResult
  → Node → Pi AssistantMessage → 下一轮 / UI
```

### 4.3 模型能力数据（前置）

现在 `logicalmodel` 的 `capability_spec_json` 对 text 只有 `{version, capability, operations}`（后端测试里的 text spec 例子：`backend/assembly/platform_agent_worker_live_test.go:292`），**没有 reasoning 词汇**。建议在模型 revision 的 capability spec 或 catalog 投影里加（字段名待定）：

```jsonc
"reasoning": {
  "supported": true,
  "levels": ["low", "medium", "high"],      // 该模型允许的 Pi 等级
  "map": { "high": "high", "xhigh": null }    // 可选：Pi 等级 → provider 值的映射；null=不支持
}
```

- Node `openRealPiSession` 从这里设 `model.reasoning`、`thinkingLevelMap`；`getSupportedThinkingLevels(model)` 自动得出可选等级。
- Go `/internal/platform/agent/v1/profile` 的 model 视图（现在只有 id/capability/context_window）也需要把 supported 等级透出来（Node 需要）；浏览器 capabilities 同理。
- 不另建模型能力表（声明单一真源）。

### 4.4 Node Pi 侧（白拿的部分）

`openRealPiSession`：

- 注册 model 时 `reasoning` 由 capability 决定（不是写死 false）；如需 `thinkingLevelMap`。
- `createAgentSession({ thinkingLevel: snapshot.reasoning_level })`（或 `session.setThinkingLevel`）。等级必须先按 `getSupportedThinkingLevels` 验证；Snapshot 里存**解析后**的合法值。
- 可选 `thinkingBudgets`（如果 provider 是 token-budget 型）。
- `streamSimple` 的 `callOptions.reasoning` 就是 loop 传下来的等级（`agent-loop.js:271-275`）。`createModelStream` 应把它放进 `ModelRequest.reasoning`，并**纳入 requestFingerprint**（重试同值）。

### 4.5 Go model-step → provider

- `ModelRequest`（`agent/src/frames.ts:50-55`）加 `reasoning?: ThinkingLevel`。
- Go `modelStepRequestObject`（`agent_billing.go:237-245`）加 `Reasoning string` 并校验词表；`agentWorkerModelStepInput.RequestJSON` 原样保存（幂等 digest 也会随之变化）。
- **映射**：4 个 text protocol 适配器各自把 `reasoning` 翻成自家字段（OpenAI chat-completion 是 `reasoning_effort`，Anthropic 是 thinking / budget，DeepSeek 是 `thinking` 等；具体枚举以 `capability/protocol` 现有 text 协议为准）。`AgentRequestContext.Request` 已经是原样 map，**读取容易，难的是每个协议的值域/默认值需要各自定**。
- 与 `max_output_tokens` 的交互：thinking token 通常包含在输出预算里；如用 Pi `thinkingBudgets` 的 token 档，也要一起传给 provider（协议相关）。

### 4.6 回程 / 多轮连续性（最大工作量，建议分期）

现状：Go 只解析 text + tool_calls；`storedModelStepResult` 只有这些；`partsFromPiContent` 把 `thinking` 块丢弃（`model.ts:123-126`）。

两条路：

- **A（最低成本，先做）**：只做请求侧 reasoning effort。响应里的 thinking 一律不进 transcript；适用于"不需要回传 thinking"的 provider。
  - 风险：Anthropic extended thinking 的 tool-use 续轮要求回传 thinking blocks/signature；OpenAI 系列某些推理模型有自己的规则。**只能按协议白名单启用，不能对所有 provider 开**。
- **B（完整）**：把 thinking 块走完整链路：
  - Go `AgentResult`/`storedModelStepResult` 增 thinking（文本+signature）；`agentWorkerModelStepOutput` 同样；
  - Node `ModelStepResult.message` 增 thinking → `AssistantMessage.content` 放 `{type:"thinking", ...}`；
  - `partsFromPiContent` 接受 thinking（现在丢）；`toWireMessages`/canonical content 增加 thinking part 表示（现在只有 text / tool_call / 图片拒绝）；
  - Go 请求侧再把 thinking 块拼回 provider payload。
  - 这跨 Go↔Node `contracts/agentprotocol` 与持久化（`storedModelStepResult`），需要 schema 变更和恢复兼容。
- usage：`Usage.reasoning`（Pi）是 output 的子集，计费仍按 output tokens；如要展示需在 `agentWorkerModelUsage` 加可选的 `reasoning_tokens`。

### 4.7 UI / 词表

- web 现词表：`low | balanced | high`（`reasoning-options.ts:9`）。Pi 词表：`minimal/low/medium/high/xhigh/max` + `off`。
- 选项一：保留现有 3 档，映射 `low→low, balanced→medium, high→high`；加 `off` 作为"默认/关"。
- 选项二：改用 Pi 词表，由模型 supported levels 驱动下拉。
- 无论哪种，都需要一个"模型支持哪些等级"的数据来源（见 §4.3）；当前 `capabilities` 无端点、`ModelOption.requirements` 也不含 reasoning。

### 4.8 建议分期

| 期 | 内容 | 验收 |
| --- | --- | --- |
| P0 | 模型 capability 加 reasoning 字段 + `/profile` 透出 supported 等级 | 不改行为，`reasoning:false` 的模型仍只有 `off` |
| P1 | 请求侧：selection → send wire → message → Snapshot → Pi thinkingLevel → ModelRequest.reasoning → adapter 映射；Snap 冻结 + fingerprint | 单测：等级被 clamp、同 step 重试同 fingerprint、不支持 → off；provider payload 含对应参数 |
| P2 | 回程：thinking 块 / reasoning usage 持久化 + transcript round-trip（按协议） | 需要单独裁决 provider 白名单与 schema |

---

## 5. permission mode 设计

### 5.1 目标语义（建议）

把 `toolapi.Approval` 三个值各自落地，`permission_mode` 只影响**确认**，不影响授权：

| approval | request_approval | auto |
| --- | --- | --- |
| `none` | 不审批 | 不审批 |
| `always` | 需人审批 | **仍需人审批** |
| `by_policy` | 需人审批（无策略规则 → fail-closed） | **可直接执行**（冻结工具集内、预算内） |

- **审批 ≠ 授权**：auto 也必须过 Go 的 owner/target 鉴权、租约 fence、幂等/回执、预算；省掉的只是"点确认"。
- 这与老 UI 文案对得上（`auto` = "预算内执行已授权工具"）。
- `write=true` 必须 `approval != none` 仍由 `toolcatalog.New` 保证（写工具不可能用 auto 变相免审）。

### 5.2 mode 的归属：run 级冻结

- 与 reasoning 同型：`web store.permissionMode`（已有）→ `AgentSelection.permissionMode`（现在没有）→ `AgentRunRequest` → send wire `permission_mode` → message 持久化 → `Snapshot.permission_mode`。
- 恢复/重试沿用 Snapshot 里的值；修改只影响下一次 run（UI 已有"从下一次运行生效"文案）。
- 默认 `request_approval`。

### 5.3 Node 侧分支

`LocalToolRuntime.classify`（`tool-runtime.ts:284-354`）：

- 现状：needsApproval → 建 approval 行 / pending。
- 加 mode 后：mode=auto 且 `spec.approval === "by_policy"` → decision `execute`，**不建 approval 行**、不拿 credential（`executeCall` 的 `approvalId` 为 null）；`always` 照旧 pending。
- `needsApproval` 应变成 `(spec, mode)` 的纯函数，避免两处判断。

### 5.4 Go 权威门：必须读服务端自己记的 mode

`checkAgentWorkerToolApproval` 现在对 `Write || Approval != none` 一律要 credential。要支持 auto：

- **不能**因为 Node 在 `tools/invoke` 里带一个 `permission_mode: "auto"` 就放行——那就变成"Node（或攻破 Node 的人）可以自授豁免"，破掉 "no fallback to Node's own approved flag"。
- 推荐方案（A）：在 **Go 自己的 control lease / Task** 上冻结 mode。`agentWorkerControlSubmitRequest`（`agentworker_execution_control.go:17-21`）现在只有 owner_user_id/run_id/idempotency_key；加 `permission_mode` → `SubmitControlLease` 冻进 Task 输入/Intent（或 `Metadata`）→ tools/invoke 时用现有 control snapshot 读回（`verifyControl` 已经拿到 lease + `Task.Snapshot`）。
  - 需确认 `TaskSnapshot` 能读回这个字段（现在 `TaskSnapshot` 没有 InputJSON；要么扩 Task 侧的投影字段，要么用已有可读字段保存）。
- 方案 B：run 启动时发一个 per-run 的 signed policy grant（类似 approval credential，但 non-single-use），invoke 时随带，Go 验签并绑定 run。
- 方案 C：不做 per-run 选择，`by_policy` 是否自动放行只读服务端策略（policysettings）。最省事但与 UI 的两态自选不符。
- 推荐 **A**：它和 fence run 的是同一份记录，不新造凭证类型。

### 5.5 web / capabilities

- `AgentSelection` / `AgentRunRequest` 加 `permissionMode`；`AgentSendRequest` / Node `SendWire` 加 `permission_mode`。
- `capabilities.permissionModes` 必须来自服务端（现在是硬编码 `[]`）。可以按 scope/policy 宣告允许的 mode；客户端只能从服务端给的表里选，不许自造。
- `agent-controls.tsx` 已经按 `capabilities.permissionModes.includes(...)` 过滤可用项，UI 门控现成。
- `panel-config` 的 `controls.permissions` 仍控制显隐。

### 5.6 安全边界 / 审计

- auto 不跳：`identity` 的 `authorize`、`Task` lease/fence、幂等（OpID/idem key）、预算、schema 校验、字段声明 `Writers`。
- `approval: always` 的工具在 auto 下仍需审批；这是"自动执行"的边界。
- audit：auto 放行的 `by_policy` 调用留一条非阻断的审计记录（"auto_approved"）；不要伪造一条人工 approval credential。
- 不能改 mode 影响正在运行的 run（Snapshot 冻结）；不能由 Node 的单方面声明改变 Go 门的判定。

### 5.7 建议分期

| 期 | 内容 |
| --- | --- |
| P0 | 定义 mode 词表 + frozen Snapshot 字段 + Node `classify` 分支（先能跑通但 Go 门仍拒 → 不能上） |
| P1 | Go control lease 冻结 mode；`checkAgentWorkerToolApproval` 对 `by_policy` + auto 放行（其他条件照旧）；capabilities 暴露 allowed modes |
| P2 | auto approval 审计、UI 文案/提示、按 scope 的策略限制 |

---

## 6. 待裁决（阻塞设计定稿的 4 个点）

1. **reasoning 词表**：沿用 web 的 `low/balanced/high`（映射 low/medium/high）加 `off`，还是改用 Pi 的完整 6 档？能力字段放 `logicalmodel` spec 还是 `/profile` + `/api/models`？
2. **reasoning 回程**：P1 只做请求侧（不回传 thinking，按协议白名单）还是直接做完整 thinking 块回传？
3. **auto 语义**：auto 只放行 `approval=by_policy`（本文建议），还是 auto 下所有写工具都免审批？
4. **mode 的权威落点**：Go control lease（方案 A，推荐）还是 signed policy grant（方案 B）？

## 7. 明确不做 / 不采用

- 不拿 Pi 的 `beforeToolCall` / extension `tool_call` 当权限权威（无状态、无凭证、进程内）。
- 不在 tools/invoke 的请求体里让 Node 单方面声明 `permission_mode=auto` 来放行。
- 不为"permissionMode"补一个客户端布尔就完事；不伪造 permissionModes 能力值。
- 不重建第二份模型能力表；不把 reasoning 文本当普通 content 塞回。
- 不复活旧 Go `RunDefinition.PermissionMode`（它历史上从未有执行分支）。

## 8. 证据索引（主要）

- Pi：`pi-ai/dist/types.d.ts:24,34,227,807-817`；`pi-ai/dist/models.js:554-580`；`pi-agent-core/dist/agent-loop.js:271-275`；`pi-agent-core/dist/types.d.ts:44-52,275`；`pi-coding-agent/dist/core/agent-session.d.ts:324,535`；`pi-coding-agent/dist/core/extensions/types.d.ts:744-790,887-895`；`pi-coding-agent/docs/security.md`。
- Node：`agent/src/worker/pi-session.ts:166,205-216`；`agent/src/worker/model.ts:123-126,287-316`；`agent/src/frames.ts:50-55,126-141`；`agent/src/agentcore/snapshot.ts:276-289`；`agent/src/scheduler/tool-runtime.ts:177-179,284-354,571-596`；`agent/src/worker/tools.ts:427-444`；`agent/src/management/handler.ts:263-273,294-304,772-777`。
- Go：`backend/assembly/agent_billing.go:237-245,339-341`；`backend/assembly/agentworker_modelstep_types.go:38-45`；`backend/assembly/agentworker_tools.go:334-337,531-559`；`backend/assembly/agentworker_execution_control.go:17-21`；`backend/capability/provider/text/internal/agent.go:321+`；`backend/capability/agentgateway/approval.go:201-204`。
- web：`web/src/features/agent/model/types.ts:310-332`；`web/src/features/agent/model/reasoning-options.ts:9`；`web/src/app/adapters/agent-capability-ports.ts:102,405-421,620,681-690`；`web/src/features/agent/model/store-conversation.ts:72-73`。
- 历史：`docs/superpowers/plans/2026-12-17-s4-agent-ledger.md:111`；`docs/superpowers/plans/2026-12-17-parallel-delivery-ledger.md:141`；旧提交 `1de37eb76` 的 `agentprofiles/api/types.go` / `profile.go`。

---

## 9. 裁决与首轮落地记录（2026-12-24，用户裁定后）

> 用户裁定：reasoning 用 Pi 词表；**暂定只做 OpenAI 系请求侧（不碰 Claude，不代表以后不用）**；R2/R3 经 Agent HUD 问询 codex 与 agy；B1–B4 按建议收口；施工前 agy 审阅落地计划（结论：无硬性架构冲突；`reasoning.default` 放 block 内部；新建 `logicalmodel/reasoning`；B4 建议拆下一批）。

### 9.1 已冻结的语义

| 问题 | 裁定 |
| --- | --- |
| 词表 | 统一 Pi ThinkingLevel：`off/minimal/low/medium/high/xhigh/max`；web 原 `low/balanced/high` 删除 |
| 声明 | `logicalmodel` revision 的 `capability_spec_json.reasoning = { supported, levels, default? }`；`levels` 只列规范等级（不含 `off`），`default` 可为 `off` 或某 level，缺省 `off`；**不存 provider map**（同一 logical model 可挂多协议路由） |
| 投影 | `/api/models`（`api.LogicalModel.Reasoning` 仅 HTTP 读侧填充）与 `/internal/platform/agent/v1/profile` 的 model 视图同源（`logicalmodel/reasoning` 解析）；web `LogicalModelDTO` / `AgentPublicModelDTO` 加 `reasoning` |
| R3 | 显式非法 level → 拒绝 `invalid`（不 clamp）；未传 → 声明 default，否则 `off`（Node `resolveReasoningLevel`） |
| provider 映射 | 归 `provider/text`：`chat-completion` → 顶层 `reasoning_effort`；`openai-response` → `reasoning: { effort }`；P1 接受 `minimal/low/medium/high`，`off`/空省略字段；其他值 fail-closed；`claude-api` 收到非 off reasoning 返回 invalid（无 thinking 回程） |
| Node 冻结 | `agent_messages.reasoning_level`（migration 0003，SQLite+PG 同列）→ `buildInitialSnapshot` 按模型能力校验后写 `Snapshot.reasoning_level`（off 省略）→ `openRealPiSession` 设 `model.reasoning` + `createAgentSession({thinkingLevel})` → `streamSimple` 把 `callOptions.reasoning` 写入 `ModelRequest.reasoning`（off/空不写）→ request fingerprint 自动含之 |
| 幂等指纹 | `sendFingerprint` 在 `reasoning_level` 非空时追加 `"reasoning_level"` 成员；空（legacy 请求）保持原字节，legacy 重放不破 |
| Go model-step | `modelStepRequestObject.Reasoning` + 规范词表校验；adapter 再验协议子集 |
| 回程 | **不做**：thinking 块不回传、`usage.reasoning` 不落库不展示、不新增计费轴（reasoning tokens 仍是 output 子集） |
| permission mode | **未裁（P1–P4），本轮不碰**；设计稿 §5 保留为建议 |

### 9.2 落点（证据）

- `backend/capability/logicalmodel/reasoning/{reasoning.go,reasoning_test.go}`：唯一 Parse/Validate/Resolve；`logicalmodel.Module.PublishRevision` 发布期校验。
- `backend/capability/logicalmodel/api/contract.go`：`ReasoningCapability` + `LogicalModel.Reasoning`（读侧投影）。
- `backend/capability/logicalmodel/surface/http/handler.go`：`/api/models` 与 detail 从 active revision 投影。
- `backend/assembly/agentworker_catalog.go`：`AgentWorkerModelCatalog.Revision` + model view `reasoning`。
- `backend/assembly/agent_billing.go`：`modelStepRequestObject.reasoning` + canonical 校验。
- `backend/capability/provider/text/internal/agent.go`：两 OAI 协议映射 + claude 拒绝。
- `agent/migrations/0003_reasoning_level.ts`、`agent/src/store/**`、`agent/src/management/{handler,service,fingerprint}.ts`、`agent/src/agentcore/{profile,snapshot}.ts`、`agent/src/frames.ts`、`agent/src/protocol.ts`、`agent/src/worker/{pi-session,model}.ts`、`agent/src/platform/client.ts`。
- `contracts/agentprotocol/agentprotocol.schema.json`：snapshot `reasoning_level`、model-step `reasoning`（enum）。
- web：`reasoning-options.ts`（Pi 词表 + `reasoningOptionsForModel`）、`agent-controls.tsx` / `agent-panel-settings.tsx`（按所选模型 supported 过滤）、`use-agent-conversation.ts`（切模型回落）、3 个 adapter 透传、`agent-capability-ports.ts`、contracts、messages、i18n registry。

### 9.3 B1–B4 收口

| 项 | 本轮处置 |
| --- | --- |
| B1 拒绝理由 | 首轮收口为删 UI；**用户改判**：拒绝理由当 user 消息发给 Agent，见 §10.1（不扩 Go gateway→Node→store/claims 全链） |
| B2 toolCalling/vision 假值 | **收口为未声明态**：`ModelRequirements` 字段改可选；`baseModelRequirements()` 仅 `{text:true}`；`toModelOptions` 仅 `{text:true}`；不再伪造 `toolCalling:false, vision:false`（`canvas` adapter 仍按 `writeTools` 显式设 `toolCalling`） |
| B3 skills 两列 | 首轮登记债务；**第二轮已落地**：补 `library_category_id` 写路径，删从未写的 `agent_mode`，见 §10.2 |
| B4 platform 工具 | **本轮不做**；拆下一批（`task.task.list` / `assets.asset.list` 涉及授权映射与工具 schema） |

### 9.4 登记债务

- `DEBT-AGENT-REASONING-CG-01`：reasoning 未纳入 `capabilityguard` 渠道覆盖（渠道 `capability_config` 没有 reasoning 词表；`Covers` 用普通 JSON 解析，新增顶层 `reasoning` 不会被误判）。临时：发布期形状校验 + 运行期 Node/Go/adapter 校验。硬门禁：无。退出：渠道能力事实能声明 reasoning 词表后，扩展 `Covers` 校验 levels 覆盖。
- `DEBT-AGENT-REASONING-USAGE-01`：`usage.reasoning` 未透出/不落库/不计费（output 子集）。退出：P2 回程设计时与 `reasoning_tokens` 展示同批处理。
- `DEBT-AGENT-SKILLS-STATE-01`（原 B3）：**已关闭**，见 §10.2。
- `DEBT-AGENT-B4-TOOLS-01`（原 B4）：平台 scope 缺 `task.task.list` / `assets.asset.list`。归属：task/assets（授权映射 `agentWorkerIdentityTargetKind`）与 assembly 装配。退出：下一批按独立设计落地。

### 9.5 验证（本轮）

- backend：`go test ./capability/logicalmodel/...`、`go test ./capability/provider/text/...`、`go test ./assembly` 通过；`go run ./scripts/arch` → OK（0 findings）。
- agent：`npm run build` + 全量 `node --test` 通过（318 tests，0 fail）；含 snapshot reasoning 冻结、model stream reasoning、migration 0003、protocol 校验。
- web：`bun run typecheck`、`bun run i18n:check`、`bun run guard` 通过；`bun test --isolate src/features/agent src/app/adapters/agent-capability-ports.test.ts` → 141 pass。全量 `bun test --isolate` 的 46 fail 与本轮前 baseline（stash 实测）的 46 fail 相同（1616→1617 pass），属既有失败，非本轮引入。

---

## 10. B1–B3 第二轮落地（2026-12-24，用户改判 B1 / B3 深化）

> 用户裁定：B1 不扩审批合同，拒绝理由以 user 身份发给 Agent；B2 保持“未声明态”；B3 按 agy 审阅后的方案：补 `library_category_id` 写路径、删 `agent_mode`。B4 仍不做。

### 10.1 B1：拒绝理由 → 下一条 user 消息（只动 web）

- 审批卡恢复“拒绝理由（可选）”折叠输入（`agent-approval-card.tsx`）；理由初值固定为 `''`（**不能用 `approval.reason` 预填**，那是服务端/Agent 的“为什么需要审批”，不是用户拒绝理由）；理由只在 `skip` 时带出，`allow`/`defer` 不读取。`agent-panel.tsx` 渲染 `<AgentApprovalCard key={approval.approvalId} …>`，换审批卡时重置理由/折叠状态。
- `use-agent-conversation.ts`：抽出共享的 `deliverRequest(state, request, signal)`（发送回执落地：消息入 store、refreshQueue、refreshSessions、attach/discover）；`decideApproval` 仍以 `decideApproval(sessionId, approvalId, decision, '')` 提交审批（**reason 不进入审批决定**），成功后若 `skip` 且 reason 非空：
  - 用当前 `modelId`/`reasoningLevel` + 空 refs 走 `adapter.buildRequest` 生成 `AgentRunRequest`；`mode: 'interject'`，`prompt = t('agent.approval.reasonMessage', { reason })`（zh：`已拒绝该操作。原因：{reason}`；en：`Rejected the action. Reason: {reason}`），`idempotencyKey = 'agent-approval-reason:<approvalId>'`；调 `transport.sendMessage`（同一 session）。
  - 审批卡在 decide 成功即关闭；若理由消息发送失败：`showError(approval:<id>:reason-error, 'agent.error.approvalReasonSendFailed')` 并把文案回填 composer 草稿（不保留已生效审批卡、不自动重试已关闭审批）。
- **边界（已知，不扩本轮）**：`mode: 'interject'` 当前 Node 无消费者，`claimNextMessage` 要求 `active_run_id=''`，worker 未接 Pi `steer()`；所以理由消息等当前 run 结束后才被 claim 为下一条 user 消息（拒绝后当前 run 仍会收到 denied tool result 并继续若干步），不是 run 内 steer。真 steer 需接 Pi `session.steer()` + recovery ledger/事件另立。本轮不做 promote / interject 优先排序。
- 测试：`agent-panel.connected.test.tsx` 新增：skip+reason → 审批决定 `decision:'skip'` 且 `reason:''`，并发出 `mode:'interject'`、固定幂等键、模板文案的 user 消息；不填理由直接 skip → 不发送 user 消息；换审批卡时理由草稿重置；发送失败 → 审批卡关闭 + 错误卡 + 回填草稿；allow 带理由不发送理由消息。

### 10.2 B3：skills 用户状态收口（单写者补齐 + 删死列）

- **`library_category_id` 写路径**（真正写入 `user_skill_states`）：
  - API：`SkillCatalog.AssignLibraryCategory(ctx, principal, id, categoryID) (UserSkillState, error)`；`SkillStore` 同名端口方法。
  - Store：`store.S` 新增 `AssignLibraryCategory`（同事务：非空 category 必须 `skill_library_categories.user_id = caller`，否则 `api.ErrInvalidRequest`；无 row 时 insert `is_favorite=0, is_added=0, library_category_id`；已有 row 时只改 `library_category_id/updated_at`，保留 favorite/added；空串清除）。所有权探测在 PG 上带 `SELECT … FOR UPDATE`（`sqldb.LockRow(…, sqldb.DialectOf(txn))`），与并发 `DeleteCategory` 串行化：删除先提交则探测失败，探测先拿锁则删除等其提交后清空 state，不会留悬空 id。SQL 常量移除 `agent_mode`。
  - Module/Skill 门面：`AssignLibraryCategory`（G4 禁 `Set*` 后构造注入命名，评审时改用 `Assign*`）授权走 `authorizeSelf(CapWrite)` + `IsVisibleToCaller`（与 favorite/add 相同可见性规则）。
  - HTTP：`PUT /skills/{id}/library-category`，body `{"library_category_id":"..."}`，返回 `UserSkillState`；仅 PUT（其它方法 405）。
  - web：`capabilities/skills` 新增 `SetLibraryCategoryRequest`、`SkillsLibraryPort.setLibraryCategory`、adapter `PUT`；`features/skills` 新增 `SkillItem.libraryCategoryId`、`SkillsPorts.setLibraryCategory`（返回 `SkillLibraryAssignment`，非 boolean/null，避 G24）、`filterSkills` 同时匹配 `category` 或 `libraryCategoryId`；`skills-page` 在个人库范围传个人分类给 `SkillCard`，卡片内“个人分类”选择器（`model/library-category.ts` 做 `__unassigned__` 哨兵值与空串互转，选择后调用端口并 `library.reload()`）；失败不再吞错：页面显示 `role="alert"` 的 `skills.card.libraryCategoryUpdateFailed` 文案。i18n `skills.card.libraryCategory` / `.none` / `.libraryCategoryUpdateFailed`。
- **`agent_mode` 删除**：从 `api.SkillSummary`/`UserSkillState`、store select/scan/insert/update、contracttest、sqlite 测试建表、web `capabilities/skills` 的 wire/DTO/adapter 删除。全仓无业务消费者/定义。
- **迁移 `backend/migrations/00083_skills.sql`**：`ALTER TABLE user_skill_states DROP COLUMN agent_mode;`（SQLite/PG 均适用）；SQLite 迁移测试 `skills_user_state_migration_test.go` 应用两次并验证列与 ledger。真实 PG live 测试 `capability/skills/store/pg_live_skills_test.go`（`//go:build pg_live`）覆盖 00083 列检查、assign/upsert/foreign/clear/delete cascade，以及**确定性并发锁证明**（测试侧持 `FOR UPDATE` 锁后起 `AssignLibraryCategory`，须阻塞；提交分类删除后须以 `ErrInvalidRequest` 失败且无悬空 `library_category_id` 行）。**已在 VM3 隔离 PostgreSQL 17 容器实跑 PASS（1.25s）**。
- 测试：skills 能力包契约测试新增 `library_category_assignment_and_clearing`；store SQLite 新增 upsert/保留 flags/跨用户拒绝/清空/删分类清空；HTTP 新增 `TestHTTP_LibraryCategoryAssignment`；web 新增 adapter wire、app 端口转发、filter、SkillCard 挂载与 `library-category` 值映射单测；全部运行与构建见下。

### 10.3 验证记录（第二轮）

- backend（本地）：`go test ./capability/skills/... ./migrations -count=1` 全过；`go build ./capability/skills/... ./migrations ./assembly ./cmd/...` 过；`go vet` 过；`go run ./scripts/arch` → OK（0 findings）。
- backend（VM3 PG live）：隔离目录 `/home/kemove/bashart-skills-vm3-20261224` + 临时 `postgres:17-alpine` 容器（`127.0.0.1:55441`），`go test -tags pg_live ./capability/skills/store -run '^TestPG_Live_SkillsLibraryCategory$' -count=1 -v` → **PASS（1.25s）**，日志存 `brain/503a…/scratch/vm3-skills-pg-live-20261224.log`（临时 PG 容器已删）。
- web：`bun run typecheck`、`bun run i18n:check`（3456 keys）、`bun run guard`（1050 文件）、`bun run build` 过；skills 组 46 pass（10 files）、agent 组 145 pass（21 files）。skills 与 agent DOM 测试文件合并跑会因既有 happy-dom 全局串扰出现 agent 用例失败（agent 组单独跑绿），非本轮改动。

### 10.4 AGY 代码审阅与修复（2026-12-24 第二轮）

agy 对 `adb3149e1` 的只读审阅发现已全部处理：

1. **[High] 拒绝理由预填服务端原因** → `useState('')`；`AgentApprovalCard` 加 `key={approvalId}`；补“不填理由直接 skip 不发消息”“换卡重置理由草稿”两条测试。
2. **[Medium] PG 并发悬空** → 所有权探测在 PG 走 `FOR UPDATE` 行锁；更新注释；`pg_live` 测试增加确定性锁/并发删除证明并在 VM3 PG17 实跑通过。
3. **[Medium] `sendApprovalReason` `!adapter` / `!built` 静默丢理由** → 抽出 `reportApprovalReasonFailure`，三处失败统一 `showError(approval:<id>:reason-error, approvalReasonSendFailed)` + 回填草稿；带 `adapter_unavailable` / `request_unavailable` 诊断。
4. **[Low–Medium] `SkillsPage.setLibraryCategory` 吞错** → 页面持有 `categoryError`，失败显示 `role="alert"` 的 `skills.card.libraryCategoryUpdateFailed`。
5. 漏清理：`00083_skills.sql` 注释 `(SetLibraryCategory)` → `(AssignLibraryCategory)`。
6. 漏测：补 B1 两条测试与 `library-category` 值映射单测（`__unassigned__` ↔ `''`）；Radix Select 浮层在 happy-dom 下触发 aria-hidden 兼容错误，故组件选择交互改由纯映射单测 + 适配器/端口测试覆盖，未引入 mock.module 以避免跨文件污染。
