# Agent 技能能力包债务台账（2026-12-25）

> 状态：**台账，不是裁决或施工单**。本文只登记本轮「首页整页对话 P1」范围确认时明确**不做**、留待 skills 能力包 / Agent 集成后续处理的技能链路缺陷。
>
> **范围声明**：`docs/design/gen2/technical-debt-ledger.md` 自述只收 canvas 跨子包轴散居条目；`docs/design/gen2/declaration-ledger.md` 只收跨端清单。本文不写入这两份台账，也不复制其它台账内容。
>
> **来源裁决（2026-12-25）**：首页 P1 先不做技能；`platform/self` 技能缺失属于能力包功能缺陷，先登记债务。已明确**不得**用消费端把 `platform` 映射成 `global` 的方式绕开 skills 能力包 scope 模型；后续修复须由 `skills` 能力包拥有 `platform` scope 并按正门接线。

---

## DEBT-SKILLS-01 · skills 能力包缺少 `platform` scope（resolve / defaults / 管理端 / 表约束）

| 字段 | 内容 |
| --- | --- |
| **ID** | `DEBT-SKILLS-01` |
| **现象** | `skills` 能力包的 agent 默认技能 scope 只有 `global`、`canvas`、`drama`。平台 Agent 会话（`platform/self`）调用 `/api/skills/resolved?scope=platform` 会被校验拒绝（400），管理端也没有 `platform` 默认技能可配置。 |
| **证据路径** | - `backend/capability/skills/api/contract.go:40-45`：`DefaultScopeGlobal` / `DefaultScopeCanvas` / `DefaultScopeDrama` 闭集，无 `platform`<br>- `backend/capability/skills/skill/internal/rules.go:78-90`：`NormalizeResolveScope` 只接受 global/canvas/drama，`platform` 落入默认分支返回 invalid<br>- `backend/capability/skills/defaults/internal/rules.go:17-29`：`NormalizeScope` 同样只接受三值<br>- `backend/migrations/00082_skills.sql:124-134`：`skill_agent_defaults.scope CHECK (scope IN ('global', 'canvas', 'drama'))`；镜像 DDL 见 `backend/capability/skills/store/sqlite_test.go:136-137`<br>- `web/src/app/adapters/agent-capability-ports.ts:839-851`：`listSkills` 把 `scope.kind`（platform 声明即 `platform`）传给 `resolveSkills`<br>- `web/src/capabilities/skills/contracts.ts:21`、`web/src/features/admin/model/types.ts:1121`、`web/src/features/admin/ui/skill-curation-panel.tsx:29-33`：前端 scope 联合与选项目前也是三值 |
| **根因** | agent 默认技能的 scope 词汇与表约束在 `platform` Agent scope 之前就定死；新增 `platform/self` 时只改了 Agent profile/context，没有扩 `skills` 能力包自己的 scope 模型、默认值表和管理端。 |
| **归属** | `capability/skills`（scope 常量、校验、store、迁移、管理端 API）+ 管理端前端 |
| **影响路径** | `features/agent` 的 `listSkills`（平台声明下）→ `/api/skills/resolved?scope=platform` → 400 → 技能列表为空；管理端无法保存/读取 `platform` 默认技能；平台会话无法确定“本次可用技能集合”。 |
| **临时方案** | 本轮首页 P1 不提供技能入口，不调用/展示假技能列表；保持现有诚实空态。`platform/self` 继续以“无技能”运行。 |
| **门禁类型** | 功能缺口为**软门禁**；后续实现涉及迁移与表约束，属于数据完整性/SQL 变更，必须按 `AGENTS.md §10` 做 SQLite + 真 PostgreSQL 双目标验收（硬门禁）。 |
| **退出条件** | - `skills` 能力包新增 `DefaultScopePlatform = "platform"` 并在 `NormalizeResolveScope` / defaults `NormalizeScope` 接受；`Resolve` 按 `global → platform → 用户已添加` 继承<br>- 新迁移重建 `skill_agent_defaults` 表把 `CHECK` 扩为含 `'platform'`（可移植 SQL，SQLite 重建 + PostgreSQL 同步；无种子数据）<br>- 管理端 scope 类型/选项/中英文案加 `platform`，可读写平台默认技能<br>- SQLite 与真 PostgreSQL 验证迁移幂等、真实默认值往返与非法 scope 拒绝；管理端窄测通过<br>- 全仓不存在 `platform → global` 的消费端 scope 映射 |
| **负责人** | skills 能力包负责人（管理端前端协同） |

---

## DEBT-AGENT-SKILLS-01 · 平台 Agent 的技能选择、下发与注入链路未接

| 字段 | 内容 |
| --- | --- |
| **ID** | `DEBT-AGENT-SKILLS-01` |
| **现象** | 即使将来 skills 能力包接受 `platform` scope，平台整页对话/浮窗也还无法真正使用技能：Web 勾选的 `skillIds` 不进入发送请求；Go 平台 `/internal/platform/agent/v1/profile` 不向 Node 下发解析后的技能；Node 默认静态 profile 无技能，收到非空 `skill_ids` 会以 `skill_not_allowed` 拒绝；Node 已有的技能注入机制在生产链路未被喂到数据。 |
| **证据路径** | - `web/src/features/agent/hooks/use-agent-conversation.ts:694-702`（普通发送 `refs: []`）、`:965-972`（审批拒绝理由发送 `refs: []`）<br>- `web/src/features/agent/model/store-conversation.ts:36,136-141`：`skillIds` 仅存在本地 store 与 `toggleSkill`<br>- `web/src/app/adapters/agent-capability-ports.ts:642`：`sendMessage` 会把 `refs` 中 `kind === 'skill'` 映射为 `skill_ids`，但上游从未产生 skill ref<br>- `agent/src/agentcore/profile.ts:71-77`：`DEFAULT_STATIC_PROFILE` 的 `skills` 为空；`:449-462` `resolveSkills` 对非 admitted skill fail-closed `skill_not_allowed`<br>- `agent/src/server.ts:215`：`createSnapshotBuilder({ platform })` 未传 per-run `staticProfile` / `resolvedSkills`<br>- `agent/src/management/service.ts:203-215`：`resolveSendWireDefaults(profile, ...)` 未传静态 profile 技能；默认空技能集导致非空 `skill_ids` 被拒<br>- `backend/assembly/agentworker_catalog.go:81-101`：`AgentWorkerPlatformDeps` 没有 skills 解析端口；`:283-289`：profile 响应无 skills 字段<br>- `agent/src/platform/client.ts:110-116`：`PlatformProfileResponse` 无 skills 字段<br>- 已有注入接缝但生产未用：`agent/src/agentcore/snapshot.ts:200-202`、`agent/src/agentcore/profile.ts:496+`（`formatSkillsPromptSection`） |
| **根因** | skills 能力包与 Agent 平台/Node 两侧此前各自演进：技能解析结果没有进入平台 profile 合同，Web 勾选状态没有进入统一 `AgentSelection`/请求，Node 保持“默认零技能”的 fail-closed 静态 profile，没有负责人把三层合起来并验收。 |
| **归属** | Agent 集成（Go `assembly` + Node `agentcore`/`management`/`platform/client`）+ Web `features/agent` + `app/adapters`；前置依赖 `DEBT-SKILLS-01` |
| **影响路径** | `platform/self` 无法启用任何技能；技能的 `instructions` 永远进不了 run 的 system prompt；若只开放 UI 勾选而不修链路，用户会看到可勾选但发送失败或无效的假功能。 |
| **临时方案** | 本轮首页 P1 不做技能入口/技能库展示，不发送 `skill_ids`；悬浮面板维持现状（平台 scope 下列表为空，不伪造）；不把“技能已补齐”写入验收或文案。 |
| **门禁类型** | 功能缺口为**软门禁**；后续实现时以下保留为**硬门禁**：未授权/未解析 skill 必须 fail-closed（`skill_not_allowed`）；技能 `instructions` 不写入冻结 `Snapshot`/持久化 wire，只进 runtime prompt；不得用消费端 scope 映射绕过能力包。 |
| **退出条件** | - 在 `DEBT-SKILLS-01` 关闭后，Go 平台 profile 由 `skills` 能力包 `ResolveSkills(principal, "platform")` 经窄端口投影 resolved skills（服务间私密，不暴露给浏览器直接调用）<br>- Node 以 per-run 方式接收/校验 resolved skills，经现有 `resolveSelectedSkills` + `formatSkillsPromptSection` 注入运行时 systemPrompt，冻结 Snapshot 不含 instructions<br>- Web 把用户勾选的技能以 `refs`（`kind: 'skill'`）或等价单一字段带入 `AgentSelection` → 三个 request builder → `skill_ids`；首页技能列表按 `platform` scope 解析<br>- 覆盖测试：Go profile 技能投影失败/成功、Node 有/无技能注入与 `skill_not_allowed` 拒绝、Web 发送体含 `skill_ids`、真实链路本地验证通过<br>- 全仓不存在 `platform → global` 映射 |
| **负责人** | Agent 集成负责人（skills 能力包负责人 + Web agent 协同） |
