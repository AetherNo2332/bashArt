# `groups_admin.go`

> 域：modelaccess · 角色：用户分组管理用例（列表/创建/更新/删除） · 迁移判断：保留并重写 · 代码量：约 141 行

## 1. 角色（承担什么）
管理员分组的 CRUD 编排：`AdminUserGroups` 列表（组 + 渠道绑定 + 覆盖项 + 用户数 + `IsDefault`）；`CreateUserGroup`（code 正则/唯一、写库、清缓存、审计）；`UpdateUserGroup`（code 不可改）；`DeleteUserGroup`（默认组不可删、仍有用户拒删、审计）；`adminUserGroupView` 回读。

## 2. 业务逻辑（可验证的事实）
- ✅ code 规则（`groups_admin.go:13,60-68`）：`^[a-z0-9][a-z0-9_-]{0,39}$`（1–40 位小写字母/数字/下划线/连字符，首字符字母数字）；先转小写去空白；`UserGroupByCode` 命中 → “分组编码已存在”；其他错误向上；创建 `ID=kernel.NewID()`。
- ✅ 列表（`:15-54`）：`RequireAdmin`；读 `UserGroups()` + `UserGroupChannels()` + `UserGroupCounts()`；渠道按 `GroupID` 聚合并保序；**用户数**：`entry.Code == group.Code` **或**（`group.Code=="default" && entry.Code==""`）的计数相加（空编码历史用户归 default）；`IsDefault = code=="default"`；无绑定时 `ChannelIDs=[]`；覆盖项 `decodeUserGroupOverrides` 失败则整列表报错。
- ✅ 创建（`:56-82`）：`RequireAdmin` → code 校验/唯一 → `applyUserGroupRequest` 填字段与渠道 → `SaveUserGroupWithChannels(group, channelIDs, true)` → `Invalidate()` → 审计 `user_group.create`（metadata 见 `groups_validation.go`）→ `adminUserGroupView`。**保存成功后才审计，审计失败返回错误但已创建**。
- ✅ 更新（`:84-110`）：`RequireAdmin` → 按 id 取组（不存在 → 404 “用户分组不存在”）→ 若请求带 code 且与现有不同 → “分组编码创建后不能修改”；`applyUserGroupRequest`（不改 code）→ `SaveUserGroupWithChannels(group, channelIDs, false)` → `Invalidate()` → 审计 `user_group.update` → 回读。
- ✅ 删除（`:112-134`）：`RequireAdmin` → 取组（404）→ `code=="default"` → “默认分组不能删除”；`DeleteUserGroup(id, code)`：存储事务内检查该 code 用户数>0 → `ErrGroupInUse` → “分组下仍有用户，请先把用户调整到其他分组”；成功后 `Invalidate()` → 审计 `user_group.delete`（metadata code）。**删除审计在删除提交之后**（失败无法回滚）；删除与审计也未同事务。
- ✅ `adminUserGroupView`（`:136-147`）：重新调 `AdminUserGroups` 后按 ID 找；找不到 404。创建/更新返回值是整表重读，不是刚写对象。

## 3. 连接（谁用它 / 它用什么）
- 上游：旧 `service`/Host 的 `AdminUserGroupsRaw/CreateUserGroupRaw/UpdateUserGroupRaw/DeleteUserGroup`（`handler/admin_user_group_routes.go:13-75`、`handler/step14_ports.go:100-105`）；`bootstrap` 装配 `GroupService` 后注入旧 service 别名（`service/aliases_types.go:350-352`）。
- 下游：`GroupStore`（UserGroups/UserGroupByCode/UserGroupChannels/UserGroupCounts/SaveUserGroupWithChannels/DeleteUserGroup）、`GroupHost.RequireAdmin`、`appendAudit`、`kernel.BadAuthRequest/NotFound/NewID`、`model.UserGroup`。
- 跨域边：用户数读取 `users.user_group`（`identity` 的 users 表）——分组与身份共享用户归属；渠道绑定属 `channeladmin` 系统渠道；审计走 `audit`。绿地 `group` 管理用例经 store 事务完成，审计同事务/outbox。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可复用内核：code 不可变 + 唯一；default 不可删；有用户不可删（且空 code 历史用户算 default 计数）；创建/更新/删除后失效缓存；默认组 `IsDefault` 与用户数合并规则；删除 metadata 记 code；创建/更新用同一校验。
- 反面 1：**管理写与审计不同事务**（创建/更新保存后审计、删除后审计）：审计失败/进程崩溃会缺审计或“报错但已生效”；绿地应把审计与写同事务（或 outbox），并保证幂等。
- 反面 2：`CreateUserGroup` 的 code 唯一检查与插入非原子（先查后插，并发可能撞唯一索引；旧 store 依赖 DB 唯一约束）；绿地依赖 DB 唯一约束并把冲突映射为稳定错误，不靠预查。
- 反面 3：删除只按 code 查用户数（`DeleteUserGroup`），与 `user_group` 为空/default 的历史用户关系需要 store 保证；若遗漏，删除后用户变“无效分组”403——绿地在 store 事务内以同一归一化规则（空串=default）检查。
- 反面 4：`adminUserGroupView` 整表重读（N+1 式读全量 + counts），小数据可接受但应返回单对象；`Invalidate()` 只清当前实例缓存（多实例滞后，见 `groups_read.go`）。
- 反面 5：`RequireAdmin`/`kernel`/`NotFound` HTTP 语义混在领域用例。

## 5. 绿地重写落点（What if rewriting）
- 落点：`capability/logicalmodel/module.go` 的分组管理用例（`Create/Update/Delete/List/UpdateChannels`）+ `group/internal/validate`；`store/` 实现分组写事务、唯一约束、删除前用户计数（空串归 default）、审计同事务；`surface/http` 管理路由。
- 要保留的语义：code 规则/不可改/唯一；default 不可删；在用不可删；用户数合并空编码；写后失效（共享）；审计动作与 metadata；返回视图（IsDefault/ChannelIDs/Overrides/UserCount）。
- 必须改变的做法：删除 `GroupHost`/RequireAdmin 在领域调用；审计与写同事务；并发唯一用 DB 约束；缓存共享失效；错误 typed（404/冲突/校验）。
- 最小测试点：code 正则与唯一冲突（并发）；更新改 code 拒绝；删 default 拒绝；有用户（含空编码 default 用户）拒绝；删除后组消失；审计与写同事务回滚；列表用户数/default 归类；多实例写后读取一致。

## 6. 证据
- `backend/internal/access/modelaccess/groups_admin.go:13-82` — code 规则、列表、创建。
- `backend/internal/access/modelaccess/groups_admin.go:84-134` — 更新/删除/用户数与审计。
- `backend/internal/repository/repository_user_groups.go:44-99` — 组+渠道绑定事务、删除前计数。
- `backend/internal/handler/admin_user_group_routes.go:13-75` — HTTP 管理入口（经旧 service）。
- `backend/internal/access/modelaccess/groups_read.go:98-105` — `Invalidate` 仅本实例。
