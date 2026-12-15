# `groups_ports.go`

> 域：modelaccess · 角色：GroupStore/GroupHost 依赖与 GroupService 壳、内存快照状态、GroupAccess 构造 · 迁移判断：仅作反例 · 代码量：约 107 行

## 1. 角色（承担什么）
定义旧分组服务的依赖形状与对象：`GroupStore`（9 方法：用户、组列表/按 ID/按 code、绑定、计数、系统渠道、保存、删除）、`GroupHost`（`RequireAdmin`、`AppendAdminAuditRaw`）；`GroupService{store, host, state userGroupState{mu, snapshot, at}}`；`NewGroupService`；`ready/requireAdmin/appendAudit`；`GroupAccess` 结构（userID/group/bypassVisibility）；`NewGroupAccess`（从已授权不可变快照构造）；`SelectionSnapshotAccess`（无 per-model override，admin bypass）。

## 2. 业务逻辑（可验证的事实）
- ✅ 错误（`:12-14`）：`ErrGroupsUnavailable`、`ErrGroupNotFound`、`ErrGroupInUse`。
- ✅ `GroupService` 构造（`:35-63`）：`store` 与 `host` 任一 nil（含 typed nil，`groupMissing` 用 reflect）→ `ErrGroupsUnavailable`；每次 `ready()` 重查；`requireAdmin` 先 ready 再 `host.RequireAdmin`；`appendAudit` 转 `host.AppendAdminAuditRaw`。
- ✅ 状态（`:74-84`）：`userGroupState{mu sync.RWMutex, snapshot *userGroupSnapshot, at time.Time}`；`userGroupSnapshot{byCode map[string]*resolvedUserGroup}`；`resolvedUserGroup` 内嵌 `model.UserGroup` + `channels map[string]bool` + `overrides map[string]UserGroupModelOverride`。
- ✅ `GroupAccess`（`:85-101`）：`userID`、`group *resolvedUserGroup`、`bypassVisibility bool`；`NewGroupAccess(userID, group, channels, overrides, bypass)` 把渠道/覆盖项转 map；**从已授权快照构造**，不查存储（注释：认证与组查找属 GroupService，不信任调用方输入）。
- ✅ `SelectionSnapshotAccess(userID, group, admin, channelIDs)`（`:110-114`）：`NewGroupAccess(..., overrides=nil, bypass=admin)`；注释：**legacy selection admission 故意不带 per-model 价格覆盖**（Agent 媒体选择准入）。
- `UserID()` 返回 userID；nil 安全。

## 3. 连接（谁用它 / 它用什么）
- 上游：`groups_admin.go`/`groups_read.go`（方法接收者）、`bootstrap/access_groups.go:9-14`（`NewGroupService(accessstore.New(repo), channeladmin.PlatformAccess{...})`）；`UserAccessFromStore` / `SelectionSnapshotAccess` 由 `canvas/agentadapter/agentmedia/models.go:42` 等调用。
- 下游：`model`、`time`、`sync`、`reflect`、`json`、`errors`；`accessstore`（实际 GroupStore 实现，`repository/accessstore`）。
- 跨域边：`GroupHost` 把 `channeladmin.PlatformAccess` 的 admin/audit 带进分组；`GroupAccess` 被 `model_access.go` 的 projector 转成 `logicalmodel.Access`。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可取：`GroupAccess` 从不可变授权快照构造、不信任调用方；`SelectionSnapshotAccess` 明确“legacy 准入不带覆盖项”；`ready` 防半配置；`GroupStore` 概念上把存储与策略分开。
- 反面 1：`GroupHost`（RequireAdmin + AppendAdminAuditRaw）是旧 Host 注入的缩影；分组域应经 `api.Deps` 的窄 `Audit`/admin 判定，不应接旧 channeladmin host。
- 反面 2：`GroupService` 自己持 `sync.RWMutex + snapshot + at`（30s 缓存）——**典型不可多实例的进程内权限/价格状态**；绿地状态落 DB/Redis（或共享缓存+版本）。
- 反面 3：`GroupStore` 9 方法混合用户/组/渠道/计数/写；`SystemChannelsByIDs` 让分组存储直接读 `channeladmin` 表；绿地应由 `channeladmin/api` 或 `group` 的窄端口查询渠道存在性，store 只管本域表。
- 反面 4：`SelectionSnapshotAccess` 是第二个访问构造入口，与 `AccessForUser`/`UserAccess` 的差异（无 overrides）只靠注释；绿地统一 `GroupGrant` 结构并显式字段（`Overrides: nil` 由调用场景决定）。
- 反面 5：`reflect` 判 typed nil（`groupMissing`）是动态依赖检查；绿地直接接口 nil 判断。

## 5. 绿地重写落点（What if rewriting）
- 落点：`capability/logicalmodel/group/`：`group.go` 门面 + `ports.go`（只导出 const/Err* 与窄接口）+ `internal/` 纯规则；`store/` 实现分组表与绑定；`api` 定义 `UserGroup/GroupPolicy/GroupGrant`；`module.go` 注入 `Audit`、`SystemChannelDirectory`（channeladmin api）、`Clock`。
- 要保留的语义：不可变访问快照构造（不信任入参）；legacy selection 不带 per-model override 的独立场景；Store/Host 缺失 fail-closed；`GroupGrant` 含 AllChannels/ChannelIDs/RatioBPS/Points/Overrides/Admin-bypass。
- 必须改变的做法：无 Host；无进程内 30s 权限快照；无 `reflect` 判空；`SystemChannelsByIDs` 不属 group store；不依赖 `logicalmodel.Access` 闭包。
- 最小测试点：缺依赖构造失败；`GroupGrant` 可见性/覆盖；legacy selection 无 override；两模块实例共享 store 的失效一致性；分组绑定只允许系统渠道。

## 6. 证据
- `backend/internal/access/modelaccess/groups_ports.go:12-72` — 错误、Store/Host、构造/就绪/审计。
- `backend/internal/access/modelaccess/groups_ports.go:74-114` — 内存快照状态、GroupAccess、SelectionSnapshotAccess。
- `backend/cmd/server/bootstrap/access_groups.go:9-14` — Host 与 Store 装配。
- `backend/internal/canvas/agentadapter/agentmedia/models.go:42` — `UserAccessFromStore` 调用。
