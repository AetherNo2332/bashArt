# `groups_store_access.go`

> 域：modelaccess · 角色：按单次存储快照构造 GroupAccess（不缓存/不种子/不写） · 迁移判断：收敛合并 · 代码量：约 64 行

## 1. 角色（承担什么）
另一个分组访问构造入口：`SnapshotStore`（User/UserGroupByCode/UserGroupChannels）→ `UserAccessFromStore(store,userID)` 或 `SystemAccessFromStore(store)`，在**调用方拥有的事务/存储快照**上解析用户的分组与渠道，返回 `*GroupAccess`；不读缓存、不补种 default、不写。供 Agent 媒体选择/准入等需要“一次性快照读”的场景。

## 2. 业务逻辑（可验证的事实）
- ✅ `UserAccessFromStore`（`groups_store_access.go:18-33`）：store nil → `ErrGroupsUnavailable`；userID 去空白为空 → Unauthorized；`store.User(userID)`：`ErrGroupNotFound` 或 `(user==nil && err==nil)` → “账号不存在或已删除”；其他错误向上；按 `user.ID`、`user.UserGroup`、`isAdmin = (user.Role==admin)` 调 `accessFromStore`。
- ✅ `SystemAccessFromStore`（`:35-40`）：store nil → ErrGroupsUnavailable；`accessFromStore(store, "", "default", bypass=true)`。
- ✅ `accessFromStore`（`:42-69`）：
  - `UserGroupByCode(NormalizeUserGroupCode(code))`（空→default）；找不到或 nil → `403“当前账号分组配置无效，请联系管理员”`（**失败关闭，不回退 default**）；
  - 解码 `ModelOverridesJSON`（非法 → 错误向上）；
  - 仅当 `!group.AllChannels && !bypass` 才读 `UserGroupChannels()` 并收集该组渠道 ID（bypass 或全渠道时不读绑定，渠道列表为空）；
  - `NewGroupAccess(userID, *group, channels, overrides, bypass)`。
- 与 `GroupService` 路径的差异：不缓存（每次读 store）、不补种 default、不写；`SystemAccessFromStore` 也用 default 分组（bypass 可见性）。
- 注释（`:50-51`）：价格覆盖项属于目录/报价/账单快照；独立的 `SelectionSnapshotAccess` 合同刻意保留 legacy 准入规则（不带覆盖）。

## 3. 连接（谁用它 / 它用什么）
- 上游：`canvas/agentadapter/agentmedia/models.go:42`（`UserAccessFromStore(accessstore.New(h.repo), userID)`，在一次性快照里读）；推断还有 Agent 媒体选择准入。
- 下游：`SnapshotStore`（`accessstore` 实现，读 users/user_groups/user_group_channels）、`NewGroupAccess`、`NormalizeUserGroupCode`、`decodeUserGroupOverrides`、`kernel.Forbidden/Unauthorized`、`model`。
- 跨域边：用户（identity）+ 分组/绑定（group）+ 渠道（经 group 绑定）在一次快照内联查；绿地 `group` 提供读侧 `ResolveGrant(ctx, userID)`，`store` 负责同一事务快照；`identity` 提供 user 事实。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可复用内核：在调用方事务快照内解析成员/分组/绑定，避免 TOCTOU；失败关闭（缺组 403，不默认）；admin bypass；`AllChannels` 不读绑定表；覆盖项用于定价、selection 场景可不带。绿地应保留“同快照一致读”的语义。
- 反面 1：与 `GroupService.UserAccess` 形成**两套访问解析路径**（一个缓存 30s、一个读 store 快照），行为差异（缓存陈旧/是否种子/是否错误文案）需靠注释辨别；绿地只保留一条 `Resolve` 路径（带显式缓存/快照参数）。
- 反面 2：`GroupAccess` 里 `bypassVisibility` + `channels` 为空在 “AllChannels” 与 “bypass” 下含义不同但都允许全部，测试容易漏；绿地 `GroupGrant` 用 `AllChannels bool` 与 `AdminBypass bool` 分开。
- 反面 3：`SnapshotStore` 直接读 users 表（identity）和 user_group_channels（group）；跨界。绿地 group store 若要读用户分组编码，需 `identity/api` 或在本域维护投影（owner 确认 ❓）。
- 反面 4：`ErrGroupNotFound` 被同时用于“用户不存在”和“分组不存在”，错误来源靠上下文；绿地 store 错误分类应区分 not-found 实体。

## 5. 绿地重写落点（What if rewriting）
- 落点：`capability/logicalmodel/group` 读侧 `ResolveGrant(ctx, userID)`（或 `Policy`）+ `store` 在同一事务内读 user（经 `identity/api` 或 store 联读窄接口）、group、bindings；`api` 输出 `GroupGrant{Code, AllChannels, ChannelIDs, RatioBPS, Points, Overrides, AdminBypass}`。
- 要保留的语义：同快照一致读；缺用户/缺组失败关闭（无默认回退）；admin 旁路可见性；AllChannels 不读绑定；overrides 供定价，legacy selection 可显式不带。
- 必须改变的做法：只保留一条解析路径（不再 `UserAccess` vs `UserAccessFromStore` 两套）；`GroupGrant` 明确区分 admin bypass 与 all channels；不把 users 表读散在 group store（经端口）。
- 最小测试点：事务快照内成员变更前后一致读；缺组 403；admin 全部渠道但倍率不变；AllChannels 不查绑定；`normalize` 空→default；禁用/不存在用户 Unauthorized。

## 6. 证据
- `backend/internal/access/modelaccess/groups_store_access.go:12-69` — SnapshotStore、两个入口、失败关闭与 bypass。
- `backend/internal/access/modelaccess/groups_read.go:193-231` — 另一条 `UserAccess/SystemAccess` 路径（对比）。
- `backend/internal/canvas/agentadapter/agentmedia/models.go:42` — 实际调用方。
- `backend/internal/access/modelaccess/groups_ports.go:110-114` — legacy selection 无覆盖项。
