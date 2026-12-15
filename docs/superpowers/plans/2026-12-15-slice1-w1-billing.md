# Slice 1 W1（billing 账实一致）详细施工计划 — 2026-12-15

> For agentic workers: REQUIRED SUB-SKILL: subagent-driven-development / executing-plans。每 Task 一个 fresh 实现子代理 + 独立 reviewer。
> 基线是 W0 完成后的 `F:\bashart\backend`（W0 的 22 文件改动已通过 4 份 review；别回退）。
> Spec：`docs/greenfield/01-slice-day0-and-w1a-spec.md` §4.5/§6；`docs/greenfield/00` 计费口径；`docs/legacy-s1-2/03-landing-playbook.md:86`；D2/D3/D5/D6 已确认；缺口底账 `.s1-gap/billing.md`。

**Goal:** 把 billing 从“只有纯函数/contracttest”修成：真实 usage 分档结算、ChargeLimit/差额/补扣正确、订单读模型可供 Snapshot、整笔退款 callers key 幂等、Restore admin-only、订单/流水同事务、支付回调校验/对账不崩、自动退款按旧仓条件、HTTP 钱包面补齐。

**Architecture:** 只在 `capability/billing/**` + 新 `migrations/00006_billing.sql` + `assembly/slice1.go` 内动。规则仍放 `<sub>/internal`，store 是唯一可开事务处。**G1 预算**：`billing/api` 目前 39/40 符号、12/12 interface、`api.Deps` 4/4 函数字段；pricing 9/10 符号、3/3 方法；order.T / wallet.T / payment.T 已 3/3 导出方法。**只允许新增 1 个顶层普通类型 `SettleRequest`（→40/40）**；不再加 interface / func 字段 / facade 导出方法。新能力用已有 DTO 字段或已有 interface 的新方法。

## 已锁语义（不得再改）

- **D2**：`token` → `actual=min(usage 算的钱, ChargeLimit)` 截断；`per_second` → 超限**报错**（交由上层转 uncertain）；`fixed` → 按订单金额。`refund=max(R−A,0)` 在 Settle 同一事务内退完、**计入 `RefundedMicrocredits` 并写 `order_refund` 流水**，订单保持 `settled`；token `supplement=max(A−R,0)` 从 available 补扣（不足→失败/uncertain）。**后续没有 `settled→refunded`**。
- **D6（方案 A）**：只做**整笔退**（`amount == R−A−F`）；`Refund` 带 caller `idempotencyKey`，reference=`order:<id>:refund:<key>`；同 key 同参 → 原结果，同 key 异参冲突，新 key 不可再退（remaining=0）。不做部分退款。`Restore` 仅 admin，按 usage 重算、从 available 扣并须足额；`refunded`→`settled`，`Refunded=R−A`、清 `refunded_at`。
- **D3**：`reserved`/`uncertain` 免 40m（但需 failed/cancelled 证据且无 media recovery/result_persistence_failed/providerSucceeded）；`running` 需 `updated_at` 满 40m。
- **D5**：支付运行面（通知重试 15s×20、关单、对账、导出、金额/币种/tradeNo 校验）归 S1；真实 `yingce.payment/v1` 插件仍延后。
- **legacy usage fail-closed**：新迁移 `usage_available` 默认 `false`；新订单 Reserve 时写 `true`（UsageAvailable 字段）；旧行 false → token `Settle` 不得当 0 成功，返回 usage 不可用错误。**不要 UPDATE 旧行为 0。**

## W1-A — `SettleRequest` + usage/价格快照 + token 分档结算（T1.1 + T1.2）

**Files**：`capability/billing/api/contract.go`；`migrations/00006_billing.sql`(new)；`capability/billing/store/store.go`(+ sqlite test)；`capability/billing/pricing/internal/logic.go`(+test)；`capability/billing/order/internal/logic.go`(+test)；`capability/billing/order/order.go`；`capability/billing/module.go`；`billing/api/contracttest/contracttest.go`。

**Interfaces（精确名字）**
- `api.SettleRequest`（唯一新增顶层类型）：`OrderID string`，`InputTokens, OutputTokens, CachedTokens, CacheWriteTokens int64`，`ActualDurationMillis int64`。
- `OrderManager.Settle(ctx, req SettleRequest) (Order,error)` 替换旧 `(ctx, orderID string, actual big.Int)`；`api.OrderManager` interface 仍在，方法与 `contracttest.contract_shape_is_stable` 的 `OrderManager` 方法数同步更新。
- `api.Order` 加字段（全部 non-pointer）：`BillingMode string`、`UsageAvailable bool`、4 个 token 数 + `ActualDurationMillis int64`、`RefundIdempotencyKey string`、`PriceTierID string`、`PriceTierVersion int64`、`UserGroup string`、`PriceCurrency string`、`CurrencyRateMicrocredits big.Int`、`VideoFormulaTokens int64`、`ReferenceVideoDurationMillis int64`、`ReferenceVideoPixels int64`、`InputTokenPriceMicrocredits`/`OutputTokenPriceMicrocredits`/`CachedTokenPriceMicrocredits`/`CacheWriteTokenPriceMicrocredits`/`UnitPriceMicrocredits big.Int`。
- `api.ReserveRequest` 加同套价格/模式字段（`BillingMode`, 5 个 price fields, `PriceTierID`, `PriceTierVersion`, `UserGroup`, `PriceCurrency`, `CurrencyRateMicrocredits`, `VideoFormulaTokens`, `ReferenceVideoDurationMillis`, `ReferenceVideoPixels`）。`BillingMode` 空 → `"token"`；`MultiplierBPS` 0 → 10000。
- `api.QuoteRequest` 加 4 个 token price fields；`QuoteText/QuoteVideo` 只在四档价任意非零时按档算，否则回退旧 `TokenMicrocredits` 平铺（旧 quote 测试不改数字）。
- 新迁移 `00006_billing.sql` 给 `billing_orders` 加列：`billing_mode TEXT NOT NULL DEFAULT 'token'`、`usage_available BOOLEAN NOT NULL DEFAULT FALSE`、`input_tokens/output_tokens/cached_tokens/cache_write_tokens/actual_duration_ms BIGINT NOT NULL DEFAULT 0`、`refund_idempotency_key TEXT NOT NULL DEFAULT ''`、`input_token_price_microcredits/output_token_price_microcredits/cached_token_price_microcredits/cache_write_token_price_microcredits/unit_price_microcredits BIGINT NOT NULL DEFAULT 0`、`price_tier_id TEXT NOT NULL DEFAULT ''`、`price_tier_version BIGINT NOT NULL DEFAULT 0`、`user_group TEXT NOT NULL DEFAULT 'default'`、`price_currency TEXT NOT NULL DEFAULT 'CNY'`、`currency_rate_microcredits BIGINT NOT NULL DEFAULT 0`、`video_formula_tokens BIGINT NOT NULL DEFAULT 0`、`reference_video_duration_ms BIGINT NOT NULL DEFAULT 0`、`reference_video_pixels BIGINT NOT NULL DEFAULT 0`。（`billing_orders` 原表已有后 6 列中的 price_tier/version/user_group/price_currency/currency_rate/token_price_rules/video_formula/reference_*，**重核 00005 再决定不再重复**：若已有就不 ADD；用 `ALTER TABLE ADD COLUMN` 只补确实缺的。）
- store 的 `insertOrderSQL` / `selectOrderSQL` / `updateOrderSQL` / `scanOrderRow` 必须读写这些字段。

**语义**
- token：`actual = outputTokens*OutputPrice + max(input-cached-cacheWrite,0)*InputPrice + cached*CachedPrice + cacheWrite*CacheWritePrice`；**video 只算 outputTokens*OutputPrice**；乘 `multiplierBPS/10000`（0→10000；用 big.Int 现有 floor 口径即可）。
- token `ChargeLimitSet && actual>limit` → `actual=limit`。`per_second`：`seconds=ceil(ActualDurationMillis/1000)`，`actual=unitPrice*seconds*bps/10000`；若 `ChargeLimitSet && actual>limit` → **返回错误**（消息含 “requires review”，不改状态；上层转 uncertain）。`fixed`：`actual=ReservedMicrocredits`；limit 约束超→错误。
- `refund=max(R−A,0)`：写 `order_refund` 流水（reference `order:<id>:settle-refund`）、`Refunded+=refund`、**保持 `settled`**。`supplement=max(A−R,0)`：申请 available；available 不足→错误（不得负余额）。
- settle ledger：`order_settle` 的 `reservedDelta=−min(A,R)`、`availableDelta=−supplement`；随后 refund row（若 refund>0）`availableDelta=+refund`、`reservedDelta=−refund`。settle 后 reserved 必须为 0。
- 状态：`CanTransition` 删 `settled→refunded`（`refunded→refunded` 也不再作为普通路径）；same-value Settle replay（当前 settled 且 actual 相等，可直接返回当前）幂等，different actual → 错误。`settled` 前允许 reserved/running/uncertain→settled。
- `usage_available=false` 的 token 订单 `Settle` → 返回 `ErrInvalidRequest` 或明确 sentinel 包装（不得当 0）。
- **pricing**：不改 facade 导出方法数（仍 3 个）；helpers 放 `pricing/internal`。`QuoteText` 的 prompt/output 使用 input/output 价（四档为零则回退 TokenMicrocredits）；`QuoteVideo` 同。

**测试名（必须新增/改造）**：`TestSettleUsage_ComputeTextTiers`；`TestSettleUsage_VideoUsesOutputOnly`；`TestQuoteSnapshot_RoundTrips`（真实 SQLite store round-trip 新字段）；`TestSettle_LegacyUsageMissingFailsClosed`；`TestSettle_CapsAtChargeLimitAndRefundsDifference`；`TestSettle_ActualBelowHoldReleasesDifference`；`TestSettle_AudioOverLimitRequiresReview`；`TestCanTransition_SettledToRefundedIsRefused`；`TestSettle_ReplaySameActualIsIdempotent`；`TestSettle_DifferentActualAfterSettledIsRefused`；`TestSettle_SupplementFromAvailable`（A>R within limit）；`TestSettle_SupplementInsufficientFails`。
**旧测试同步**（必须改，不许删函数名）：`order_test.go` 的 `TestSettle_AboveTheHoldIsRefusedAndWritesNothing`、`TestSettle_AboveTheChargeLimitIsRefused`（旧期望“拒”变成 token 截断调整）、`TestRefund_AboveTheRemainingHoldIsRefused`、`TestTransitions_AllowTheDocumentedPath`；`billing/api/contracttest/contracttest.go` 的 `reserve_and_settle_move_the_balance_once`（旧 600/150 → 差额退后 750/0 口径按测试数字）、`settle_above_the_hold_is_refused`、`refund_above_the_remainder_is_refused`；`order/internal/logic_test.go`、`billing/refund/refund_test.go` 中受 40m 影响的用例；所有 `Settle(` 调用点；`contract_shape_is_stable` 的 OrderManager 方法数。

**验收**：`go test ./capability/billing/... -count=1` PASS；全量 `go test -race -count=1 ./...` PASS；`go run ./scripts/arch` 0 findings（黄金：billing/api 符号必须 ≤40）。

## W1-B — 订单读模型 + 整笔退幂等 + Restore + 状态（T1.3）

**Files**：`billing/api/contract.go`、`billing/order/order.go` + `internal/logic.go` + tests、`billing/module.go`、`billing/store/store.go`、`contracttest`。

**Interfaces**
- `OrderManager.Order(ctx, orderID string) (Order, error)`（加到已有 interface；方法数 6→7→+Restore）。`module.Order` 实现必须走 `m.ordersStore.Get`（`billing/store` 的 Get）→ 零值 → `ErrNotFound`；字段要含 Snapshot 所需 `Status/Reserved/Actual/Refunded/ChargeLimit/UncertainReason/UsageAvailable`。
- `OrderManager.Refund(ctx, orderID string, amount big.Int, actorUserID, reason, idempotencyKey string) (Order,error)`：加 `idempotencyKey`；`refund idempotency` 语义（上文）。`RefundIdempotencyKey` 存到 order；已 refunded 且同 key → return current nil（同参）；不同 key → error；未退`amount` 必须 == remaining，否则 `ErrInvalidRequest`/`ErrRefundExceeds`（二选一写死）。
- `OrderManager.Restore(ctx, actorUserID string, req SettleRequest) (Order,error)`（S1 无 task/provider usage store；由 admin 用 `SettleRequest` 传 usage；status refunded→settled；`Actual=A`、`Refunded=R−A`、`SettledAt=now`、`RefundedAt=zero`、`RefundIdempotencyKey=""`、`UsageAvailable=true`；账本 `order_settle` reference `order:<id>:restore`、`availableDelta=−A`、`reservedDelta=0`、需 available≥A；已 settled 幂等返回；其他状态 `ErrIllegalTransition`/ErrInvalidRequest；“仅 admin”由 `AdminResolve`/surface gate 管；Module.Restore 要求 actorUserID 非空）。
- `CanTransition` 的对外矩阵与旧测试改：`settled` 不再→refunded；`refunded→settled` 仅 Restore 的明确路径（纯函数表中的期望按新语义更新）。
- HTTP `AdminResolve` 是否透传 `idempotency_key`：可另加（不阻塞）；`orderRequest` 可保留但 `actor_user_id` 不读。
**测试**：`TestOrderRead_ReturnsSnapshot`、`TestOrderRead_UnknownIsNotFound`、`TestRefund_RejectsPartial`、`TestRefund_SameKeyReplayIsIdempotent`、`TestRefund_SameKeyDifferentAmountConflicts`、`TestRefund_AfterSettledIsRefused`、`TestRestore_RequiresAdminAndRecomputesWithinChargeLimit`、`TestRestore_RequiresEnoughAvailable`、`TestRefund_SettledNeverBecomesRefunded`。
**旧测试**：`TestTransitions_AllowTheDocumentedPath`、`TestRefund_AboveTheRemainingHoldIsRefused`（整笔退语义：amount>remaining 仍 ErrRefundExceeds；amount<remaining 现在 ErrInvalidRequest）、`contracttest` 的 `refund_above_the_remainder_is_refused`；所有 `orders.Refund(` 调用点（surface/refund/autorefund/contracttest）。

## W1-C — 订单/流水同事务（T1.4）

**目标**：消除“先 Insert 后 Apply / 先 Update 后 Apply / 先 Apply 后 Update”的半账状态。
**不改 api 顶层符号**：给 `api.LedgerEntry` 加 `AvailableDeltaMicrocredits big.Int`/`ReservedDeltaMicrocredits big.Int` 字段（或等价）；在 `api.Orders`/`api.Ledger` 已有 interface 上各加 1–2 个组合方法（**不新增 interface**）。
**建议形状**（实现人可微调但前后一致）：`Orders.CommitNew(ctx, order Order, entries []LedgerEntry) (Order, bool, error)`（reserve：INSERT + ledger 同 tx；幂等重放返回 existing）与 `Orders.CommitTransition(ctx, currentStatus string, order Order, entries []LedgerEntry) (Order, error)`（settle/refund/restore：条件 UPDATE + 多条 ledger 同 tx）。`Ledger.Apply` 保留给 wallet/referral/payment 现有路径（可选后续把它们的组合也合）。
- `order.T.reserve/settle/refund` 改为用这些组合方法（不再分步调用）。
- **不** 在本 Task 做外部 tx seam（W5）。
**测试**：真实 SQLite 文件 + 故障注入/after-fail 验证 `TestReserve_RollbackLeavesNoOrderAndNoHold`、`TestSettle_OrderWriteFailureLeavesLedgerUntouched`、`TestRefund_ConcurrentTwiceAppliesOnce`（并发/重复 idem key）、`TestSettleRollbackLeavesHoldIntact`。
**旧测试**：all order_test fake 需要实现新组合方法（或 fake 内部复用同逻辑）；contracttest；store sqlite tests。

## W1-D — 支付回调 + 对账 + 导出 + 通知（T1.5/D5）

**Files**：`billing/api/contract.go`、`billing/payment/payment.go` + `internal/logic.go`、`billing/store/store.go`、`billing/module.go`、`migrations/00006_billing.sql`、tests。
**改**
- `api.Notification` 加 `TradeNo string`（已有 PaidCents/Currency）；`api.PaymentOrder` 加 `TradeNo string`、`PaidCents int64`（已有多数）；migration 给 `payment_orders` 加 `trade_no`（部分唯一 `(provider, trade_no) WHERE trade_no<>''`）、`paid_cents`、`pay_url`（若现表没有）；`payment_notifications` 加 `attempts`/`next_attempt_at`/`last_error` 如选 DB 收件箱；不要重复 ALTER 已有列。
- `HandleNotify`：`parsed.PaidCents == order.AmountCents`、`parsed.Currency == order.Currency`、`TradeNo` 非空且同 provider 全局唯一；重复 callback 只入账一次（唯一 ref `payment:<orderID>` 已 dedupe）；新增错误码用已存在 sentinel 包装（不新增 api 顶层错误）。
- `Reconcile`：同日多次调用不再撞 `payment_reconciliation_runs(day)` 唯一索引 → 改成复用/upsert 当日 run（`ON CONFLICT(day) DO UPDATE` 或先查再更新；`RecordReconciliation` 适配），同一天 Reconcile/Export 任意次数成功；>10000 渠道流水**拒绝**（`ErrLimitExceeded`），不静默截断；CSV 防注入先 `strings.TrimSpace` 去空白/BOM/控制符再判 `= + - @ \t \r`。
- D5 其余：通知重试 15s×20（纯 helper + 表/字段 + 测试，不必真定时器循环——W4 maintenance 会调度）；过期关单；双向对账（本地未在渠道出现等，完成可测最小：Classify 加 `KindMissingLocal`/已存在）；storage 权益/限购按 D10（Product 加 `Kind string`, `StorageBytes int64`, `StorageDays int64`, `PerUserLimit int64` 字段 if no new symbol；`credit` 时对 storage 类型要写资产 grant——可先用接口/表，若超出范围先只校验并标 todo；不要留空）。**若范围太大就把“storage 权益/通知重试 worker 调度”作为已披露的后置，但 T1.5 核心校验/对账/导出必须做完。**
**测试**：`TestHandleNotify_RejectsAmountMismatch`、`TestHandleNotify_RejectsCurrencyMismatch`、`TestHandleNotify_TradeNoReplayCreditsOnce`、`TestReconcile_TwiceSameDay`、`TestExport_RejectsOver10000Rows`、`TestExportCSV_LeadingWhitespaceFormulaNeutralized`、`TestNotifyRetry_AtMost20Attempts`。
**旧测试**：payment_test / contracttest 中 `Notification` 构造补 TradeNo；`reconciliation...` 若硬编码 run; `module.ExportCSV` 相关；store sqlite。

## W1-E — 自动退款恢复旧口径（T1.6）

**Files**：`api/contract.go`（`Incident` 加 `ResultPersistenceFailed bool`、`ProviderSucceeded bool`；`Thresholds` 加 `AutoRefundDisabled bool`（零值=enabled 以兼容旧测试；assembly 在 policysettings 缺/非法时置 disabled=true）——或等价，写死）；`billing/refund/internal/logic.go` + `refund.go` + tests；`billing/order/internal/logic.go`/`order.go`（阈值/状态）；`assembly/slice1.go`；`billing/api/deps.go` Backoff 端口如需 attempt（可改签名/加方法，必须全实现体同步）。
- D3 扫描：`reserved`/`uncertain` 无 40m；`running` 需 `UpdatedAt` 满 `AutoRefundCutoff`；`Recoverable` 用 incident：failed/cancelled（含 canceled 拼写）且 !MediaRestored 且 !ResultPersistenceFailed 且 !ProviderSucceeded。
- `AutoRefundDisabled` 由 thresholds resolver 提供；`Scan` 若 disabled → 0 candidates（不报错）。
- 退避：持久化 attempt/delay（改 Backoff interface: `Load(ctx,key) (time.Time,int,error)`, `Store(... attempt int)` 可行 + assembly billingBackoff 同步；或把 attempt 编码进 KV 值）；窗口 **2m 起点、逐次翻倍、上限 1h**（旧 `order/refund.go:16-24`、`application_auto_refund.go:95`）；失败后写 next；成功后 Clear。 
- 扫描 `(created_at,id)` 游标 100 条/页（对 `Patrol.Scan` 新增带 cursor 方法或另用已有 scan；不改 W5 契约即可）；单笔超时（context timeout 5s 由调用方注入/内部）。
**测试**：`TestScan_OnlyRunningWaits40m`、`TestScan_UsesAutoRefundSwitch`、`TestScan_IncidentExclusions`、`TestScan_CursorDoesNotStarve`、`TestBackoff_DoublesFrom2mTo1h`、`TestScan_ReservedUncertainNeedNoCutoff`。
**旧测试**：`billing/refund/refund_test.go` 15m/40m、`order/internal/logic_test.go` 的 `InFlightStatuses`/thresholds 期望；contracttest 中 `Thresholds` 字面量（加字段零值兼容）；任何 `Backoff` fake。

## W1-F — 钱包/HTTP/返佣 + assembly integration（T1.7/T1.8）

**Files**：`billing/module.go`, `billing/surface/http/handler.go` + tests, `billing/wallet/**`, `billing/referral/**`, `billing/payment/**`, `assembly/slice1.go` + new tests。
- 补 HTTP：`GET /billing/account`（self）、`POST /billing/redeem`（self）、`POST /billing/admin/grant`（admin, actor=admin）、`POST /billing/admin/redeem-batches`（admin）、`GET /billing/orders/{id}`（owner/admin? 至少 self）、可能 `POST /billing/referral/bind`；沿用 W0 的 `UserID`/`AdminActor` 鉴权。全部走 auth-first。
- 返佣：`payment.credit` 后调用 `Profiles`/referral 的接口（不跨域直读）；`BindReferral` 绑定/自返拒绝已存在；给 payment 的依赖加必要 port fields（若 G4 4 func 字段已满，改为已有 interface 的方法或 Policy via deps? 核实后再定；不能新增 func 字段除非删等量）。 
- `assembly/slice1.go`：thresholds resolver 从 `policysettings` 读 `auto_refund_enabled`（`Feature` 缺失/非法→disabled=true），传入 `billing.New` 的 `Thresholds`；不需要改 `billing/api.Deps` 结构（已有 `Thresholds` func 字段）。
- 最终全量：`go test -race -count=1 ./...`、`go run ./scripts/arch` 0 findings。

## 验收与顺序

按 **W1-A → W1-B → W1-C → W1-D → W1-E → W1-F** 顺序，每个子代理完成 → 独立 reviewer（Spec + Quality）→ 修到 clean 才下一个。每步骤都跑 `go test -race -count=1 ./...` 与 `go run ./scripts/arch`。
**旧测试不得删除；名字保留并更新断言**。review 时要检查：G1 预算、无 fake-only 的正向证据（关键 atomic/quota等用真实 SQLite store）、无新依赖、无放宽 guard。
