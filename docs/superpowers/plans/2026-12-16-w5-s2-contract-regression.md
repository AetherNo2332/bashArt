# W5-6 — `s2-contracts` 12 条 P0 回归表与证据（2026-12-16）

- 基线与范围：PR17 分支 `feat/slice1-w1-billing-backfill`，W5 交付 commit 见 `git log`（基线 `20ab94f`）。
- 输入：`.s1-gap/s2-contracts.md` 的 P0-1..P0-12、P1-1..P1-5；W5 计划 `2026-12-16-w5-contracts-plan.md`；lead decisions R1–R6 在 plan §9。
- 判定：`已承载` / `W5 交付` / `**明确移出**`。W5 不改 S2 域代码；本表不是“没有 blocker”的主观结论，每行给 api 坐标 + 可执行检查名。
- **W5 exit ≠ S2 E2E 可跑**：P0-5 报价仍移出（`W5-X`），P1-3 worker claim grant 移出；S2 域本身（task/workbench/channeladmin/logicalmodel/generation/provider）尚未存在，需按本表的“S2-ADAPTER”事项接入。

## 1. 12 条 P0

| P0 | W5 后状态 | api 坐标（当前 PR17） | api-only fake consumer | 真实行为证据（SQLite / PG / capability） | 属性 / 接入注意 |
|---|---|---|---|---|---|
| P0-1 订单读模型 | **已承载**（W1） | `billingapi.OrderManager.Order(ctx,id)`；`billingapi.Order`（Status/Reserved/Actual/Refunded/ChargeLimit*/UncertainReason/UsageAvailable/usage/price snapshot） | `TestFakeConsumer_TaskSnapshotBilling` | W1 `TestBillingHTTP_OrderByIDOwnerOrAdmin`、`TestQuoteSnapshot_RoundTrips`、`TestSettle_RealSQLiteMovesBalanceAndRefundsDifference` | S2-ADAPTER：映射 `Billing{Status,Amount,Charged,Refunded}` = Order{Status, Reserved, Actual, Refunded}；`big.Int` 转 S2 数字 |
| P0-2 usage 分档结算 | **已承载**（W1） | `billingapi.SettleRequest{OrderID, InputTokens, OutputTokens, CachedTokens, CacheWriteTokens, ActualDurationMillis}`；`OrderManager.Settle(ctx, req)` | `TestFakeConsumer_TaskSettleSendsUsage` | `TestSettleUsage_ComputeTextTiers`、`TestSettleUsage_VideoUsesOutputOnly`、`TestSettleUsage_PerSecondAndFixed`、`TestSettle_RealSQLiteMovesBalanceAndRefundsDifference` | S2-ADAPTER：发送 usage，不发送金额；旧 `Settle(orderID, amount)` 必须改 |
| P0-3 ChargeLimit/差额/状态 | **已承载**（W1） | `billingapi.Order` `Actual/Refunded/ChargeLimit*/UsageAvailable`；`Settle`；`order/internal/logic.go` `PlanSettle`；`CanTransition` 拒绝 settled→refunded | `TestFakeConsumer_BillingChargeLimitAndDifference` | `TestSettle_CapsAtChargeLimitAndRefundsDifference`、`TestSettle_ActualBelowHoldReleasesDifference`、`TestSettle_AudioOverLimitRequiresReview`、`TestCanTransition_SettledToRefundedIsRefused` | S2-ADAPTER：差额已在 Settle 内退，不调 Refund；settled 仍读成功，Refunded 可 >0 |
| P0-4 完整价格快照 | **已承载**（W1） | `billingapi.ReserveRequest` / `Order` 的价格快照字段：BillingMode、ChargeLimit*、MultiplierBPS、PriceTierID/Version、UserGroup、PriceCurrency、CurrencyRateMicrocredits、VideoFormulaTokens、ReferenceVideoDurationMillis/Pixels、四档 token price、UnitPriceMicrocredits | `TestFakeConsumer_OrderPriceSnapshotComplete` | `TestQuoteSnapshot_RoundTrips`、`TestBillingHTTP_ReserveForwardsPriceSnapshot`、`TestSettleUsage_*` | S2-ADAPTER：Reserve 前由可信 Quote 填快照；HTTP reserve 仅 admin |
| P0-5 image/fixed/per_second/币种报价 | **明确移出 W5 → `W5-X`** | 缺：`billingapi.Quoter`/`QuoteRequest` 仅 text/video；`pricing` facade 方法 3/3；结算三模式已承载（`BillingMode`、`UnitPriceMicrocredits`、`PlanSettle`） | —（无；移出，不冒充） | 结算：`TestSettleUsage_PerSecondAndFixed`（已承载）；报价无 image 测试 | DECISION：S2 接入前必须补（负责人：lead，后续 W5-X）。W5 不碰 pricing；不得在 S2 自算价（违反唯一计价） |
| P0-6 Reserve + task 单事务 | **W5 交付** | `billingapi.ReserveRequest.Then func(tx.Tx) error`（billing store 的 `db.Atomic` 内 order+hold 写完末步执行；`tx` 是 `foundation/tx.Tx`）；`order.Command.Then` / `CommitNewThen` 既有；`Module.Reserve` 透传 | `TestFakeConsumer_ReserveJoinsCallerTransaction` | `TestReserveThen_CallbackRunsAfterOrderAndHoldInSameTx`、`TestReserveThen_CallbackFailureRollsBackOrderAndHold`、`TestReserveThen_ReplaySkipsCallback`、`TestReserveThen_ReserveFailureNeverRunsCallback`（真 SQLite 文件）；PG：`TestPG_Live_ReserveThenTransaction`（同事务可见、replay 不回调、失败全回滚、同 key 可重试） | W5 + S2-ADAPTER：callback 内 task store 用 `tx.Tx` 自行按方言 rebind 写 tasks/binding/idempotency；replay 不执行 Then，consumer 用闭包 `wrote` bool + 按幂等键回查/fingerprint；callback 错整体回滚（普通回调错映射 ErrStoreUnavailable） |
| P0-7 Restore | **已承载**（W1） | `billingapi.OrderManager.Restore(ctx, actorUserID, SettleRequest)`；`OrderManager.Restore` 仅 refunded→settled；`Order` | `TestFakeConsumer_RestoreRefundedOrder` | `TestRestore_RecomputesActualAndChargesAvailable`、`TestRestore_PerSecondNeedsDurationAndFixedUsesHold`、`TestRestore_ConcurrentTwiceChargesOnce`、`TestBillingHTTP_UsageSettleAndRestoreForwardUsageAndRequireAdmin` | S2-ADAPTER：仅管理员显式媒体恢复 `charge` 才调 Restore；`waive` 不调；已退款禁止自动二次扣费 |
| P0-8 控制 Grant | **W5 交付** | `identityapi.TargetAuthorizer.IssueControlGrant/VerifyControlGrant/RevokeControlGrant`；`AccessRequest` 增 `TargetID/OwnerUserID/Epoch/Capabilities`；`Grant`/`Claims`/`GrantRequest` 增绑定字段；`KV.Exists`；`workergrant` 新 kind `control_grant`（24h、可重复验、不耗 nonce）；`Revoke` 走 KV marker | `TestFakeConsumer_ControlGrantBoundToTargetEpoch` | `TestControlGrant_IssueVerifyRoundTrip`、`_RejectsCrossTargetEpochCapabilityOwner`、`_ExpiresAt24h`、`_VerifyIsRepeatable`、`_RevocationFailsClosed`、`_RevokeRequiresOwnerOrAdmin`、`_RejectsFutureIssuedToken`、`_IssueRequiresExistingAuthorize`、`_VerifyRechecksAccountStatus`、`_RotationKeysVerifyOldGrants`、`_WorkerGrantsStay5mAndOneShot` | W5 + S2-ADAPTER：S2 target kind 必须加入 `Deps.Scopes`；target owner/epoch resolver 由消费域适配器提供（identity 只认证/绑定，拒绝 Epoch<=0）；worker 5m claim grant 未改（P1-3 移出） |
| P0-9 audit 事务内 Writer | **已承载**（W4） | `auditapi.Recorder.AppendTx(ctx, tx.Tx, Entry)`；`foundation/audit.Sink`；`foundation/tx` | `TestFakeConsumer_AuditJoinsBusinessTx` | `TestAuditStore_InsertTxCommitsAndRollsBackWithCaller`、`TestAdminGrant_WritesAuditInSameTx`、`TestAdminGrant_AuditFailureRollsBack`、`TestPolicysettingsSet_WritesAudit`、`TestDeleteResources_WritesAuditInSameTx`、`TestSlice1_GovernanceAuditWiredThroughRealGraph` | S2-ADAPTER：S2 管理写在业务 tx 回调里调 `AppendTx`；同 tx 失败回滚；审计只覆盖 W4 R5 的 5 个 hook，其余 admin 写是 `AUDIT-1` debt |
| P0-10 S2 动态开关 | **W5 交付** | `policysettingsapi` 新增 `KeyWorkbenchImageEnabled` (`workbench.image.enabled`)、`KeyWorkbenchVideoEnabled` (`workbench.video.enabled`)、`KeyTaskExecutionTimeoutSeconds` (`task.execution_timeout_seconds`)、`KeyTaskMaxConcurrency` (`task.max_concurrency`)；构造期 `Deps.Keys` 注入（`assembly.s2SettingSpecs`） | `TestFakeConsumer_WorkbenchSwitchAccepted` | `TestSettings_S2CustomKeyDefinitionsAccepted`；assembly 真图 `TestSlice1_S2SettingsCatalogue`（seed：image/video=false、max_concurrency=8；timeout 无 default；越界/错类型拒绝；重 seed 不覆盖） | W5 + S2-ADAPTER：S2 在 assembly 构造期传入/使用 specs，消费方自己解码 bool/int 且 missing/非法 fail-closed；内置 7 条/W4 计数不变；`workbench.enabled` 既有键保留 |
| P0-11 assets owner 读资源 | **W5 交付** | `assetsapi.ResourceManager.Resource(ctx, userID, resourceID) (Resource, error)`；不存在/他人统一 `ErrNotFound`；空 ID → `ErrInvalidInput`；行存在=ready；`Resource` 含 Kind/StorageLocation/Probe 字段 | `TestFakeConsumer_OwnerReadsResource` | `TestResource_OwnerScopedRead`（真 SQLite）；PG：`TestPG_Live_AssetsOwnerReadAndPutBytes`（owner 读、foreign ErrNotFound） | W5 + S2-ADAPTER：workbench/task 引用校验调用 `Resource` 后自己比对 `Resource.Kind`；assets 不加 CheckReference；ready=行存在 |
| P0-12 assets 服务端字节入库/恢复登记 | **W5 交付** | `assetsapi.ResourceManager.PutBytes(ctx, UploadRequest, data []byte) (Resource,error)`；`UploadRequest` 既有字段（UserID/UploadKey/TotalSize/Kind；不新增字段）；object key 服务端派生（`req.ObjectKey` 或 `objects/<user>/<upload_key>`）；`ingest.Register(ctx, req, data)` 扩展（ingest.T 仍 3 方法） | `TestFakeConsumer_TaskRegistersResultThroughAssets` | `TestPutBytes_StoresObjectAndRegistersResource`、`_RefusesOverQuotaWithoutStoringBytes`、`_IsIdempotentOnUploadKey`、`_RejectsEmptyOrMismatchedSize`、`_PutFailureLeavesNoResource`、`_CommitFailureDeletesOrphanOrReturnsWinner`；PG：`TestPG_Live_AssetsOwnerReadAndPutBytes`（写入/used bytes/owner 读/幂等/配额拒不写行） | W5 + S2-ADAPTER：worker 结果登记/媒体恢复改用 `PutBytes`，不再直接 `objects.Put`；upload key 须稳定（如 `result:<taskID>:<index>`）；不做 provider 下载/`RegisterFromURL`/512MiB/24h/7d 暂存预算 |

## 2. 关键 P1（对账，不新增 W5 生产代码）

| P1 | 状态 | 结论 / 坐标 | 证据 |
|---|---|---|---|
| P1-1 ApplyRetryCap / CheckRetryEligibility | 读模型已承载；**billing 无同名方法** | S2 `task/retry` 自己按 Order 快照做 fail-closed：缺记录/`ChargeLimitSet=false`/refunded/超 `ChargeLimit` 均拒；`big.Int` 由 S2 适配 | `TestFakeConsumer_ApplyRetryCapFromOrderSnapshot`（api-only 判定）；`OrderManager.Order` |
| P1-2 Incident 证据 | 已承载（W1） | `billingapi.Incident` 有 `ResultPersistenceFailed`/`ProviderSucceeded`；refund 扫描排除 | `TestScan_IncidentExclusions` |
| P1-3 worker claim grant 形状 | **明确移出 W5** | 仍只有 run_lease（RunID，5m）与 task_grant（TaskID，5m、nonce 一次性）；control_grant 与 worker grant 分离。worker 级 claim token（WorkerID/Consumers）归 S2 worker 接入设计 | `TestControlGrant_WorkerGrantsStay5mAndOneShot`；S2 worker 接入另行设计 |
| P1-4 完成事务 + 素材目录写 | 部分已承载 / S2 编排 | `AssetCatalog.AddVersion/AddRepresentation` owner-scoped；跨域“task 完成 + asset/resource”仍由 S2 用 W5-3 `Then` + `PutBytes` + AddVersion 编排；不做跨域单事务 | `TestPin_AfterAddVersion`、`TestCatalog_OwnerScoped`、`TestPutBytes_*`、`TestReserveThen_*` |
| P1-5 媒体恢复/离线转存 | 部分已承载 / 移出 | `PutBytes` 提供登记缝；`Resource.StorageLocation`/offload 既有；staging TTL 512MiB/24h/7d 与媒体恢复状态机不在 S1/W5 | `TestOffload_*`、`TestPutBytes_*`；S2 后续 |

## 3. 可执行检查（W5-6 人工核对清单）

每项必须能跑出绿：

1. `go test ./assembly/contracttest -run '^TestFakeConsumer' -v` → 全 PASS；且 `TestFakeConsumer_ImportsOnlyCapabilityAPI` PASS（校验此包只 import capability api / foundation/tx / stdlib）。
2. `go test ./capability/identity -run '^TestControlGrant_' -count=1`、`go test ./capability/billing/store -run '^TestReserveThen_' -count=1`、`go test ./capability/assets/store -run '^(TestResource_|TestPutBytes_)' -count=1`、`go test ./capability/policysettings -run '^TestSettings_S2' -count=1` → 全 PASS。
3. `go test ./assembly -run 'TestSlice1_S2SettingsCatalogue|TestSlice1_SeedsPolicysettingsDefaults' -count=1` → PASS。
4. VM F3（`BASHART_TEST_PG_DSN`）：`go test -tags pg_live -p 1 ./assembly -run '^TestPG_Live' -count=1 -v` → 含 `TestPG_Live_ReserveThenTransaction`、`TestPG_Live_AssetsOwnerReadAndPutBytes` 在内全 PASS；`./capability/policysettings/store` 与 `./capability/assets/store` 的 `pg_live` 全 PASS。
5. 本表 12 行逐条检查：或有 api-only fake consumer（+真实证据），或“明确移出 + 原因 + 负责人”。当前仅 P0-5 移出（`W5-X`）；P1-3 移出。
6. `git diff --stat` 不含新的 S2 域目录（`capability/task|workbench|taskadapters|generation|...`）或新 S2 migration；W5 生产改动仅在既有 capability 接口/实现 + assembly 接线。
7. `go vet ./...`、`go run ./scripts/arch`（0 findings）；`gofmt -l` 干净。
8. `grep -R "objects.Put" assembly`：S2 假消费者无；assembly 既有仅头像适配/既有测试（W5 未让 S2 接触 Objects）。

## 4. 测试 / 文档 / 未完成事项

- **独立 review**：`.superpowers/sdd/slice1-w5/w5-review.md` → **PASS**（生产契约 0 Critical；3 个 Important 均针对 lead 新 PG 测试，已由 `3c68e16` 修复并由 reviewer 复核关闭：PG callback rows/rollback、首超限宽限语义、PG 测试文件波次命名）。
- **F3 证据**（final head `3c68e16`，PG17 VM）：本地 `go test ./...` + `go test -race ./...` + `go vet ./...` + `arch` 0（`.superpowers/sdd/slice1-w5/f3-local.log`）；VM full + race PASS（`f3-vm-final-full-race.log`）；VM `pg_live`：assembly **12/12**（含 `TestPG_Live_ReserveThenTransaction`、`TestPG_Live_AssetsOwnerReadAndPutBytes`；`f3-vm-pg-assembly-retry.log`）、policysettings store 3/3、assets store 1/1。
- **W5 已知未做**：P0-5 报价延后 `W5-X`；P1-3 worker claim grant；S2 接入 adapter（big.Int→数字、task store tx 写、target owner/epoch resolver、wrote/fingerprint replay 判法、PutBytes 结果登记替换 objects.Put）。W4 debts `AUDIT-1`、`DEBT-W4-NOTIFY-RETRY`、`W4-M1/M2/M3` 已在后续债务收口中关闭（见 `2026-12-16-w4-debt-register.md` §3；PR17 @ `4c83086`，VM full/race + PG live assembly 15/15）；仅 topup/referral seed 仍等产品值，storage grant、T2.6 等仍在。
- **结论**：W5 的 12 条 P0 中 6 条已承载、5 条 W5 交付、1 条（P0-5）明确移出。W5 可完成 F3 + review 后把 PR17 转 ready / 进入 S2 接入评估；S2 接入前必须先做 `W5-X` 报价与 S2 adapter 事项。

## 5. F3 / review 后的状态

- **W5 exit：PASS**。W5 review PASS；F3 全绿；PR17 仍为 draft（lead 未擅自转 ready）。
- 未阻塞的 follow-up（S2 接入前置）：fake consumer 的错误分类（过期/配额用 fake 近似）、`retryCapDecision` 未建模 `Reserved>0`/UserID、Verify 不再复查 `Deps.Scopes`、`PutBytes` 对 `req.ObjectKey`/`UploadKey` 无形状校验（HTTP 不暴露 objectKey，S2 必须服务端派生）；这些记为 S2-ADAPTER 注意，不是 S1 缺陷。
