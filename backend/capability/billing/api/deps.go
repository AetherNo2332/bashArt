package api

import (
	"context"
	"math/big"
	"time"
)

// The interfaces below are the persistence and integration ports of the
// capability. They are declared here so assembly/ can implement them once and
// inject them; every invariant subpackage declares a structurally identical
// local interface instead of importing this file (guard G3).

// Ledger is the one and only landing point for balance movement. Every credit
// change in the capability goes through Apply, which appends one entry with its
// unique reference_key and moves the account in the same transaction.
type Ledger interface {
	// Apply appends entry and moves the account by the two signed deltas. A
	// duplicate reference_key applies nothing and returns applied=false with
	// the current account. The stored snapshots are computed by the adapter
	// inside the transaction, so concurrent callers cannot persist stale ones.
	Apply(ctx context.Context, entry LedgerEntry, availableDelta, reservedDelta big.Int) (Account, bool, error)
	// Account returns the current balance snapshot of one user.
	Account(ctx context.Context, userID string) (Account, error)
	// Entries pages one user's ledger, newest first, filtered by entry types
	// (nil means every type).
	Entries(ctx context.Context, userID string, entryTypes []string, limit, offset int) ([]LedgerEntry, int64, error)
}

// Orders is the billing_orders persistence seam. State changes are conditional
// updates, so an illegal transition is rejected by the database as well as by
// the state machine.
type Orders interface {
	// Insert stores a new order. The unique (user_id, idempotency_key) index
	// makes a replay return the stored order with created=false.
	Insert(ctx context.Context, order Order) (Order, bool, error)
	// Get loads one order by id. A missing row yields the zero Order and no error;
	// callers decide whether absence is ErrNotFound for their use case.
	Get(ctx context.Context, orderID string) (Order, error)
	// Update writes order if its current status is expectedStatus and returns
	// the stored row. A status mismatch is ErrIllegalTransition.
	Update(ctx context.Context, order Order, expectedStatus string) (Order, error)
}

// Patrol is the operational reporting seam: the patrol and refund scans read
// through it, and the T+1 reconciliation run is recorded through it.
type Patrol interface {
	// Scan returns orders in the given statuses whose updated_at is at or
	// before updatedBefore, newest first, at most limit rows.
	Scan(ctx context.Context, statuses []string, updatedBefore time.Time, limit int) ([]Order, error)
	// ActivePayments counts the user's in-flight top-up orders.
	ActivePayments(ctx context.Context, userID string) (int64, error)
	// RecordReconciliation stores one reconciliation run and its item rows.
	RecordReconciliation(ctx context.Context, report ReconcileReport) error
}

// Backoff is the KV seam for the automatic refund retry state. It must behave
// like Redis `SET key value EX ttl`: state never lives in a process map.
type Backoff interface {
	// Load returns the stored expiry for key.
	Load(ctx context.Context, key string) (time.Time, bool, error)
	// Store writes key with an absolute expiry.
	Store(ctx context.Context, key string, until time.Time) error
	// Clear removes key; clearing a missing key is not an error.
	Clear(ctx context.Context, key string) error
}

// Shop is the redeem-code and top-up product seam.
type Shop interface {
	// PublishBatch stores one redeem batch and its codes atomically.
	PublishBatch(ctx context.Context, batch RedeemBatch) error
	// ClaimCode marks code redeemed by userID at the given time and returns
	// its value. An unknown code is ErrNotFound; an already redeemed code is
	// ErrInvalidRequest.
	ClaimCode(ctx context.Context, code, userID string, at time.Time) (big.Int, error)
	// Product returns one top-up product. A missing row is reported as the zero Product.
	Product(ctx context.Context, productID string) (Product, error)
}

// Payments is the payment_orders seam.
type Payments interface {
	// Create stores a checkout and reserves one stock unit of its product,
	// returning the stored row with StockReserved set. A replay of the same
	// (user_id, idempotency_key) returns the stored row with created=false. An
	// empty product stock is ErrLimitExceeded.
	Create(ctx context.Context, order PaymentOrder) (PaymentOrder, bool, error)
	// Find returns the payment order a provider reference points at; an
	// unknown reference is reported as the zero PaymentOrder.
	Find(ctx context.Context, provider, providerOrderID string) (PaymentOrder, error)
	// Advance writes order if its status is still expectedStatus. When the
	// stored row had StockReserved set and order.StockReserved is false, the
	// adapter returns that stock unit to the product.
	Advance(ctx context.Context, order PaymentOrder, expectedStatus string) (PaymentOrder, error)
}

// Gateway is the payment provider ABI seam (signature verification, checkout
// creation, settlement pulls). The concrete adapter owns transport and retry;
// this capability owns the accounting.
type Gateway interface {
	// Open starts a checkout and returns the provider order id and pay URL.
	Open(ctx context.Context, order PaymentOrder) (providerOrderID, payURL string, err error)
	// Parse verifies the callback signature and normalizes the wire body. A
	// bad signature is ErrSignatureInvalid.
	Parse(ctx context.Context, notification Notification) (Notification, error)
	// Settlements returns the provider-side paid records of one day, each
	// projected onto the provider fields of PaymentOrder.
	Settlements(ctx context.Context, day string) ([]PaymentOrder, error)
}

// Profiles is the referral seam: profile lookup, binding and commission rows.
// Codes are lowercased by the caller before they reach an adapter, so stored
// referral codes are always lowercase.
type Profiles interface {
	// Lookup resolves a referral code to its owner and commission basis points.
	Lookup(ctx context.Context, code string) (referrerUserID string, commissionBPS int64, err error)
	// Bind records referredUserID under the code's owner. The unique
	// referred_user_id index makes a second bind a no-op (bound=false).
	Bind(ctx context.Context, code, referredUserID string, at time.Time) (referrerUserID string, bound bool, err error)
	// Record stores one commission row; the unique reference_key makes the
	// write idempotent (recorded=false on replay).
	Record(ctx context.Context, commission CommissionRequest) (bool, error)
}

// Deps is the complete dependency statement of the billing capability: eight
// narrow ports plus four injected pure functions. There is no option bag and no
// post-construction injection.
type Deps struct {
	Ledger   Ledger
	Orders   Orders
	Patrol   Patrol
	Backoff  Backoff
	Shop     Shop
	Payments Payments
	Gateway  Gateway
	Profiles Profiles

	// Now is injected so every timestamp is deterministic in tests.
	Now func() time.Time
	// NewID mints order, entry and batch identities (UUIDv7 in production).
	NewID func() (string, error)
	// Thresholds resolves the two operations clocks per capability. It may be
	// nil: every consumer then falls back to the contract defaults.
	Thresholds func(capability string) Thresholds
	// Facts reports the task/media evidence behind the given orders. Billing
	// does not own task state, so assembly injects the task capability query
	// here; unknown orders are simply absent from the answer.
	Facts func(ctx context.Context, orderIDs []string) ([]Incident, error)
	// Provider is the active payment provider name. It is configuration, read
	// once by assembly/ and injected — never a process environment lookup.
	Provider string
}
