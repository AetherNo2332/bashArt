# identity-access lane 实施报告（2026-12-19 admin-settings-gap）

> 基线：`742cee216`；分支：`feat/admin-identity-access`；worktree：`F:\Trae projects\bashArt-greenfield-wt-identity-access`。
> 范围：侦察报告 `docs/build/recon/2026-12-19-admin-settings-gap/05-identity-access.md` P0 及 P1/P2/P3 已落到的读轴、策略键与账号写面；未做项与债务见 §7。

## 1. 状态与结论

**状态：本轮范围内完成（后端闭环；前端读轴、account 写面与 admin 用户目录写面 UI 接通；残留筛选/分页与跨域详情子页签登记为债务 D-IA-10）。**

一句话结论：访问策略键目录/校验/公开读轴、identity 管理目录合同与 HTTP 面、分组读端点、audit 台账筛选扩展与登录事件写线、前端 admin 用户目录管理面（新建/编辑/停用/批量停用/详情抽屉）与 account 写面均已落地并通过后端窄测/build/arch 与前端 typecheck/窄测/lint/i18n/build；PG 实库未验证，登记债务。

## 2. 改动文件清单

### 2.1 后端（`backend/`）

**capability/policysettings（策略键目录 + 校验 + 快照读取器）**
- `api/contract.go` — 新增键常量：`require_email_on_register`、`require_verification_on_register`、`login_mode`（`modal`/`page`）、`agreement_title`、`agreement_content`、`linuxdo_enabled`、`linuxdo_oauth`；新增 DTO `RegistrationPolicy`、`LinuxDOConfig`（`HasClientSecret`，secret 不回显）。
- `module.go` — 内置目录补齐 spec：`login_mode` 枚举校验；`linuxdo_oauth` 结构校验（拒未知字段、四个上游 URL 必填、secret 仅报是否已配置）；typed reader `RegistrationPolicy(ctx)`。
- `snapshot/snapshot.go`、`snapshot/internal/logic.go` — 新增 `String(key)` 读取器。
- `module_test.go`、`store/module_sqlite_test.go`、`store/pg_live_policysettings_test.go` — 夹具/断言跟进（SQLite 实库测试；PG 测试仅编译 vet，未跑实库）。

**capability/identity（管理目录合同 + 公开读轴投影 + 事件写线 + admin HTTP 面）**
- `api/contract.go` — `PublicAuthSettings` 补 `LoginMode`；新增 `RegistrationPolicy`、`AdminUserSummary`、`AdminUserQuery`、`AdminUserPage`、`AdminUserDetail`、`AdminUserCreateRequest`、`AdminUserUpdateRequest`、`BulkDisableResult` 与 `AdminDirectory` 接口；`Profile` 投影补 `IdentityProvider`（json `identity_provider,omitempty`）。
- `api/deps.go` — 新增端口 `PolicySource`（`RegistrationPolicy`）、`AuditRecorder`（`Append`）、`AdminStore`（`List`/`ApplyStatus`）；Deps 对应字段；`requireDeps` 将 Policy/Audit/Admin 列为必填。
- `module.go` — `PublicSettings` 改为读 PolicySource 投影（取消硬编码的 RequireEmail/RequireVerification/agreement 空值；LinuxDOEnabled 由策略决定）；`Profile()` 经 `ListByUser` 取首条绑定提供方；登录/登出/注册/OAuth 成功与失败事件经 `recordEvent` 写台账（metadata：method/result/reason）。
- `admin.go`（新文件）— `AdminDirectory` 实现：`List`/`Detail`/`Create`/`Update`/`Disable`/`BulkDisable`；管理员自检（禁改/停自己）；角色/状态白名单；创建走 `passwords.Hash`；每个 admin 动作经 `Audit.Append` 写台账；best-effort `recordEvent`。
- `store/admin.go`（新文件）— `List`（search 模糊匹配 username/email/phone；role/status/group 过滤；page 默认 20、上限 100）、`ApplyStatus`（事务内改状态并 `DELETE FROM auth_sessions` 清会话；返回是否变更）。
- `surface/http/handler.go` — Deps 补 `Admin`/`Authorize` 并在 `New` 校验；`/admin/users` 前缀路由分发。
- `surface/http/admin.go`（新文件）— admin users HTTP 处理器（路由见 §3）。
- `api/contracttest/contracttest.go`、`backend_test.go`、`publicsettings_test.go`、`surface/http/handler_test.go`、`surface/http/register_flow_test.go` — 夹具/断言跟进。

**capability/audit（台账读面筛选扩展）**
- `api/contract.go` — `Filter` 扩 `Reason`、`Result`、`IP`、`UserAgent`、`SessionRef`、`From`、`To`。
- `store/internal/query/query.go` — WHERE 补 reason 等值、`created_at` 时间区间、metadata JSON 指纹（result/ip/user_agent/session_ref）子串匹配。
- `surface/http/handler.go` — 解析新查询参数（from/to 按 RFC3339Nano 解析；result/ip/user_agent/session_ref/limit/offset）。

**capability/logicalmodel（分组读端点补全）**
- `surface/http/handler.go` — `GET /admin/user-groups` 列表分支，调 `h.groups.List`（合同 `Groups.List` 既有，返回裸数组）。

**assembly（装配接线）**
- `slice1.go` — `wireIdentity` 签名补 `auditModule *audit.Module`；Deps 注入 `Policy=policySource`、`Audit=auditModule`、`Admin=store`；surface 注入 `Admin=module`、`Authorize=adminActor(module)`。
- `policy_source.go`（新文件）— `policySource` 把 policysettings `RegistrationPolicy` 薄映射到 identity `RegistrationPolicy`（组合根 DTO 转发，无规则复制）。
- `email_policy_internal_test.go`、`oauth_providers_test.go` — 夹具跟进（后者补 Policy/Audit/Admin 三个必填端口的测试假实现）。

### 2.2 前端（`web/src/`）

**新能力包 `capabilities/audit/`**（contracts/ports/adapter/index/adapter.test.ts）
- `AuditEntryWire`/`AuditListWire`/`AuditLogQuery`/`AuditEntry`/`AuditListResult`/`AuditError`；`AuditLogPort.list`；GET `/admin/audit`；wire 代码 + HTTP 状态 → 分类 kind；metadata method/result 投影。

**新能力包 `capabilities/logicalmodel/`**（contracts/ports/adapter/index/adapter.test.ts）
- `UserGroupWire`/`UserGroup`；`GroupDirectoryPort.listGroups`；GET `/admin/user-groups` 裸数组。

**`capabilities/identity/` 扩展**
- `contracts.ts` — 管理目录 wire DTO（`AdminUserSummaryWire`/`IdentityBindingWire`/`AdminUserDetailWire`/`AdminUserQuery`/`AdminUserPageWire`/`AdminUserCreateRequest`/`AdminUserUpdateRequest`/`BulkDisableResultWire`）；`IdentityProfile` 加 `identity_provider`。
- `ports.ts` — `AdminDirectoryPort`（`listUsers`/`getUserDetail`/`createUser`/`updateUser`/`disableUser`/`bulkDisableUsers`）。
- `adapter.ts` — 实现并 wrap（query 拼接、204 写线、分类化错误）。

**`features/admin/`**
- `model/types.ts` — `AdminUserQuery`/`AdminLoginLogQuery`。
- `model/types.ts` — `AdminUserQuery`/`AdminLoginLogQuery`；写面草稿 `AdminUserDraft`/`AdminUserUpdateDraft`、详情投影 `AdminUserDetailView`/`AdminUserIdentityBinding`、批量停用回执 `AdminBulkDisableResult`。
- `model/ports.ts` — 读轴 `listUsers`/`listUserGroups`/`listLoginLogs`；写轴 `createUser`/`updateUser`/`disableUser`/`bulkDisableUsers`/`getUserDetail`（写动作结果为判别联合 `AdminActionResult`，失败带 kind + message）。
- `model/configs/registry.ts` — users 列（name/role/status/group/time）与新建/停用/批量停用动作启用；user-groups 列（name/rate/currency）；login-logs 列（user/status/device/time）；`ACCESS_FIELDS` 扩为 19 个访问设置字段（标量键 + `linuxdo_oauth.<field>` 嵌套键，`policyKey` 标注）；access 配置 gap 改 capability、save 动作启用。
- `ui/panes/users-pane.tsx`（新）— 用户目录管理面：搜索框、行选择（单选/全选）、新建/编辑弹窗、停用与批量停用二次确认、详情抽屉入口；写后重读列表，失败按分类 reason + 后端 message 提示。
- `ui/panes/users-form-dialog.tsx`（新）— 新建/编辑表单弹窗（用户名/邮箱/手机号/密码/显示名/角色/状态/分组/推广员；编辑不改密码与邮箱）。
- `ui/panes/user-detail-drawer.tsx`（新）— 右侧详情抽屉：概览 + 联邦绑定；账本/存储/任务/审计子页签保留明确占位。
- `ui/admin-shell.tsx` — `users` 路由分发到 `UsersPane`；`ui/admin-page.mount.test.tsx` — 回退夹具下工具栏挂载回归。
- `index.ts`、`messages/en-US.ts`、`messages/zh-CN.ts` — 门面导出与新 i18n 键（两 locale 键集一致）。

**`features/account/`**
- `model/types.ts` — `AccountProfile` 加 `emailVerified`、`oauthProvider`。
- `model/ports.ts` — `changePassword`/`requestEmailCode`/`changeEmail`/`updateAvatar`/`beginOAuthRebind`（返回 `AccountWriteResult` 判别联合；`requestEmailCode` 成功带 `retryAfter`）。
- `api/unavailable.ts` — 对应 no-op 回退（`unavailable` 分类）。
- `ui/panes/profile-pane.tsx` — 头像文件选择上传、改邮箱（发码/提交）、改密码（一致性校验）、OAuth 重绑定按钮（无绑定提供方禁用）、Notice 状态条；面板不直读路由/`window.location`。
- `index.ts`、`messages/en-US.ts`、`messages/zh-CN.ts` — 门面与新 i18n 键。

**`app/adapters/` 与装配**
- `admin-capability-ports.ts` — 重写：签名 `(policySettings, identityAdmin, audit, groups, assetsAdmin, affiliate, fallback)`；`readAccess` 跨 9 个 policysettings 键投影草稿行；`saveAccess` 拆回标量键与 Linux.do 连接对象；users/groups/login-logs 行投影；identity 写端口（create/update/disable/bulkDisable/detail）wire ↔ 域形状映射与分类化错误归一。
- `account-capability-ports.ts` — 扩 capability Pick（`getProfile`/`getAvatar`/`updateAvatar`/`requestCode`/`changePassword`/`changeEmail`/`begin`）；分类化映射；`beginOAuthRebind` 经注入 `redirect?(url)` 回调跳转。
- `audit-runtime.ts`（新）、`logicalmodel-runtime.ts`（新）— 仿 identity-runtime 单例，`createCapabilityRuntime` 注入 baseUrl/fetchImpl。
- `routes/route-modules.ts` — AdminPage lazy 加载 audit/logicalmodel runtime 并传入新签名；SettingsPage 接 account 新端口。
- `adapters.test.ts` — 旧签名夹具更新（补 unused 端口；account fixture 补全 7 方法）。

**i18n 生成物**
- `i18n/generated/registry.ts`、`i18n/generated/boot-messages.json` — `bun run i18n:gen` 生成（2316 keys × 2 locales）。

## 3. 后端契约 / HTTP 端点 / 迁移与归属登记

### 3.1 HTTP 端点（本轮新增或扩展）

| 域 | 方法 | 路径 | 说明 |
| --- | --- | --- | --- |
| identity | GET | `/admin/users` | 目录列表（search/role/status/group/page/page_size）；admin 门禁 `Authorize` 闭包解析 actor |
| identity | POST | `/admin/users` | 新建托管账号 |
| identity | GET | `/admin/users/{id}` | 详情（概览 + 联邦绑定） |
| identity | PATCH / PUT | `/admin/users/{id}` | 编辑（display_name/role/status/user_group/is_promoter）；204 |
| identity | POST | `/admin/users/{id}/disable` | 停用单账号并清会话；204 |
| identity | POST | `/admin/users/bulk-disable` | 批量停用；返回 `disabled`/`skipped` |
| logicalmodel | GET | `/admin/user-groups` | 分组列表（既有写面保留） |
| audit | GET | `/admin/audit` | 既有台账读面；Filter 扩 reason/result/ip/user_agent/session_ref/from/to/limit/offset |
| policysettings | GET | `/admin/settings?key=` | 既有 KV 读；键目录扩展 |
| policysettings | PUT | `/admin/settings/{key}` | 既有 KV 写；键校验扩展 |

### 3.2 迁移 / ownership / dag

- **未新建 SQL 迁移**：登录日志按路线 A 复用既有 audit 台账 `admin_audit_events`；分配号段 `00056-00058_identity.sql` **未占用**（若后续走路线 B 独立 `login_logs` 表，再按号段落迁移并登记 ownership）。
- `backend/migrations/ownership.txt`：**未改动**（无新表）。
- `backend/scripts/arch/dag.txt`：**未改动**（未新增同域 internal/ 门面边；`arch --quiet` 0 findings 确认既有规则覆盖新文件）。
- 新子包：identity 根新增 `admin.go`（管理目录能力实现，非独立不变量子包）；store 新增 `store/admin.go`；surface 新增 `surface/http/admin.go`；assembly 新增 `policy_source.go`。前端新能力包 `capabilities/audit`、`capabilities/logicalmodel`。

## 4. 待裁决点的保守选择与理由

1. **登录日志表形态（报告 §4.2 路线 A/B）**：选 **路线 A — 复用 audit 台账**。
   - 理由：报告 §6.2 要求复用既有 audit 存储、不新建第二份审计台账；本轮以 audit `Entry.Metadata` 承载 method/result/ip/user_agent/session_ref，读面筛选扩展已落地。
   - 风险登记：登录高频事件混入治理台账的保留期与查询性能边界，见债务 D-IA-04/D-IA-06；若集成裁决路线 A 不满足旧仓筛选/详情展示，再走路线 B 独立 `login_logs` 表（号段未占用）。
2. **旧仓专用端点收敛（报告 §4.3/§6.3）**：选 **收敛为 KV 键读写**，不保留 `/admin/settings/linuxdo`、`/admin/settings/registration` 专用形状。
   - 理由：新架构以 policysettings KV + revision 为统一策略存储；专用端点形状待合同评审。Linux.do 连接以单 JSON 行 `linuxdo_oauth` 存储，标量键 `linuxdo_enabled`/`login_mode`/协议字段独立成行。
3. **Linux.do 配置键形状（报告 §6.3）**：单 JSON 行（连接对象 + 字段映射）+ 独立开关键；secret 仅存后端、快照只报 `HasClientSecret`，前端表单不出现 secret 字段。

## 5. 测试证据

### 5.1 后端（`backend/`）

- `go build ./...` → exit 0。
- `go run ./scripts/arch --quiet` → `arch: OK (0 findings, no baseline, no exemptions)`；仅 observe advisory（identity/api 导出符号、billing/assets/channeladmin/logicalmodel 既有结构对齐建议，均为基线存量）。
- 四域 race 窄测（`go test -race -count=1`）：
  - `capability/policysettings/...`：模块/api/snapshot/snapshot-internal/store(SQLite 实库)/surface/http 全部 ok。
  - `capability/identity/...`：根模块/avatar/credentials/oauth/principal/scopeauthz/session/store(SQLite 实库)/store-internal-query/surface/http/verification/workergrant 全部 ok。
  - `capability/audit/...`：api/journal/journal-internal/store(SQLite 实库)/store-internal-query/surface/http 全部 ok。
  - `capability/logicalmodel/...`：模块/attempts/catalog/group/routing/store(SQLite 实库)/surface/http 全部 ok。
- `go test -count=1 ./assembly/...` → `ok assembly`（45.7s）、`ok assembly/contracttest`；含 `TestOAuthProviders_OIDCFlowSendsConfiguredClientSecret`（夹具补 Policy/Audit/Admin 后通过）。
- `go test -count=1 ./migrations/...` → `ok migrations`。
- `go vet -tags pg_live ./capability/policysettings/... ./capability/identity/... ./capability/audit/...` → 无输出（编译通过）。
- SQLite 实库测试覆盖：`policysettings/store/module_sqlite_test.go`、`policysettings/store/store_sqlite_test.go`、`identity/store/sqlite_test.go`、`identity/store/store_test.go`、`audit/store/store_sqlite_test.go`、`audit/store/store_test.go`、`audit/store/internal/query/query_test.go`、`logicalmodel/store/store_sqlite_test.go`、`logicalmodel/surface/http/handler_test.go` 等。

### 5.2 前端（`web/`）

- `bun run i18n:gen` → 生成 `registry.ts`（2316 keys × 2 locales）。
- `bun run typecheck` → exit 0（`tsc --noEmit` 零错）。
- 窄测 `bun test --isolate src/capabilities/audit src/capabilities/logicalmodel src/capabilities/identity src/features/admin src/features/account src/app/adapters` → **115 pass / 0 fail / 714 expect**，17 files（含 identity admin 写端口映射 3 条：create/update/disable/bulk/detail 映射与分类化失败回归）。
- `bun run lint`（`node scripts/guard.mjs`）→ 通过（837 文件；仅既有 skills/tasks advisory，非本轮引入）。
- `bun run i18n:check` → 注册表一致（2316 keys × 2 locales）。
- `bun run build` → ✓ built（admin chunk 53.70 kB、account chunk 31.58 kB 产物正常）。

### 5.3 PG 状态（如实登记）

本机 **未设置** `BASHART_TEST_PG_DSN`；PG 实库路径（store SQL、dialect 门控、唯一约束冲突分类）**未跑实库验证**。本轮 SQL 变动只经 SQLite 实库测试覆盖；PG 测试文件以 `pg_live` build tag 编译 vet 通过。不得声称 PG 已测。

## 6. 遗留债务与未做项

| ID | 证据 | 根因 | 归属 | 影响 | 临时方案 | 退出条件 |
| --- | --- | --- | --- | --- | --- | --- |
| D-IA-01 | 本机无 `BASHART_TEST_PG_DSN`；`pg_live` 测试未运行 | 环境未提供 PG 实例 | identity/audit/policysettings store | PG 部署前 SQL 正确性、冲突分类未证实 | 仅编译 vet；SQLite 实库测试覆盖语义 | 在有 DSN 环境跑通 `pg_live` 测试并核对方言差异 |
| D-IA-02 | **已闭环（本轮写面增量）**：admin `AdminPorts` 已暴露 createUser/updateUser/disableUser/bulkDisableUsers/getUserDetail；UsersPane 接通新建/编辑/停用/批量停用/详情抽屉，写后重读、分类化失败提示 | 前端写面框架（选择件/表单/抽屉）已落地 | 前端 admin | 见 D-IA-10 残留筛选/分页缺口 | — | — |
| D-IA-10 | 用户目录列表仅搜索框 + 单页 20 条；无角色/状态/分组下拉筛选与分页控件；详情抽屉账本/存储/任务/审计子页签未接 | 通用列表框架未提供筛选下拉与分页器；跨域子页签合同未对齐 | 前端 admin | 大目录下翻页与按角色/状态筛选不可用；详情子页签保持占位 | 搜索 + 单页；抽屉概览与联邦绑定可用 | 列表筛选下拉/分页控件落地；跨域快照随各能力包接通 |
| D-IA-03 | `saveAccess` 不传 `expectedRevision`；访问设置多键保存无 per-key 乐观锁 | 草稿行未回带 revision；适配器保存分支未接 CAS | admin 装配 / policysettings | 后台低频并发写可能相互覆盖 | 顺序写；失败按分类错误返回 | 表单草稿回带 revision，保存时传 `expectedRevision`，冲突按 `ErrConflict` 分支 |
| D-IA-04 | audit 指纹字段（result/ip/user_agent/session_ref）走 `metadata_json LIKE` 子串匹配 | 未扩结构化列/索引；metadata 为 JSON 文本 | audit store | 高频日志查询性能、特殊字符转义边界未保证 | 保守子串匹配 + 时间区间过滤 | 如需结构化过滤，扩列 + 索引（路线 B 裁决时一并落地） |
| D-IA-05 | identity 事件写线未记录 IP/UA/SessionRef；metadata 仅 method/result/reason | surface 请求上下文未传入 module 事件写线 | identity / assembly | 审计取证字段不全 | 记录事件类型与结果成败 | 事件写线经窄端口接入请求指纹（IP/UA/会话引用） |
| D-IA-06 | 前端登录日志复用 audit 台账筛选；是否需要独立 `/admin/login-logs` 路由未裁决 | 路线 A 呈现形态待集成确认 | 集成者 / admin 前端 | 台账视图与旧仓登录日志页语义可能不一致 | login-logs 列表经 audit 读轴投影 | 集成裁决独立路由或台账视图；必要时转路线 B |
| D-IA-07 | 分组写面/编辑器未接：`listUserGroups` 只读；渠道勾选/倍率覆盖/模型覆盖/徽章/排序表单未落地 | 后端 logicalmodel 写面已备，前端编辑器表单未建 | 前端 admin（F-5 写面） | 后台不能编辑分组配置 | 只读列表接通 | 分组编辑器表单 + 渠道勾选接通写端口 |
| D-IA-08 | account 偏好/模型默认/提示词模板/Agent 记忆/反馈/诊断导出仍 fallback | 后端对应合同未对齐（报告 F-13 等） | account / 对应后端域 | 这些账号能力不可用 | `unavailable` 分类占位，不造假成功 | 后端偏好投影合同落地后接通 |
| D-IA-09 | Linux.do 上游真实 OAuth 联调不在本轮 | 凭据/端点/字段映射后台读写链路已通，公开选择按策略派生 | identity / 集成 | 联邦登录端到端未联调 | 配置读写闭环 | 上游 provider 联调与回调校验完成 |

### 明确未做（不在本轮范围）

- agent/skill/Workers/Web 搜索/默认技能、prompt/agentmemory、prompts 偏好；workbench/ecommerce/drama 消费业务包重做；ecommerce 后台配置页；02 ARK 私域素材；07 灵感上新；10 analytics 大看板与 diagnostics 看板（对应 F-13/诊断导出保持占位）。
- admin 用户详情抽屉的账本（billing）/存储（assets）/任务（task）/审计（audit）子页签对接：identity 目录 DTO 不携带账本/存储内部字段（R3），跨域快照对接随各能力包落地。

## 7. 共享文件改动清单与冲突风险

### 7.1 共享文件（本轮在本分支改动，集成时统一解冲突 / 重生成）

- `backend/assembly/slice1.go`（`wireIdentity` 签名与 Policy/Audit/Admin/surface 注入）、`backend/assembly/policy_source.go`（新）。
- `backend/capability/audit/api/contract.go`、`store/internal/query/query.go`、`surface/http/handler.go`。
- `backend/capability/identity/api/contract.go`、`api/deps.go`、`module.go`、`surface/http/handler.go`。
- `backend/capability/logicalmodel/surface/http/handler.go`。
- `backend/capability/policysettings/api/contract.go`、`module.go`、`snapshot/snapshot.go`、`snapshot/internal/logic.go`。
- `web/src/app/adapters/admin-capability-ports.ts`、`account-capability-ports.ts`、`adapters.test.ts`、`routes/route-modules.ts`。
- `web/src/features/admin/model/configs/registry.ts`、`model/ports.ts`、`model/types.ts`、`index.ts`、`messages/*`、`ui/admin-shell.tsx`、`ui/admin-page.mount.test.tsx`、`ui/panes/users-pane.tsx`、`ui/panes/users-form-dialog.tsx`、`ui/panes/user-detail-drawer.tsx`。
- `web/src/features/account/model/ports.ts`、`model/types.ts`、`index.ts`、`api/unavailable.ts`、`messages/*`、`ui/panes/profile-pane.tsx`。
- `web/src/i18n/generated/registry.ts`、`boot-messages.json`（生成物，集成阶段重新生成）。

### 7.2 冲突风险与注意点

- **registry.ts / admin-capability-ports.ts / route-modules.ts**：多 lane 并行扩展同一注册表、适配器签名与装配链；`createAdminCapabilityPorts` 签名本轮已改为 7 参，其他 lane 若既有调用点需同步；集成时按能力轴合并字段/列/动作，避免覆盖本轮 access/users/groups/login-logs 接线。
- **slice1.go 装配**：`wireIdentity` 签名变更影响装配测试与其他 lane 的 wire 调用；Policy/Audit/Admin 为必填，缺少端口会在构造期失败（fail-closed）。
- **i18n 生成物**：`registry.ts`/`boot-messages.json` 由 gen 产出，集成时以重新生成结果为准；本轮 en-US/zh-CN 键集已对齐。
- **未触碰**：主 worktree、其他 lane worktree、`git push`、主分支合并；`web/dist/` 未纳入提交（显式排除，未用 `git add -A`）。

## 8. 提交哈希

分支 `feat/admin-identity-access`，基线 `742cee216`，6 个逻辑小提交：

| 提交 | 类型/范围 | 内容 |
| --- | --- | --- |
| `3e657d543` | feat(policysettings) | 访问策略键目录与校验：协议/Linux.do/登录模式/邮箱与验证码要求键及快照读取器（7 文件） |
| `1e35bcb76` | feat(identity-access) | 管理目录与分组读端点：identity admin HTTP 面、audit 台账筛选扩展、登录事件写线、assembly 接线（20 文件） |
| `5268aa4e1` | feat(front identity-access) | admin/account 接线：audit/logicalmodel 能力包、用户/分组/登录日志读轴、访问设置多键、账号写面与 i18n（33 文件） |
| `6b4de6bf5` | docs(identity-access) | 首版 lane 报告（改动清单、端点与迁移归属、测试证据、债务与共享文件冲突点） |
| `f033dfe39` | feat(front admin) | 用户目录写端口与适配器映射：新建/编辑/停用/批量停用/详情，分类化失败归一（6 文件） |
| `5f1b2d64d` | feat(front admin) | 用户目录管理面：行选择/新建编辑弹窗/停用二次确认/详情抽屉与 i18n（9 文件） |

> 注：docs 提交可能经 amend 更新哈希；代码提交 `3e657d543`/`1e35bcb76`/`5268aa4e1`/`f033dfe39`/`5f1b2d64d` 稳定可溯。`web/dist/` 未纳入提交。
