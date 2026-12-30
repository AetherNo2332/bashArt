// Package api is the only public surface of capability/billing: the credit
// ledger, the order state machine, the single quote implementation of the
// repository, redeem codes and refunds. Payment checkout and reconciliation
// belong to capability/payment; affiliate binding and commission rules belong
// to capability/affiliate. Billing is the only writer of its ledger.
//
// Money never appears as float64 anywhere in this capability. Every amount is
// an integer number of microcredits carried as int64; CreditScale = 1_000_000
// microcredits is one credit. Every money amount (including the metrics bucket
// totals) is that same int64; there is no second numeric representation.
//
// Persisted ledger convention (capability/billing/store owns the SQL, the
// conventions below are the contract):
//
//	entry_type            amount_microcredits   available   reserved
//	redeem, admin_grant,  signed income         +amount     0
//	admin_adjustment,
//	signup_bonus,
//	checkin_bonus,
//	payment_topup,
//	referral_commission
//	order_reserve         magnitude R          -R          +R
//	order_settle          magnitude A          -supplement -min(A,R)
//	order_refund          magnitude X          +X          -X
//	payment_topup_reversal magnitude R          -R          0
//
// For a settlement, A is the charged amount (measured usage or an operator's
// declared amount on AdminResolve), supplement = max(A-R, 0) is the part taken
// from available above the hold, and the settle row releases min(A,R) of the
// hold. The difference max(R-A, 0) is written as a second order_refund row
// with reference "order:<id>:settle-refund". Token settlements truncate at
// ChargeLimitMicrocredits; per_second/fixed settlements above the limit fail
// for review instead.
//
// A whole-order refund happens only before settlement and must return the
// entire remaining hold R-A-F in one order_refund row. Its reference is
// "order:<id>:refund:<idempotencyKey>" (unique, key supplied by the caller);
// the order stores that key and a replay with the same key and amount returns
// the stored refunded order without moving the ledger again. The order's
// RefundedMicrocredits holds the whole refunded amount, so a refunded order
// has no remaining refundable hold.
//
// Restoring a refunded order is the explicit administrator reversal: the
// actual A is recomputed from usage with the same mode formula and charge
// limit as a settlement, then charged directly from available (the hold was
// already released) with one order_settle row (available -A, reserved 0) and
// reference "order:<id>:restore". The order becomes settled with Actual=A and
// Refunded=max(R-A, 0), the refund fields are cleared and no hold is placed
// again. A settled order returns the current snapshot idempotently.
//
// So available + reserved always equals the running sum of the movement value,
// and any ledger row can be reconciled against the snapshots it stores.
// Every row also stores the signed (available, reserved) movement it applied,
// in AvailableDeltaMicrocredits and ReservedDeltaMicrocredits: the split of an
// order_settle row is decided by the order state at write time (hold release,
// supplement above the hold, or a restore charged directly from available), so
// the stored delta is the authority for chain verification instead of a rule
// derived from the entry type and amount.
package api

import (
	"context"
	"time"

	"bashart/backend/foundation/tx"
)

// KeyCreditPolicy is the billing-owned policysettings key storing the
// CreditPolicy JSON document.
const KeyCreditPolicy = "billing.credit_policy"

// BillingReviewStaleAfter is the default age at which an in-flight order shows
// up on the operations patrol. It is an alarm clock, not a refund rule.
const BillingReviewStaleAfter = 15 * time.Minute

// AutoRefundRunningCutoff is the default age after which an in-flight order
// becomes eligible for the automatic refund scan. Both clocks are defaults for
// Thresholds and are overridable per capability.
const AutoRefundRunningCutoff = 40 * time.Minute

// Administrator read pagination: page is 1-based, a zero value takes the
// default, and an explicit page_size above MaxPageSize is ErrInvalidRequest.
const (
	DefaultPageSize = 30
	MaxPageSize     = 100
)

// Derived redeem status vocabulary. A batch is "redeemed" when its redeemed
// code count equals its total count; "active" otherwise. "disabled" wins over
// every other derived status, and "expired" means the batch expiry is at or
// before now while not every code is redeemed. A code is "redeemed" once a user
// has claimed it, "unredeemed" otherwise.
const (
	RedeemBatchActive    = "active"
	RedeemBatchRedeemed  = "redeemed"
	RedeemBatchDisabled  = "disabled"
	RedeemBatchExpired   = "expired"
	RedeemCodeRedeemed   = "redeemed"
	RedeemCodeUnredeemed = "unredeemed"
)

// Ledger entry-type vocabulary grouped by the administrator recharge /
// consumption totals (U5). The recharge total sums only declared paid top-ups:
// signup/checkin bonuses, redeem grants and referral commissions are not
// user-paid recharge. The consumption total is the settle net of refunds:
// order_settle magnitudes minus order_refund magnitudes.
const (
	EntryTypePaymentTopup = "payment_topup"
	EntryTypeOrderSettle  = "order_settle"
	EntryTypeOrderRefund  = "order_refund"
	// EntryTypeSignupBonus and EntryTypeCheckinBonus are the marketing grant
	// entry types. They are income for the balance chain but are never counted
	// in the U5 recharge total, which sums only EntryTypePaymentTopup.
	EntryTypeSignupBonus  = "signup_bonus"
	EntryTypeCheckinBonus = "checkin_bonus"
	// EntryTypePaymentTopupReversal is the negative landing point of one
	// fully reversed paid top-up: it deducts the credited magnitude back from
	// available balance. It is never an income type and never a manual
	// administrator adjustment.
	EntryTypePaymentTopupReversal = "payment_topup_reversal"
)

// Audit vocabulary owned by this capability (target_type / action). The
// foundation/audit package owns the result and metadata-key constants; billing
// declares its own object and action constants here until the shared audit
// vocabulary registry lands in a separate integration change.
const (
	AuditTargetBillingOrder       = "billing_order"
	AuditActionAdminRestoreCharge = "billing.admin_restore_charge"
	AuditActionAdminWaive         = "billing.admin_waive"
	AuditActionTopupReversal      = "billing.topup_reversal"
)

// Quoter is the only pricing implementation in the repository. Business
// domains ask it for a quote and persist the returned breakdown; they never
// recompute prices themselves. One entry prices token (text/video), fixed (all
// four capabilities; ImageCount for image) and per_second (video/audio)
// quotes, and the returned BillingQuote carries the canonical BillingMode plus the
// price snapshot needed to build ReserveRequest.
type Quoter interface {
	Quote(ctx context.Context, req QuoteRequest) (BillingQuote, error)
}

// OrderManager owns the billing order state machine
// (reserved | running | settled | refunded | uncertain). Order is the read
// model; every write is a guarded transition: an illegal transition is an
// error, never a silent write.
type OrderManager interface {
	// Reserve places a hold: available -> reserved, and records order_reserve.
	// When ReserveRequest.Then is set, it runs last inside that same store
	// transaction, after the order and hold are written; see ReserveRequest.Then
	// for the rollback and replay rules. Reserve is the trusted in-process
	// entry (task wiring and other server-side callers) and writes no audit
	// entry; the administrator surface uses AdminReserve.
	Reserve(ctx context.Context, req ReserveRequest) (Order, error)
	// AdminReserve is the audited administrator entry point for Reserve. It
	// writes the order and hold exactly like Reserve and additionally appends
	// billing.admin_reserve for actorUserID in the same transaction. It mints
	// the order id before the write so the audit target is the stored order id.
	// ReserveRequest.Then is preserved: the caller's Then (the S2 seam) runs
	// first inside the reserve transaction and the audit append follows it.
	// A non-nil error from either callback rolls the order, the hold and every
	// callback write back together. A replay of (UserID, IdempotencyKey) runs
	// neither callback and writes no audit entry. actorUserID must be
	// non-empty (ErrInvalidRequest otherwise; the surface resolves the live
	// administrator).
	AdminReserve(ctx context.Context, actorUserID string, req ReserveRequest) (Order, error)
	// MarkRunning records that the provider accepted the work.
	MarkRunning(ctx context.Context, orderID, providerReqID string) (Order, error)
	// AdminMarkRunning is the audited administrator entry point for
	// MarkRunning. It appends billing.admin_running for actorUserID in the
	// same transaction as the guarded status update. A same-state replay is a
	// no-op and writes no audit entry. actorUserID must be non-empty.
	AdminMarkRunning(ctx context.Context, actorUserID, orderID, providerReqID string) (Order, error)
	// Order reads one order snapshot by id. A blank id is ErrInvalidRequest;
	// an unknown id is ErrNotFound. It is the read model used by task/view.
	Order(ctx context.Context, orderID string) (Order, error)
	// Settle charges the measured usage of the order against its recorded
	// price snapshot: token usage is tiered, video usage is output-only and
	// per_second/fixed orders use their own snapshot. The difference below the
	// hold is refunded in the same call; a supplement above the hold is taken
	// from available. Settle is the trusted in-process entry and writes no
	// audit entry; the administrator surface uses AdminSettle.
	Settle(ctx context.Context, req SettleRequest) (Order, error)
	// AdminSettle is the audited administrator entry point for the usage-based
	// settlement (the HTTP usage_settle action). It appends
	// billing.admin_usage_settle for actorUserID in the same transaction as
	// the settle order update, its order_settle row and any settle-difference
	// refund row. A same-actual replay of a settled order writes nothing and
	// records no audit entry. actorUserID must be non-empty. The
	// operator-declared amount override remains AdminResolve("settle").
	AdminSettle(ctx context.Context, actorUserID string, req SettleRequest) (Order, error)
	// Refund returns the whole remaining hold R-A-F to available. Only an
	// in-flight order (reserved, running or uncertain) can be refunded: amount
	// must equal the remainder (a smaller amount is a partial refund and is
	// refused with ErrInvalidRequest; a larger one with ErrRefundExceeds) and
	// idempotencyKey must be non-empty. The ledger row uses reference
	// "order:<id>:refund:<idempotencyKey>" and the key is stored on the order;
	// replaying the same key and amount on a refunded order returns the stored
	// order, writes nothing and records no audit entry. A settled order is
	// terminal and refuses Refund with ErrIllegalTransition. The persisted
	// idempotency fingerprint is the order, the key and the amount; actor and
	// reason are audit metadata of the first successful call. A successful
	// first write appends billing.admin_refund for actorUserID in the same
	// transaction as the order row and its ledger row; actorUserID must be
	// non-empty (ErrInvalidRequest otherwise). This is the administrator
	// entry: the automatic refund scan reaches the order facade directly
	// through the refund facade, so a system refund is not an administrator
	// audit action.
	Refund(ctx context.Context, orderID string, amountMicrocredits int64, actorUserID, reason, idempotencyKey string) (Order, error)
	// MarkUncertain parks the order for human review. It is the trusted
	// in-process entry and writes no audit entry; the administrator surface
	// uses AdminMarkUncertain.
	MarkUncertain(ctx context.Context, orderID, reason string) (Order, error)
	// AdminMarkUncertain is the audited administrator entry point for
	// MarkUncertain: it appends billing.admin_uncertain (with the reason) for
	// actorUserID in the same transaction as the guarded status update. An
	// order already in uncertain is a no-op and records no audit entry.
	// actorUserID must be non-empty.
	AdminMarkUncertain(ctx context.Context, actorUserID, orderID, reason string) (Order, error)
	// Restore is the administrator-only reversal of a whole refund. It
	// recomputes the actual charge from req with the order's billing mode and
	// price snapshot (the same formula and charge-limit rules as Settle),
	// charges it directly from available with one order_settle row referenced
	// "order:<id>:restore" (available -A, reserved 0), and moves a refunded
	// order back to settled with Actual=A and Refunded=max(R-A, 0). The refund
	// fields are cleared and UsageAvailable is set true. A settled order returns
	// the current snapshot idempotently and records no audit entry; any other
	// state is ErrIllegalTransition. A successful restore appends
	// billing.admin_restore for actorUserID in the same transaction as the
	// order update and its ledger row. actorUserID must be non-empty (the
	// administrator gate is owned by the surface); a missing usage input is an
	// error, never a zero charge.
	Restore(ctx context.Context, actorUserID string, req SettleRequest) (Order, error)
	// AdminResolve settles or refunds an uncertain order by an operator.
	// action "settle" is the explicit operator-declared override: amountMicrocredits
	// is charged as declared and must fit the hold and charge limit (no
	// supplement above the hold), while the usage/billing-mode formulas and
	// usage_available are not consulted. It is the only declared settlement
	// bypass; the order is marked UsageAvailable=false because its usage
	// snapshot is not trustworthy. Normal settlement must go through Settle.
	// action "refund" is the whole-order refund and always carries a
	// deterministic idempotency key derived from actor, order, amount and note
	// (AdminResolve owns the derivation), so repeating the same operator
	// request is idempotent.
	AdminResolve(ctx context.Context, actorUserID, orderID, action string, amountMicrocredits int64, note string) (Order, error)
	// AdminResolveBatch applies AdminResolve to a batch of orders, one outcome
	// per item. Each successful settle/refund appends its own audit entry in the
	// same transaction as its order write; a failed item is recorded as a failed
	// outcome and does not roll back the other items. The batch never returns a
	// wholesale error for per-item business failures.
	AdminResolveBatch(ctx context.Context, actorUserID string, items []ResolveItem) (ResolveBatchResult, error)
	// DisableRedeemBatch disables one unredeemed batch and every still
	// unredeemed code in it, audited in the same transaction. A redeemed or
	// already-disabled batch is a no-op that writes no audit entry.
	DisableRedeemBatch(ctx context.Context, actorUserID, batchID, note string) (RedeemBatch, error)
	// DisableRedeemCode disables one unredeemed code, audited in the same
	// transaction. A redeemed or already-disabled code is refused / no-op.
	DisableRedeemCode(ctx context.Context, actorUserID, codeID, note string) (RedeemCode, error)
	// AdminRestoreCharge is the administrator recovery decision "charge the
	// declared amount after a refund" (D-1 / B11). The refund already released
	// the hold to available, so amountMicrocredits is charged directly from
	// available with one order_settle row referenced
	// "order:<id>:restore-charge"; the refunded order moves to settled with
	// Actual=amountMicrocredits and its refund fields cleared. It is an operator-
	// declared charge, so the usage snapshot is marked untrusted. A replay on an
	// already settled order returns the stored snapshot idempotently and writes
	// nothing. actorUserID and reason must be non-empty (ErrInvalidRequest); a
	// non-positive amount is refused. The audit entry is appended in the same
	// transaction as the order write and its ledger row.
	AdminRestoreCharge(ctx context.Context, actorUserID, orderID string, amountMicrocredits int64, reason string) (Order, error)
	// AdminWaive is the administrator recovery decision "forgive the order"
	// (D-1 / B11): the refund stands, no ledger movement is written, and the
	// refunded order moves to the terminal "waived" status. A replay on an
	// already waived order returns the stored snapshot idempotently and writes
	// nothing. actorUserID and reason must be non-empty (ErrInvalidRequest).
	// The audit entry is appended in the same transaction as the status update.
	AdminWaive(ctx context.Context, actorUserID, orderID, reason string) (Order, error)
}

// Wallet exposes the balance, the ledger and the three credit-granting writes.
type Wallet interface {
	Account(ctx context.Context, userID string) (Account, error)
	// Ledger pages one user's entries. entryType "income" is the aggregate of
	// every credit-in type (see the package doc); any other value is an exact
	// entry type.
	Ledger(ctx context.Context, userID, entryType string, limit, offset int) ([]LedgerEntry, int64, error)
	Redeem(ctx context.Context, userID, code, clientIP string) (Account, error)
	// CreateRedeemBatch generates at most 5000 codes. expiresAt is optional:
	// the zero time means the batch never expires; a non-zero instant must be
	// in the future. The plaintext codes are returned once in RedeemBatch.Codes
	// and are never stored; see RedeemCode.CodeSuffix for the admin projection.
	CreateRedeemBatch(ctx context.Context, actorUserID string, amountMicrocredits int64, count int, note string, expiresAt time.Time) (RedeemBatch, error)
	AdminGrant(ctx context.Context, actorUserID, userID string, amountMicrocredits int64, memo string) (Account, error)
}

// BillingAdminRead is the administrator read contract of billing: cross-user ledger
// movements, redeem batches and the single codes of one batch. It is read-only
// and carries no write axis.
type BillingAdminRead interface {
	// AdminLedger pages ledger entries across every user, newest first by
	// created_at then id. EntryType "income" is the same credit-in aggregate as
	// Wallet.Ledger; From/To are inclusive YYYY-MM-DD created_at day bounds.
	AdminLedger(ctx context.Context, query LedgerQuery) (LedgerPage, error)
	// ListRedeemBatches pages redeem batches newest first; Status filters on
	// the derived batch status ("active" | "redeemed", empty means all).
	ListRedeemBatches(ctx context.Context, query RedeemBatchQuery) (RedeemBatchPage, error)
	// ListRedeemCodes pages the codes of one batch newest first; Status filters
	// on the derived code status ("redeemed" | "unredeemed", empty means all).
	// An unknown batchID yields an empty page, never fabricated rows.
	ListRedeemCodes(ctx context.Context, batchID string, query RedeemCodeQuery) (RedeemCodePage, error)
	// GetRedeemCode reads one code by its identity; an unknown id is
	// ErrNotFound. It is the single-code detail behind the administrator view.
	GetRedeemCode(ctx context.Context, codeID string) (RedeemCode, error)
	// ListBillingOrders pages the administrator billing order list. Status,
	// Capability and UserID are exact matches; Keyword is a substring match on
	// id or idempotency_key; From/To are inclusive YYYY-MM-DD created_at bounds.
	ListBillingOrders(ctx context.Context, query BillingOrderQuery) (BillingOrderPage, error)
	// OrdersByIDs reads the orders for the requested IDs in one batch. The IDs
	// are trimmed, blank entries dropped and duplicates removed before the read.
	// Unknown IDs are omitted from the result: no zero-value row is fabricated
	// and no missing ID is silently padded; the caller aligns the returned rows
	// to the requested IDs. The read model is the same Order returned by
	// ListBillingOrders.
	OrdersByIDs(ctx context.Context, ids []string) ([]Order, error)
}

// AdminOrderMetricsReader is the administrator cost/profit overview read axis.
// It aggregates the frozen order snapshots on read: every figure comes from the
// billing_orders sale snapshot and the WS3 cost snapshot already on the row; the
// reader never looks up the current catalog price, never re-prices and never
// builds a second analytics table. It is a separate narrow interface from
// BillingAdminRead so the frozen BillingAdminRead shape stays untouched.
type AdminOrderMetricsReader interface {
	// OrderMetrics aggregates the cost/profit metrics over the orders matching
	// the query. The result carries a total bucket plus one bucket per
	// capability present in the window.
	OrderMetrics(ctx context.Context, query OrderMetricsQuery) (OrderMetricsResult, error)
}

// OrderMetricsQuery filters the metrics overview. From/To are inclusive
// YYYY-MM-DD created_at day bounds (empty means unbounded), the same column and
// half-open day-range convention as the order list; Capability is an exact
// match, empty means every capability. The query carries no model filter; the
// result breaks the matched orders down by the persisted model_key fact.
type OrderMetricsQuery struct {
	Capability string `json:"capability,omitempty"`
	From       string `json:"from,omitempty"`
	To         string `json:"to,omitempty"`
}

// OrderMetricsBucket is one cost/profit aggregate over a selected set of orders
// (the total or one capability group). Every money amount is an integer number
// of int64 microcredits; BPS figures are whole basis points (×10000).
//
// Income convention: only status="settled" orders contribute ActualMicrocredits
// to revenue. Refunded, waived, reserved, running and uncertain orders are
// counted in Orders but contribute no revenue.
//
// Cost convention: an order is a known-cost order only when its frozen cost
// snapshot carries every price line its billing mode needs and the order still
// holds the usage fact required to recompute the upstream cost. A missing cost
// line or a missing usage fact makes the order unknown-cost: it is counted in
// UnknownCostOrders, excluded from the cost and profit totals, and never
// substituted by a zero cost line.
//
// Cost currency convention (mixed CostCurrency): the frozen cost prices are
// already final microcredits, so CostCurrencyRateMicrocredits is not applied to
// convert a second time. A known-cost order additionally requires a non-empty
// CostCurrency and a non-nil CostCurrencyRateMicrocredits that is > 0; an empty
// currency or a missing/non-positive rate leaves the cost unit unverifiable, so
// the order is unknown-cost (no zero-rate stand-in). The aggregate never
// sums orders whose CostCurrency differs: CostCurrencies collects the sorted,
// deducted currencies of the orders that cleared the per-order cost check;
// when more than one currency appears, the non-base-currency orders are kept
// out of the cost/profit totals and counted in UnknownCostOrders rather than
// being silently mixed. The aggregate never re-reads the current price.
//
// ProfitMicrocredits = (revenue of known-cost settled orders) − (their cost).
// ProfitMarginBPS divides by that same known-cost revenue; CostCoverageBPS
// divides by SettledOrders. A zero denominator yields BPS 0; the aggregate
// never panics on an empty window.
type OrderMetricsBucket struct {
	Orders              int64 `json:"orders"`
	SettledOrders       int64 `json:"settled_orders"`
	RevenueMicrocredits int64 `json:"revenue_microcredits"`
	KnownCostOrders     int64 `json:"known_cost_orders"`
	UnknownCostOrders   int64 `json:"unknown_cost_orders"`
	CostMicrocredits    int64 `json:"cost_microcredits"`
	ProfitMicrocredits  int64 `json:"profit_microcredits"`
	ProfitMarginBPS     int64 `json:"profit_margin_bps"`
	CostCoverageBPS     int64 `json:"cost_coverage_bps"`
	// CostCurrencies is the sorted, deduplicated set of CostCurrency values on
	// the orders that cleared the per-order cost check. It is empty when no
	// order carries a verifiable cost currency.
	CostCurrencies []string `json:"cost_currencies"`
	// MixedCurrencies reports whether more than one distinct CostCurrency was
	// observed (CostCurrencies has length > 1); mixed-currency orders are kept
	// out of the cost and profit totals.
	MixedCurrencies bool `json:"mixed_currencies"`
}

// OrderMetricsGroup is one capability group of the metrics overview: the
// capability name plus the bucket aggregated over its orders only.
type OrderMetricsGroup struct {
	Capability string `json:"capability"`
	OrderMetricsBucket
}

// OrderMetricsModelGroup is one model group of the metrics overview: the
// persisted model_key (empty string when the order row carries no model fact),
// the read-time model_code/model_name projections, and the bucket aggregated
// over that model's orders only. ModelKey carries key/id only; the projections
// are empty when the port is missing or the id has no catalog entry.
type OrderMetricsModelGroup struct {
	ModelKey  string `json:"model_key"`
	ModelCode string `json:"model_code"`
	ModelName string `json:"model_name"`
	OrderMetricsBucket
}

// OrderMetricsResult is the metrics overview: the total bucket over every
// matching order, the per-capability breakdown and the per-model breakdown.
// Groups are sorted by capability name; ModelGroups are sorted by model_key
// (an empty model_key forms its own group). An empty window returns a zero
// total and empty breakdown lists.
type OrderMetricsResult struct {
	Total       OrderMetricsBucket       `json:"total"`
	Groups      []OrderMetricsGroup      `json:"groups"`
	ModelGroups []OrderMetricsModelGroup `json:"model_groups"`
}

// BillingOrderQuery filters the administrator billing order list.
type BillingOrderQuery struct {
	UserID     string `json:"user_id,omitempty"`
	Capability string `json:"capability,omitempty"`
	Status     string `json:"status,omitempty"`
	Keyword    string `json:"keyword,omitempty"`
	From       string `json:"from,omitempty"`
	To         string `json:"to,omitempty"`
	Page       int    `json:"page,omitempty"`
	PageSize   int    `json:"page_size,omitempty"`
}

// BillingOrderPage is one page of billing orders.
type BillingOrderPage struct {
	Orders   []Order `json:"orders"`
	Total    int64   `json:"total"`
	Page     int     `json:"page"`
	PageSize int     `json:"page_size"`
}

// OrderFilter is the normalized administrator order list filter the records
// subpackage hands to the persistence port. FromDay/ToDay are inclusive
// YYYY-MM-DD created_at bounds (empty means unbounded).
// seam: billing/order-admin / 持久化过滤端口，不出 wire
type OrderFilter struct {
	UserID     string
	Capability string
	Status     string
	Keyword    string
	FromDay    string
	ToDay      string
}

// ResolveItem is one order to settle or refund in a batch resolve.
type ResolveItem struct {
	OrderID            string `json:"order_id"`
	Action             string `json:"action"`
	AmountMicrocredits int64  `json:"amount_microcredits"`
	Note               string `json:"note"`
}

// ResolveOutcome is the per-order result of a batch resolve. Status is
// "settled", "refunded", "skipped" or "failed"; Message carries the classified
// failure detail for failed items.
type ResolveOutcome struct {
	OrderID            string `json:"order_id"`
	Action             string `json:"action"`
	Status             string `json:"status"`
	AmountMicrocredits int64  `json:"amount_microcredits"`
	Message            string `json:"message"`
}

// ResolveBatchResult is the batch resolve summary with one outcome per item.
type ResolveBatchResult struct {
	Outcomes []ResolveOutcome `json:"outcomes"`
	Settled  int              `json:"settled"`
	Refunded int              `json:"refunded"`
	Failed   int              `json:"failed"`
	Skipped  int              `json:"skipped"`
}

// LedgerQuery is the administrator cross-user ledger query.
type LedgerQuery struct {
	UserID    string `json:"user_id,omitempty"`
	EntryType string `json:"entry_type,omitempty"`
	From      string `json:"from,omitempty"`
	To        string `json:"to,omitempty"`
	Page      int    `json:"page,omitempty"`
	PageSize  int    `json:"page_size,omitempty"`
}

// LedgerFilter is the normalized cross-user ledger filter the records
// subpackage hands to the persistence port: EntryTypes nil means every type;
// FromDay/ToDay are inclusive YYYY-MM-DD business-day bounds on created_at
// (empty means unbounded).
// seam: billing/ledger / 持久化过滤端口，不出 wire
type LedgerFilter struct {
	UserID     string
	EntryTypes []string
	FromDay    string
	ToDay      string
}

// LedgerPage is one page of the administrator ledger read.
type LedgerPage struct {
	Entries  []LedgerEntry `json:"entries"`
	Total    int64         `json:"total"`
	Page     int           `json:"page"`
	PageSize int           `json:"page_size"`
}

// RedeemBatchQuery is the administrator redeem batch list query. Keyword is a
// substring match on the batch id, its note or a code suffix.
type RedeemBatchQuery struct {
	Status   string `json:"status,omitempty"`
	Keyword  string `json:"keyword,omitempty"`
	Page     int    `json:"page,omitempty"`
	PageSize int    `json:"page_size,omitempty"`
}

// RedeemBatchPage is one page of redeem batches.
type RedeemBatchPage struct {
	Batches  []RedeemBatch `json:"batches"`
	Total    int64         `json:"total"`
	Page     int           `json:"page"`
	PageSize int           `json:"page_size"`
}

// RedeemCodeQuery is the administrator single-code list query of one batch.
// Keyword is a substring match on the code display suffix.
type RedeemCodeQuery struct {
	Status   string `json:"status,omitempty"`
	Keyword  string `json:"keyword,omitempty"`
	Page     int    `json:"page,omitempty"`
	PageSize int    `json:"page_size,omitempty"`
}

// RedeemCode is one redeem code as the administrator read returns it. The
// plaintext code is never part of this projection: CodeSuffix is the display
// tail and the full secret is only returned once by CreateRedeemBatch. Status
// is derived: "redeemed" once a user claimed it, "unredeemed" otherwise.
// ExpiresAt is the effective expiry of the owning batch; the zero time means
// the batch never expires.
type RedeemCode struct {
	ID                 string    `json:"id"`
	BatchID            string    `json:"batch_id"`
	CodeSuffix         string    `json:"code_suffix"`
	AmountMicrocredits int64     `json:"amount_microcredits"`
	Status             string    `json:"status"`
	Disabled           bool      `json:"disabled"`
	RedeemedBy         string    `json:"redeemed_by"`
	RedeemedAt         time.Time `json:"redeemed_at"`
	DisabledAt         time.Time `json:"disabled_at"`
	DisabledBy         string    `json:"disabled_by"`
	CreatedAt          time.Time `json:"created_at"`
	ExpiresAt          time.Time `json:"expires_at"`
}

// RedeemClaim is the store's confirmation of one claimed redeem code. It
// carries the amount plus the stored lookup digest and display suffix so the
// wallet can build the ledger reference key and memo without ever handling the
// plaintext again: ReferenceKey uses CodeHash, the memo uses CodeSuffix only.
// seam: billing/redeem / store 认领回执（金额 + 码哈希），wallet→store 端口形状
type RedeemClaim struct {
	AmountMicrocredits int64
	CodeHash           string
	CodeSuffix         string
}

// RedeemCodePage is one page of redeem codes.
type RedeemCodePage struct {
	Codes    []RedeemCode `json:"codes"`
	Total    int64        `json:"total"`
	Page     int          `json:"page"`
	PageSize int          `json:"page_size"`
}

// CommissionCreditRequest is one affiliate commission credit submitted through
// the billing public contract. Billing remains the only writer of
// credit_accounts / credit_ledger_entries: it stamps the ledger entry type
// ("referral_commission") itself and idempotently applies the credit by
// ReferenceKey (a replay returns Applied=false).
// seam: billing/commission / affiliate 佣金记账跨域端口（billing 唯一账本写者）
type CommissionCreditRequest struct {
	EntryID            string
	UserID             string
	OrderID            string
	ReferenceKey       string
	ActorUserID        string
	Memo               string
	AmountMicrocredits int64
	CreatedAt          time.Time
}

// CommissionCreditResult reports whether this call applied a new ledger entry.
// seam: billing/commission / 佣金记账是否落新账本行的端口结果
type CommissionCreditResult struct {
	Applied bool
}

// CommissionCreditor is the billing public contract used by capability/affiliate
// to credit a commission without touching the ledger tables.
type CommissionCreditor interface {
	CreditCommission(ctx context.Context, req CommissionCreditRequest) (CommissionCreditResult, error)
}

// RecoveryDecision is the programmatic seam consumed by capability/task for the
// two recovery decisions on a refunded order (D-1 / B11). It is the trusted
// in-process counterpart of the audited OrderManager.AdminRestoreCharge /
// AdminWaive HTTP entries: the task-owned recovery orchestration supplies the
// caller's referenceKey, which lands in the ledger restore-charge reference and
// names the replay boundary. Billing remains the single ledger writer; the task
// capability owns the persisted idempotency record and its fingerprint. A
// replay of a settled / waived order returns the stored snapshot without
// moving money again.
type RecoveryDecision interface {
	// RestoreChargeByReference charges the declared amount directly from
	// available after the refund released the hold; the order moves back to
	// settled with the declared actual and its refund fields cleared.
	RestoreChargeByReference(ctx context.Context, actorUserID, orderID string, amountMicrocredits int64, reason, referenceKey string) (Order, error)
	// WaiveByReference forgives the order: the refund stands, no ledger movement
	// is written, and the order moves to the terminal waived status.
	WaiveByReference(ctx context.Context, actorUserID, orderID, reason, referenceKey string) (Order, error)
}

// BonusCreditRequest is one signup / check-in bonus grant submitted through the
// billing public contract. Billing owns the entry type, the account row and the
// ledger row; the caller supplies only the credit facts. The referenceKey prefix
// selects the bonus entry type: "signup:" → EntryTypeSignupBonus, "checkin:" →
// EntryTypeCheckinBonus. These grants are income for the balance chain but are
// never part of the U5 recharge total, which sums only payment_topup.
// seam: billing/bonus / 营销赠金记账跨域端口
type BonusCreditRequest struct {
	EntryID            string
	UserID             string
	ReferenceKey       string
	ActorUserID        string
	Memo               string
	AmountMicrocredits int64
	CreatedAt          time.Time
}

// BonusCreditResult reports whether this call applied a new ledger entry.
// seam: billing/bonus / 赠金记账端口结果
type BonusCreditResult struct {
	Applied bool
}

// BonusCreditor is the billing public contract used by capability/affiliate to
// credit a marketing grant without touching the ledger tables. The port is
// idempotent on ReferenceKey: a replay returns Applied=false and writes no row.
type BonusCreditor interface {
	CreditBonus(ctx context.Context, req BonusCreditRequest) (BonusCreditResult, error)
}

// QuoteRequest is a fully specified pricing input. The caller resolves model,
// price tier and multiplier BPS before asking; the quoter never reads config.
//
// BillingMode selects one of the three formulas the rest of billing already
// settles with: "token" (the text/video token formulas), "fixed" (a fixed
// price per billable unit) and "per_second" (a per-second duration price).
// Every formula applies the fused multiplier with one floor division, the same
// convention as order.PlanSettle. UnitPriceMicrocredits is the final resolved
// microcredit price: currency metadata is echoed for audit and never used to
// convert an amount a second time.
// seam: billing/pricing / 全量定价入参，内部 quoter 端口
type QuoteRequest struct {
	// Capability is one of "text", "image", "video" or "audio" (trimmed and
	// lowercased). It is required: an empty or unknown capability is
	// ErrInvalidRequest. Which capabilities each billing mode prices is
	// documented on BillingMode.
	Capability string
	// BillingMode selects the formula. Empty means "token" for text and video
	// and "fixed" for image; audio has no default and must name "fixed" or
	// "per_second". Accepted inputs are "token", "fixed" (plus the legacy
	// "fixed_request" alias, which is reported as canonical "fixed"), and
	// "per_second" (trimmed, case-insensitive). The returned BillingQuote.BillingMode
	// is always canonical "token", "fixed" or "per_second", so it can be
	// assigned to ReserveRequest.BillingMode unchanged.
	//
	//   - token: only text and video. The existing token formulas and fields
	//     (Text, MaxOutputTokens, VideoMillis, VideoPixels, TokenMicrocredits
	//     and the four token tier prices) are used unchanged.
	//   - fixed: text, image, video and audio. The quantity is ImageCount for
	//     image (0 means 1; 1..20) and 1 for every other capability; the unit
	//     price is UnitPriceMicrocredits.
	//   - per_second: only video and audio. The quantity is Quantity seconds
	//     when Quantity > 0, otherwise ceil(DurationMillis/1000); the unit
	//     price is UnitPriceMicrocredits.
	//
	// A capability/mode pair outside those sets is ErrInvalidRequest. Inputs
	// belonging to another mode are ignored, matching how the text and video
	// token formulas already ignore each other's fields; only the money
	// snapshot fields are validated in every mode (all must be non-negative).
	BillingMode string
	// Text is the prompt: its rune count seeds the prompt-token estimate.
	Text string
	// MaxOutputTokens caps the completion. 0 means the default (4096); values
	// above 131072 are rejected.
	MaxOutputTokens int64
	// VideoMillis is the requested duration. 0 means the reference duration
	// (15000 ms).
	VideoMillis int64
	// VideoPixels is the requested pixel count (width * height). 0 means the
	// 1024x1024 reference.
	VideoPixels int64
	// MultiplierBPS is the extra multiplier (user group, model tier, ...).
	// 0 means 10000 (1.0x). It is combined with the base multiplier by the
	// quoter and must stay below 1<<40.
	MultiplierBPS int64
	// BaseMultiplierBPS is the capability-wide multiplier. 0 means 10000.
	BaseMultiplierBPS int64
	// TokenMicrocredits is the resolved price of one token in microcredits.
	TokenMicrocredits int64
	// The four token tiers are the resolved per-token prices. When any of them
	// is non-zero the quote prices prompt tokens at the input tier (cached and
	// cache-write tokens are not part of a quote) and output tokens at the
	// output tier; when all four are zero the flat TokenMicrocredits is used.
	InputTokenPriceMicrocredits      int64
	OutputTokenPriceMicrocredits     int64
	CachedTokenPriceMicrocredits     int64
	CacheWriteTokenPriceMicrocredits int64
	// UnitPriceMicrocredits is the resolved unit price for fixed and per_second
	// quotes, already in microcredits: no currency conversion is applied again.
	// For fixed it prices one billable unit (one image for capability image, one
	// request otherwise); for per_second it prices one second. 0 is a free unit
	// and a negative value is ErrInvalidRequest. Token quotes do not read it
	// (their units are priced per line).
	UnitPriceMicrocredits int64
	// ImageCount is the number of images of an image quote. Only fixed billing
	// for capability image reads it: 0 means the default 1 and a value outside
	// 1..20 is ErrInvalidRequest. Every other capability and mode derives its
	// quantity from the mode (1, Quantity or DurationMillis) and ignores
	// ImageCount, so a request that sets both ImageCount and Quantity is priced
	// by the selected mode alone: fixed image uses ImageCount, per_second uses
	// seconds and never ImageCount.
	ImageCount int
	// Quantity is the billable quantity of per_second billing, in seconds. When
	// Quantity > 0 it takes precedence over DurationMillis. It is ignored by
	// fixed (quantity is ImageCount for image and 1 otherwise) and token quotes
	// (quantity is derived from the token lines). A negative value is
	// ErrInvalidRequest for per_second.
	Quantity int64
	// DurationMillis is the per_second duration input in milliseconds. The
	// quoter bills ceil(DurationMillis/1000) seconds, matching
	// order.PlanSettle; it is read only when Quantity is 0. A missing
	// (<= 0) duration with no Quantity is ErrInvalidRequest, and a negative
	// value is always ErrInvalidRequest for per_second. Other modes ignore it.
	DurationMillis int64
	// PriceCurrency is the currency metadata of the frozen quote snapshot. It
	// is echoed verbatim on the BillingQuote and is never used to convert an amount:
	// UnitPriceMicrocredits is already the final microcredit price.
	PriceCurrency string
	// CurrencyRateMicrocredits is the resolved rate metadata of the price
	// snapshot (microcredits per currency unit). It must be non-negative, is
	// echoed on the BillingQuote, and is never applied to UnitPriceMicrocredits: the
	// quote never converts currency a second time.
	CurrencyRateMicrocredits int64
}

// BillingQuote is an auditable price: the total plus one line per formula component.
// seam: billing/pricing / 内部报价结果（含 QuoteLine 切片）
type BillingQuote struct {
	Capability string
	// BillingMode is the canonical mode of this quote: "token", "fixed" or
	// "per_second". A fixed_request input is always reported as "fixed".
	BillingMode string
	// OutputTokens is the text completion token count or the video headroom
	// token count. Token quotes keep that documented meaning; fixed and
	// per_second quotes leave it 0.
	OutputTokens int64
	// Quantity is the billable quantity of this quote. Fixed: the image count
	// for image, 1 for every other capability. Per_second: the billed seconds
	// (Quantity or ceil(DurationMillis/1000)). Token: the total quoted token
	// count (prompt+output for text, formula+headroom for video); per-line
	// quantities remain in Lines.
	Quantity int64
	// UnitPriceMicrocredits is the unit price used by fixed and per_second
	// quotes: per image for fixed image, per request for other fixed
	// capabilities, per second for per_second. It is the resolved microcredit
	// price and is echoed unchanged from the request. Token quotes leave it 0
	// because their units are priced per line.
	UnitPriceMicrocredits int64
	// PriceCurrency and CurrencyRateMicrocredits are the quote-time currency
	// metadata echoed from the request. No amount is converted with them.
	PriceCurrency            string
	CurrencyRateMicrocredits int64
	Microcredits             int64
	MultiplierBPS            int64
	Lines                    []QuoteLine
}

// QuoteLine is one component of a BillingQuote.
// seam: billing/pricing / 报价行内部投影
type QuoteLine struct {
	Label            string
	Quantity         int64
	UnitMicrocredits int64
	Microcredits     int64
}

// CostSnapshotRequest is the reserve facts the injected cost source resolves
// its frozen upstream cost prices for. Billing owns no second pricing table:
// the cost source looks up the channel / catalog cost, never the sale prices
// echoed here for selector matching.
// seam: billing/cost / 上游成本解析入参，内部 cost source 端口
type CostSnapshotRequest struct {
	Capability       string
	BillingMode      string
	PriceTierID      string
	PriceTierVersion int64
	UserGroup        string
	MultiplierBPS    int64
	// ModelKey/LogicalModelID/ChannelID/ChannelModelID are the frozen model/route
	// facts the cost source uses to select the channel/catalog cost. They carry
	// key/id only, no display name.
	ModelKey       string
	LogicalModelID string
	ChannelID      string
	ChannelModelID string
	// Resolution and VideoSeconds are request-side selector facts carried to the
	// cost tier match only. They are not persisted on the order and billing
	// never derives a price from them; empty / 0 means unknown.
	Resolution   string
	VideoSeconds int64
}

// CostSnapshot is the frozen upstream cost price answer for one reserve.
// Every nil amount means that cost line is unknown (not configured): a nil
// must never be read as a free zero cost (B8 zero-value semantics). Empty
// Currency means the cost currency is unknown as well.
// seam: billing/cost / 冻结上游成本价答案（*int64 未知语义）
type CostSnapshot struct {
	InputTokenPriceMicrocredits      *int64
	OutputTokenPriceMicrocredits     *int64
	CachedTokenPriceMicrocredits     *int64
	CacheWriteTokenPriceMicrocredits *int64
	UnitPriceMicrocredits            *int64
	Currency                         string
	CurrencyRateMicrocredits         *int64
}

// ModelNameProjection is the read-time catalog code/name snapshot billing
// resolves for one logical model id. It mirrors the logicalmodel directory
// projection without importing that capability: assembly maps the injected
// directory answer onto this DTO.
// seam: billing/model-name / 逻辑模型 code/name 目录窄读投影
type ModelNameProjection struct {
	ID   string
	Code string
	Name string
}

// ModelNameReader resolves catalog code/name facts for a batch of logical model
// ids on an admin read. It is injected by assembly over the logicalmodel
// directory; billing keeps no second model catalog. The ids passed in are the
// Order.LogicalModelID values (aligned with logicalmodel's Directory.
// ModelNamesByIDs semantics). A nil port leaves the Order ModelCode/ModelName
// projections explicitly empty.
type ModelNameReader interface {
	ModelNamesByIDs(ctx context.Context, ids []string) ([]ModelNameProjection, error)
}

// Order is one billing order with its full price snapshot.
type Order struct {
	ID         string `json:"id"`
	UserID     string `json:"user_id"`
	Capability string `json:"capability"`
	// ModelKey is the persisted provider/model key (key/id only, no display
	// name). LogicalModelID/ChannelID/ChannelModelID are the persisted frozen
	// routing ids; none stores a display name.
	ModelKey       string `json:"model_key"`
	LogicalModelID string `json:"logical_model_id"`
	ChannelID      string `json:"channel_id"`
	ChannelModelID string `json:"channel_model_id"`
	// Quantity is the persisted billable usage count the order froze at reserve:
	// the image count for a fixed image order, otherwise 0. 0 means not provided
	// / unknown and must never be filled with a default 1 to stand in for the
	// missing fact; per_second bills from ActualDurationMillis, token from the
	// token lines, so Quantity is not their usage fact.
	Quantity int64 `json:"quantity"`
	// ActualQuantity is the billable quantity reported at settlement (delivered
	// image count for a fixed image order). 0 means not provided / unknown; it
	// must not overwrite the reserve-frozen Quantity, ReservedMicrocredits or any
	// recorded price/charge. It only feeds the fixed image cost recomputation,
	// which falls back to Quantity when ActualQuantity is 0.
	ActualQuantity int64 `json:"actual_quantity"`
	// ModelCode and ModelName are read-time projections, NOT persisted. They
	// are filled from the injected ModelNameReader on an admin read; both stay
	// explicitly empty when the port is missing or the id has no projection.
	ModelCode                        string    `json:"model_code"`
	ModelName                        string    `json:"model_name"`
	Status                           string    `json:"status"`
	BillingMode                      string    `json:"billing_mode"`
	UsageAvailable                   bool      `json:"usage_available"`
	ReservedMicrocredits             int64     `json:"reserved_microcredits"`
	ActualMicrocredits               int64     `json:"actual_microcredits"`
	RefundedMicrocredits             int64     `json:"refunded_microcredits"`
	ChargeLimitSet                   bool      `json:"charge_limit_set"`
	ChargeLimitMicrocredits          int64     `json:"charge_limit_microcredits"`
	MultiplierBPS                    int64     `json:"multiplier_bps"`
	ProviderReqID                    string    `json:"provider_req_id"`
	IdempotencyKey                   string    `json:"idempotency_key"`
	UncertainReason                  string    `json:"uncertain_reason"`
	RefundIdempotencyKey             string    `json:"refund_idempotency_key"`
	PriceTierID                      string    `json:"price_tier_id"`
	PriceTierVersion                 int64     `json:"price_tier_version"`
	UserGroup                        string    `json:"user_group"`
	PriceCurrency                    string    `json:"price_currency"`
	CurrencyRateMicrocredits         int64     `json:"currency_rate_microcredits"`
	VideoFormulaTokens               int64     `json:"video_formula_tokens"`
	ReferenceVideoDurationMillis     int64     `json:"reference_video_duration_ms"`
	ReferenceVideoPixels             int64     `json:"reference_video_pixels"`
	InputTokenPriceMicrocredits      int64     `json:"input_token_price_microcredits"`
	OutputTokenPriceMicrocredits     int64     `json:"output_token_price_microcredits"`
	CachedTokenPriceMicrocredits     int64     `json:"cached_token_price_microcredits"`
	CacheWriteTokenPriceMicrocredits int64     `json:"cache_write_token_price_microcredits"`
	UnitPriceMicrocredits            int64     `json:"unit_price_microcredits"`
	// Cost snapshot (O2/O4/B6): the upstream cost prices frozen at reserve,
	// kept next to the sale snapshot. Settlement, refund and restore never
	// rewrite these fields. Every nil amount means that cost line is unknown
	// (not configured): a nil must never be read as a free zero cost (B8
	// zero-value semantics); empty CostCurrency means the cost currency is
	// unknown as well.
	CostInputTokenPriceMicrocredits      *int64   `json:"cost_input_token_price_microcredits"`
	CostOutputTokenPriceMicrocredits     *int64   `json:"cost_output_token_price_microcredits"`
	CostCachedTokenPriceMicrocredits     *int64   `json:"cost_cached_token_price_microcredits"`
	CostCacheWriteTokenPriceMicrocredits *int64   `json:"cost_cache_write_token_price_microcredits"`
	CostUnitPriceMicrocredits            *int64   `json:"cost_unit_price_microcredits"`
	CostCurrency                         string   `json:"cost_currency"`
	CostCurrencyRateMicrocredits         *int64   `json:"cost_currency_rate_microcredits"`
	InputTokens                          int64    `json:"input_tokens"`
	OutputTokens                         int64    `json:"output_tokens"`
	CachedTokens                         int64    `json:"cached_tokens"`
	CacheWriteTokens                     int64    `json:"cache_write_tokens"`
	ActualDurationMillis                 int64    `json:"actual_duration_ms"`
	StartedAt                            time.Time `json:"started_at"`
	SettledAt                            time.Time `json:"settled_at"`
	RefundedAt                           time.Time `json:"refunded_at"`
	CreatedAt                            time.Time `json:"created_at"`
	UpdatedAt                            time.Time `json:"updated_at"`
	// CostMicrocredits is a read-time projection (NOT persisted), derived from
	// the frozen cost snapshot and usage facts using the same per-order rules as
	// OrderMetrics. nil = unknown (missing currency/rate, cost line or usage
	// fact); it never stands in for 0 and never re-prices from the current
	// catalog.
	CostMicrocredits *int64 `json:"cost_microcredits"`
}

// ReserveRequest places a hold. IdempotencyKey makes the reserve replay-safe
// per user: the store keeps a unique (user_id, idempotency_key) index.
//
// ReserveRequest is the trusted, server-side hold input: it carries the frozen
// price snapshot that later decides the settlement charge. The HTTP
// POST /billing/orders "reserve" action is therefore an administrator /
// operations surface only; a self-service user is never allowed to supply this
// snapshot. Future task wiring builds the request from a trusted BillingQuote on the
// server and calls Reserve internally.
// seam: billing / 受信服务端挂单输入（冻结价格快照 + 事务回调 Then），不出 HTTP wire
type ReserveRequest struct {
	UserID         string
	Capability     string
	IdempotencyKey string
	// OrderID is the optional pre-minted order id. Consumers that must write
	// their own rows inside Then (the S2 task seam) need the order id before
	// Reserve returns, so they mint it and pass it here. Empty makes Reserve
	// mint its own id, as before. A replay of (UserID, IdempotencyKey) returns
	// the stored order and keeps the stored id.
	OrderID                 string
	Microcredits            int64
	ChargeLimitSet          bool
	ChargeLimitMicrocredits int64
	MultiplierBPS           int64
	// ModelKey/LogicalModelID/ChannelID/ChannelModelID are the frozen model/route
	// facts persisted on the order. They carry key/id only, no display name.
	ModelKey       string
	LogicalModelID string
	ChannelID      string
	ChannelModelID string
	// Quantity is the explicit billable usage count (image count for fixed
	// image). 0 means not provided / unknown; the reserve path must not default
	// it to 1 to stand in for a missing fact.
	Quantity int64
	// Resolution and VideoSeconds are request-side selector facts passed through
	// to the cost source for tier matching only. They are not persisted on the
	// order and billing never derives a price from them; empty / 0 means unknown.
	Resolution   string
	VideoSeconds int64
	// BillingMode is "token" (empty means token), "per_second" or "fixed".
	BillingMode                      string
	PriceTierID                      string
	PriceTierVersion                 int64
	UserGroup                        string
	PriceCurrency                    string
	CurrencyRateMicrocredits         int64
	VideoFormulaTokens               int64
	ReferenceVideoDurationMillis     int64
	ReferenceVideoPixels             int64
	InputTokenPriceMicrocredits      int64
	OutputTokenPriceMicrocredits     int64
	CachedTokenPriceMicrocredits     int64
	CacheWriteTokenPriceMicrocredits int64
	UnitPriceMicrocredits            int64
	// Then, when non-nil, runs inside the reserve transaction after the order
	// row and its order_reserve hold are written and before the transaction
	// commits. The billing store owns that transaction and hands the callback
	// the open tx.Tx; the callback writes through that handle only and must not
	// begin, commit or roll back. Statements reach the driver verbatim, so the
	// callback rebinds its own SQL for the live dialect.
	//
	// A non-nil error from Then aborts the reserve: the order, the hold ledger
	// entry and every write the callback made (including DDL) are rolled back
	// together and Reserve returns an error. A reserve rejected before the
	// write (validation, insufficient credits, ...) never runs Then.
	//
	// Then runs only when this call creates the order. A replay of the same
	// (UserID, IdempotencyKey) returns the stored Order, writes nothing and
	// does not run Then. A consumer must therefore distinguish "this call
	// wrote" from "this call replayed": keep a local bool set inside Then (or
	// observe a write it made there), and on replay reload its own row by the
	// same idempotency key and compare the request fingerprint. Do not treat
	// the second call with that key as a new write, and do not infer replay
	// from the returned Order, which is the stored order in both cases.
	Then func(tx.Tx) error
}

// SettleRequest reports the measured usage of one order. The caller sends
// usage, never money: the order's recorded price snapshot decides what the
// usage costs. The token counts are used by token orders and
// ActualDurationMillis by per_second orders; fixed orders ignore both.
// seam: billing/order / worker 结算用量端口
type SettleRequest struct {
	OrderID              string
	InputTokens          int64
	OutputTokens         int64
	CachedTokens         int64
	CacheWriteTokens     int64
	ActualDurationMillis int64
	// Quantity is the actual delivered billable quantity (image count for a
	// fixed image order). 0 means not provided; a negative value is refused as
	// invalid. It only corrects the fixed image cost quantity; it does not
	// recompute the sale price or the reserved amount.
	Quantity int64
}

// Account is one user's balance snapshot.
type Account struct {
	UserID                string `json:"user_id"`
	AvailableMicrocredits int64  `json:"available_microcredits"`
	ReservedMicrocredits  int64  `json:"reserved_microcredits"`
	Version               int64  `json:"version"`
}

// LedgerEntry is one append-only balance movement. ReferenceKey is the
// idempotency key enforced by a unique index; a replay applies nothing.
//
// AvailableDeltaMicrocredits and ReservedDeltaMicrocredits are the signed
// movements the row applied to the two balance buckets. The store writes the
// same values it applies to the account, reads them back for every row and
// keeps them immutable afterwards. Orders.CommitNew and
// Orders.CommitTransition take entries with these two fields set; Apply
// persists the deltas passed to it. Both fields are additive members of the
// serialized entry: the HTTP ledger page returns the api type as-is, so they
// appear on the wire alongside the snapshots and older readers can ignore them.
type LedgerEntry struct {
	ID                         string    `json:"id"`
	UserID                     string    `json:"user_id"`
	EntryType                  string    `json:"entry_type"`
	AmountMicrocredits         int64     `json:"amount_microcredits"`
	AvailableAfterMicrocredits int64     `json:"available_after_microcredits"`
	ReservedAfterMicrocredits  int64     `json:"reserved_after_microcredits"`
	AvailableDeltaMicrocredits int64     `json:"available_delta_microcredits"`
	ReservedDeltaMicrocredits  int64     `json:"reserved_delta_microcredits"`
	ReferenceKey               string    `json:"reference_key"`
	OrderID                    string    `json:"order_id"`
	ActorUserID                string    `json:"actor_user_id"`
	Memo                       string    `json:"memo"`
	CreatedAt                  time.Time `json:"created_at"`
}

// WalletCommand multiplexes the wallet writes so the wallet facade keeps three
// methods. Kind is "redeem", "grant" or "batch".
// seam: billing/wallet / 钱包写多路复用命令（含 Then 回调）
type WalletCommand struct {
	Kind         string
	UserID       string
	ActorUserID  string
	Microcredits int64
	Code         string
	ClientIP     string
	Count        int
	Note         string
	ReferenceKey string
	// ExpiresAt is the optional batch expiry of a "batch" command. The zero
	// time means the batch never expires.
	ExpiresAt time.Time
	// BatchID is the pre-generated id of a "batch" command. The Module mints it
	// before the write so its audit entry can name the same batch; the wallet
	// falls back to a fresh id when it is empty.
	BatchID string
	// Then is the governance callback run inside the transaction of the write
	// that actually happened. It is set by the Module for audited admin actions.
	Then func(tx.Tx) error
}

// RedeemBatch is one generated batch of redeem codes. On the administrator
// list read RedeemedCount, AvailableCount and ExpiredCount are filled from the
// codes table and Status is derived: "disabled" when the batch was explicitly
// disabled, otherwise "expired" when the expiry is at or before now and not
// every code is redeemed, otherwise "redeemed" when RedeemedCount equals Count,
// otherwise "active". AvailableCount is the unredeemed, non-expired code
// count; ExpiredCount is the unredeemed expired code count. On creation Codes
// carries the generated plaintext codes once and Status is "active"; they are
// not stored and no later read returns them. ExpiresAt is optional; the zero
// time means no expiry.
type RedeemBatch struct {
	ID             string    `json:"id"`
	CreatedBy      string    `json:"created_by"`
	Count          int       `json:"count"`
	RedeemedCount  int       `json:"redeemed_count"`
	AvailableCount int       `json:"available_count"`
	ExpiredCount   int       `json:"expired_count"`
	Status         string    `json:"status"`
	Disabled       bool      `json:"disabled"`
	Microcredits   int64     `json:"microcredits"`
	Note           string    `json:"note"`
	CreatedAt      time.Time `json:"created_at"`
	DisabledAt     time.Time `json:"disabled_at"`
	DisabledBy     string    `json:"disabled_by"`
	ExpiresAt      time.Time `json:"expires_at"`
	Codes          []string  `json:"codes"`
}

// Incident is injected evidence about the work an order paid for. Billing owns
// the order; it does not own task state, so the task capability reports facts
// and the refund rule stays here.
//
// ResultPersistenceFailed and ProviderSucceeded are the two extra facts the
// automatic refund rule must exclude: a task that failed only because its
// result could not be persisted, or one whose provider call actually succeeded,
// must never be auto-refunded from failed/cancelled evidence alone.
// seam: billing/incident / 内部对账证据快照
type Incident struct {
	OrderID                 string
	TaskStatus              string // "failed", "canceled", "succeeded", "unknown"
	MediaRestored           bool   // media recovery evidence exists
	ResultPersistenceFailed bool   // the task result could not be persisted
	ProviderSucceeded       bool   // the upstream provider reported success
}

// TopupEntry is the idempotent ledger landing point a paid top-up calls through.
// The reference key is "payment:<orderID>": a repeat call with the same key
// applies nothing a second time and returns the already-credited result. The
// payment capability owns the checkout, the callback and the reconciliation;
// billing only owns the wallet ledger movement.
// seam: billing/topup / 支付充值幂等账本落点（payment 跨域 seam）
type TopupEntry struct {
	UserID       string
	OrderID      string
	ReferenceKey string
	// AmountMicrocredits is the credited microcredit value (product value).
	AmountMicrocredits int64
	Memo               string
}

// ReversalResult is the outcome of a top-up credit. AlreadyCredited is true when
// the reference key was recorded by an earlier call.
// seam: billing/topup / 充值记账结果端口
type TopupResult struct {
	AvailableMicrocredits int64
	AlreadyCredited       bool
}

// ReversalEntry is the idempotent negative ledger landing point a paid top-up
// reversal calls through. The whole credited amount is reversed; no partial
// reversal exists. The reference key is "payment_reversal:<orderID>": a repeat
// call carrying the same body applies nothing a second time and returns the
// already-reversed result; the same key with a different body (different user,
// order or amount) is a classified conflict, never a second row. The payment
// capability owns the refund decision and the reconciliation; billing only owns
// the fail-closed wallet deduction, its same-transaction audit entry and the
// ledger row.
// seam: billing/topup-reversal / 支付充值冲正幂等账本落点（payment 跨域 seam）
type ReversalEntry struct {
	UserID       string
	OrderID      string
	ReferenceKey string
	// ActorUserID records the caller the audit entry attributes the reversal
	// to; it is required, so the audit entry is never anonymous.
	ActorUserID string
	// Reason is the required audit reason recorded in the same transaction.
	Reason string
	Memo   string
	// AmountMicrocredits is the positive magnitude deducted back from the
	// available balance.
	AmountMicrocredits int64
}

// ReversalResult is the outcome of a top-up reversal. AlreadyReversed is true
// when the reference key was recorded by an earlier call.
// seam: billing/topup-reversal / 充值冲正结果端口
type ReversalResult struct {
	AvailableMicrocredits int64
	AlreadyReversed      bool
}

// Reverser is the billing public contract used by capability/payment to reverse
// a credited top-up after its refund, over the contract edge with the billing
// api ReversalEntry / ReversalResult types directly.
type Reverser interface {
	ReverseCredits(ctx context.Context, req ReversalEntry) (ReversalResult, error)
}

// Thresholds are the two operations clocks and are configurable per capability
// (text, video, ...): the patrol clock never drives the refund decision.
// AutoRefundDisabled is the fail-closed operations switch: zero (false) keeps
// automatic refunds enabled so existing callers stay compatible, while the
// assembly resolver sets it to true when the policysettings switch is missing,
// false, or malformed.
// seam: billing/operations / 运营时钟阈值（time.Duration），policy 配置端口
type Thresholds struct {
	// ReviewStaleAfter marks an order "stale" for the operations patrol.
	ReviewStaleAfter time.Duration
	// AutoRefundCutoff marks an order eligible for the automatic refund scan.
	AutoRefundCutoff time.Duration
	// AutoRefundDisabled suppresses the automatic refund scan when true. The
	// zero value is enabled for backward compatibility with existing callers.
	AutoRefundDisabled bool
}

// Normalized fills zero fields with the contract defaults, so a partially
// configured capability still behaves safely.
func (t Thresholds) Normalized() Thresholds {
	if t.ReviewStaleAfter <= 0 {
		t.ReviewStaleAfter = BillingReviewStaleAfter
	}
	if t.AutoRefundCutoff <= 0 {
		t.AutoRefundCutoff = AutoRefundRunningCutoff
	}
	return t
}

// AdminUserTotals is the administrator recharge / consumption projection for
// one account. Both totals are computed from the ledger on read: there is no
// persisted totals table. RechargedMicrocredits sums declared paid top-ups;
// ConsumedMicrocredits is the settle amount net of refunds.
// seam: billing/admin-accounts / 单账户充值/消耗读模型（端口 map 值）
type AdminUserTotals struct {
	RechargedMicrocredits int64
	ConsumedMicrocredits  int64
}

// AdminAccountsReader projects balance snapshots and recharge/consumption
// totals for a bounded set of user IDs. It reads only billing-owned account
// rows and never reads identity's users table.
type AdminAccountsReader interface {
	AdminAccounts(ctx context.Context, userIDs []string) (map[string]Account, error)
	// AdminTotalsByUserIDs projects the recharge/consumption totals of the
	// trimmed, deduplicated, non-empty user IDs, aggregated from the ledger on
	// read. Missing accounts carry zero totals; an oversized ID list is refused
	// by the admin facade before any read.
	AdminTotalsByUserIDs(ctx context.Context, userIDs []string) (map[string]AdminUserTotals, error)
}

// BillingAdminOverviewReader is the cross-user overview-total read axis. It returns the
// aggregate available balance figure behind the overview balance card. It reads
// only billing-owned account rows and never reads identity's users table, and
// keeps a separate narrow seam from AdminAccountsReader (per-user snapshots /
// totals) and AdminOrderMetricsReader (order cost/profit metrics) so each
// overview axis keeps its own contract edge.
type BillingAdminOverviewReader interface {
	// TotalAvailableMicrocredits returns the sum of every account's available
	// balance. Reserved credits are excluded; an empty account table yields
	// zero.
	TotalAvailableMicrocredits(ctx context.Context) (int64, error)
}

// CreditPolicy is the administrator-configurable credit issuance policy
// document. SignupBonusMicrocredits and CheckinBonusMicrocredits default to 0
// so no bonus credits are minted until explicitly configured. Enabled defaults
// to true when evaluating the policy; DailyCheckinEnabled defaults to false.
type CreditPolicy struct {
	SignupBonusMicrocredits  int64 `json:"signup_bonus_microcredits"`
	CheckinBonusMicrocredits int64 `json:"checkin_bonus_microcredits"`
	Enabled                  bool  `json:"enabled"`
	DailyCheckinEnabled      bool  `json:"daily_checkin_enabled"`
}

// CreditPolicyManager owns the administrator read/write path for the credit
// policy document. Reads return the policy plus its revision; writes are CAS
// against expectedRevision and reject negative bonus amounts with
// ErrInvalidRequest.
type CreditPolicyManager interface {
	CreditPolicy(ctx context.Context) (CreditPolicy, int64, error)
	SaveCreditPolicy(ctx context.Context, actorUserID string, policy CreditPolicy, expectedRevision int64) (int64, error)
	ResetCreditPolicy(ctx context.Context, actorUserID string, expectedRevision int64) (int64, error)
}

// PrepareRetryRequest re-arms an in-flight billing order (reserved or running)
// for a task retry without placing a second hold or writing a ledger row.
//
// Only reserved and running orders keep an intact hold that can be re-armed in
// place; settled, uncertain and refunded orders are refused with
// ErrRetryNotAllowed (uncertain orders must be resolved by an operator first,
// and settled or refunded orders require a new reserve order).
//
// IdempotencyKey is required and identifies this retry request. Because
// billing_orders has no retry-log table and PrepareRetry moves no ledger entry,
// durable deduplication of IdempotencyKey belongs to the caller's Then
// callback (for example task_retry_requests written through the same tx.Tx).
//
// Now overrides the refreshed updated_at timestamp on the order; the zero time
// uses the capability's injected clock.
//
// Then, when non-nil, runs last inside the billing store's atomic transaction
// after the conditional order lock/update; returning a non-nil error rolls
// back the updated_at touch and every write the callback made.
type PrepareRetryRequest struct {
	OrderID        string
	IdempotencyKey string
	Now            time.Time
	Then           func(tx.Tx) error
}

// RetryPreparer is the narrow billing contract used by task retry flows to
// verify an intact hold and run the task's retry transition inside one store
// transaction. It is kept separate from OrderManager so existing OrderManager
// consumers and fakes stay unchanged.
type RetryPreparer interface {
	PrepareRetry(ctx context.Context, req PrepareRetryRequest) (Order, error)
}
