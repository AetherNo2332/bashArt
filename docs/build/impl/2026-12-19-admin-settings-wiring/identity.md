# identity lane 实施报告（2026-12-19 admin-settings-wiring）

> 基线：`439b85f17`；分支：`feat/admin-wire-identity`；worktree：`F:\Trae projects\bashArt-greenfield-wt-wire-identity`。
> 范围：共同简报 `lanes-brief.md`、`recon-settings-policy.md` §3.6、`recon-actions.md` §1.2 / §2.A / §2.F-6。P0：access 多键保存真实生效 + 真回执 + 低成本启用 disabled；user-groups 写面前端闭环；access 回显核对与 `client_auth_method` 接入。
>
> **2026-12-26 后置注记**：H-CHANNEL-20 已落（`ab848e55c`）：`UserGroup.model_overrides` 为结构化 `[]GroupOverride`（snake_case 键；`model_overrides_json` 仅保留为 DB 列名），不再经 JSON 字符串序列化；下文旧字段为 2026-12-19 当时记录。

## 1. 状态与结论

**状态：本轮范围内完成。**

一句话结论：

- `saveAccess` 多键保存不再伪造 `revision: 0`：读轴逐键保留真实 revision，写轴逐键向 `policySettings.set(key, value, expectedRevision)` 传 CAS 基线；冲突按后端 sentinel 分类返回 `{ ok:false, kind, message }`，失败键前缀标明；成功回执取各键存储 revision 的最大值，保存后前端重读后端真实值作为新基线。
- user-groups 后端 `Groups.Create/Update/Delete` 合同与 `GET/POST/PUT/DELETE /admin/user-groups` HTTP 面在 HEAD 已存在；本轮补齐前端 `capabilities/logicalmodel` 写轴端口与适配器、admin 端口接线、分组新建/编辑/删除弹窗与列表行动作、registry 解除 `new` disabled 并补 edit/delete 行内动作、i18n 与窄测。
- access 回显核对通过：`linuxdo_oauth` 嵌套对象字段映射到表单行；后端 `LinuxDOConfig` 投影已支持 `client_auth_method`（JSON 键 `client_auth_method`），前端补该 select 控件并映射；公开注册/协议/登录方式轴未改动，HEAD 既有公开读轴保持原样。
- Linux.do 运行时消费策略键受加密端口缺失与未提交 identity 批次阻断，登记为 P1 债务，未伪造已接。

## 2. 改动文件清单

### 2.1 后端（`backend/`）

**本轮未改动任何 Go 文件。** 已核对既有合同与 HTTP 面：

- `backend/capability/logicalmodel/api/contract.go`：`Groups.Create(ctx, actor, group)` / `Update(ctx, actor, group)` / `Delete(ctx, actor, id)` 已存在；`UserGroup` wire 字段 `code/name/description/badge_label/badge_style/sort_order/ratio_basis_points/points_per_usd/points_per_cny/all_channels/model_overrides_json`。
- `backend/capability/logicalmodel/surface/http/handler.go`：`GET /admin/user-groups`、`POST /admin/user-groups`（201）、`PUT /admin/user-groups/:id`、`DELETE /admin/user-groups/:id`（`{status: deleted}`）已挂载；冲突 → HTTP 409（`ErrConflict` / `ErrDefaultGroupProtected`），参数/币种非法 → 400。
- `backend/capability/policysettings/module.go`：`linuxdo_oauth` 值结构含 `client_auth_method`；`LinuxDOConfig` 投影回显该字段；secret 不投影，只报 `HasClientSecret`。

### 2.2 前端（`web/src/`）

**`capabilities/logicalmodel/`（分组目录读轴 + 写轴）**
- `contracts.ts` — 新增 `UserGroupWriteInput`（新建/编辑写表单 camelCase DTO）；`LogicalModelErrorCode` 补 `conflict`。
- `ports.ts` — 新增 `GroupDirectoryWritePort`（`createGroup` / `updateGroup` / `deleteGroup`）；聚合 `GroupDirectoryAdminPort extends GroupDirectoryPort, GroupDirectoryWritePort`。
- `adapter.ts` — 实现写轴：POST / PUT / DELETE `/admin/user-groups[/:id]`，JSON body 翻译 camelCase → snake_case；409 分类为 `conflict`；写后按 wire 投影回 camelCase；DELETE 解析空回执。
- `adapter.test.ts` — 补 create/update/delete 往返、body 字段断言、409 conflict 不假成功。
- `index.ts` — 门面导出新类型。

**`features/admin/`（admin 域）**
- `model/types.ts` — 新增写面草稿 `AdminUserGroupDraft`（code/name/description/ratioBasisPoints/pointsPerUsd/pointsPerCny/allChannels）；`AdminActionIntent` 补 `createUserGroup` / `editUserGroup` / `deleteUserGroup`。
- `model/ports.ts` — `AdminPorts` 补 `createUserGroup` / `updateUserGroup` / `deleteUserGroup`；`savePolicySetting` 的 `expectedRevision` 类型放宽为 `number | Record<string, number>`。
- `api/unavailable-ports.ts` — 三个分组写轴补 `unavailable` 回退回执（不造假成功）。
- `model/configs/registry.ts` — `user-groups`：`new` 动作解除 disabled（intent `createUserGroup`）；补 edit / delete 行内动作（`editUserGroup` / `deleteUserGroup`）；`ACCESS_FIELDS` 补 `linuxdoClientAuthMethod` select（`client_secret_post` / `client_secret_basic`）。
- `hooks/use-admin-action.ts` — 新增 `GroupDialogState`（创建/编辑共用，row 为预填行）；`confirmState` intent 补 `deleteUserGroup`；`submitGroup` 经端口创建/更新，成功关弹窗、回执通知、触发重读；删除走二次确认；失败按分类 message 提示。
- `ui/dialogs/group-dialog.tsx`（新）— 分组编辑器弹窗：名称/编码/描述/倍率（万分比）/每美元积分/每人民币积分/全渠道开关；名称或编码空值本地拦截；提交态显示；纯展示 + 回调，不直连 IO。
- `ui/config-list.tsx` — 挂载 `GroupDialog`；确认弹窗标题/正文按 intent 分流（关闭公告 / 删除横幅 / 删除分组）。
- `ui/config-form.tsx` — 读基线：单键投影取行内 `revision`，多键 access 投影取 `revisionByKey` 每键映射；保存成功后重读后端真实值刷新基线（避免后续保存沿用旧 revision）。
- `index.ts` — 门面导出 `AdminUserGroupDraft`。
- `messages/zh-CN.ts`、`messages/en-US.ts` — 新 i18n 键两 locale 对齐（分组标题/字段/确认删除/通知；Linux.do 鉴权方式标签与两个选项）。

**`app/adapters/`**
- `admin-capability-ports.ts`
  - `readAccess`：跨 9 个 policysettings 键投影草稿行；每键真实 revision 存入内部映射 `revisionByKey`（不进表单草稿字段）；补 `linuxdoClientAuthMethod` 回显映射。
  - `saveAccess`：草稿拆回标量键与 Linux.do 连接对象；逐键带读到的真实 revision 调 `set`；冲突分类返回并在 message 前缀标明失败键；成功回执 revision = 各键存储 revision 最大值。
  - `groups` 依赖类型由 `Pick<GroupDirectoryPort,'listGroups'>` 改为 `GroupDirectoryAdminPort`；补 `createUserGroup` / `updateUserGroup` / `deleteUserGroup` 适配器方法（wire ↔ 域形状映射，分类化错误归一 `AdminActionResult`）。
  - `groupToRow` 补写表单预填字段（description/ratioBasisPoints/pointsPerUsd/pointsPerCny/allChannels）。
- `adapters.test.ts` — 既有分组假端口补 create/update/delete 未用桩，跟随新端口形状。
- `admin-capability-ports.test.ts`（新）— 窄测：读回每键 revision；保存逐键传 expectedRevision；乐观锁冲突分类并标明键、不假成功；成功后回读真实 revision；空/默认键行为；分组新建/编辑/删除闭环；分组端口分类化失败归一。

**i18n 生成物**
- `web/src/i18n/generated/registry.ts` — `bun run i18n:gen` 重新生成（仅本轮新增键）。

## 3. 契约 / HTTP 端点 / 迁移与归属登记

### 3.1 HTTP 端点（本轮核对，未新增后端路由）

| 域 | 方法 | 路径 | 说明 |
| --- | --- | --- | --- |
| logicalmodel | GET | `/admin/user-groups` | 分组列表（HEAD 既有） |
| logicalmodel | POST | `/admin/user-groups` | 新建分组；code 唯一、名称非空；201 返回创建项 |
| logicalmodel | PUT | `/admin/user-groups/:id` | 编辑分组；`default` code 受保护 |
| logicalmodel | DELETE | `/admin/user-groups/:id` | 删除分组；`default` 受保护；返回 `{status: deleted}` |
| policysettings | GET/PUT | `/admin/settings[/:key]` | 既有 KV 读写；access 为多键前端投影，逐键 CAS |

### 3.2 迁移 / ownership / dag

- **未新增 schema 迁移**：本轮无新表、无列变更；`backend/migrations/ownership.txt` 未改动。
- `backend/scripts/arch/dag.txt` 未改动；未新增同域 internal/门面边。
- 前端新文件：`group-dialog.tsx`（admin 域 UI）、`admin-capability-ports.test.ts`（app 适配器窄测）；`capabilities/logicalmodel` 能力包扩写轴。

## 4. 待裁决点的保守选择与理由

1. **多键投影回执 revision 约定**：access 由 9 个 policysettings 键投影而成，单键回执无法对应某一具体键。约定：成功后取各键 `set` 返回的真实存储 revision 的**最大值**作为回执 `revision`；逐键基线以下次读轴 `revisionByKey` 为准。读轴保留每键真实 revision，不在行内塞嵌套映射当表单字段。
2. **冲突键标注方式**：`AdminWriteResult` 失败变体只有 `kind` / `message` 两个字段；失败键以 `message` 前缀标明（`<key>: <message>`），分类 `kind` 仍由后端 sentinel（`conflict` / `invalid` / …）决定。窄测断言 kind 与 message 内含失败键。
3. **分组写表单字段子集**：本轮表单覆盖名称、编码、描述、倍率（万分比）、每美元积分、每人民币积分、全渠道；徽章（badgeLabel/badgeStyle）、排序（sortOrder）、单模型倍率覆盖（model_overrides_json）、渠道勾选（UpdateChannels）不在本轮表单，适配器以空/默认值下发，留作后置项。
4. **Linux.do 运行时消费未接**：identity 提供方表在装配期由 env `OAuthProviders` 静态注入；策略键 `linuxdo_oauth` 的 secret 不持久化（加密端口未就位），且运行时消费需 identity 模块按登录请求解析策略配置或装配期重建提供方表，属未提交 identity 批次重叠范围。本轮只打通后台读写与回显，不伪造运行时已接（见 §6 债务 D-WI-03）。
5. **公开轴不破坏**：注册开关、协议标题/正文、登录方式的公开读取走 HEAD 既有 `PublicSettings` 轴；本轮未改后端公开投影，前端映射保持与后端公开设置一致。

## 5. 测试证据

### 5.1 后端（`backend/`）

- `go build ./...`（`backend/` 模块根）→ exit 0。
- `go run ./scripts/arch --quiet` → `arch: OK (0 findings, no baseline, no exemptions)`；输出中既有 observe advisory（子包导出计数咨询触发、既有结构对齐建议），均为基线存量，非本轮红线。
- 本轮未改 Go，未重跑域级 `go test`；HEAD 既有后端合同与 HTTP 面已按 §2.1 核对。

### 5.2 前端（`web/`）

- `bun run i18n:gen` → 生成 `registry.ts`；`bun run i18n:check` → 注册表一致（键集两 locale 对齐）。
- `bun run typecheck` → `tsc --noEmit` 零诊断，exit 0。
- 窄测 `bun test --isolate` 相关子集：`capabilities/logicalmodel/adapter.test.ts`、`app/adapters/admin-capability-ports.test.ts`、`features/admin/model/configs/registry.test.ts`、`features/admin/hooks/use-admin-action.test.tsx` → 全部通过（adapter 分组写轴 4 条、admin 适配器 access CAS + 分组闭环 10 条、注册表 9 条、动作钩子 9 条）。
- `bun run lint`（`node scripts/guard.mjs`）→ 通过；输出仅既有 advisory 观测，无新增红线。
- `bun run build` → `✓ built`，exit 0；`admin` / `mount` / `vendor-react` 等 chunk 产物正常。

### 5.3 基线既有失败与环境说明（如实登记）

- 全量 `bun test --isolate` 下，`scripts/bundle-guard.test.ts` 的「真实产物零违规」依赖先跑 `bun run build` 生成 `dist/.vite/manifest.json` + sidecar；`bun run build` 后该用例通过。`scripts/gen-i18n.test.ts` 临时夹具用例在并发隔离下受 5s 单测超时与本机负载影响出现抖动；基线 `439b85f17` 同样存在，非本轮引入。
- PG 实库路径未验证：本机未设置 `BASHART_TEST_PG_DSN`；本轮无 SQL 变更，不涉及 PG 方言/唯一约束测试。

## 6. 遗留债务与未做项

| ID | 证据 | 根因 | 归属 | 影响 | 临时方案 | 退出条件 |
| --- | --- | --- | --- | --- | --- | --- |
| D-WI-01 | 分组徽章/排序/单模型倍率覆盖/渠道勾选未进表单 | 本轮表单只覆盖基础分组字段；`UpdateChannels` / `model_overrides_json` 写面未在表单落地 | 前端 admin（logicalmodel 写轴） | 后台不能配置分组渠道与模型倍率覆盖 | 基础字段可写；未覆盖字段下发默认值 | 分组编辑器补渠道勾选、徽章/排序、模型倍率覆盖表单并接写端口 |
| D-WI-02 | 分组 code 编辑语义未细化 | 后端 Update 接受整组载荷；`default` code 受保护；前端编辑态编码可改 | 前端 admin / logicalmodel | 非默认分组编码可被改名，需后端唯一约束兜底 | 表单提交 code 原值 | 裁决 code 是否不可变；前端按裁决锁定/可编辑 |
| D-WI-03 | Linux.do 运行时未消费策略键 | identity 提供方表装配期静态注入；secret 不落库（加密端口缺失）；运行时消费改动与未提交 identity 批次重叠 | identity / assembly / policysettings | 联邦登录端到端未联调；后台配置暂不驱动运行时 provider | 后台读写闭环；公开选择按 HEAD 既有轴派生 | 加密端口就位后，identity 按策略解析 provider 配置；上游 OAuth 联调与回调校验完成 |
| D-WI-04 | PG 实库未验证 | 本机无 `BASHART_TEST_PG_DSN` | 对应 store 域 | PG 部署前 SQL 正确性未证实（本轮无 SQL 变更，风险低） | 编译 vet；SQLite 实库覆盖语义 | 在带 DSN 环境跑通 `pg_live` 用例并核对方言差异 |
| D-WI-05 | 浏览器端到端联调未做 | 前端仅单测（注入 fetch / 假适配），未与真实后端同起走查 | 前端 admin | 表单读写 / revision 冲突 / 删除仲裁未在真实链路验证 | 窄测覆盖分类化回执与闭环 | 与后端同起走查 access 保存冲突、分组 CRUD、列表刷新 |

### 明确未做（不在本轮范围）

- 用户删除 / 解锁；跨域详情子页签；登录日志独立路由；存储配额（P1 债务）。
- 未新增 schema 迁移；未修改主工作区未提交的 policysettings / identity 新键逻辑（以 HEAD 为准）。
- 公告/横幅写编辑器既有闭环不在本轮重复；payment / billing / affiliate / mail / assets / channeladmin 其他轴未触碰。

## 7. 共享文件改动清单与冲突风险

### 7.1 本轮在本分支改动的文件（集成时统一解冲突 / 重生成）

- `web/src/app/adapters/admin-capability-ports.ts`
- `web/src/app/adapters/adapters.test.ts`
- `web/src/app/adapters/admin-capability-ports.test.ts`（新）
- `web/src/capabilities/logicalmodel/contracts.ts` / `ports.ts` / `adapter.ts` / `adapter.test.ts` / `index.ts`
- `web/src/features/admin/model/types.ts` / `ports.ts` / `configs/registry.ts`
- `web/src/features/admin/api/unavailable-ports.ts`
- `web/src/features/admin/hooks/use-admin-action.ts`
- `web/src/features/admin/ui/config-list.tsx` / `config-form.tsx`
- `web/src/features/admin/ui/dialogs/group-dialog.tsx`（新）
- `web/src/features/admin/index.ts`
- `web/src/features/admin/messages/zh-CN.ts` / `en-US.ts`
- `web/src/i18n/generated/registry.ts`（生成物，集成阶段重新生成）

### 7.2 可能与未提交批次重叠的文件与语义合并注意点

下列文件在主工作区未提交的 identity / auth 批次中可能被并行修改，集成时按能力轴语义合并，避免 ours/theirs 简单丢弃：

- `web/src/app/adapters/admin-capability-ports.ts`：access 多键投影、分组读/写轴接线、`createAdminCapabilityPorts` 依赖形状；注意本轮 `groups` 已扩为 `GroupDirectoryAdminPort`，其他批次若仍按 `Pick<GroupDirectoryPort,'listGroups'>` 裁剪需同步。
- `web/src/features/admin/model/configs/registry.ts`：user-groups 动作/行内动作、ACCESS_FIELDS 的 Linux.do 鉴权方式字段；合并时保留各条目 `disabled` 状态与 `policyKey` 映射。
- `backend/capability/policysettings/module.go`、`api/contract.go`：访问策略键目录与 `linuxdo_oauth` 值结构；本轮未改后端，若未提交批次扩键/扩字段，前端映射需跟随核对。
- `backend/capability/identity/**`：管理目录合同、公开读轴投影、事件写线；运行时 Linux.do provider 消费与该批次重叠（D-WI-03）。
- `backend/modules/auth-scene/**`、`backend/assembly/**`：登录场景装配与 identity/policy 注入；本轮未触碰。
- `web/src/features/admin/model/ports.ts`、`types.ts`、`hooks/use-admin-action.ts`、`ui/config-list.tsx`：admin 域动作意图、弹窗态与确认分流；合并时保留 HEAD 既有能力（导入/启停/探测/排序/拉取/导出/测试信/禁用/存储自检/资源读取）。
- i18n 生成物：`registry.ts` / `boot-messages.json` 由 gen 产出，集成以重新生成结果为准；本轮 en-US / zh-CN 键集已对齐。

### 7.3 未触碰

- 主 worktree、其他 lane worktree、`git push`、主分支合并；`web/dist/` 未纳入提交（构建产物，显式排除，未用 `git add -A`）。

## 8. 提交哈希

分支 `feat/admin-wire-identity`，基线 `439b85f17`，两个提交：

| 提交 | 类型/范围 | 内容 |
| --- | --- | --- |
| `5bdd4472e` | feat(admin-wire-identity) | access 逐键 CAS 与真实 revision 回执；logicalmodel 分组写轴端口/适配器；admin 分组新建/编辑/删除弹窗与行内动作；`client_auth_method` 回显控件；适配器窄测（20 文件） |
| HEAD（docs 提交） | docs(admin-wire-identity) | 本 lane 报告（改动清单、端点与迁移归属、测试证据、债务与共享文件冲突点） |

> `web/dist/` 构建产物未纳入提交。
