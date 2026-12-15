# `admin_user_contract.go`

> 域：channeladmin · 角色：管理端用户/参照 DTO 与渠道类型别名（纯类型） · 迁移判断：收敛合并（DTO 归还各域） · 代码量：约 84 行

## 1. 角色（承担什么）

纯类型文件：把渠道相关类型导出别名（`ChannelRequest = ChannelInput`、`PublicModelChannel = PublicChannel`、`PublicChannelModelPrice = PublicChannelPrice`、`AdminChannelPage = ChannelPage`），并定义管理端用户管理 DTO：`CreateAdminUserRequest`、`UpdateUserRequest`、`BulkDisableUsersRequest/Result`、`AdminListQuery`、`AdminUserPage`、`AdminUser`（内嵌 `model.User` + 可用/预留/累计充值/累计消耗）、`AdminUserReference`、`AdminChannelReference`、`AdminReferenceData`。`accounts` 子包通过 type alias 直接复用这些类型。

## 2. 业务逻辑（可验证的事实）

- ✅ 别名（5-8）：`ChannelRequest=ChannelInput`、`PublicModelChannel=PublicChannel`、`PublicChannelModelPrice=PublicChannelPrice`、`AdminChannelPage=ChannelPage`——旧 handler 用这些名字绑定；绿地不需要。
- ✅ `CreateAdminUserRequest`（10-19）：`username/displayName/email/password/role/status/userGroup`；注释：`userGroup` 为空表示默认分组。
- ✅ `UpdateUserRequest`（21-31）：`displayName/email/password/role/status/isPromoter *bool/userGroup *string`；注释：`IsPromoter` 为 nil 表示不修改；`UserGroup` 为 nil 不修改、空串或 `"default"` 表示默认分组。
- ✅ `BulkDisableUsersRequest{UserIDs}`、`BulkDisableUsersResult{Users []model.User, DisabledCount int}`（33-40）。
- ✅ `AdminListQuery{Keyword, Status, Type, Group, Page, Limit}`（42-49）—— `Type` 承载角色过滤（`AdminUsers` 里转 `model.UserRole(query.Type)`），`Group` 小写；`AdminUserPage{Users, Total, Page, Limit}`（51-56）。
- ✅ `AdminUser`（58-65）：内嵌 `model.User` + `AvailableMicrocredits`、`ReservedMicrocredits`（来自 `CreditAccount`）+ 仅列表填充的 `RechargedMicrocredits`、`ConsumedMicrocredits`（来自 `UserCreditTotals`）。
- ✅ `AdminUserReference{ID, Username, DisplayName}`；`AdminChannelReference{ID, Name, Enabled, Models []string（仅启用）, ModelDisplayNames []string（全部）}`；`AdminReferenceData{Users, Channels}`（67-84）。
- ✅ 无独立业务规则，只有字段合同与「nil vs 空串」语义；真正的行为在 `accounts/service.go`。

## 3. 连接（谁用它 / 它用什么）

- 上游：`accounts/service.go` 直接使用（`CreateAdminUserRequest`、`UpdateUserRequest`、`AdminListQuery`、`AdminUser`、`AdminUserPage`、`AdminReferenceData`、`BulkDisableUsers*`）；旧 handler 的用户管理/参照数据路由。
- 下游（import）：`model`（`User`、`UserRole`、`UserStatus`）。
- 02 边：这些 DTO 属于 identity 的管理面；`accounts` 反向 import `channeladmin` 只是复用别名的权宜。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：用户管理 DTO 定义在 channeladmin、消费在 `channeladmin/accounts`（`accounts/ports.go:13-22` 全部 type alias）；`accounts` 为了用这些类型必须 import `channeladmin`，形成「用户管理是渠道管理的子包」的错觉。绿地：DTO 归 `capability/identity/api`（或 identity 的 `admin` 子包），`channeladmin` 不再拥有用户类型。
- 病灶：类型别名（`ChannelRequest` 等）是旧 handler 迁移期的兼容名，无业务含义；绿地删除。
- 病灶：`AdminUser` 直接嵌入 `model.User`（含 `Email` 等全部账号字段）；`PasswordHash` 是 `json:"-"`（`internal/model/models_identity.go:21`），故不会经 JSON 输出密码哈希，但管理端列表仍被绑死在持久化模型上；绿地管理端 DTO 显式列出字段，禁止嵌入持久化模型。
- 可复用内核：`*bool`/`*string` 的「nil=不修改」语义；`AdminUser` 的四个金额字段语义（可用/预留/累计充值/累计消耗）；`AdminChannelReference` 模型只列启用、显示名列全部；参照数据结构。

## 5. 绿地重写落点（What if rewriting）

- 落点：用户 DTO 移 `capability/identity`（管理端 surface 或 `api`）；`AdminReferenceData` 若要保留，作为管理后台的只读聚合（`identity` 出用户、`channeladmin` 出启用的渠道/模型参照，经各自 `api` 在 surface 组合）；`channeladmin` 只保留渠道/模型/价档类型（在 `api/contract.go`）。
- 必须保留：nil 不修改 vs 空串默认分组的语义；`AdminChannelReference` 的 Models 仅启用、显示名全量；金额四字段语义；`bulk disable` 结果含实际被停用用户列表与计数。
- 必须改变：DTO 归 identity；不嵌入 `model.User`；去别名。
- 最小测试点：JSON 序列化不泄漏 `passwordHash`；`UpdateUserRequest.UserGroup` nil/""/"default" 三态；`AdminUser` 金额投影。

## 6. 证据

- `backend/internal/channeladmin/admin_user_contract.go:5-8` — 渠道类型别名。
- `backend/internal/channeladmin/admin_user_contract.go:10-40` — 创建/更新/批量停用请求与结果。
- `backend/internal/channeladmin/admin_user_contract.go:42-65` — 列表查询与 `AdminUser` 投影。
- `backend/internal/channeladmin/admin_user_contract.go:67-84` — 参照数据 DTO。
- `backend/internal/channeladmin/accounts/ports.go:13-22` — `accounts` 复用别名。
- `backend/internal/channeladmin/accounts/service.go:17-52,101-130` — 使用这些 DTO 的用例。
