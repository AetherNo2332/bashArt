# `accounts/service.go`

> 域：channeladmin（accounts 子包） · 角色：管理端用户列表/创建/更新/删除（=停用）/批量停用 + 参照数据 · 迁移判断：收敛合并（归 identity） · 代码量：约 391 行

## 1. 角色（承担什么）

管理后台「用户管理」用例：用户分页列表（附余额与累计充值/消耗）、参照数据（用户 + 系统渠道 + 渠道模型）、创建用户（含注册赠送）、更新用户（角色/状态/密码/邮箱/显示名/推广人/分组）、删除（实为停用 + 清会话/任务文本增量）、批量停用。全部要求管理员 + 端口就绪。业务归属应是 identity（+ billing 赠送），**不属于**渠道管理。

## 2. 业务逻辑（可验证的事实）

- ✅ **列表** `AdminUsers`（17-53）：`authorize`；分页归一（`normalizePage`，1..100，默认 20，383-391）；过滤：`keyword`、`Type→model.UserRole`、`Status→model.UserStatus`、`Group` 小写 trim；仓储返回用户 + total；再批量取 `CreditAccounts`、`UserCreditTotals` 映射回每行；`AdminUser{User, AvailableMicrocredits, ReservedMicrocredits, RechargedMicrocredits, ConsumedMicrocredits}`。
- ✅ **参照** `AdminReferences`（55-99）：`authorize`；`AdminUserReferences()`；`AdminSystemChannelReferences()`；按渠道 ID 取 `ChannelModelReferences`；`AdminChannelReference{ID, Name, Enabled, Models(仅启用 modelKey, UniqueNonEmpty), ModelDisplayNames(全部非空去重, UniqueNonEmpty)}`（**注意显示名不区分启用**）。
- ✅ **创建** `CreateAdminUser`（101-131）：`authorize`；`prepareNewUser`（270-313）：`auth.NormalizeUsername/Email/DisplayName` → `ValidateUsername`、`ValidatePassword`（72 字节 UTF-8 上限等由 auth 规则）、email 可选但非空要 `ValidateEmail`；role 只允许 `admin|user`；status 只允许 `active|disabled`；用户名已存在 → 400「用户名已存在」；email 已注册 → 400「邮箱已被注册」；`Groups.RequireExistingUserGroup(userGroup)` 校验/归一分组（空→默认）；`auth.HashPassword`；返回 User。`user.ID=kernel.NewID()`、时间戳；`CreateUser`；`Credits.EnsureSignupBonus(user.ID)`；审计 `user.create`（metadata `{role,status}`）；读账户返回 `AdminUser`（余额）。
- ✅ **更新** `UpdateUser`（133-173）：`authorize`；取用户；`validateTransition`（315-347）：不能把当前登录管理员自己禁用（400「不能禁用当前管理员账号」）；role 只接受合法值否则保持；若原角色 admin 且新角色非 admin，或原 admin 且新状态非 active，都必须 `ActiveAdminCountExcluding(user.ID) > 0`，否则分别 400「至少需要保留一个管理员」/「至少需要保留一个可用管理员」；`updateIdentity`（349-381）：`displayName` 非空才归一覆盖；`email` 非空才校验并查重（排除自己，冲突 400「邮箱已被注册」）；`password` 非空才校验+hash，**随后 `DeleteUserAuthSessions`，失败则包错误「清理旧登录会话失败，密码未更新」**（先清会话再写新 hash，失败不写）；若新状态为 disabled → `DeleteUserAuthSessions`；写 role/status/isPromoter（非 nil 才改）/userGroup（非 nil 才 `RequireExistingUserGroup`）；`SaveUser`；审计 `user.update`（含 role/status/isPromoter/归一后的 userGroup）。
- ✅ **删除 = 停用** `DeleteUser`（175-208）：`authorize`；不能删自己（400「不能删除当前登录的管理员账号」）；不能删最后一个管理员（400「至少需要保留一个管理员」）；`DeleteUserAuthSessions`；`DeleteUserTaskTextDeltas`；**因有资金流水必须保留主体：把 `Status=disabled` 保存并返回，不物理删除**；审计 `user.disable`（summary「停用用户并清除登录态」）。
- ✅ **批量停用** `BulkDisableUsers`（210-256）：`authorize`；trim 去重；空 ID → 400；无有效 → 400「请选择要停用的用户」；**上限 100**（400「单次最多停用 100 个用户」）；为每个用户构造一条审计事件 `user.bulk_disable`（同 metadata `{userIds, count}`、同 now）；调用 `repo.BulkDisableUsers(actor.ID, userIDs, events, now)`（由存储事务实现并返回 `ErrBulkUserNotFound` / `ErrBulkCurrentAdmin` / `ErrBulkLastActiveAdmin`，分别映射 400 文案：「部分用户不存在，请刷新列表后重试」「不能停用当前登录的管理员账号」「批量操作后至少需要保留一个可用管理员」）；返回 `{Users, DisabledCount: len(users)}`。
- ✅ 另：`appendAdminAudit`（258-268）把 metadata 序列化为 raw JSON 后走 `AuditPort.AppendAdminAudit`（审计事件由 `channeladmin.PlatformAccess` → `AppendAudit` → `NewAdminAuditEvent` 再脱敏/截断）。

## 3. 连接（谁用它 / 它用什么）

- 上游：旧 handler 的用户管理/参照路由（经 `accounts.Service`）；`cmd/server/bootstrap/admin_bootstrap.go` 构造。
- 下游：`accounts.Store` 实现、`CreditPort`（billing 的注册赠送）、`GroupPort`（`access/modelaccess` 的分组）、`AuditPort`、`auth`（用户名/邮箱/显示名/密码规则）、`kernel`、`model`。
- 02 边：`identity ⇄ billing`（注册赠送）、`identity → modelaccess/groups`（分组校验）、`identity → audit`；与 channeladmin 的唯一连接是 `AdminReferences` 里的渠道参照（应改由管理后台 surface 组合）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：整个文件是 identity 的管理端用例却住在 `channeladmin/accounts`，还反向使用 `channeladmin` 类型与 `channeladmin.RequireAdmin`；`AdminReferences` 把渠道目录掺进用户管理。绿地迁 `capability/identity` 的管理端，`AdminReferences` 拆成 `identity.Users` + `channeladmin.Directory.Channels` 两个只读查询在 surface 组合。
- 病灶：**最后管理员保护**依赖 `ActiveAdminCountExcluding` 的非事务读（315-347）与 `SaveUser` 分开，两个管理员并发互相降级/禁用可能都通过检查而变成 0 管理员；批量版本在 repo 事务里实现（`BulkDisableUsers`），单条更新/删除版本没有事务/CAS。绿地要把「至少保留一个可用管理员」做成 store 事务内条件（如带 advisory lock / 计数在同一事务），并统一单条与批量路径。❓ 需核对旧 `repository` 是否有额外锁。
- 病灶：`DeleteUser` 名为删除实为停用，且先删会话/文本增量再保存 disabled（若保存失败会话已清，用户仍 active 但被迫重登）；`UpdateUser` 改密时先 `DeleteUserAuthSessions` 再保存用户（若保存失败，旧密码仍有效但已强制登出）——补偿边界不严。绿地应把「改密+撤会话」放同一事务或顺序为先落 hash 再撤会话并接受短暂旧会话（或事务 outbox）。
- 病灶：单条禁用与批量禁用两套实现/两套审计文案（`user.disable` vs `user.bulk_disable`），`validateTransition` 与 repo 批量规则重复；绿地收敛成一条用例。
- 可复用内核：不能删除自己、不能删除/禁用最后一个管理员；有资金流水用户只能停用（保留主体）；改密/禁用即清全部会话；删除时清任务文本增量；创建时校验用户名/邮箱唯一并发放注册赠送；列表的余额/累计充消投影；参照数据「模型只列启用、显示名列全部」；批量 100 上限与三类错误语义；密码/邮箱校验委托 auth（72 字节等规则在 identity 内统一）。

## 5. 绿地重写落点（What if rewriting）

- 落点：**迁出 channeladmin**。`capability/identity` 的管理端用例/子包（users/admin），`store/` 走 identity 表；`billing/api` 提供注册赠送；分组校验走 `modelaccess/groups` 的 `api`；审计走 `audit.Recorder`。管理后台的「用户详情/参照」由 `modules/admin` 或 cmd 的 surface 聚合 identity + channeladmin + billing + task + assets 的只读 `api`。
- 必须保留：最后一管理员保护（必须事务化）；不能禁用/删除自己；有流水不物理删；改密/禁用清全部会话；批量 100、去重、三类错误；创建的唯一性与注册赠送；列表金额字段语义。
- 必须改变：位置归 identity；单条与批量统一为事务化 store 操作；清会话与改密的补偿顺序明确；`AdminReferences` 拆域；错误码化。
- 最小测试点：并发两个管理员互相禁用/降级只允许一个成功且至少留 1 个；删除自己/最后管理员拒绝；改密后所有旧会话失效且新密码可登录；批量 100/101、含不存在/含自己/含最后管理员；有流水用户删除后仍存在且 disabled；注册赠送只发一次。

## 6. 证据

- `backend/internal/channeladmin/accounts/service.go:17-53` — 用户列表与余额投影。
- `backend/internal/channeladmin/accounts/service.go:55-99` — 参照数据与渠道模型。
- `backend/internal/channeladmin/accounts/service.go:101-173` — 创建/更新与管理员保护。
- `backend/internal/channeladmin/accounts/service.go:175-256` — 删除=停用、批量停用与错误映射。
- `backend/internal/channeladmin/accounts/service.go:270-381` — 新用户准备、状态迁移、身份更新与分页。
- `backend/internal/channeladmin/accounts/service.go:383-391` — 分页边界。
- `backend/internal/channeladmin/accounts/ports.go:38-69` — 端口与 `Store` 契约。
- `backend/internal/channeladmin/platform_access.go:32-41` — 审计转接（metadata 脱敏）。
