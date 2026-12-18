// Package api is the only public surface of capability/payment: the top-up
// checkout, the provider callback accounting and the T+1 reconciliation. The
// wallet ledger, usage orders, pricing snapshots and redeem codes stay in
// billing; affiliate binding and commission rules live in capability/affiliate,
// reached through the assembly-injected Creditor and CommissionSink ports.
//
// Money never appears as float64 in this capability. Every amount is an
// integer number of microcredits carried in math/big.Int; CreditScale =
// 1_000_000 microcredits is one credit.
package api

import (
	"context"
	"math/big"
	"time"
)

// MaxActiveOrdersPerUser is the per-user in-flight checkout cap.
const MaxActiveOrdersPerUser = 5

// MaxNotifyBodyBytes is the callback body cap: anything above it is refused
// before a signature is even checked.
const MaxNotifyBodyBytes = 1 << 20

// MaxExportRows is the reconciliation export cap.
const MaxExportRows = 10000

// Pay owns the top-up checkout, the provider callback and the T+1
// reconciliation report. It is the contract the module root implements; a use
// case never reaches a payment subpackage directly.
type Pay interface {
	// CreateOrder starts a top-up checkout. At most MaxActiveOrdersPerUser
	// orders may be in flight per user.
	CreateOrder(ctx context.Context, userID, productID, idempotencyKey string) (PaymentOrder, error)
	// HandleNotify credits a paid top-up exactly once per payment order.
	HandleNotify(ctx context.Context, notification Notification) (PaymentOrder, error)
	// Reconcile compares one day of provider settlements with the ledger.
	Reconcile(ctx context.Context, day string) (ReconcileReport, error)
	// ExportCSV renders the reconciliation rows as CSV: formula-injection safe
	// and bounded by MaxExportRows.
	ExportCSV(ctx context.Context, day string) ([]byte, error)
}

// Maintenance is the narrow operational surface the scheduler reaches. The
// module root keeps the public maintenance methods; internal subpackages do
// not leak their own result types through these signatures.
type Maintenance interface {
	// RetryPaymentNotifications replays due failed callbacks at now, at most
	// limit rows. The first return value is the number of rows processed to a
	// terminal state.
	RetryPaymentNotifications(ctx context.Context, now time.Time, limit int) (int, error)
	// CloseExpiredOrders closes unpaid checkouts older than the payment window
	// and returns their reserved stock. It returns the number closed.
	CloseExpiredOrders(ctx context.Context, now time.Time, limit int) (int, error)
}

// PaymentOrder is one top-up checkout.
type PaymentOrder struct {
	ID              string
	UserID          string
	ProductID       string
	Provider        string
	ProviderOrderID string
	// TradeNo is the provider-side transaction number of a paid top-up. It is
	// required for a paid callback and unique per provider while non-empty.
	TradeNo string
	// AmountCents is the order price in cents. PaidCents is what the provider
	// actually collected; a paid callback must report exactly AmountCents.
	AmountCents int64
	PaidCents   int64
	Currency    string
	Status      string
	// CreditedMicrocredits is the microcredit value granted on this product.
	CreditedMicrocredits big.Int
	StockReserved        bool
	IdempotencyKey       string
	PayURL               string
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

// Product is one top-up product. Kind is "credits" (empty means credits for
// rows written before the column existed) or "storage"; storage products carry
// the entitlement bytes, duration in days and the per-user purchase cap.
// PerUserLimit 0 means no extra per-user cap beyond the stock.
type Product struct {
	ID           string
	Name         string
	Kind         string
	Microcredits big.Int
	PriceCents   int64
	Currency     string
	Stock        int64
	Active       bool
	StorageBytes int64
	StorageDays  int64
	PerUserLimit int64
}

// Notification is a provider callback. Raw is the untouched body; Signature is
// whatever the provider signed with. Status is the normalized provider status
// ("paid", "closed", "failed"), filled by the Gateway parser.
//
// Attempts, NextAttemptAt and LastError are the durable inbox retry state read
// back from payment_notifications. They are zero on a notification as it
// arrives from the provider; the maintenance retry reads a failed inbox row
// into a Notification to replay the same callback body.
type Notification struct {
	Provider        string
	EventID         string
	ProviderOrderID string
	// TradeNo is the provider-side transaction number. It is required on a
	// paid callback.
	TradeNo    string
	Signature  string
	PaidCents  int64
	Currency   string
	Status     string
	Raw        []byte
	ReceivedAt time.Time
	// Attempts is how many delivery attempts have failed for this inbox row.
	Attempts int
	// NextAttemptAt is when a failed row becomes due again. The zero time means
	// no retry remains (the row is exhausted).
	NextAttemptAt time.Time
	// LastError is the truncated text of the most recent failure.
	LastError string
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

// TopupCredit is the idempotent ledger landing point a paid top-up calls
// through. The reference key is "payment:<orderID>": a repeat call with the
// same key returns the already-credited result and never writes a second row.
//
// This DTO is payment-owned: the billing adapter translates it onto the
// billing ledger entry. Payment does not reference billing api types.
type TopupCredit struct {
	UserID       string
	OrderID      string
	ReferenceKey string
	// AmountMicrocredits is the credited microcredit value (product value).
	AmountMicrocredits big.Int
	Memo               string
}

// CreditResult is the outcome of a top-up credit. AlreadyCredited is true when
// the reference key was recorded by an earlier call.
type CreditResult struct {
	AvailableMicrocredits big.Int
	AlreadyCredited       bool
}

// CommissionRequest is one affiliate commission to record after a paid credits
// order. The seam is injected by assembly, which adapts this port onto the
// affiliate capability; payment never imports affiliate, and the affiliate
// rule (binding lookup, rate, idempotency) stays there.
type CommissionRequest struct {
	ReferredUserID   string
	OrderID          string
	BaseMicrocredits big.Int
}
