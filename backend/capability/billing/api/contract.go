// Package api is the only public surface of capability/billing: the credit
// ledger, the order state machine, the single quote implementation of the
// repository, payments, refunds and referral commissions.
//
// Money never appears as float64 anywhere in this capability. Every amount is
// an integer number of microcredits carried in math/big.Int, where
// CreditScale = 1_000_000 microcredits is one credit.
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
//	order_settle          magnitude A           0           -A
//	order_refund          magnitude X          +X          -X
//
// so that available + reserved always equals the running sum of the movement
// value, and any ledger row can be reconciled against the snapshots it stores.
package api

import (
	"context"
	"math/big"
	"time"
)

// BillingReviewStaleAfter is the default age at which an in-flight order shows
// up on the operations patrol. It is an alarm clock, not a refund rule.
const BillingReviewStaleAfter = 15 * time.Minute

// AutoRefundRunningCutoff is the default age after which an in-flight order
// becomes eligible for the automatic refund scan. Both clocks are defaults for
// Thresholds and are overridable per capability.
const AutoRefundRunningCutoff = 40 * time.Minute

// Quoter is the only pricing implementation in the repository. Business
// domains ask it for a quote and persist the returned breakdown; they never
// recompute prices themselves.
type Quoter interface {
	Quote(ctx context.Context, req QuoteRequest) (Quote, error)
}

// OrderManager owns the billing order state machine
// (reserved | running | settled | refunded | uncertain). Every method is a
// guarded transition: an illegal transition is an error, never a silent write.
type OrderManager interface {
	// Reserve places a hold: available -> reserved, and records order_reserve.
	Reserve(ctx context.Context, req ReserveRequest) (Order, error)
	// MarkRunning records that the provider accepted the work.
	MarkRunning(ctx context.Context, orderID, providerReqID string) (Order, error)
	// Settle consumes the actual charge and releases nothing else.
	Settle(ctx context.Context, orderID string, actualMicrocredits big.Int) (Order, error)
	// Refund returns an amount of the held remainder to available.
	Refund(ctx context.Context, orderID string, amountMicrocredits big.Int, actorUserID, reason string) (Order, error)
	// MarkUncertain parks the order for human review.
	MarkUncertain(ctx context.Context, orderID, reason string) (Order, error)
	// AdminResolve settles or refunds an uncertain order by an operator.
	AdminResolve(ctx context.Context, actorUserID, orderID, action string, amountMicrocredits big.Int, note string) (Order, error)
}

// Wallet exposes the balance, the ledger and the three credit-granting writes.
type Wallet interface {
	Account(ctx context.Context, userID string) (Account, error)
	// Ledger pages one user's entries. entryType "income" is the aggregate of
	// every credit-in type (see the package doc); any other value is an exact
	// entry type.
	Ledger(ctx context.Context, userID, entryType string, limit, offset int) ([]LedgerEntry, int64, error)
	Redeem(ctx context.Context, userID, code, clientIP string) (Account, error)
	CreateRedeemBatch(ctx context.Context, actorUserID string, amountMicrocredits big.Int, count int, note string) (RedeemBatch, error)
	AdminGrant(ctx context.Context, actorUserID, userID string, amountMicrocredits big.Int, memo string) (Account, error)
}

// Pay owns the top-up checkout, the provider callback and the T+1
// reconciliation report.
type Pay interface {
	// CreateOrder starts a top-up checkout. At most five orders may be in
	// flight per user (payment.MaxActiveOrdersPerUser).
	CreateOrder(ctx context.Context, userID, productID, idempotencyKey string) (PaymentOrder, error)
	// HandleNotify credits a paid top-up exactly once per payment order.
	HandleNotify(ctx context.Context, notification Notification) (PaymentOrder, error)
	// Reconcile compares one day of provider settlements with the ledger.
	Reconcile(ctx context.Context, day string) (ReconcileReport, error)
	// ExportCSV renders the reconciliation rows as CSV: formula-injection safe
	// and bounded by payment.MaxExportRows.
	ExportCSV(ctx context.Context, day string) ([]byte, error)
}

// QuoteRequest is a fully specified pricing input. The caller resolves model,
// price tier and multiplier BPS before asking; the quoter never reads config.
type QuoteRequest struct {
	// Capability selects the formula: "text", "image" or "video".
	Capability string
	// ImageCount is the number of generated images for the image formula.
	// Zero means one image.
	ImageCount int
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
	TokenMicrocredits big.Int
}

// Quote is an auditable price: the total plus one line per formula component.
type Quote struct {
	Capability    string
	OutputTokens  int64
	Microcredits  big.Int
	MultiplierBPS int64
	Lines         []QuoteLine
}

// QuoteLine is one component of a Quote.
type QuoteLine struct {
	Label            string
	Quantity         int64
	UnitMicrocredits big.Int
	Microcredits     big.Int
}

// Order is one billing order with its full price snapshot.
type Order struct {
	ID                      string
	UserID                  string
	Capability              string
	Status                  string
	ReservedMicrocredits    big.Int
	ActualMicrocredits      big.Int
	RefundedMicrocredits    big.Int
	ChargeLimitSet          bool
	ChargeLimitMicrocredits big.Int
	MultiplierBPS           int64
	ProviderReqID           string
	IdempotencyKey          string
	UncertainReason         string
	StartedAt               time.Time
	SettledAt               time.Time
	RefundedAt              time.Time
	CreatedAt               time.Time
	UpdatedAt               time.Time
}

// ReserveRequest places a hold. IdempotencyKey makes the reserve replay-safe
// per user: the store keeps a unique (user_id, idempotency_key) index.
type ReserveRequest struct {
	UserID                  string
	Capability              string
	IdempotencyKey          string
	Microcredits            big.Int
	ChargeLimitSet          bool
	ChargeLimitMicrocredits big.Int
	MultiplierBPS           int64
}

// Account is one user's balance snapshot.
type Account struct {
	UserID                string
	AvailableMicrocredits big.Int
	ReservedMicrocredits  big.Int
	Version               int64
}

// LedgerEntry is one append-only balance movement. ReferenceKey is the
// idempotency key enforced by a unique index; a replay applies nothing.
type LedgerEntry struct {
	ID                         string
	UserID                     string
	EntryType                  string
	AmountMicrocredits         big.Int
	AvailableAfterMicrocredits big.Int
	ReservedAfterMicrocredits  big.Int
	ReferenceKey               string
	OrderID                    string
	ActorUserID                string
	Memo                       string
	CreatedAt                  time.Time
}

// WalletCommand multiplexes the wallet writes so the wallet facade keeps three
// methods. Kind is "redeem", "grant" or "batch".
type WalletCommand struct {
	Kind         string
	UserID       string
	ActorUserID  string
	Microcredits big.Int
	Code         string
	ClientIP     string
	Count        int
	Note         string
	ReferenceKey string
}

// RedeemBatch is one generated batch of redeem codes.
type RedeemBatch struct {
	ID           string
	CreatedBy    string
	Count        int
	Microcredits big.Int
	Note         string
	CreatedAt    time.Time
	Codes        []string
}

// Incident is injected evidence about the work an order paid for. Billing owns
// the order; it does not own task state, so the task capability reports facts
// and the refund rule stays here.
type Incident struct {
	OrderID       string
	TaskStatus    string // "failed", "canceled", "succeeded", "unknown"
	MediaRestored bool   // media recovery evidence exists
}

// PaymentOrder is one top-up checkout.
type PaymentOrder struct {
	ID                   string
	UserID               string
	ProductID            string
	Provider             string
	ProviderOrderID      string
	AmountCents          int64
	Currency             string
	Status               string
	CreditedMicrocredits big.Int
	StockReserved        bool
	IdempotencyKey       string
	PayURL               string
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

// Product is one top-up product.
type Product struct {
	ID           string
	Name         string
	Microcredits big.Int
	PriceCents   int64
	Currency     string
	Stock        int64
	Active       bool
}

// Notification is a provider callback. Raw is the untouched body; Signature is
// whatever the provider signed with. Status is the normalized provider status
// ("paid", "closed", "failed"), filled by the Gateway parser.
type Notification struct {
	Provider        string
	EventID         string
	ProviderOrderID string
	Signature       string
	PaidCents       int64
	Currency        string
	Status          string
	Raw             []byte
	ReceivedAt      time.Time
}

// Thresholds are the two operations clocks and are configurable per capability
// (text, video, ...): the patrol clock never drives the refund decision.
type Thresholds struct {
	// ReviewStaleAfter marks an order "stale" for the operations patrol.
	ReviewStaleAfter time.Duration
	// AutoRefundCutoff marks an order eligible for the automatic refund scan.
	AutoRefundCutoff time.Duration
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

// ReconcileReport is the T+1 result. Items are "kind|payment_order_id|detail"
// rows, already classified for the operator.
type ReconcileReport struct {
	Day        string
	RunID      string
	Checked    int64
	Mismatched int64
	Items      []string
}

// CommissionRequest is one referral commission to record and credit.
type CommissionRequest struct {
	ReferrerUserID   string
	ReferredUserID   string
	OrderID          string
	BaseMicrocredits big.Int
	ReferenceKey     string
}
