# 4AI Agent 上下文分层 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking. 默认由当前执行者顺序实施；本计划不要求并行子代理。

**Goal:** 将账户偏好和当前画布规则从 system 分离为可恢复的用户指令，保留 Pi 原生技能目录，删除已失效的账户自由文本提示词功能。

**Architecture:** Go 持有按 Run 冻结的用户指令与执行事实来源，并在请求边界按权威运行态构造临时 Run 上下文；Node 为 Pi provider 视图和两条 preflight 路径执行相同的非持久投影。来源生命周期表是两侧共同合同，持久 transcript、压缩材料、provider 视图分开。Pi 继续负责 system 的 preamble/skills/cwd 组装与会话压缩，Go 负责最终投影校验、工具、预算和 provider 准入。

**Tech Stack:** 仓库 main 的 Go 1.25.0 约束；Node >=22.19.0；Pi 三包固定 0.87.1；TypeScript、React、Bun；执行时从锁文件重新确认工具链。

**Spec:** `../specs/2026-11-30-4ai-agent-context-layers.md`。

## Global Constraints

- 基准为远端 main `141afab23`；执行前重新 fetch，并逐文件核对差异。
- 当前 `open-ai-canvas4ai-main` 是大量未提交桌面改造的工作区，不在其中实施；执行时从远端 main 创建隔离工作区和 `codex/agent-context-layers` 分支。
- 这两份文档暂存在父工作区，执行时复制到目标仓库同名 `docs/superpowers/` 位置随实现提交。
- 不升级 Pi、不改工具权限/计费业务语义、不新建技能激活工具，不改生产环境。
- 不删除历史数据库行或表，不改已应用 migration。允许保留仅供历史 schema 的最小类型。
- 使用现有代理协议和新版本 fail-closed 切换，不增加永久双写/双引擎。
- 前端只调整真实组件、调用和文案；功能与投影逻辑在 Go/Agent。
- 只执行与本次改动直接相关的定向窄测试。用测试名、测试文件或单一验收场景限制范围，禁止运行全量模式、未过滤的整仓/整模块测试，或因选择器遗漏而扩大范围。

## Review Focus

1. 同一会话更新画布规则后，第二轮不得带入第一轮的旧规则；同 Run 重试必须使用原快照（任务 2、3）。
2. 压缩切掉全部旧 user 消息后，冻结指令仍恢复一次；不能破坏 assistant/tool 配对（任务 3）。
3. 用户正文包含伪造标签或恰好与系统生成正文相同，不能导致删除用户原文或接受篡改指令（任务 1、2）。
4. 空偏好、空画布规则、无 Skill、跨业务及跨账号的运行不能产生空消息或跨范围污染（任务 1、4）。
5. 新旧 worker 混用、退役合同存量队列续跑或退回旧版本，必须在模型/收费操作之前明确终态化或拒绝；队列不能无限重试不可恢复的 409，历史记录仍可查看（任务 5）。
6. 空技能、两套前端用量组件、Pi 图片恢复浅拷贝、首步 SDK system sections 尚未物化时，投影和读数仍与实际 provider 视图一致（任务 3、4）。

---

## 目标文件职责

| 单元 | 主要文件 | 职责 |
| --- | --- | --- |
| Run 上下文来源与投影 | 新建 `backend/internal/app/agent_run_context.go` | 用户指令/执行事实快照、来源生命周期分类、权威重建、fingerprint 前规范化与核验 |
| Run 编译 | `agent_context_policy.go`、`cloud_agent_run_create.go`、`cloud_agent_policy.go` | 冻结输入、策略/事实拆分、构建初始 canonical |
| Go 请求边界 | `cloud_agent_pi_model_step.go`、`cloud_agent_pi_bridge.go`、`cloud_agent_contract.go` | 导出 `PiAgentSnapshot`、统一 preflight/正式步权威重建、系统分段校验、旧合同排空 |
| Pi 投影 | 新建 `agent/src/user-instructions.ts`；修改 `bridge.ts`、`runner.ts` | context hook、canonical/preflight 投影、保留来源 |
| 压缩与恢复 | `cloud_agent_pi_native_compaction.go`、`cloud_agent_pi_compaction_source.go`、`cloud_agent_compaction_history.go`、`cloud_agent_context_compaction.go`、`cloud_agent_legacy_history.go`、`cloud_agent_continuation.go`；`native-compaction.ts` | 按来源生命周期分开持久 transcript、压缩原料和请求投影 |
| 删除旧功能 | `cloud_agent_system_prompt.go`、`handler/agent_settings.go`、`repository/agent_profile.go`；Web 对应文件 | 取消失效设置的完整调用链 |
| 计量与发布 | `cloud_agent_context_pressure.go`、typed Pi wire DTO、两套 web 用量模块/环形组件、wire 常量、队列兼容、专题文档 | 与真实 provider 请求一致的分层读数和可控升级 |

## Task 1：定义 Run 上下文来源合同和 Go 权威投影

**Files:** 新建 `backend/internal/app/agent_run_context.go` 与 `agent_run_context_test.go`；修改 `agent_context_policy.go`、`agent_workspace.go`、`cloud_agent_runtime.go`、`cloud_agent_pi_bridge.go`。

**Interfaces:**

- `cloudAgentRunContextSnapshot` 是 `cloudAgentRuntime` 持久保存的类型化快照，含 `UserInstructions *AgentUserInstructionSnapshot`、冻结 `CanvasCatalog`、`DramaEpisodeID` 与 `Memory cloudAgentMemorySnapshot`。Canvas catalog 与记忆必须能在 Worker 重启/压缩后按原版本恢复；压缩不得使 Go 丢失其权威正文。`AgentUserInstructionSnapshot` 包含 `Version int`、`Scope AgentContextScope`、`Preferences AgentSharedPreferences`、`CanvasRules *AgentRuleSnapshot`。
- `cloudAgentExecutionSnapshot` 使用有字段的结构体承载 source、permissionMode、reasoningMode、businessType、budget、drama episode/read path、skillRuntimeMode、maxOutputBytes。权限决策不读取该消息。
- `cloudAgentRunContextSource` 分类每个 `agentContextSource`：持久对话、Run 内事实、每步重建的快照、一次性交接/运行回执；明确 user_interjection 是真实用户回合，checkpoint 是压缩结构。分类器是包内未导出类型，不向导出 API 暴露 `map`。
- `projectCloudAgentRunContext(state, canonical) (canonicalAgentRequest, error)` 从当前解码后的 Go run state 确定性重建所有受保护的 Run 快照来源；相同输入幂等。无需增加表。
- 固定来源名：`agent_user_instructions`、`execution_snapshot`；既有 `canvas_catalog`、`drama_episode`、`agent_memory_doc`、`plan_state`、`runtime` 等来源逐个登记生命周期，不把所有来源一概视为可删的临时数据。

- [ ] 测试用户指令空快照不产消息；非空只产一条；渲染固定、范围含 user/business/canvas 身份；文本 JSON 编码保真。
- [ ] 测试执行事实由服务端重建，客户端修改 `permissionMode`、budget、drama episode 或 skillRuntimeMode 对应来源时拒绝；用户正文中的相同文本/伪造标签不被删改。
- [ ] 测试生命周期分类：普通用户回合和插话进入对话；Run 当前快照不进入跨 Run 历史；交接和工具回执按原合同保留。已知来源逐个显式分类；未知的 `agentContextSource` 在涉及快照校验时 fail closed，不靠来源前缀猜测。
- [ ] 运行 `go test ./internal/app -run 'Test(AgentRunContext|AgentUserInstruction)' -count=1`，确认新增合同测试先失败。
- [ ] 实现快照序列化、来源分类和投影；架构守卫要求新增 Go 文件 <=600 行、函数 <=120 行、圈复杂度 <=20，导出 DTO 不含非类型化 `map`。
- [ ] 重跑专项；提交 `refactor(agent): 上下文 - 定义 Run 来源与权威投影`。

## Task 2：把策略、用户指令和 Run 事实接入 Go 请求边界

**Files:** 修改 `cloud_agent_run_create.go`、`cloud_agent_policy.go`、`agent_context_policy.go`、`cloud_agent_runtime.go`、`cloud_agent_pi_model_step.go`、`cloud_agent_pi_bridge.go`、`cloud_agent_contract.go`；测试 `agent_context_policy_test.go`、`cloud_agent_rules_test.go`、`cloud_agent_pi_preflight_test.go`、新增 `cloud_agent_run_context_test.go`。

**Interfaces:**

- 扩展 `PiAgentSnapshot`（`cloud_agent_pi_bridge.go`），以有类型的消息列表向 Worker 提供 Go 已渲染的 Run 投影及其插入位置。Node 原样传递正文和来源，省去两端独立渲染 JSON 导致的字节差异。Go 继续从持久运行态独立重建并核验这一列表。
- `PiModelStepRequest` 增加 `[]PiSystemPromptSection` 等有类型 DTO，以 `DisallowUnknownFields` 兼容解码；不接受任意 map。DTO 中的 SDK sections、实际 `canonical.systemPrompt`、服务端冻结 policy/Harness 必须互相校验，保留空 sections 表示 SDK 尚未物化的合法首步情形；Go 强制结构并检查与 system string 一致，sections 自报不能替代实际请求验证。
- `piModelStep` 在 fingerprint/resume 比对前先从 Run snapshot 规范化并验证受保护来源，再计算 fingerprint；预算/preflight 和正式 enqueue 复用该规范请求。客户端发来的保留来源消息与 Go 投影不匹配则拒绝，缺失/重复投影按服务端规范结果替换。preflight 不持久化临时消息；正式 provider 输入使用同一规范请求。
- 从 system 移出的 execution JSON 改由 Go 按 Run state 权威生成 `execution_snapshot`。策略文案仍留在 system；`cloudAgentPolicySnapshot.SystemSegments` 不再把 execution JSON 记入 system。`canvasSummary` 仅是隔离编译测试入口，生产路径已将目录放在 `canvas_catalog`。

- [ ] 测试偏好/当前画布规则不在 preamble、只存在于 Run 快照并按 scope 核验；同 Run 重试仍同版本，新 Run 才读更新设置。
- [ ] 测试 `execution_snapshot` 各字段由 Go state 构造，伪造/删改 worker 消息不能改变它；权限和收费判定不从消息正文推导。
- [ ] 测试 preflight 与正式步使用同一来源分类及规范化 canonical；fingerprint 对规范化请求计算；重试命中既有模型步不重复准入/收费。
- [ ] 分别覆盖 policy fragments 开关关/开、canvas、drama、平台对话；将 `subagentSystemPrompt` 中的行为约束和“每步最多提交一个写工具调用”留在 preamble，并在 system segment 测试验证。分集目标等执行事实由当前 Run 快照提供。
- [ ] 运行 `go test ./internal/app -run 'Test(AgentRunContext|AgentUserInstruction|Pi.*(Instruction|Preflight)|CloudAgentRules)' -count=1`，确认合同测试先失败。
- [ ] 拆出 system 中 preferences/canvasRules/execution JSON；调用统一投影和 Go 权威验证；准入估算计入每次实际投影消息，缓存身份仍由 system/tools 的真实身份生成。
- [ ] 重跑专项，并用架构基线检查器核对本次 Go 改动。提交 `refactor(agent): 上下文 - 分离平台策略用户指令与运行事实`。

## Task 3：Pi 投影、preflight、会话恢复和压缩对齐

**Files:** 新建 `agent/src/user-instructions.ts`、`agent/test/user-instructions.test.ts`；修改 `bridge.ts`、`runner.ts`、`session-history.ts`、`native-compaction.ts`；Go 修改 `cloud_agent_pi_native_compaction.go`、`cloud_agent_pi_compaction_source.go`、`cloud_agent_compaction_history.go`、`cloud_agent_context_compaction.go`、`cloud_agent_legacy_history.go`、`cloud_agent_continuation.go` 及相邻测试。

**Interfaces:**

- Node 镜像 Go DTO，增加 `projectCanonicalRunContext` 与 `createRunContextExtension`。一份无副作用的确定性投影器用于 `pi.on("context")`、首步 preflight、`prepareNextTurnWithContext` 的 preflight 和 stream 前 canonical；Hook 不调用 appendMessage。
- 保留来源使用模块私有 `Symbol` 附着到投影消息，允许 `createImageContextExtension` 浅拷贝传播且不会 JSON 序列化；`toCanonical` 显式序列化为保留 `agentContextSource`。恢复 seed 过滤受保护来源，普通用户消息绝不按内容去重。
- Extension 顺序在 `createStableSkillPromptExtension`、`createTerminalHistoryExtension`、`createImageContextExtension` 之后注册 `createRunContextExtension`；投影器必须保留 image hook 已放在队首的 `canvasContent` 恢复消息，并保证用户指令/事实消息的固定相对位置。
- Provider 视图、Pi transcript、Go `TextHistory`/压缩 preparation 是三种不同结构。续聊与 `withCanonicalRunContext` 仅传播明确定义的当轮事实来源，不把 `agent_user_instructions`/`execution_snapshot` 合并进当前 prompt。

- [ ] 使用固定 Pi SDK 0.87.1 的真实 `AgentSession` 和 stub provider，断言 hook 的消息进入 `streamSimple`/`toCanonical`，而不出现在 session entries、branch summary 或持久 checkpoint。
- [ ] 测试首步 `modelPreflight`、工具后 `prepareNextTurnWithContext` preflight 与正式 stream payload 使用相同 user 指令及 Run facts；Go 权威投影仍是最终边界。
- [ ] 测试 image hook 先恢复消息后仍保留 CanvasContent 和唯一指令；浅拷贝后 Symbol 来源仍在；`JSON.stringify` 和 checkpoint 中没有 Symbol。
- [ ] 测试两轮续聊、当前 Run 规则变更不影响冻结快照、插话、Worker 重建、已完成 tool batch 恢复、Pi-native compaction 和 Go fallback checkpoint。
- [ ] 修改 Go 的 `cloudAgentCompleteTurnTail`、`cloudAgentConversationTurnCount`、`cloudAgentFallbackCheckpoint`、`cloudAgentPiRetentionIndex`、`cloudAgentLegacyHistory` 及 continuation projection，逐项依据 Task 1 来源分类过滤或保留；保底摘要不能吸收受保护指令/执行快照。压缩后通过下一次统一投影恢复当前 Run context。
- [ ] 以完整投影的当步请求估算补足 Pi 自动压缩盲区，不能用上一请求的 token 实测代替。Go preflight 和正式模型步都在创建模型任务前按当前预算执行兜底。区分可裁剪历史和固定开销：达到压缩线且有可裁剪历史时返回 `decision=compact`，压缩后重试；无可裁剪历史且超过硬上限时走既有可见的超限错误与结算路径。
- [ ] 在 `agent/` 执行 `npm run build`，再执行 `node --test --test-timeout=20000 --test-force-exit dist/test/user-instructions.test.js dist/test/runner.test.js dist/test/native-compaction.test.js`。在 `backend/` 执行 `go test ./internal/app -run 'Test.*(RunContext|UserInstruction|NativeCompaction|CompactionSource|ContextCompaction|LegacyHistory)' -count=1`。
- [ ] 架构守卫及两侧专项通过后提交 `fix(agent): 上下文 - 保障请求投影与压缩恢复一致`。

## Task 4：锁定 Pi skills 段并补齐可观察计量

**Files:** 修改 `agent/test/native-skills.test.ts`、`agent/test/runner.test.ts`、`agent/test/system-prompt.test.ts`、`backend/internal/app/cloud_agent_context_pressure.go`、相邻 Go 测试、`web/src/lib/agent/context-usage.ts`、`web/src/lib/canvas/agent-context-usage.ts`、`web/src/components/agent/agent-panel.tsx`、`web/src/components/agent/agent-panel-controls.tsx`、两组相应用量测试。

**Interfaces:** 保留 `createStableSkillPromptExtension`、`materializeNativeSkills`、`readNativeSkill` 合同。Go `PiModelStepRequest`/snapshot 使用与 SDK `SystemPromptSections` 字段一致的 typed slice DTO；`context breakdown` 的 `systemSegments` 精确记 `<skills>`、`<cwd>` 及已有分段，另以 typed `messageSegments` 记 `agent_user_instructions` 与可展示的 Run facts。两份前端用量模块通过一个实现或同步适配保持类型/展示一致。

- [ ] 从真实 SDK `getCurrentSystemMessage(messages)?.sections` 断言：preamble 不含 `<available_skills>`；有技能时 `<skills>` 恰一份，无技能时缺省；`<cwd>` 单列；默认 Pi coding 身份不出现。SDK 首步 preflight 发生在 `before_agent_start` 之前，按冻结 Skill snapshot 明确计算索引成本，不能谎称该时点已有完整 sections。
- [ ] 保留受限 read 测试：入口 SKILL.md 作为 Pi discovery 输入传给 Worker，但模型初始只见索引；技能正文/引用内容仅经受限 Go-backed read 结果进入模型。校验本轮仅在存在技能时启用 read、冻结版本/hash/路径白名单、越目录/错版本/越界拒绝。压缩不得重置 Run 级 `ReadCallsPerRun` 账本；连续 read 到预算上限仍拒绝。
- [ ] 为压力读数添加分解测试：skills 单独显示，账户/画布指令进入 messageSegments；各段 bytes 与桶一致，本地 tokens 标明估算，不冒称 provider 精确计数。
- [ ] 从 `PiModelStepRequest` typed sections 与 Go 规范后的 source 标记读取实际 system/message segments，校验其和 `systemPrompt`/canonical 一致，不按任意用户标题切消息。UI 两套 ring 都渲染同一 breakdown；当前尚未拆分展示的正文明确留在 message 桶，不虚报独立用量。
- [ ] 在 `agent/` 执行 `npm run build`，再执行 `node --test --test-timeout=20000 --test-force-exit dist/test/native-skills.test.js dist/test/runner.test.js dist/test/system-prompt.test.js`。在 `backend/` 执行 `go test ./internal/app -run 'Test.*Context.*(Layer|Pressure|Breakdown)' -count=1`。在 `web/` 执行 `bun test test/agent-context-usage.test.ts test/agent-run-state.test.ts test/agent-context-ring-view.test.tsx` 和 typecheck。提交 `test(agent): 上下文 - 锁定技能分段并对齐计量展示`。

## Task 5：移除旧设置并完成协议升级

**Files:** 删除旧账户自由文本提示词的 app/service/handler/repository CRUD、别名、OpenAPI 路由/schema、Web API/面板及专用 CRUD 测试；同步修改 `backend/internal/service/aliases_agent.go`、`backend/internal/handler/openapi.yaml`、`web/src/components/canvas/canvas-agent-rules-settings.tsx`、共享设置 API 与测试。保留最小 `model.AgentProfile` legacy schema，核对 `migrations.go`、`migrations_test.go`、`schema.go`、`cmd/migrate-sqlite-postgres/main.go`。协议文件还包括 `scripts/verify-production-agent-smoke.py`、`agent/test/bridge-wire-contract.test.ts`、`backend/internal/app/agent_message_dispatch.go` 和旧 compiler/context 兼容逻辑。

**Interfaces:** `agentContextVersion` 从 1 到 2，`cloud-agent-policy-compiler/v8` 到 v9，`canvas-pi-wire/v8` 到 v9；Pi SDK 0.87.1 和 session format 3 不变。基于源码清点并明确旧 `cloud-agent-policy-compiler/v6` 恢复路径、旧 context Run 与旧 worker 各自的终态、退款/释放预留和可读历史语义。

- [ ] 添加路由/OpenAPI 测试：GET/PATCH 精确 `/agent/settings` 退役，删掉 `/agent/settings` schema 与 `AgentProfileRequest` API schema；`/agent/settings/shared-preferences`、记忆及当前画布 Workspace 仍成功。前端 `canvas-agent-rules-settings.tsx` 只显示当前画布页，不残留原“全局”旧提示词 tab。
- [ ] 清理 `service/aliases_agent.go` 和调用旧写 API/`agentSystemPromptMaxRunes` 的 `agent_context_policy_test.go`、`cloud_agent_rules_test.go`、`cloud_agent_sdk_test.go`、`handler/agent_sdk_e2e_test.go`；移除旧 CRUD 专项测试，但将“旧账户行不进入策略”改为直接创建历史 `AgentProfile` 行的隔离测试。同步移除/改造 `web/test/agent-system-prompt.test.tsx` 并更新 `agent-workspace-settings.test.tsx`。
- [ ] 仅把 `repository/agent_profile.go` 运行期 CRUD 方法移除；保留 `model.AgentProfile` 的 legacy schema 形状，以满足 `schema.go`、migration 15、`migrations_test.go` 和 SQLite→PostgreSQL 搬迁表映射。保留 migration 15 与 checksum、表和历史数据，不加 DROP migration。
- [ ] 面板说明改为“仅作用于当前画布的新运行；本次明确要求优先于画布规则，画布规则优先于账户默认偏好。运行中的任务保持原有设置。”
- [ ] 同步 wire 身份、`bridge-wire-contract.test.ts` 和 production smoke 脚本全部 v8 固定引用；更新 `internal_agent.go` 版本门禁。升级时处理旧 compiler v6 与 context v1 在途/排队 Run：不可恢复项在任何新模型/工具副作用前终态化、释放未消费预留；队列 dispatcher 对 `agent_context_new_conversation_required` 不退避重试并暂停 continuation。旧会话保留历史详情并显示新建会话路径。
- [ ] 运行 `go test ./internal/handler -run 'Test(OpenAPIRouteContract|AgentSettings|InternalAgentProtocol)' -count=1`、数据库 migration/搬迁专项、架构门禁、Agent wire 和 production smoke 协议检查。在 `web/` 执行 `bun test test/agent-workspace-settings.test.tsx test/agent-shared-preferences.test.ts` 和 typecheck。提交 `refactor(agent): 设置 - 移除旧提示词并升级上下文合同`。

## Task 6：整条管线验收与交付

**Files:** 更新 `docs/content/docs/backend/agent-prompt-policy.mdx`、`agent-context-compaction.mdx`、`http-api.mdx`、`backend-database.mdx`、`code-map.mdx`、`docs/content/docs/progress/pending-test.mdx`；必要调整现有 stub smoke，不新建独立演示页面。

- [ ] 将规范/spec 与计划放入实现分支，修订旧 Harness 热加载和账户设置描述；说明历史表留存与新旧合同不能混用。
- [ ] 用已有跨进程/受控模型链验证实际 provider payload：画布两轮、规则更新、工具 read、压缩、Worker 中断恢复；覆盖至少 Chat Completions 和 Responses，其他已支持协议运行序列化合同测试；不调用收费媒体生成。
- [ ] 在真实面板确认旧入口移除、共享偏好保存、当前画布规则保存、上下文面板各段展示及新建会话提示。不能浏览器验证时明确缺口。
- [ ] 分别验证 Profile prompts 开关关闭和 `CANVAS_AGENT_PROFILE_PROMPTS=1`；覆盖 `cloud_agent_run_create.go` 后续追加的 subagent/write-tool 策略，确认它们仍在 preamble 且不与执行事实混淆。
- [ ] 如需核对选测范围，仅运行 `bun scripts/verify-before-push.mjs --base origin/main --mode affected --plan-only` 查看清单。手动执行本计划列出的定向测试。若清单遗漏相关链路，补该链路的单个测试或验收场景。
- [ ] 在 `backend/` 执行 `go run ./cmd/check-architecture-baseline --base origin/main`、`go test ./internal/handler -run '^TestOpenAPIRouteContract$' -count=1` 和 `go test ./internal/app -run '^TestAgentToolSchemaArtifactMatchesRuntime$' -count=1`。架构基线不可增加豁免，存量指标降低后同步收紧对应项。交付记录实际命令、结果与未执行的宽范围检查。
- [ ] 按仓库要求执行 changelog 脚本、更新内部 VERSION，复核最终差异和检查结果，再提交文档/版本；本计划不预先声明测试通过。

## 发布、回滚与阶段交付

- 上述任务按顺序提交在同一分支，作为一个上下文合同变更 PR 交付；中间提交不单独部署。
- 生产发布前单独复盘：暂停新 Run 准入、等待已有模型和工具操作结算，确认无在途租约后成套更新 backend/agent，启动后验证 wire 身份再恢复准入。
- 不以强制终止未知收费调用的方式排空。排空失败时延迟发布，先核对操作回执。
- 回滚保留新 Run 记录但不让旧 Worker 执行新合同；同样先排空再成套回滚。历史资料和画布不需要逆向数据迁移。
- 交付应给出：受控 provider 请求证据、各阶段专项结果、统一验证结果、新旧协议拒绝证据、浏览器覆盖范围和实际未验收项。

## 计划自检

- 四层定义、所有来源的生命周期、提示/事实权威、请求序列和压缩恢复均有任务与测试对应。
- 涉及新增运行时消息来源时，Task 1 必须枚举所有消费者；Task 3 对原生/Go fallback 压缩、续聊和首步 preflight 做端到端验证。
- 计量协议明确由 Go `PiModelStepRequest` typed section DTO 承载 SDK sections；Node 传送真实 sections；Go 对照 system 字符串验证。Message segments 使用既有 source 字段和 typed DTO，不依赖 JSON map 扩散。
- UI 实际使用 `web/src/lib/agent/context-usage.ts`，部分测试/旧 controller 还使用 `web/src/lib/canvas/agent-context-usage.ts`；Task 4 必须统一或同步，两个 ring 都验证。
- 旧账户设置删除列出 Go alias/OpenAPI/迁移 schema/SQLite→PostgreSQL/画布面板/旧测试和全部 wire v8 常量。
- 旧 compiler/context 的队列兼容不可只拒绝 worker 新请求，必须验证排队自动续跑会终止而非对 409 无限退避。
- Pi SDK 0.87.1 首步 `modelPreflight` 发生在 `before_agent_start` 之前；`transformContext` 晚于 SDK 自动压缩估算。因此 Go preflight 是估算临时消息的强制兜底。
- 不把“代码保存了快照”当作“模型收到正确分层”的证明；任务 6 必须检查跨进程实际请求。
