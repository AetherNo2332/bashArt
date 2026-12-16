# W4 债务清单（截至 2026-12-16，W5 后重核）

> 基线：PR17 分支 `feat/slice1-w1-billing-backfill` @ `5465a83`（W5 完成）。来源：W4 plan §7/§9 lead decisions、`w4-review.md` §3–§4、README/docs 已知债务、当前代码复核。以下只列 **W4 自身**未关闭项；W1/W2/W3/W5 债务在各自报告/回归表（例如 `W5-X` 报价、`T2.6`、`allow_user_s3`、`storage` grant 等不在本表）。
>
> 状态：`OPEN` 未做 / `BLOCKED` 等外部输入 / `ACCEPTED` 已接受不修（写明理由）/ `FIXED` 已关闭。
>
> **收口状态（2026-12-16）**：`AUDIT-1`、`DEBT-W4-NOTIFY-RETRY`、`W4-M1/M2/M3` 均已修复并通过本地 + VM PG17 live；仅 `SEED-1` 仍 `BLOCKED`（等产品值）。§1 保留为修复前的根因/证据记录，状态以 §0 与 §3 为准。

## 0. 一页结论

| ID | 事项 | 状态 | 是否挡 S2 接入 | 预计 |
|---|---|---|---|---:|
| **AUDIT-1** | 7 个 admin-gated billing 写未接审计（+ 自动退款系统动作审计未定义） | **FIXED**（`2e1a4e7` / merge `b1d85b4`；PG `dbabb6d`） | — | 已关 |
| **DEBT-W4-NOTIFY-RETRY** | `billing_notify_retry` job 未调度；`payment_notifications` 无 inbox 读写/public 入口 | **FIXED**（`4c83086`；migration `00014_billing.sql`；9 job；VM PG live PASS） | — | 已关 |
| **SEED-1（R2）** | `topup_products` / `referral_profiles` 默认种子未做 | BLOCKED（缺产品目录/返佣值） | 不挡 S2 | 0.5–1h（给值后） |
| **W4-M1-EMAIL-NIL** | `EmailAllowed` 在 `m.policy==nil` 时仍 return true（latent fail-open） | **FIXED**（`bab2d5f`） | — | 已关 |
| **W4-M2-DST** | `PaidOn` 业务日无真实 DST 日测试（只 FixedZone UTC+8） | **FIXED**（`bab2d5f`，`TestSQLite_PaidOnUsesConfiguredBusinessDayAcrossDST`） | — | 已关 |
| **W4-M3-LEASE-RELEASE** | 停机关闭时 lease release 用已取消 ctx，lease 残留至 TTL | **FIXED**（`bab2d5f`，`TestRedis_LeaseReleaseSurvivesCallerContextCancellation`） | — | 已关 |
| **W4-M5-RECONCILE-NOGATEWAY** | 无 provider 时 reconcile 每小时 fail-closed 失败/退避，需文档明示 | FIXED（docs/API 已写） | — | — |
| **W4-M6-POLICY-NEWID** | policysettings `Deps.NewID` 可选（nil→RequestID=entry id） | ACCEPTED | — | — |
| **W4-M7-PG-SEED-TEST** | PG governance 测试删 `allow_user_s3` seed 走 revision-0（SQLite 覆盖 seed 契约） | ACCEPTED | — | — |
| W4-M4 命名 / W4-I1 docs / W4-I2 本地真实图审计测试 | 已修 | FIXED（`5705c13`） | — | — |

**总计（不含已 ACCEPTED/FIXED）**：仅 **SEED-1**（等产品输入）。AUDIT-1、DEBT-W4-NOTIFY-RETRY 与 W4-M1/M2/M3 已关闭（见 §3）；无 Critical 正确性/安全缺陷。**S2 契约本身不依赖这些**。

---

## 1. 明细（按 AGENTS 债务口径）

### AUDIT-1 — admin-gated billing 写与自动退款审计覆盖不全

- **状态 / 归属**：OPEN；owner lead（billing/audit），可在 S2 前独立小批。
- **证据**：`capability/billing/module.go` 只在 `AdminResolve`（:319）、`CreateRedeemBatch`（:400）、`AdminGrant`（:436）调用 `m.audit.AppendTx`；`Reserve`（:179）、`MarkRunning`（:209）、`Settle`（:236）、`Refund`（:251）、`MarkUncertain`（:256）、`Restore`（:267）没有。W4 plan §9 R5 明确「其余 7 个 admin-gated billing 写（reserve/running/settle/usage_settle/restore/refund/uncertain）与自动退款审计记 `AUDIT-1`」。
- **根因**：W4 为控时间盒只承诺 PRD 点名的 5 个 hook（billing AdminGrant/AdminResolve/CreateRedeemBatch + policysettings.Set + assets.DeleteResources）；其余 admin 路由同批未接。
- **影响路径**：管理员通过 `/billing/orders` 做 running/settle/usage_settle/restore/refund/uncertain（以及 admin reserve）不留 audit 行；无法对“谁对哪张订单做了什么”追责；`auto-refund` 由 maintenance 系统动作触发，无系统 action/actor 约定，当前不写 admin audit（是“未定义”而非安全漏洞，需拍板）。
- **临时方案**：这 7 个写仍受 admin 鉴权、ledger/order 原子性保护；审计只覆盖 W4 的 3 个 billing admin 写 + 2 个其他域 hook。README/docs 已声明范围（不是全部 admin 写）。
- **硬/软门禁**：软门禁（不挡编译/S2 契约）；按 AGENTS「计费/退款硬门禁」审计属于应尽快补的治理项，S2 接入后若与 S2 管理写共享审计面会放大缺口。
- **退出条件**：7 个 admin-gated billing 写的成功/失败路径有同事务 audit（`Then` 或 `CommitTransitionThen` 机制）；审计失败回滚；非 admin/校验失败无幽灵审计；`TestAdmin*_WritesAuditInSameTx`/rollback 测试 + SQLite 真图；若接受自动退款审计，另立系统 actor/action 规范并测试。**注意**：W5 给 `ReserveRequest` 加了 `Then func(tx.Tx) error`（S2 task seam）；admin HTTP reserve 的 audit 需与 S2 callback 组合（不能覆盖丢回调），实现前先定组合方式（例如 module 内部审计 wrapper / 可叠加的 Then 链），不要改坏 W5-3。
- **验证**：`go test ./capability/billing/... ./assembly/...`；VM `pg_live` 的 governance 扩展；`arch` 0。
- **估算**：3–4h（含 `Reserve` audit 与 W5 `Then` 组合设计）；不含自动退款系统审计规范则可先 2.5h。

### DEBT-W4-NOTIFY-RETRY — payment notify durable inbox/retry 没接通

- **状态 / 归属**：OPEN；owner lead（billing/payment + W4 runtime），可单开 W4-6。
- **证据**：`assembly/maintenance.go:362` 注释明确 `billing_notify_retry` 不在 8 job 表里（`TestMaintenance_JobTableIsTheEightScheduledSweeps`）；非测试代码只有 `capability/billing/payment/internal/logic.go:56` `NotifyRetryInterval=15s`、`:115` `NextNotifyAttempt`、`MaxNotifyAttempts=20`；`migrations/00011_billing.sql:26-28` 有 `attempts/next_attempt_at/last_error` 列；全仓非测试没有 `payment_notifications` 的 INSERT/查询/公开重试方法，`HandleNotify` 不写 inbox。W4 plan §9 R1：本批不注册并记 `DEBT-W4-NOTIFY-RETRY`。
- **根因**：W1-D 只落了重试合同常量/纯 helper + 列，缺 inbox 持久化写入（何时写、幂等键/事件 ID）、store 查询/更新（attempt、next_attempt_at、last_error）、billing public retry 入口、调度 job。
- **影响路径**：支付回调的处理失败没有本地队列重试；可靠性依赖 provider at-least-once 重放。`payment_notifications` 表/列目前是“有 schema 无写入”。S2 不依赖它。
- **临时方案**：不注册 job、不宣称已调度；W1-D 的 referral 补偿同样依赖 provider 重放；README/docs 已写明 `DEBT-W4-NOTIFY-RETRY`。
- **硬/软门禁**：软（S2 契约不挡）；但任何“支付通知已可靠重试”的验收/对外宣称不得通过，直到本债关闭。
- **退出条件**：`HandleNotify` 在验签/幂等后落 durable inbox 行；`payment_notifications` 按 `next_attempt_at` 有界 claim + attempt 递增到 20 + 退避；成功后清/标终态、失败记录 last_error；billing module 暴露最小 retry 门面（当前 internal helper 不能被 assembly 直接调用）；`assembly/maintenance.go` 注册 `billing_notify_retry`（15s）并测试；真实 SQLite + VM PG live（并发/重复/回滚）；`TestMaintenance_*Notify*`。
- **估算**：3–4h（含 PG live）。**不建议**只 re-export helper 就号称已调度。

### SEED-1（原 W4-R2）— topup_products / referral_profiles 默认种子未做

- **状态 / 归属**：BLOCKED（缺产品目录与返佣比率）；owner lead + 产品。
- **证据**：`topup_products`/`referral_profiles` 表在 `migrations/00005_billing.sql`；非测试代码无 seed 方法/调用（grep 只有测试 INSERT）；W4 plan §9 R2：PRD 未给目录/比率、`legacy-s1-2` 无 billing 域依据，不编造数字；`TestSeedProducts` 不在 W4 exit。
- **根因**：这是产品数据决策，不是缺实现代码；没有可信默认值。
- **影响路径**：全新部署后无商品可买、无 referral profile 可绑定，需管理员通过现有写入面/后续 admin surface 建；`policysettings` 的种子（auto_refund 等）已 seed，不受影响。
- **临时方案**：不编造默认目录；文档/README 已说明待产品值；可由管理员/DB 手工初始化。
- **硬/软门禁**：软；产品给出目录后实现。
- **退出条件**：产品确认商品/返佣种子值；billing store 的幂等 seed（只插缺、不覆盖已有）；`TestSeedProducts`（真 SQLite，重跑幂等）；assembly 在启动 seed 且失败 fail-closed；VM PG live。
- **估算**：0.5–1h（拿到值后）。

### W4-M1-EMAIL-NIL — `EmailAllowed` nil-policy 分支 fail-open（latent）

- **状态 / 归属**：OPEN；lead（assembly/slice1.go）。**证据**：`assembly/slice1.go` `identityMail.EmailAllowed` 开头 `if m.policy == nil { return true, nil }`。当前 `BuildSlice1` 的 `wirePolicysettings` 永不返回 nil，`wireIdentity` 唯一调用方传 policy，所以无实际触发路径（W4 review M-1）。
- **问题/影响**：若未来装配错误传入 nil（比如测试/新 composition root），邮箱域白名单会静默放行，是 fail-open 的隐患。
- **退出条件**：nil 时返回错误（或至少 false + classified error），补一个小测试；跑 `go test ./assembly -run 'TestSlice1_EmailPolicy|EmailAllowed'`。
- **估算**：10min。**建议在 S2 前顺手清**。

### W4-M2-DST — `PaidOn` 业务日的 DST 覆盖只有 FixedZone UTC+8

- **状态 / 归属**：OPEN（**测试缺口，不是已知 bug**）；lead。
- **证据**：`capability/billing/store/billing_backfill_sqlite_test.go:473` `s.location = time.FixedZone("UTC+8", 8*60*60)`；`assembly/pg_live_billing_test.go:267` 同样 FixedZone；`store.go` 注释声称包含 DST transitions（`AddDate` + 9 位 UTC 界推断正确，但无真实 `time.LoadLocation` 的 23h/25h 日用例）。
- **影响**：对带 DST 时区（America/New_York 等）没有实跑证据；如果实现/时区加载回归，现测试不会红；`BASHART_TIMEZONE` 默认 Asia/Shanghai 无 DST，对当前默认无影响。
- **退出条件**：新增真实 `time.LoadLocation("America/New_York")` 的 SQLite 测试（spring-forward 23h / fall-back 25h 日的本地日界，含日首/日末亚秒）并保留 PG live 至少一个真实 Location；不要改查询使 UTC 混淆。`go test ./capability/billing/store -run PaidOn`。
- **估算**：20min。**建议 S2 前顺手清**（属 R4 的验收补强）。

### W4-M3-LEASE-RELEASE — 优雅停机时 lease release 用已取消 ctx，残留至 TTL

- **状态 / 归属**：OPEN（运维卫生）；lead（assembly/maintenance.go 或 infra/redis.go）。
- **证据**：`assembly/maintenance.go` 的 `attempt` 用运行上下文 `ctx`（非 `attemptCtx`）调用 `m.kv.Lease(ctx,...)`，`:215 release()` 使用 acquire 时捕获的 ctx；停机关闭时 `runCtx` 已取消，`cmd/server/infra/redis.go` 的 `TryAcquire` release 闭包把该 ctx 交给 `CompareAndDelete` → context canceled，release 失败（日志 `lease_release_failed`），lease 留在 Redis 直到 TTL（job lease TTL 1m–15m，最长 15m）。**注意**：attempt 限时超时路径没事（acquire ctx 未失效）；仅 shutdown 路径。
- **影响**：重启/滚动升级后新实例的同类 job 会被旧 lease 挡住最多 TTL（少跑几轮），系统最终自愈；不会重复执行。无数据错误。
- **退出条件**：release 使用 `context.WithoutCancel(ctx)` + 短超时（或 infra release 自带独立 ctx），并补 `TestMaintenanceRuntime_...` 的 shutdown lease release 用例；确认 attempt timeout/正常路径仍释放。也可选择记录为可接受运维行为（当前未接受）。
- **估算**：30min。**S2 前低优先**（不挡契约）；如果 W4 想干净收口可顺手做。

### 已关闭 / 已 ACCEPTED（不需再做）

- **W4-I1** docs 残留（PaidOn 新语义、已调度 job、旧 head）— FIXED（`5705c13`）。
- **W4-I2** 本地 SQLite assembly 真实 audit 正例/回滚覆盖缺口 — FIXED（`5705c13`，`TestSlice1_GovernanceAuditWiredThroughRealGraph`）。
- **W4-M4** 波次命名 `w4_integration_test.go` → `governance_wiring_test.go` — FIXED（`5705c13`）。
- **W4-M5** `billing_reconcile` 无 provider 每小时失败 — 文档已写明 fail-closed/退避（`docs/API.md` §3.3），无代码改动；接受。
- **W4-M6** `policysettings.Deps.NewID` 可选（nil→RequestID=entry id）；生产 wire 已传 newID，无实际影响 — ACCEPTED。
- **W4-M7** PG governance 测试删除 `allow_user_s3` seed 以走 revision-0 创建；seed 契约由 `TestSlice1_SeedsPolicysettingsDefaults`（SQLite）覆盖 — ACCEPTED。
- **W4-R8** Version 广播删除 — 已按决定执行（无订阅者）；**R9** Audit 必填 — 已执行；**R4** PaidOn 业务日 — 已执行（M2 是测试补强）。

---

## 2. 建议处理顺序（S2 接入前 → 后）

1. **S2 前的小清理批次（约 1h）**：W4-M1 + W4-M2 + W4-M3（三小项，低风险、可直接测；不改变 S2 契约）。可选顺手把 `W4-M6` 的注释说清。
2. **AUDIT-1（3–4h）**：S2 接入前把 7 个 admin-gated billing 写接审计；先定与 W5 `ReserveRequest.Then` 的组合方式（S2 callback 与 admin audit 不能互相覆盖）。这属计费治理硬门槛，建议在 S2 接入之前清掉；如用户接受可延后，则在 S2 接入评估里明确标注 `AUDIT-1` 仍未关。
3. **DEBT-W4-NOTIFY-RETRY（3–4h + VM PG）**：支付通知可靠重试的独立批（W4-6）；不挡 S2 契约，但挡“支付通知重试已上线”的宣称。
4. **SEED-1（等产品值）**：拿到 `topup_products` 与 `referral_profiles` 的目录/返佣值后，0.5–1h 补幂等 seed + 测试；在那之前不编造。
5. 其他已 accepted/W5-X（报价）和 T2.6 等不属本 W4 表；S2 接入前仍须先做 **W5-X（P0-5 报价）**（见 W5 回归表），与 W4 债务无关。

> 如果只清一项：**AUDIT-1**（治理硬门槛）；如果只做廉价清理：**W4-M1/M2/M3 三小项**；**DEBT-W4-NOTIFY-RETRY** 与 **SEED-1** 可独立后置。

---

## 3. W4 债务收口记录（2026-12-16）

| 项 | 处理 | 证据 |
|---|---|---|
| **W4-M1** | `EmailAllowed` nil policy 改 fail-closed（返回 `ClassUnavailable`）；新增内部测试 `TestIdentityMail_EmailAllowedRefusesNilPolicy` | commit `bab2d5f`（PR17） |
| **W4-M2** | 新增真实 `America/New_York` DST 日测试：spring-forward 23h（2026-03-08）与 fall-back 25h（2026-11-01），本地日首/日末亚秒边界 | 同上，`TestSQLite_PaidOnUsesConfiguredBusinessDayAcrossDST` PASS |
| **W4-M3** | `infra.Redis.TryAcquire` 的 release 改用 `context.WithoutCancel(ctx)` + 2s timeout；新增 `contextCheckingCommander` 测试证明 shutdown 取消后仍能释放 lease | 同上，`TestRedis_LeaseReleaseSurvivesCallerContextCancellation` PASS |
| **AUDIT-1** | `api.OrderManager` 8→**12** 方法（显式契约扩展）：新增 `AdminReserve` / `AdminMarkRunning` / `AdminSettle` / `AdminMarkUncertain`；`Restore` / `Refund` 加同事务 audit；6 个新 action：`billing.admin_reserve` / `billing.admin_running` / `billing.admin_usage_settle` / `billing.admin_restore` / `billing.admin_refund` / `billing.admin_uncertain`（+ 既有 `billing.admin_resolve`/`admin_grant`/`redeem_batch_create`）。HTTP 的 reserve/running/usage_settle/uncertain 改调 `Admin*` 并传 live admin actor；审计改在 `Then` 内、audit 失败整体回滚；`AdminReserve` 先跑 S2 `req.Then` 再 audit、replay 两者都不执行；`billing/api` 仍 40/12；`contracttest` 方法数 fixture 8→12。自动退款（system:auto-refund）仍非 admin audit；`Module.Refund` 空 actor 现 `ErrInvalidRequest`。 | lane commit `2e1a4e7`，merge `b1d85b4`；真实 SQLite `store/admin_order_audit_sqlite_test.go` + handler 测试；PG live `TestPG_Live_AdminOrderAuditSameTx`（`dbabb6d`，VM PASS：`PG_LIVE_ADMIN_ORDER_AUDIT_OK`）；本地 billing 全量 + `-race`、assembly 全量、full、arch 0、vet 0 |
| **DEBT-W4-NOTIFY-RETRY** | `migrations/00014_billing.sql` 加 `provider_order_id`；`api.Notification` 加 `Attempts/NextAttemptAt/LastError`；`api.Payments` +4 通知 inbox 方法（`NotificationAttempts` / `RecordNotificationFailure` / `DueNotifications` / `MarkNotificationProcessed`）；`payment.NextNotifyAttempt` 包装（payment 10/10 符号、3/3 方法）；`Module.HandleNotify` 可重试失败写 durable inbox；`Module.RetryPaymentNotifications`（15s×20，attempt/next/last_error，processed/exhausted）；maintenance 第 **9** job `billing_notify_retry`（15s/30s/lease 1m/backoff 5s）。不可重试六类不写 inbox；`ErrInsufficientCredits`/未知上游错误按可重试 fail-closed。 | lane commit `4c83086`；SQLite `store/notify_retry_sqlite_test.go`（6）+ `billing/notify_retry_test.go`（3）+ `assembly/maintenance_notify_test.go`（2）；PG live `TestPG_Live_NotifyRetry`、`TestPG_Live_NotifyRetryConcurrentSameEvent`（VM PASS：`PG_LIVE_NOTIFY_RETRY_OK` / `..._CONCURRENT_OK`）；VM `w4-debt-vm-final.log` |
| **SEED-1** | 仍 `BLOCKED`：没有可信产品目录/返佣值，不编造；拿到后按退出条件补 | — |

**最终验证（2026-12-16，PR17 head `4c83086`）**：本地 `go test ./...` + `go test -race ./...` + `go vet ./...` + `go run ./scripts/arch` 0；VM PG17 全量 `go test ./...` + `go test -race ./...` PASS；VM `pg_live` assembly **15/15**（新增 admin audit 1、notify 2）、policysettings store 3/3、assets store 1/1 PASS。日志 `.superpowers/sdd/slice1-w4/w4-debt-vm-final.log`。**W4 debts 除 SEED-1 外全部关闭**。
