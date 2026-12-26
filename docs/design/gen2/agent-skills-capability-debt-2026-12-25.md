# Agent 技能能力包债务台账（2026-12-25）

> 状态：**台账，不是裁决或施工单**。本文只登记本轮「首页整页对话 P1」范围确认时明确**不做**、留待 skills 能力包 / Agent 集成后续处理的技能链路缺陷。
>
> **范围声明**：`docs/design/gen2/technical-debt-ledger.md` 自述只收 canvas 跨子包轴散居条目；`docs/design/gen2/declaration-ledger.md` 只收跨端清单。本文不写入这两份台账，也不复制其它台账内容。
>
> **来源裁决（2026-12-25）**：首页 P1 先不做技能；`platform/self` 技能缺失属于能力包功能缺陷，先登记债务。已明确**不得**用消费端把 `platform` 映射成 `global` 的方式绕开 skills 能力包 scope 模型；后续修复须由 `skills` 能力包拥有 `platform` scope 并按正门接线。

> **状态更新（2026-12-26，Wave 3 集成验收）**：
> - `DEBT-SKILLS-01`：**已关闭**（PR #60 / #62 / #63）。
> - `DEBT-AGENT-SKILLS-01`：**已关闭**（PR #60 / #62 / #63）。
> - `DEBT-SKILLS-02`：**已关闭**（Wave 3，2026-12-26 集成验收通过）——Step 0 提交 `4bfdf6ea4` 冻结 256 文件数上限、合集包 inspect/install、`skill.file.read` + 文件清单 + 读取预算合同；实现与验收证据见本节末尾。
>
> 各条目的「现象 / 证据路径 / 根因 / 临时方案」保留登记时（2026-12-25）快照，仅作历史；当前分支的落地坐标、测试落点与仍待满足的条件见每条标题下的状态说明及末尾「2026-12-26 状态更新」小节。文内行号为 2026-12-26 在 worktree 实读快照；Wave 3 并行施工中的文件（`backend/assembly/agentworker_*.go`、`agent/src/agentcore/*`、`backend/capability/skills/skill/**`、`backend/capability/skills/surface/**` 等）以「文件 + 符号名」定位为准，行号可能随施工移动。

---

## DEBT-SKILLS-01 · skills 能力包缺少 `platform` scope（resolve / defaults / 管理端 / 表约束）

> **状态（2026-12-26 更新）**：**已关闭**（PR #60 / #62 / #63）。下表为 2026-12-25 登记时快照；当前落地坐标与本次验证见本节末尾「2026-12-26 状态更新」。

| 字段 | 内容 |
| --- | --- |
| **ID** | `DEBT-SKILLS-01` |
| **状态** | 已关闭（PR #60 / #62 / #63） |
| **现象** | `skills` 能力包的 agent 默认技能 scope 只有 `global`、`canvas`、`drama`。平台 Agent 会话（`platform/self`）调用 `/api/skills/resolved?scope=platform` 会被校验拒绝（400），管理端也没有 `platform` 默认技能可配置。 |
| **证据路径** | - `backend/capability/skills/api/contract.go:40-45`：`DefaultScopeGlobal` / `DefaultScopeCanvas` / `DefaultScopeDrama` 闭集，无 `platform`<br>- `backend/capability/skills/skill/internal/rules.go:78-90`：`NormalizeResolveScope` 只接受 global/canvas/drama，`platform` 落入默认分支返回 invalid<br>- `backend/capability/skills/defaults/internal/rules.go:17-29`：`NormalizeScope` 同样只接受三值<br>- `backend/migrations/00082_skills.sql:124-134`：`skill_agent_defaults.scope CHECK (scope IN ('global', 'canvas', 'drama'))`；镜像 DDL 见 `backend/capability/skills/store/sqlite_test.go:136-137`<br>- `web/src/app/adapters/agent-capability-ports.ts:839-851`：`listSkills` 把 `scope.kind`（platform 声明即 `platform`）传给 `resolveSkills`<br>- `web/src/capabilities/skills/contracts.ts:21`、`web/src/features/admin/model/types.ts:1121`、`web/src/features/admin/ui/skill-curation-panel.tsx:29-33`：前端 scope 联合与选项目前也是三值 |
| **根因** | agent 默认技能的 scope 词汇与表约束在 `platform` Agent scope 之前就定死；新增 `platform/self` 时只改了 Agent profile/context，没有扩 `skills` 能力包自己的 scope 模型、默认值表和管理端。 |
| **归属** | `capability/skills`（scope 常量、校验、store、迁移、管理端 API）+ 管理端前端 |
| **影响路径** | `features/agent` 的 `listSkills`（平台声明下）→ `/api/skills/resolved?scope=platform` → 400 → 技能列表为空；管理端无法保存/读取 `platform` 默认技能；平台会话无法确定“本次可用技能集合”。 |
| **临时方案** | 本轮首页 P1 不提供技能入口，不调用/展示假技能列表；保持现有诚实空态。`platform/self` 继续以“无技能”运行。 |
| **门禁类型** | 功能缺口为**软门禁**；后续实现涉及迁移与表约束，属于数据完整性/SQL 变更，必须按 `AGENTS.md §10` 做 SQLite + 真 PostgreSQL 双目标验收（硬门禁）。 |
| **退出条件** | - `skills` 能力包新增 `DefaultScopePlatform = "platform"` 并在 `NormalizeResolveScope` / defaults `NormalizeScope` 接受；`Resolve` 按 `global → platform → 用户已添加` 继承<br>- 新迁移重建 `skill_agent_defaults` 表把 `CHECK` 扩为含 `'platform'`（可移植 SQL，SQLite 重建 + PostgreSQL 同步；无种子数据）<br>- 管理端 scope 类型/选项/中英文案加 `platform`，可读写平台默认技能<br>- SQLite 与真 PostgreSQL 验证迁移幂等、真实默认值往返与非法 scope 拒绝；管理端窄测通过<br>- 全仓不存在 `platform → global` 的消费端 scope 映射 |
| **负责人** | skills 能力包负责人（管理端前端协同） |

### DEBT-SKILLS-01 · 2026-12-26 状态更新（已关闭）

判定：**已关闭**。以下为当前分支实读坐标（PR #60 / #62 / #63 落地结果）。

- **能力包 scope 闭集**：`backend/capability/skills/api/contract.go:40-46` 新增 `DefaultScopePlatform = "platform"`（:45）。
- **校验**：`backend/capability/skills/skill/internal/rules.go:98-110` `NormalizeResolveScope` 接受 `global` / `canvas` / `drama` / `platform`（:105）；`backend/capability/skills/defaults/internal/rules.go:17-29` `NormalizeScope` 接受四值（:24）。非法 scope 仍返回 `invalid` 错误。
- **继承顺序（global → platform → 用户已添加）**：`backend/capability/skills/skill/skill.go:623-680` `Resolve`：`scopes := []string{api.DefaultScopeGlobal}`，非 global 时追加 normScope（:633-636）；`ListEnabledDefaults(ctx, scopes)`（:637）；按 `scopes` 顺序读入，后读入的 scope 覆盖同 `skill_id`（:650-665）；最后追加用户已添加技能（:666-680）。全链路无 `platform → global` 映射。
- **迁移与表约束**：`backend/migrations/00084_skills.sql:8-29` 重建 `skill_agent_defaults`，`CHECK (scope IN ('global', 'canvas', 'drama', 'platform'))`（:9），`INSERT ... SELECT` 保留存量行、再 `DROP` / `RENAME`（:20-29）；可移植 SQL（SQLite 与 PostgreSQL 共用）。镜像 DDL：`backend/capability/skills/store/sqlite_test.go:136-137`。
- **管理端 API**：`backend/capability/skills/surface/http/handler.go:72-73` 挂载 `/admin/agent/skill-defaults`，`adminDefaults` GET / PUT 在 `:716-761`；经 `backend/capability/skills/module.go:218-226` 转发到 `backend/capability/skills/defaults/defaults.go:62-77`（Get）与 `:79-114`（Update，按 `expected_revision` CAS、写审计）。
- **管理端 Web**：`web/src/capabilities/skills/contracts.ts:21` `SkillDefaultScope` 含 `platform`；`web/src/features/admin/model/types.ts:1258` `AdminSkillDefaultScope` 含 `platform`；`web/src/features/admin/ui/skill-curation-panel.tsx:35-40` `scopeOptions` 含 `platform`；文案 `web/src/features/admin/messages/zh-CN.ts:1622`、`web/src/features/admin/messages/en-US.ts:1622`。适配器 `web/src/capabilities/skills/adapter.ts` 的 `getAgentSkillDefaults` / `updateAgentSkillDefaults`（核对时 :1004、:1023）读写 `/admin/agent/skill-defaults`。
- **消费端（传递真实 scope，不做别名）**：`web/src/app/adapters/agent-capability-ports.ts:906-912` `listSkills(scope)` 直接以 `scope.kind` 调 `options.skills.resolveSkills`；`web/src/capabilities/skills/adapter.ts` 的 `resolveSkills`（核对时 :864-867）以 `scope` 查询 `GET /skills/resolved`；`backend/assembly/agentworker_catalog.go:331-344` `agentWorkerSkillScope` 将 `platform` 映射到 `skillsapi.DefaultScopePlatform`（`canvas` / `drama` / `drama_episode` 各自映射，未知类型回落 `global`，不存在 `platform → global`）。
- **测试落点与本次验证**：
  - `backend/migrations/skills_platform_scope_migration_test.go:12-43`：SQLite 下验证 00084 扩 CHECK、保留四类 scope 存量行、拒绝 `invalid`、重复 `ApplyDialect` 幂等、`schema_migrations` 记 00084。**本 lane 实跑（2026-12-26）**：`go test ./migrations -run TestSkillsPlatformScopeMigration_ExpandsCheckAndPreservesRows -count=1` → `ok bashart/backend/migrations 1.689s`。
  - `backend/assembly/agentworker_skills_test.go:32-111` `TestAgentWorkerProfile_ProjectsSkillsByExactScope`：断言 `ResolveSkills` 收到的 scope 为 `DefaultScopePlatform`、profile 响应投影两条技能、resolver 失败 503 fail-closed。**本 lane 未复跑**（Wave 3 正由 Lane 2 修改该包）。
  - PostgreSQL live：`00084` 无单独 PG live 用例；通用 `backend/migrations/migrations_postgres_test.go:205`、`:287` 在 `BASHART_TEST_PG_DSN` 存在时对全部迁移执行 `ApplyDialect(..., "postgres")`。**本 lane 未运行 PG live，不把上述 SQLite 结果外推为 PostgreSQL 已验证**；PG 证据由集成者 / CI 按 `AGENTS.md §10` 补跑。

---

## DEBT-AGENT-SKILLS-01 · 平台 Agent 的技能选择、下发与注入链路未接

> **状态（2026-12-26 更新）**：**已关闭**（PR #60 / #62 / #63）。下表为 2026-12-25 登记时快照；当前落地坐标与测试落点见本节末尾「2026-12-26 状态更新」。

| 字段 | 内容 |
| --- | --- |
| **ID** | `DEBT-AGENT-SKILLS-01` |
| **状态** | 已关闭（PR #60 / #62 / #63） |
| **现象** | 即使将来 skills 能力包接受 `platform` scope，平台整页对话/浮窗也还无法真正使用技能：Web 勾选的 `skillIds` 不进入发送请求；Go 平台 `/internal/platform/agent/v1/profile` 不向 Node 下发解析后的技能；Node 默认静态 profile 无技能，收到非空 `skill_ids` 会以 `skill_not_allowed` 拒绝；Node 已有的技能注入机制在生产链路未被喂到数据。 |
| **证据路径** | - `web/src/features/agent/hooks/use-agent-conversation.ts:694-702`（普通发送 `refs: []`）、`:965-972`（审批拒绝理由发送 `refs: []`）<br>- `web/src/features/agent/model/store-conversation.ts:36,136-141`：`skillIds` 仅存在本地 store 与 `toggleSkill`<br>- `web/src/app/adapters/agent-capability-ports.ts:642`：`sendMessage` 会把 `refs` 中 `kind === 'skill'` 映射为 `skill_ids`，但上游从未产生 skill ref<br>- `agent/src/agentcore/profile.ts:71-77`：`DEFAULT_STATIC_PROFILE` 的 `skills` 为空；`:449-462` `resolveSkills` 对非 admitted skill fail-closed `skill_not_allowed`<br>- `agent/src/server.ts:215`：`createSnapshotBuilder({ platform })` 未传 per-run `staticProfile` / `resolvedSkills`<br>- `agent/src/management/service.ts:203-215`：`resolveSendWireDefaults(profile, ...)` 未传静态 profile 技能；默认空技能集导致非空 `skill_ids` 被拒<br>- `backend/assembly/agentworker_catalog.go:81-101`：`AgentWorkerPlatformDeps` 没有 skills 解析端口；`:283-289`：profile 响应无 skills 字段<br>- `agent/src/platform/client.ts:110-116`：`PlatformProfileResponse` 无 skills 字段<br>- 已有注入接缝但生产未用：`agent/src/agentcore/snapshot.ts:200-202`、`agent/src/agentcore/profile.ts:496+`（`formatSkillsPromptSection`） |
| **根因** | skills 能力包与 Agent 平台/Node 两侧此前各自演进：技能解析结果没有进入平台 profile 合同，Web 勾选状态没有进入统一 `AgentSelection`/请求，Node 保持“默认零技能”的 fail-closed 静态 profile，没有负责人把三层合起来并验收。 |
| **归属** | Agent 集成（Go `assembly` + Node `agentcore`/`management`/`platform/client`）+ Web `features/agent` + `app/adapters`；前置依赖 `DEBT-SKILLS-01` |
| **影响路径** | `platform/self` 无法启用任何技能；技能的 `instructions` 永远进不了 run 的 system prompt；若只开放 UI 勾选而不修链路，用户会看到可勾选但发送失败或无效的假功能。 |
| **临时方案** | 本轮首页 P1 不做技能入口/技能库展示，不发送 `skill_ids`；悬浮面板维持现状（平台 scope 下列表为空，不伪造）；不把“技能已补齐”写入验收或文案。 |
| **门禁类型** | 功能缺口为**软门禁**；后续实现时以下保留为**硬门禁**：未授权/未解析 skill 必须 fail-closed（`skill_not_allowed`）；技能 `instructions` 不写入冻结 `Snapshot`/持久化 wire，只进 runtime prompt；不得用消费端 scope 映射绕过能力包。 |
| **退出条件** | - 在 `DEBT-SKILLS-01` 关闭后，Go 平台 profile 由 `skills` 能力包 `ResolveSkills(principal, "platform")` 经窄端口投影 resolved skills（服务间私密，不暴露给浏览器直接调用）<br>- Node 以 per-run 方式接收/校验 resolved skills，经现有 `resolveSelectedSkills` + `formatSkillsPromptSection` 注入运行时 systemPrompt，冻结 Snapshot 不含 instructions<br>- Web 把用户勾选的技能以 `refs`（`kind: 'skill'`）或等价单一字段带入 `AgentSelection` → 三个 request builder → `skill_ids`；首页技能列表按 `platform` scope 解析<br>- 覆盖测试：Go profile 技能投影失败/成功、Node 有/无技能注入与 `skill_not_allowed` 拒绝、Web 发送体含 `skill_ids`、真实链路本地验证通过<br>- 全仓不存在 `platform → global` 映射 |
| **负责人** | Agent 集成负责人（skills 能力包负责人 + Web agent 协同） |

### DEBT-AGENT-SKILLS-01 · 2026-12-26 状态更新（已关闭）

判定：**已关闭**。三层链路均已接通（Web 发送体 → Go `/profile` 投影 → Node 冻结与运行时注入）；以下为当前分支实读坐标，Wave 3 正改动的文件以「文件 + 符号名」为准。

**1）Web 勾选 → 发送请求 `skill_ids`**

- `web/src/features/agent/model/store-conversation.ts:38` 持有 `skillIds`；`:53-56` 声明、`:145-165` 实现 `toggleSkill` / `selectSkill` / `setSkillIds`（去重、trim）。
- `web/src/features/agent/hooks/use-agent-conversation.ts:120-135` `buildSkillRefs` 把选中的 `skillIds` 编成 `{ kind: 'skill', refId, label }` 的 ref。
- 普通发送 `submitPrompt`（:869 起）在 `:876-882` 将 `refs: buildSkillRefs(state.skillIds, state.skills)` 放入 `AgentSelection`；审批拒绝说明 `sendApprovalReason`（:1136 起）在 `:1143-1149` 同样带上 `refs`。两处不再硬编码 `refs: []`。
- `web/src/app/adapters/agent-capability-ports.ts:699-706`：非 `skill` ref 装入 `selections`，`kind === 'skill'` ref 抽成 `skillIds`；`:710-720` 幂等指纹包含 `skillIds`；`:727-737` 调 `management.sendMessage` 时发送 `skill_ids: skillIds`。
- 回归测试落点：`web/src/app/adapters/agent-capability-ports.test.ts:1402`（`sendMessage 仅把 skill ref 映射进 skill_ids，不混入 selections（platform scope 拒收 selections）`）、`:1373`（`loadSession` 恢复 `skillIds`）；`web/src/features/agent/ui/agent-composer.skills.test.tsx:12`（勾选用户技能进入请求 `refs(kind=skill)`）。**本 lane 未复跑这些用例。**

**2）Go `/profile` 下发解析后的技能**

- `backend/capability/skills/module.go:163-166` `ResolveSkills` → `skill.Resolve`（`backend/capability/skills/skill/skill.go:623-680`，global → 当前 scope → 用户已添加）。
- `backend/assembly/agentworker_catalog.go:67-71` 声明窄端口 `AgentWorkerSkillResolver`（只含 `ResolveSkills`）；`:102` 依赖字段；`backend/assembly/agentworker_wiring.go:202` 编译期断言 `var _ AgentWorkerSkillResolver = (*skills.Module)(nil)`；`:212` 注入 `Skills: p.Workbench.Slice1.Skills`。
- 路由：`backend/assembly/agentworker_catalog.go:230`、`:253` 在 `agentgateway.PlatformBasePath`（`/internal/platform/agent/v1`，`backend/capability/agentgateway/api/contract.go:31`）挂载并分派 `/profile`；`serveAgentWorkerProfile`（:440 起）在 `:541-569` 调 `ResolveSkills(r.Context(), principal, agentWorkerSkillScope(scope.Type))` 并把 `id` / `name` / `version` / `source` / `instructions` 投影进响应 `skills`（视图 `:314-320`，响应字段 `:322-329`，写回 `:571-574`）；resolver 失败返回 503 `unavailable` fail-closed（:544-550）。`agentWorkerSkillScope`（:331-344）对 `platform` 精确返回 `DefaultScopePlatform`。
- 测试落点：`backend/assembly/agentworker_skills_test.go:32-111`（platform 精确 scope、投影字段、resolver 失败 503）。**本 lane 未复跑**（Wave 3 Lane 2 正在修改该包）。

**3）Node 接收、发送时冻结与运行时注入**

- 合同解析：`agent/src/platform/client.ts:116-131` `PlatformProfileSkill` / `PlatformProfileResponse.skills?`；`profile()` 响应解析在 `:604-638` 校验并保留 `skills`。
- 静态 profile 默认零技能：`agent/src/agentcore/profile.ts:75-80` `DEFAULT_STATIC_PROFILE.skills` 为空；`:140-178` `resolveStaticProfile` 支持 `resolvedSkills` 并派生可准入 ids（:157-167）。
- 合并 live profile 技能：`agent/src/agentcore/profile.ts:510-528` `mergeProfileSkills`（未显式提供 `resolvedSkills` 时采用 Go `/profile` 的 `skills`；显式 `skills` 仍只收窄不放宽）；`agent/src/server.ts:215` `createSnapshotBuilder({ platform })` 不传静态技能，靠 `agent/src/agentcore/snapshot.ts:296-315` 保留原始 override 而继承 live 技能（说明见 `:300-302`）。
- 发送时冻结「默认 ∪ 勾选」：`agent/src/agentcore/profile.ts:550-588` `resolveSkills`（带 `source` 元数据时默认技能 ∪ 请求技能、去重排序；请求不在准入集则 `skill_not_allowed`）；`:595-613` `resolveFrozenSkillIds`（执行 / 恢复按冻结列表精确校验，空列表不再展开默认）；`:824-840` `resolveSendDefaults`、`:843-864` `resolveSendWireDefaults`。`agent/src/management/service.ts:195-223` 发送前获取 live profile，调用 `resolveSendWireDefaults(... skill_ids ...)`（:207-216），`skill_not_allowed` 映射为 conflict（:219）。错误分类见 `agent/src/agentcore/errors.ts:16`、`:49`。
- 运行时 prompt 注入且不写入冻结 Snapshot：`agent/src/agentcore/snapshot.ts:192` 合并 live 技能、`:198-206` 取消息冻结的 `skillIdsJson` 并 `resolveSelectedSkills` + `formatSkillsPromptSection`；`:256-272` 冻结 `Snapshot` 无技能正文 / 提示词字段，`:283-288` 仅返回 runtime-only `systemPrompt`。执行 / 恢复：`agent/src/scheduler/scheduler.ts:109-132` `resolveFrozenRuntimePolicy` 重新取 live profile、`buildSkillsSystemPrompt`（`profile.ts:622-633`）按冻结 ids 生成运行时提示词（:126-128），空冻结列表不重新展开当前默认。
- 测试落点：`agent/test/agentcore-skills.test.ts` 覆盖空技能保持原输出（:80）、`resolvedSkills` 派生准入（:101）、有效子集注入且不改写 wire snapshot（:113）、未授权 `skill_not_allowed`（:146）、发送时默认 ∪ 勾选冻结（:308、:353）、冻结列表不重新展开默认（:385、:420）、`createSnapshotBuilder({ platform })` 继承 live 技能（:433）、撤销技能恢复时 fail-closed（:453）。**本 lane 未复跑这些用例**；Wave 3 会在同链路增加 `skill.file.read` / 版本冻结 / 读取预算测试。

**边界说明**：本条目关闭仅指「技能选择 → 下发 → 注入」链路已接通；Wave 3 新增的多文件读取、`ResolvedSkill.Files` 与读取预算属于 `DEBT-SKILLS-02`，不改变本条关闭判定。另外，`ResolvedSkill` 合同（`backend/capability/skills/api/contract.go:346-366`）不含作者字段，Web agent `listSkills` 映射（`web/src/app/adapters/agent-capability-ports.ts:922-935`）不产出 `SkillSummary.author`，因此 Agent 侧技能作者回退文案使用中性「匿名作者 / Unknown author」（`web/src/features/agent/messages/{zh-CN,en-US}.ts` 的 `agent.skills.authorFallback`），不再出现占位品牌作者。

---

## DEBT-SKILLS-02 · 技能 ZIP 上传不支持多技能合集包且单技能文件数上限低于真实合集/大技能包

> **状态（2026-12-26 更新）**：**已关闭**（Wave 3，2026-12-26 集成验收通过）。下表为 2026-12-25 / 26 登记时快照；实现与验收证据见本节末尾「2026-12-26 状态更新」。

| 字段 | 内容 |
| --- | --- |
| **ID** | `DEBT-SKILLS-02` |
| **状态** | 已关闭（Wave 3，2026-12-26 集成验收通过；Step 0 `4bfdf6ea4`） |
| **现象** | 本地上传多技能合集 `.zip`（含多个 `skills/<name>/SKILL.md`）或文件数超过 100 的大技能包时，`POST /skills/install/zip` 返回 `skills.invalid: invalid skills request: zip archive exceeds maximum of 100 files`。 |
| **证据路径** | - `backend/assembly/skills_remote.go:29`：`maxRemoteFiles = 100`（ZIP 解压上限，比保存上限更严）<br>- `backend/capability/skills/skill/internal/rules.go:22`：`MaxFilesPerSave = 128`（单技能保存文件数上限）<br>- 实测样本 `AI STUDIO洋子-V3.3.1-影策Native版-v2-技能合集.zip`（2026-12-26）：压缩 ~0.95 MB / 解压 ~1.95 MB，无反斜杠路径与 `__MACOSX`，共 **250 个文件**、**11 个 `SKILL.md`**（10 个子技能各 4–15 文件；仅 `skills/film-expert-bridge` 单技能即 **193 个文件**）。 |
| **根因** | 1. 现行 `POST /skills/install/zip` 按**单技能包**建模（只认一个根 `SKILL.md`），无合集包识别与批量导入流程；<br>2. 即使拆包后，`film-expert-bridge`（193 文件）仍同时超过 `maxRemoteFiles`（100）与 `MaxFilesPerSave`（128）；<br>3. 当前运行时仅把入口 `SKILL.md` 注入 prompt，大技能包里的附加参考文件（`references/`、`docs/` 等）缺乏 `skill.read_file` 只读读取能力。 |
| **归属** | `capability/skills`（文件上限与合集导入合同）+ `assembly/skills_remote.go` + 前端技能安装弹窗 |
| **影响路径** | 用户从外部导入影策/Agent 多技能合集包或 >100 文件的大型参考型技能包时被直接拒绝。 |
| **临时方案** | 先将 10 个小技能（4–15 文件）拆成单技能 `.zip` 分别上传；`film-expert-bridge` 等 >100 文件大技能包暂无法整包导入。 |
| **门禁类型** | 功能/容量缺口为**软门禁**；后续调整上限或实现合集导入时，总包字节数（8 MiB）、单文件字节数（1 MiB）、压缩包体积（10 MiB）、zip-slip / symlink 拦截与单技能 fail-closed 校验必须维持为**硬门禁**。 |
| **退出条件** | - 明确并统一单技能文件数上限（`maxRemoteFiles` 与 `MaxFilesPerSave` 同源对齐，避免两处不同数字）<br>- 若支持合集包导入：识别多 `skills/*/SKILL.md`，提供预览/勾选/逐个创建，保持单包原子失败语义<br>- 补齐多文件包运行时读取（参见 Wave 3 `skill.read_file` 只读工具） |
| **负责人** | skills 能力包负责人（前端技能库协同） |

### DEBT-SKILLS-02 · 2026-12-26 状态更新（已关闭）

判定：**已关闭（Wave 3，2026-12-26 集成验收通过）**。Step 0 提交 `4bfdf6ea4` 已完成合同冻结；以下为最终实现与验收证据。

**已冻结的合同（Step 0 `4bfdf6ea4`，已实读核对）**

- **文件数单一上限 256**：`backend/capability/skills/api/contract.go:56-70`；`MaxFilesPerSkill = 256`（:62-65 注释声明为单一真源，所有保存 / 上传 / 解压路径共用）；`MaxFileBytes = 1 << 20`（:67）、`MaxTotalPackageBytes = 8 << 20`（:69）、`MaxUploadedZipBytes = 10 << 20`（:60）。
- **合集包 inspect / install 合同**：`backend/capability/skills/api/contract.go:245-298`（`SkillZipBundleItem` / `SkillZipBundlePreview` / `InspectSkillZipBundleInput` / `InstallSkillZipBundleInput` / `SkillZipBundleInstallItem` / `InstallSkillZipBundleResult`）、`:484-493` `ZipBundlePackage`（`Path` + `Package` + `Error`：单根失败不拖垮其它根）、`:505-506` `SkillCatalog.InspectSkillZipBundle` / `InstallSkillZipBundle`；`backend/capability/skills/api/deps.go:78-86` `PackageExtractor.ExtractZIPBundle`；`backend/capability/skills/module.go:107-115` 门面转发。Step 0 在 `backend/capability/skills/skill/skill.go:373-381` 与 `backend/assembly/skills_remote.go:183-186` 留下 fail-closed 桩（`ErrUnsupported` / `zip bundle extraction is not implemented`），由 Lane 1 替换为实现；HTTP 层 Step 0 尚未注册 bundle 路由（`backend/capability/skills/surface/http/handler.go:61-94` 当时只有 `/skills/install/zip`，:85-86），路由按合同为 `POST /skills/install/zip/bundle/inspect` 与 `POST /skills/install/zip/bundle/install`，由 Lane 1 落地并验收。
- **Web 合同**：`web/src/capabilities/skills/contracts.ts:164-188`（bundle wire DTO）、`:393-417`（DTO）、`:554-567`（`InspectSkillZipBundleRequest` / `InstallSkillZipBundleRequest`）、`:151`（`ResolvedSkillWire.files?`）与 `:380`（`ResolvedSkillDTO.files`）；`web/src/capabilities/skills/ports.ts:72-81`（`SkillsAuthoringPort.inspectSkillZipBundle` / `installSkillZipBundle` 及对应 `POST /skills/install/zip/bundle/inspect|install` 注释）。
- **`skill.file.read` 只读工具合同**：`backend/capability/skills/surface/agent/provider.go`（Step 0 版本，:16-25 工具名 `skill.file.read` 与 `DefaultReadLimit = MaxReadLimit = 12_000`、`MaxReadPathLength = 1000`，按 Unicode rune 分页；:27-63 `Reader` 走 `ReadSkillVersionFiles`、`PrincipalDirectory` 解析 live principal、`Deps{Skills, Principals}`；:65-84 `FileReadArgs` / `FileReadResult`；:86-103 spec：`Write=false`、`Approval=None`、`Scopes=["platform","canvas","drama","drama_episode"]` 显式声明；:105-110 `Invoke` 初始为 `ErrInternal` 桩）；`backend/foundation/toolapi/toolapi.go:80-83` `Call.VersionPin`（可信调用信封携带版本 pin，不进模型参数）；`backend/capability/skills/api/contract.go:359-362` `ResolvedSkill.Files []string`（仅可读文本文件路径提示、不含正文，按字典序，受 `MaxFilesPerSkill` 约束）。
- **读取预算合同**：`backend/capability/agentgateway/api/policy.go:40-42` `DefaultMaxReadCallsPerRun = 20` / `MinMaxReadCallsPerRun = 1` / `MaxMaxReadCallsPerRun = 200`；`:56` `AgentPolicy.MaxReadCallsPerRun int json:"max_read_calls_per_run"`。

**最终实现（Wave 3）**

- **单一上限 256**：`backend/capability/skills/api/contract.go` 的 `MaxFilesPerSkill = 256` / `MaxFileBytes` / `MaxTotalPackageBytes` / `MaxUploadedZipBytes` 为唯一真源；`backend/capability/skills/skill/internal/rules.go` 的 `ValidateFiles` 与 `backend/assembly/skills_remote.go` 的 ZIP 解压均引用同一组常量，旧 `maxRemoteFiles = 100` / `MaxFilesPerSave = 128` 已删除。zip-slip、symlink、NUL/控制字符、反斜杠、1 MiB 单文件、8 MiB 总包、10 MiB 压缩包门禁保持硬门禁。
- **合集包**：`backend/assembly/skills_remote.go` `ExtractZIPBundle`；`backend/capability/skills/skill/skill.go` `InspectZipBundle` / `InstallZipBundle`；`backend/capability/skills/surface/http/handler.go` 注册 `POST /skills/install/zip/bundle/inspect` 与 `POST /skills/install/zip/bundle/install`。预览每项 `path` / `name` / `slug` / `summary` / `file_count` / `total_bytes` / `valid` / `error`；逐项原子安装并返回逐项结果，单根失败不影响已成功根；单技能 `/skills/install/zip` 保持原子失败语义。合成夹具覆盖 250 文件 / 11 根 / 单技能 193 文件、256 接受 / 257 拒绝与安全门。
- **运行时读取**：`backend/capability/skills/surface/agent/provider.go` 实现只读 `skill.file.read`（Version 1 / Write false / ApprovalNone / 显式 Scopes `platform,canvas,drama,drama_episode`；Unicode rune 分页；严格路径/文本/控制字符门禁；可信 `toolapi.Call.VersionPin`）；`ResolvedSkill.Files` 由 `skill.Resolve` 投影可读文本路径；`/profile` 增加 `version_id` / `files`；`agent.policy` 第 8 字段 `max_read_calls_per_run`（默认 20，1..200，旧行缺失/0 回落 20）。
- **Node**：`agent/migrations/0004_skill_versions.ts` 为 `agent_messages` / `agent_runs` 增加 `skill_versions_json`；发送期冻结 `skill_versions`，`skill.file.read` 以顶层 `skill_version_id` 信封透传并纳入本地 requestDigest / Go bindingDigest；prompt 文件清单；按 durable receipts 统计每 run 读取预算，超限返回含 used/limit/remaining 的非致命工具错误。
- **Web**：安装弹窗 ZIP 先 inspect，单技能走原路径，多技能合集显示可勾选清单（名称/文件数/字节/非法原因禁选）并逐项展示真实结果；`/admin/settings/agent` 增加 `max_read_calls_per_run` 字段（默认 20，1..200，留空省略）；canvas / drama（含 drama_episode）Agent 面板挂载与 scope 接线（`web/src/app/layout/agent-panel-declaration.ts`、`app-shell.tsx`、`features/agent/model/run-request/drama.ts`、`app/adapters/agent-capability-ports.ts` 的 `skillsScopeFor`；后端 `agentworker_catalog.go` 显式 scope 过滤与 `modules/drama/surface/agent/provider.go` 显式 `drama`+`drama_episode` 声明）。
- **台账清理**：`web/src/features/agent/messages/{zh-CN,en-US}.ts` 的 `agent.skills.authorFallback` 改为「匿名作者」/「Unknown author」；`web/src/features/skills/ui/skill-card.tsx` 三徽标单行不换行。

**集成验收（2026-12-26，worktree `F:\bashart-wave3`）**

- `cd backend && go run ./scripts/arch` → `arch: OK (0 findings, no baseline, no exemptions)`。
- `cd backend && go test ./capability/skills/... ./capability/agentgateway/... ./modules/canvas/... ./modules/drama/... ./assembly -count=1` → 全部 `ok`（assembly 78.287s）。
- `cd backend && go test ./scripts/export-agent-tool-schema -count=1` → `ok`（`agent/harness/TOOL_SCHEMA.json` 已重生成，5 tools 含 `skill.file.read`）。
- `cd agent && npm run build` → exit 0；`node --test --test-timeout=300000 dist/test/*.test.js` → `tests 411 / pass 410 / fail 0 / skipped 1`（唯一 skip 为 `BASHART_TEST_PG_DSN` 未设置的 PG live）；`npm run drill:migration` → `ok=true dialect=sqlite ...`。
- `cd web && bun run i18n:gen && bun run i18n:check` → `注册表一致（3948 keys × 2 locales）`；`bun run typecheck` → exit 0；`bun run guard` → `[guard] 通过（1209 文件）`；`bun run build` → `✓ built in 2.87s`；受影响 18 个测试文件 `bun test --isolate` → `180 pass / 0 fail`。
- 全量 web `bun test --isolate` → `2078 pass / 6 fail`；6 个失败在基线 `c8d385eb9` 的干净 worktree 同样复现（`canvas-session.account.test.tsx` 3 个、`creation-route.test.tsx` 3 个），与本批改动无关，未在本批修复。
- 未运行：Node PG live（`BASHART_TEST_PG_DSN` 未设置）；本批未改 Go SQL/迁移，无 Go PG17 校验项。Node 0004 迁移的 postgres 列定义已随代码提交，需在 VM3 以 `npm run test:store:pg` 复验。
