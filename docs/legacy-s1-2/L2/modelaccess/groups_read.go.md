# `groups_read.go`

> 域：modelaccess · 角色：用户分组默认种子、快照缓存、访问上下文与定价接口 · 迁移判断：保留并重写 · 代码量：约 294 行

## 1. 角色（承担什么）
旧分组域的读/访问核心：常量（倍率上限、币种积分上限、默认 USD/CNY 种子、缓存 TTL）；`UserGroupView/Request/PublicUserGroup` 类型；`EnsureDefaultUserGroup` 种子；30 秒进程内快照 `userGroupSnapshot`（组 + 渠道绑定 + 覆盖项）；`resolvedUserGroup`（缺失时自动补 default，否则失败关闭）；`AccessForUser`/`UserAccess`/`SystemAccess`；`GroupAccess` 的 `AllowsChannel/RequireChannel/Pricing`；公共分组展示、`RequireExistingUserGroup`、`RequireUserChannelAccess`。

## 2. 业务逻辑（可验证的事实）
- ✅ 常量（`groups_read.go:13-20`）：`userGroupCacheTTL=30s`；`maxUserGroupRatioBPS=1_000_000`（100 倍；BBP 单位 10000=1x）；`maxPointsPerCurrency=1_000_000 × billing.CreditScale`（每货币最多 100 万积分）；`maxUserGroupOverrides=500`；`DefaultPointsPerUSDSeed=7×CreditScale`；`DefaultPointsPerCNYSeed=1×CreditScale`；`DefaultUserGroupCode="default"`（`model`）。
- ✅ 归一/存储（`:57-72`）：`NormalizeUserGroupCode`：去空白、小写、空→`default`；`storedUserGroupCode`：default 存空串（兼容历史 `users.user_group=''`）。
- ✅ 默认分组种子（`:74-96`）：`EnsureDefaultUserGroup`：存在即返回；不存在则创建 `{Code:default, Name:"默认分组", BadgeStyle:none, RatioBasisPoints:10000, PointsPerUSD:7 credits, PointsPerCNY:1 credit, AllChannels:true, ModelOverridesJSON:"[]"}`；写库后清缓存。幂等（按 code）。
- ✅ 快照缓存（`:107-150`）：`userGroupSnapshot` 读 `UserGroups()` + `UserGroupChannels()`，解码覆盖项（非法 JSON → “用户分组模型倍率配置格式无效”）；组按 code/ID 索引，绑定挂到组；TTL 30 秒；`Invalidate()`（`:98-105`）清空。
- ✅ 解析（`:166-191`）：默认组缺失 → 尝试 `EnsureDefaultUserGroup` 后重读；仍缺失 → `403“当前账号分组配置无效，请联系管理员”`（**不回退默认分组**）；非默认组缺失同样 403（注释：删除前必须清空用户，所以只会是配置损坏）。
- ✅ 访问上下文（`:193-231`）：
  - `AccessForUser(user)`：nil → Unauthorized；`ResolvedUserGroup(user.UserGroup)`；`bypassVisibility = user.Role == admin`（**管理员只绕过可见性，价格仍按自己分组**）。
  - `UserAccess(userID)`：空 ID → Unauthorized；用户不存在 → Unauthorized；否则 `AccessForUser`。
  - `SystemAccess()`：默认分组 + `bypassVisibility=true`；仅用于不面向具体用户的内部能力探测，**不能用于账单**（注释）。
  - `AllowsChannel`：nil/无组 → false；bypass 或 `AllChannels` → true；否则 `group.channels[去空白 ID]`。
  - `RequireChannel`：不允许 → `kernel.ModelCatalogMismatch`“当前账号分组无权使用该模型，请刷新后重新选择”。
- ✅ 定价（`:257-275`）：`GroupAccess.Pricing(currency, modelKeys...)`：
  - nil/无组 → “缺少用户分组上下文”；
  - 先 `billing.NormalizePriceCurrency(currency)` 校验（保留“先校验币种再看覆盖项”的顺序）；
  - 按 modelKeys 顺序找第一个命中的 `ModelOverrides`（空白 key 跳过）；
  - 调 `billing.GroupPricing(GroupPricingFacts{Code, RatioBasisPoints, PointsPerUSD, PointsPerCNY}, currency, override)`。
- 其他：`PublicUserGroupFor(user)` 返回会话展示信息（code/name/badge/ratio），分组缺失返回 nil 不阻断登录（`:279-288`）；`RequireExistingUserGroup(code)` 校验存在并返回应写 `users.user_group` 的值（default→`""`，不存在→BadAuthRequest，`:290-309`）；`RequireUserChannelAccess`（`:311-317`）。

## 3. 连接（谁用它 / 它用什么）
- 上游：`bootstrap/access_groups.go`（`NewGroupService`）；`bootstrap/prepare.go:197`（启动 `EnsureDefaultUserGroup`）；`handler/admin_user_group_routes.go`（经旧 Host Raw 端口：`AdminUserGroupsRaw` 等——实际由旧 `service` 包装）；`modelaccess` 的 `AccessProjector`/`UserAccessFromStore`；`auth.go:117`（`PublicUserGroupFor`）；`channeladmin` 分配用户分组时调用 `RequireExistingUserGroup`（推断，经旧宿主）。
- 下游：`GroupStore`（User/UserGroups/UserGroupByCode/UserGroupChannels/UserGroupCounts/Save/Delete/SystemChannelsByIDs）、`GroupHost`（仅 admin/audit 路径）、`billing`（`GroupPricing`/`NormalizePriceCurrency`/`CreditScale`）、`model.UserGroup`、`kernel`。
- 跨域边：`group` 需读 `channeladmin` 的系统渠道列表（分组绑定校验）；`billing` 拥有倍率/币种乘积；`identity` 拥有用户与角色；`logicalmodel/routing` 消费 `GroupPolicy/GroupGrant`。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可复用内核：默认分组种子与不可删；default 存空串的兼容；缺组失败关闭（不悄悄回退 default，只有 default 自身可自动补种）；管理员只旁路可见性不旁路价格；`SystemAccess` 只做能力探测不用于账单；币种校验先于覆盖项；按 modelKeys 顺序匹配覆盖；非法覆盖 JSON 报错；公共分组查询不阻断登录。
- 反面 1：**进程内 30s 快照缓存**（`userGroupSnapshot`）在 `GroupService` 上；管理写后 `Invalidate()` 只清当前实例，多实例下其他实例最长 30s 用旧分组（权限/倍率滞后！）。绿地把分组快照放 DB/Redis，或至少用共享版本失效；安全相关（可见性/价格）不应依赖单实例内存。
- 反面 2：`GroupAccess` 提供 `AllowsChannel/Pricing` 闭包给 `logicalmodel.Access`；`UserAccess` 每次访问查用户+组快照；`Pricing` 返回 `billing.Pricing` 让逻辑模型直接算钱——跨域边界重叠。
- 反面 3：`SystemAccess` 用默认分组定价、绕过可见性；“不能用于账单”只靠注释，没有类型/调用约束，存在误用风险。
- 反面 4：管理读（`AdminUserGroups`）在 `groups_admin.go` 走 `GroupStore` 全量加载，与缓存路径两份读逻辑。
- 反面 5：`GroupService` 依赖 `GroupHost`（RequireAdmin/AppendAdminAuditRaw）和具体 `GroupStore`，`NewGroupService(store, host)` 非泛型依赖注入；绿地 group 子包用窄端口 + `module` 注入。

## 5. 绿地重写落点（What if rewriting）
- 落点：`capability/logicalmodel/group/`：`group.go` 门面（`Create/Update/Delete/Get/List/Policy/EffectiveMultiplier/ConvertPrice/UpdateChannels` 等，≤3 导出方法按 G1 约束需收敛）+ `internal/` 纯规则（归一/校验/默认种子/倍率选择/可见性判定）；`store/` 持久化分组/渠道绑定/用户计数；多实例一致性由 DB/Redis；`api` 定义 `UserGroup/GroupPolicy/GroupGrant`。
- 要保留的语义：全部常量与上限；默认组种子值；default→空串存储；缺组 403 不回退；admin 旁路仅可见性；SystemAccess 的用途限制；币种先校验；覆盖匹配顺序；`PublicUserGroup` 字段。
- 必须改变的做法：删除进程内 30s 权限缓存或改为共享缓存+版本；不返回 `billing.Pricing` 给逻辑模型（由 `billing.Quoter` 用 `GroupPolicy` 计算）；不把用户/角色读取放进 group 之外再传闭包。
- 最小测试点：default 缺席自动种子/不可删；缺组 403；admin 可见全部但倍率按本组；AllChannels/绑定列表；覆盖按 modelKeys 优先；币种非法拒绝；多实例管理写后可见性/倍率即时一致；默认种子值（10000/7/1）断言。

## 6. 证据
- `backend/internal/access/modelaccess/groups_read.go:13-20` — 常量。
- `backend/internal/access/modelaccess/groups_read.go:57-96` — 归一/存储与默认种子。
- `backend/internal/access/modelaccess/groups_read.go:107-191` — 快照缓存与缺组失败关闭。
- `backend/internal/access/modelaccess/groups_read.go:193-275` — 访问上下文、可见性、定价。
- `backend/internal/access/modelaccess/groups_read.go:279-317` — 公共展示与校验 helper。
- `backend/cmd/server/bootstrap/prepare.go:197` — 启动时补种默认分组。
- `PR13 docs/greenfield/04-slice2-w1bc-spec.md` §1.2 — 分组倍率与默认不可删、币种/综合倍率。
