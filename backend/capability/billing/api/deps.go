package api

import (
	"context"
	"time"

	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/tx"
)

// The interfaces below are the persistence and integration ports of the
// capability. They are declared here so assembly/ can implement them once and
// inject them; every invariant subpackage declares a structurally identical
// local interface instead of importing this file (guard G3).

// Ledger is the single-row landing point for balance movement: wallet writes
// and the capability-level top-up / commission credits go through Apply, which
// appends one entry with its unique reference_key and moves the account in the
// same transaction.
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
	Apply(ctx context.Context, entry LedgerEntry, availableDelta, reservedDelta int64) (Account, bool, error)
	// ApplyThen is Apply with a callback run inside the same transaction after
	// the movement lands. A duplicate reference_key applies nothing and never
	// runs the callback; a callback error rolls the whole movement back.
	ApplyThen(ctx context.Context, entry LedgerEntry, availableDelta, reservedDelta int64, then func(tx.Tx) error) (Account, bool, error)
	// ReverseThen appends one negative reversal movement and deducts it from
	// available inside one transaction, running then after the movement lands.
	// A reference_key recorded earlier is probed inside the same transaction:
	// a same-body replay returns the current account with applied=false and
	// never runs the callback; a different body returns ErrReferenceKeyConflict
	// with no row and no callback. An insufficient balance refuses the whole
	// write: no ledger row, no audit row, no account change.
	ReverseThen(ctx context.Context, entry LedgerEntry, availableDelta, reservedDelta int64, then func(tx.Tx) error) (Account, bool, error)
	// Account returns the current balance snapshot of one user.
	Account(ctx context.Context, userID string) (Account, error)
	// Entries pages one user's ledger, newest first in the ledger's explicit
	// per-user order (not by wall-clock text or random uuid low bits), filtered
	// by entry types (nil means every type).
	Entries(ctx context.Context, userID string, entryTypes []string, limit, offset int) ([]LedgerEntry, int64, error)
	// EntriesAll pages the ledger across every user newest first by
	// created_at then id, filtered by the normalized LedgerFilter (user, entry
	// types, inclusive created_at day bounds). It is the persistence read behind
	// the administrator ledger.
	EntriesAll(ctx context.Context, filter LedgerFilter, limit, offset int) ([]LedgerEntry, int64, error)
	// TotalsByUserIDs aggregates the recharge / consumption totals of the given
	// user IDs in one grouped query, computed from the ledger on read. A user
	// with no ledger rows carries zero totals.
	TotalsByUserIDs(ctx context.Context, userIDs []string) (map[string]AdminUserTotals, error)
	// TotalAvailableMicrocredits sums the available balance of every credit
	// account in one aggregate read. Reserved credits are excluded; an empty
	// account table yields zero. This is the persistence seam behind the
	// administrator overview balance total, not a per-user projection.
	TotalAvailableMicrocredits(ctx context.Context) (int64, error)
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
	// ListOrders pages orders matching the normalized administrator filter,
	// newest first by created_at then id.
	ListOrders(ctx context.Context, filter OrderFilter, limit, offset int) ([]Order, int64, error)
	// GetByIDs reads the orders for the normalized non-empty ids in one batch.
	// Unknown ids are omitted; the caller aligns the returned rows to the
	// requested ids.
	GetByIDs(ctx context.Context, ids []string) ([]Order, error)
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
	// PublishBatch stores one redeem batch and its codes atomically. The batch
	// carries plaintext codes only in memory for this call; the store persists
	// their hash and display suffix, never the plaintext.
	PublishBatch(ctx context.Context, batch RedeemBatch) error
	// PublishBatchThen is PublishBatch with a callback run in the same
	// transaction; its error rolls the batch and codes back.
	PublishBatchThen(ctx context.Context, batch RedeemBatch, then func(tx.Tx) error) error
	// ClaimCode hashes the presented code, marks it redeemed by userID at the
	// given time and returns the amount plus the stored hash/suffix. An unknown
	// code is ErrNotFound; an already redeemed or disabled code is
	// ErrInvalidRequest; a code whose batch expired at or before at is
	// ErrRedeemCodeExpired. The expiry check is part of the conditional update.
	ClaimCode(ctx context.Context, code, userID string, at time.Time) (RedeemClaim, error)
	// ListRedeemBatches pages redeem batches newest first by created_at then
	// id, with the redeemed / available / expired counts and derived status
	// filled. The normalized query carries the status filter and the keyword
	// substring (id, note or code suffix).
	ListRedeemBatches(ctx context.Context, query RedeemBatchQuery, limit, offset int) ([]RedeemBatch, int64, error)
	// ListRedeemCodes pages the codes of one batch newest first by created_at
	// then id. The normalized query carries the code status filter and the
	// keyword substring on the display suffix. An unknown batch yields an empty
	// page with total 0.
	ListRedeemCodes(ctx context.Context, batchID string, query RedeemCodeQuery, limit, offset int) ([]RedeemCode, int64, error)
	// GetRedeemCode reads one code by identity; an unknown id is ErrNotFound.
	GetRedeemCode(ctx context.Context, codeID string) (RedeemCode, error)
	// DisableBatchThen flags one unredeemed batch and its unredeemed codes
	// disabled, then runs the audit callback in the same transaction. A redeemed
	// or already-disabled batch matches no row and returns ErrNotFound /
	// ErrIllegalTransition per the store rule.
	DisableBatchThen(ctx context.Context, batchID, actor, note string, at time.Time, then func(tx.Tx) error) (RedeemBatch, error)
	// DisableCodeThen flags one unredeemed code disabled, then runs the audit
	// callback in the same transaction. A redeemed or disabled code matches no row.
	DisableCodeThen(ctx context.Context, codeID, actor, note string, at time.Time, then func(tx.Tx) error) (RedeemCode, error)
}

// CostSource resolves the channel / catalog upstream cost prices for one
// reserve. It is injected by assembly: billing never reads a channel price
// table directly and keeps no second pricing table of its own. The request and
// answer shapes are the CostSnapshotRequest / CostSnapshot DTOs in contract.go.
type CostSource interface {
	CostSnapshot(ctx context.Context, req CostSnapshotRequest) (CostSnapshot, error)
}

// Deps is the complete dependency statement of the billing capability: the
// ledger, order, patrol, backoff and redeem-code shop ports plus the injected
// pure functions. There is no option bag and no post-construction injection.
// Top-up checkout, provider callbacks, reconciliation, affiliate binding and
// commissions belong to their own capabilities.
// CreditPolicyStore is the persistence slice for the credit policy document.
type CreditPolicyStore interface {
	Load(ctx context.Context) (CreditPolicy, int64, error)
	Save(ctx context.Context, actor string, policy CreditPolicy, expectedRevision int64) (int64, error)
	Reset(ctx context.Context, actorID string, expectedRevision int64) (int64, error)
}

type Deps struct {
	Ledger       Ledger
	Orders       Orders
	Patrol       Patrol
	CreditPolicy CreditPolicyStore
	Backoff      Backoff
	Shop         Shop

	// CostSource resolves the channel / catalog upstream cost prices frozen at
	// reserve. It may be nil: a nil port leaves every cost snapshot field
	// unknown (nil), so an order can be reserved without a wired cost source.
	CostSource CostSource

	// ModelNames resolves the catalog code/name projection for admin order
	// reads. It may be nil: a nil port (or an id with no projection) leaves the
	// Order ModelCode/ModelName fields explicitly empty; billing never fabricates
	// a code or name.
	ModelNames ModelNameReader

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
	// Audit receives one governance entry for each successful admin write,
	// inside the same transaction as the write. It is required: New fails when
	// it is nil rather than letting a governance action go unaudited.
	Audit auditmodel.Sink
}
