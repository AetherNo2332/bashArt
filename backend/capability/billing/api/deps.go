package api

import (
	"context"
	"math/big"
	"time"

	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/tx"
)

// The interfaces below are the persistence and integration ports of the
// capability. They are declared here so assembly/ can implement them once and
// inject them; every invariant subpackage declares a structurally identical
// local interface instead of importing this file (guard G3).

// Ledger is the single-row landing point for balance movement: the wallet,
// referral and payment writes go through Apply, which appends one entry with
// its unique reference_key and moves the account in the same transaction.
// Order movements carry the same ledger row shape but land inside the order's
// own transaction: Orders.CommitNew / Orders.CommitTransition apply the
// entries' stored deltas together with the order write and do not call Apply.
type Ledger interface {
	// Apply appends entry and moves the account by the two signed deltas. A
	// duplicate reference_key applies nothing and returns applied=false with
	// the current account. The stored snapshots are computed by the adapter
	// inside the transaction, so concurrent callers cannot persist stale ones.
	// The applied deltas are stored on the row as well; order movements are
	// written through Orders.CommitNew / Orders.CommitTransition, which apply
	// the entries' stored deltas in the order's own transaction.
	Apply(ctx context.Context, entry LedgerEntry, availableDelta, reservedDelta big.Int) (Account, bool, error)
	// ApplyThen is Apply with a callback run inside the same transaction after
	// the movement lands. A duplicate reference_key applies nothing and never
	// runs the callback; a callback error rolls the whole movement back.
	ApplyThen(ctx context.Context, entry LedgerEntry, availableDelta, reservedDelta big.Int, then func(tx.Tx) error) (Account, bool, error)
	// Account returns the current balance snapshot of one user.
	Account(ctx context.Context, userID string) (Account, error)
	// Entries pages one user's ledger, newest first in the ledger's explicit
	// per-user order (not by wall-clock text or random uuid low bits), filtered
	// by entry types (nil means every type).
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
	// CommitNew inserts a new order and applies its ledger entries in one
	// transaction: either the row and every movement commit, or neither does.
	// A replay of the same (user_id, idempotency_key) returns the stored order
	// with created=false and applies nothing. The entries carry their signed
	// deltas in AvailableDeltaMicrocredits and ReservedDeltaMicrocredits; a
	// duplicate reference_key inside the commit is an error, never a silent
	// skip, because the order row is about to be written.
	CommitNew(ctx context.Context, order Order, entries []LedgerEntry) (Order, bool, error)
	// CommitNewThen is CommitNew with a callback run as the last step of the
	// same transaction. A replay (created=false) runs no callback.
	CommitNewThen(ctx context.Context, order Order, entries []LedgerEntry, then func(tx.Tx) error) (Order, bool, error)
	// CommitTransition writes order if its current status is expectedStatus and
	// applies its ledger entries in the same transaction. The conditional
	// update runs first: when it affects no row (a concurrent writer already
	// moved the order) the transaction is rolled back with ErrIllegalTransition
	// and no ledger entry is applied. Any ledger failure rolls the order write
	// back as well and returns the failure to the caller. The entries carry
	// their signed deltas in AvailableDeltaMicrocredits and
	// ReservedDeltaMicrocredits and must belong to this order/user.
	CommitTransition(ctx context.Context, currentStatus string, order Order, entries []LedgerEntry) (Order, error)
	// CommitTransitionThen is CommitTransition with a callback run as the last
	// step of the same transaction. A callback error rolls the transition back.
	CommitTransitionThen(ctx context.Context, currentStatus string, order Order, entries []LedgerEntry, then func(tx.Tx) error) (Order, error)
}

// Patrol is the operational reporting seam: the patrol and refund scans read
// through it, and the T+1 reconciliation run is recorded through it.
type Patrol interface {
	// Scan returns orders in the given statuses whose updated_at is at or
	// before updatedBefore, newest first, at most limit rows.
	Scan(ctx context.Context, statuses []string, updatedBefore time.Time, limit int) ([]Order, error)
	// ScanCreatedBefore pages the in-flight orders by the explicit
	// (created_at, id) cursor, newest first: rows strictly before the cursor,
	// at most limit rows (100 per page for the refund scan). A zero
	// beforeCreatedAt starts at the newest row. Every row, ineligible or in
	// backoff included, advances the cursor so the scan cannot starve behind
	// the newest 100 orders.
	ScanCreatedBefore(ctx context.Context, statuses []string, beforeCreatedAt time.Time, beforeID string, limit int) ([]Order, error)
	// ActivePayments counts the user's in-flight top-up orders.
	ActivePayments(ctx context.Context, userID string) (int64, error)
	// RecordReconciliation stores one reconciliation run and its item rows.
	// The day is the run key: a second run of the same day replaces the
	// stored header (same day, new run id) and its items in one transaction
	// instead of colliding with the unique day index.
	RecordReconciliation(ctx context.Context, report ReconcileReport) error
}

// Backoff is the KV seam for the automatic refund retry state. It must behave
// like Redis `SET key value EX ttl`: state never lives in a process map. A
// record stores the retry window end and the consecutive-failure attempt count;
// the record must outlive the window so the attempt count survives a window
// expiry (otherwise every retry would restart at the base delay).
type Backoff interface {
	// Load returns the stored window end, the attempt count and whether a
	// record exists for key. found may be true for a window that has already
	// elapsed: callers compare until with their own clock.
	Load(ctx context.Context, key string) (until time.Time, attempt int, found bool, err error)
	// Store writes key with an absolute window end and the attempt count.
	Store(ctx context.Context, key string, until time.Time, attempt int) error
	// Clear removes key; clearing a missing key is not an error.
	Clear(ctx context.Context, key string) error
}

// Shop is the redeem-code and top-up product seam.
type Shop interface {
	// PublishBatch stores one redeem batch and its codes atomically.
	PublishBatch(ctx context.Context, batch RedeemBatch) error
	// PublishBatchThen is PublishBatch with a callback run in the same
	// transaction; its error rolls the batch and codes back.
	PublishBatchThen(ctx context.Context, batch RedeemBatch, then func(tx.Tx) error) error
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
	// CommitPaid writes order from expectedStatus to its paid snapshot and
	// applies its ledger entry in one transaction: the paid order, the
	// payment_topup row and the balance movement commit or roll back together.
	// The unique (provider, trade_no) index is enforced in that same
	// transaction, so a replayed trade number can never credit a second order.
	// A status mismatch is ErrIllegalTransition.
	CommitPaid(ctx context.Context, order PaymentOrder, expectedStatus string, entry LedgerEntry) (PaymentOrder, error)
	// PaidOn returns the paid orders whose paid update falls on the UTC day
	// (YYYY-MM-DD); the reconciliation compares them against the provider
	// settlements for the same day.
	PaidOn(ctx context.Context, day string) ([]PaymentOrder, error)
	// Expired returns pending orders created at or before the cutoff, oldest
	// first, at most limit rows. The caller closes them and releases stock.
	Expired(ctx context.Context, before time.Time, limit int) ([]PaymentOrder, error)
	// NotificationAttempts returns how many delivery attempts have already
	// failed for the inbox key (provider, event id). A missing row is 0.
	NotificationAttempts(ctx context.Context, provider, eventID string) (int, error)
	// RecordNotificationFailure upserts the durable inbox row keyed by
	// (notification.Provider, notification.EventID) without creating a second
	// row. The row keeps the first insert's id and created_at; provider order
	// id, signature, raw body, attempts and last error are overwritten. A zero
	// nextAttemptAt marks the row exhausted with an empty next_attempt_at;
	// otherwise the row is failed and due at nextAttemptAt. at is the attempt
	// time used for created_at on the first insert.
	RecordNotificationFailure(ctx context.Context, id string, notification Notification, attempts int, nextAttemptAt time.Time, lastError string, at time.Time) error
	// DueNotifications returns the failed inbox rows whose next_attempt_at is
	// at or before now, oldest due first, at most limit rows. Rows with no
	// next attempt (processed or exhausted) and rows not yet due are excluded.
	DueNotifications(ctx context.Context, now time.Time, limit int) ([]Notification, error)
	// MarkNotificationProcessed marks the inbox row processed and clears its
	// retry state (next_attempt_at and last_error) while keeping the attempt
	// count as history.
	MarkNotificationProcessed(ctx context.Context, provider, eventID string) error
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
	// Binding returns the referrer currently bound to referredUserID and the
	// referrer's commission basis points. An unbound user is the zero result
	// and no error.
	Binding(ctx context.Context, referredUserID string) (referrerUserID string, commissionBPS int64, err error)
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
	// Audit receives one governance entry for each successful admin write,
	// inside the same transaction as the write. It is required: New fails when
	// it is nil rather than letting a governance action go unaudited.
	Audit auditmodel.Sink
}
