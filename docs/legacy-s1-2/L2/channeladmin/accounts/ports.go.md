# `accounts/ports.go`

> 域：channeladmin（accounts 子包） · 角色：管理端用户管理的端口、依赖与错误哨兵（纯类型/端口） · 迁移判断：收敛合并（归 identity） · 代码量：约 106 行

## 1. 角色（承担什么）

`channeladmin/accounts` 子包的依赖声明：复用 `channeladmin` 的用户 DTO（type alias）、4 个错误哨兵、`Store`（用户/账户/信用合计/参照/会话/任务文本增量/批量停用等 16 个方法）、`CreditPort`（注册赠送）、`GroupPort`（分组存在性校验与归一）、`AuditPort`（管理审计）、`Options`（4 个端口）与 `Service`，以及 `New(Options)`、`nilPort`、`ready()`、`authorize(actor)`。它是「用户管理」这一越界职责寄居在 channeladmin 的证据。

## 2. 业务逻辑（可验证的事实）

- ✅ 类型别名（13-22）：`CreateAdminUserRequest`、`UpdateUserRequest`、`BulkDisableUsersRequest/Result`、`AdminListQuery`、`AdminUser`、`AdminUserPage`、`AdminReferenceData`、`AdminUserReference`、`AdminChannelReference` 全部指向 `channeladmin` 的同名类型。
- ✅ 错误哨兵（24-28）：`ErrNotFound`（admin user not found，仓储层用来表示「查无」）；`ErrBulkUserNotFound`、`ErrBulkCurrentAdmin`、`ErrBulkLastActiveAdmin`（批量停用的三类业务错误）；`ErrUnavailable = kernel.NewAppError(503, "用户管理服务未配置")`。
- ✅ `Store`（38-55）：`AdminUsers(keyword, role, status, group, limit, offset) ([]model.User, int64, error)`；`CreditAccounts([]string)`；`UserCreditTotals([]string)`；`AdminUserReferences()`；`AdminSystemChannelReferences()`（**渠道参照属 channeladmin 数据**）；`ChannelModelReferences([]string)`；`User`、`UserByUsername`、`UserByEmail`、`CreateUser`、`SaveUser`、`CreditAccount`、`ActiveAdminCountExcluding(id)`、`DeleteUserAuthSessions(id)`、`DeleteUserTaskTextDeltas(id)`、`BulkDisableUsers(actorID, ids, events, now)`。
- ✅ 端口：`CreditPort.EnsureSignupBonus(userID)`（建用户后发注册赠送）；`GroupPort.RequireExistingUserGroup(code) (string, error)` + `NormalizeUserGroupCode(code) string`；`AuditPort.AppendAdminAudit(actor, action, target, id, summary, raw json.RawMessage)`（raw metadata）。
- ✅ `Options`（64-69）：`Store`、`Credits`、`Groups`、`Audit`；`New`（75-78）→ `ready()`：任一端口 nil/typed-nil → `ErrUnavailable`（503）。
- ✅ `authorize(actor)`（101-106）：`channeladmin.RequireAdmin(actor)`（401/403）再 `ready()`；即所有用户管理用例都是「管理员 + 依赖就绪」双前提。

## 3. 连接（谁用它 / 它用什么）

- 上游：`accounts/service.go` 所有方法；`cmd/server/bootstrap/admin_bootstrap.go` 装配（`accounts.New`）。
- 下游：`channeladmin`（RequireAdmin + 用户 DTO + `AdminSystemChannelReferences` 等）、`kernel`、`model`（`User`、`UserRole`、`UserStatus`、`CreditAccount`、`AdminAuditEvent`）、`auth`（仅 service.go）。
- 02 边：`accounts` ⇒ `identity`（用户、会话、分组）、`billing`（账户/赠送）、`audit`（审计）的业务归属；旧仓物理上放在 `channeladmin/accounts` 并反向依赖 channeladmin 类型。绿地把整个子包迁到 `capability/identity` 的管理端（用户名/邮箱/密码/角色/会话/分组/注册赠送都属于 identity + billing）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：**职责错位**：用户管理不是 channeladmin 的业务；`accounts` 只因 DTO 定义在 channeladmin 就整体放在这里，还带 `AdminSystemChannelReferences`（渠道参照）来拼 `AdminReferenceData`——把「用户管理」与「渠道目录」绑在一起。绿地按域归位：用户/角色/会话/分组 → identity；赠送 → billing（经 `billing/api`）；渠道参照由管理后台 surface 调 `channeladmin` 的 `Directory` 组合，或由 identity 不感知渠道。
- 病灶：`Store` 有 16 个方法且与 `channeladmin` 的用户 DTO/渠道参照耦合；`ErrNotFound` 用普通 errors 哨兵、与 `gorm.ErrRecordNotFound` 的边界要仓储手工翻译；`AuditPort` raw metadata 与 `audit.go` 的脱敏入口不一致（由 `auditview.AuditAdapter` 转 `channeladmin.Service.AppendAdminAudit`，会经过 `NewAdminAuditEvent`）。
- 可复用内核：依赖全量非空校验（503，构造失败而非运行时报错）；`ErrBulk*` 三类错误语义；`authorize = admin + ready`；`ActiveAdminCountExcluding` 用于「最后一个管理员」保护（由 store 的事务实现，见 service.go）。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/identity` 的管理端 surface / 子包（用户 CRUD、角色/状态、会话撤销、分组归属）；`billing/api` 的注册赠送；`audit.Recorder`；不再放 `capability/channeladmin`。
- 必须保留：管理员权限 + 依赖就绪；`ErrBulkUserNotFound`/`ErrBulkCurrentAdmin`/`ErrBulkLastActiveAdmin` 的语义（批量停用整批原子 + 至少保留一个可用管理员 + 不能停用自己）；管理员列表与参照数据的行为（见 service.go）。
- 必须改变：迁出 channeladmin；不反向依赖渠道参照；`Store` 按 identity/billing 拆窄接口；审计统一 `audit` 端口。
- 最小测试点：缺任一端口构造失败（503）；非管理员 403；typed-nil 端口被拒绝。

## 6. 证据

- `backend/internal/channeladmin/accounts/ports.go:13-28` — 类型别名与错误哨兵。
- `backend/internal/channeladmin/accounts/ports.go:30-69` — `Store`/端口/`Options`。
- `backend/internal/channeladmin/accounts/ports.go:75-106` — 构造校验与 `authorize`。
- `backend/internal/channeladmin/accounts/service.go` — 全部用例（见该文件 L2）。
- `backend/cmd/server/bootstrap/admin_bootstrap.go:98-140` — 装配点（相邻证据）。
