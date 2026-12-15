# `audit.go`

> 域：channeladmin · 角色：管理员审计事件构造（脱敏/截断）+ 管理端用户详情/账本/任务/审计查看 · 迁移判断：收敛合并（审计归 audit，查询归各域） · 代码量：约 147 行

## 1. 角色（承担什么）

两件事：① `AppendAdminAudit` / `NewAdminAuditEvent` —— 构造并写入管理员审计事件（metadata 经 `redact`、summary 截断 500 rune）；② `AdminUserDetail` / `AdminUserLedger` / `AdminUserTasks` / `AdminUserAuditEvents` —— 管理端「用户详情」聚合读：把 identity 用户、billing 账户/流水、task 任务、审计、assets 存储用量拼成一个 `AdminUserDetail`。它是 channeladmin 里越界最明显的「管理后台聚合层」。

## 2. 业务逻辑（可验证的事实）

- ✅ `AppendAdminAudit`（15-21）：委托 `NewAdminAuditEvent` 后 `repo.AppendAdminAudit`。**注意 `accounts/service.go` 不走这条**，而是走 `AuditPort`（`channeladmin.PlatformAccess.AppendAdminAuditRaw`）。
- ✅ `NewAdminAuditEvent(actor, action, targetType, targetID, summary, metadata)`（23-39）：`actor == nil` → 401「请先登录」；metadata 非 nil → `json.Marshal` → `redact.BodyString("application/json", data)`；`Summary = truncateRunes(redact.Text(trim(summary)), 500)`；`Action/TargetType/TargetID` trim；`ID = kernel.NewID()`；`ActorUserID = actor.ID`；`CreatedAt = time.Now()`。测试断言：501 rune 审 → 500；metadata 保留嵌套；nil actor 401 且不落库（`platform_access_test.go:61-118`）。
- ✅ `AppendAuditEvent(event)`（41-43）：`audit.WithAudit(context.Background(), s.repo, event)` —— 给旧 `audit.Event` 用的入口（无 ctx）。
- ✅ `AdminUserDetail(actor, userID)`（45-89）：`RequireAdmin`；依次 `repo.User` → `CreditAccount` → `AdminUserCounts` → `UserStorageUsage` → `UserStoredFileBytes` → `DailyUploadBytes(userID, time.Now().UTC().Format("2006-01-02"))`；要求 `deps.RuntimePolicy != nil && deps.StorageUsage != nil`（否则 500「管理端运行时依赖未配置」）；`RuntimePolicy()` 取 `policy.Resource`；`StorageUsage(userID, now, false)` 取容量；返回 `AdminUserDetail{User, Account, Counts, StorageUsage, StoredFileBytes, DailyUploadBytes, Quota, StorageCapacity}`。
- ✅ `AdminUserLedger(actor, userID, entryType, page, limit)`（91-115）：`RequireAdmin`；`repo.User(userID)` 必须存在（否则底层错误）；分页；`CreditAccount`；`CreditLedger(userID, entryType, limit, offset)`；**对每条流水的 `Note` 调 `deps.SanitizeTaskNote`**（非空时）再返回；返回 `WalletSummary{Account, Entries, Total, Page, Limit}`。
- ✅ `AdminUserTasks(actor, userID, page, limit)`（117-127）：`RequireAdmin`；用户存在；分页；`repo.AdminUserTasks(userID, limit, offset)`；返回 `{Tasks, Total, Page, Limit}`。
- ✅ `AdminUserAuditEvents(actor, userID, page, limit)`（129-139）：`RequireAdmin`；用户存在；分页；`repo.AdminAuditEvents("user", userID, limit, offset)`；返回 `{Events, Total, Page, Limit}`。
- ✅ `truncateRunes`（141-147）：按 rune 截断（非字节），避免中文切坏。
- ✅ 分页参数用 `normalizeAdminPage`（默认 1/20，最大 100）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`channels.go` / `presentation.go`（`audit.NewEvent` + `audit.WithAudit`，不是本文件入口）、`runtime_helpers.go`（另一套 runtime 审计）、`accounts/service.go` 的 `AuditPort`（经 `auditview.AuditAdapter` → `Service.AppendAdminAudit`）、`auditview/service.go`（`AdminUserDetail/Ledger/Tasks/AuditEvents` 经端口转发）、旧 handler 的用户详情/流水/任务/审计路由。
- 下游：`repository`（`User`、`CreditAccount`、`AdminUserCounts`、`UserStorageUsage`、`UserStoredFileBytes`、`DailyUploadBytes`、`CreditLedger`、`AdminUserTasks`、`AdminAuditEvents`、`AppendAdminAudit`）、`audit`、`redact`、`kernel`、`deps.RuntimePolicy/StorageUsage/SanitizeTaskNote`。
- 02 边：`channeladmin → identity`（用户）、`channeladmin → billing`（账户/账本）、`channeladmin → task`（任务列表）、`channeladmin → assets`（存储用量）、`channeladmin → platform`（RuntimePolicy）；旧仓全部经 `repository` 直连，绿地应经各域 `api` 或由各自 surface 提供。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：渠道管理包提供「用户详情/账本/任务/审计」的聚合读，直接 `repo` 查 10 张表、直接 import `repository`/`platform` 的 DTO，是 channeladmin 边界失控的主因之一（与 `accounts` 反向依赖互相强化）。绿地：用户详情聚合归 `identity`/管理后台 surface（消费各域 `api`），审计归 `capability/audit`，channeladmin 不参与。
- 病灶：审计事件构造有**两套**（本文件带 `redact` + 500 截断；`runtime_helpers.go:36-45` 不带）；`platform_access.go` 又复制转发。绿地把「构造+脱敏+截断」收进 `capability/audit` 一个实现（`Recorder`），其它域只提交业务字段。
- 病灶：用户详情要 `deps.RuntimePolicy/StorageUsage` 两个函数字段，缺失时才 500；`DailyUploadBytes` 用 UTC 日期字符串 `2006-01-02` 计算「今日」上限，依赖时区约定（UTC 日，见圣经 `02` 的 `UTC 日上传余量`）；绿地的 policy/用量读取应由 assets 域提供（圣经把上传配额归 assets）。
- 病灶：`AdminUserLedger` 对 Note 的脱敏依赖可空 deps（nil 就跳过 sanitize），失败开放；绿地把脱敏内置于输出投影。
- 可复用内核：`redact.BodyString` + `redact.Text` 后按 rune 截 500；审计事件字段（actor/action/targetType/targetID/summary/metadata/createdAt）；用户详情的字段组合（用户+账户+计数+存储用量+运行时配额+容量）；账本 note 脱敏；UTC 日上传量；分页 1/20/100。

## 5. 绿地重写落点（What if rewriting）

- 落点：审计归 `capability/audit`（`Recorder.Record`，内部做 redact/截断）；用户详情/账本/任务/审计查询分别归 `capability/identity`、`billing`、`task`、`audit` 的管理端 `surface/http` 或一个 `modules/admin` 读侧聚合（消费各域 `api`）；channeladmin 只保留渠道/模型/价档/调用日志的审计写入调用。
- 必须保留：审计脱敏、summary 500 rune、metadata JSON；401/403；`AdminUserLedger` 的 note 脱敏；分页边界；UTC 日上传统计口径。
- 必须改变：不在 channeladmin 里聚合用户/账本/任务/存储；审计构造统一到 audit；所有 `deps` 可空函数去掉。
- 最小测试点：审计 summary 截断、metadata 脱敏；nil actor 401；分页；账本 note 脱敏；用户详情缺依赖构造期失败（而非运行期 500）。

## 6. 证据

- `backend/internal/channeladmin/audit.go:15-43` — 审计入口与事件构造（脱敏/截断）。
- `backend/internal/channeladmin/audit.go:45-115` — 用户详情、账本聚合读。
- `backend/internal/channeladmin/audit.go:117-147` — 任务/审计分页与 rune 截断。
- `backend/internal/channeladmin/platform_access_test.go:61-118` — 审计截断/脱敏/nil actor 断言。
- `backend/internal/channeladmin/accounts/service.go:258-268` — 另一条审计入口（raw metadata）。
- `backend/internal/channeladmin/runtime_helpers.go:36-45` — runtime 侧无脱敏审计构造（对照）。
