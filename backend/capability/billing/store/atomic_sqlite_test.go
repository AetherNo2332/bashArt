package store

// Real-database proof of the atomic order/ledger commits. Every test opens
// a migrated SQLite file, drives the real order facade over the real store and
// then reads the order, account and ledger rows back from SQL. Failure paths are
// injected with SQLite triggers (an UPDATE on billing_orders or the second
// ledger INSERT), so the rollback is the real database rollback and not a fake
// returning an error. The concurrency tests force both callers to finish loading
// the same in-flight order before either commits (the concurrent double-refund window) by
// gating Get behind a barrier.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math/big"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"bashart/backend/capability/billing/api"
	billingorder "bashart/backend/capability/billing/order"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
	"bashart/backend/migrations"

	_ "modernc.org/sqlite"
)

// openAtomicSQLite opens a real temporary SQLite file (not :memory:) migrated by
// the production migrations. One connection is deliberate: the barrier tests
// force every goroutine to load before any commit, and the single connection
// then serialises the commits exactly like SQLite's write lock does.
func openAtomicSQLite(t *testing.T) (*S, *sql.DB) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "billing-atomic.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open sqlite file: %v", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.ApplyDialect(context.Background(), db, "sqlite"); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	handle, err := sqldb.Open(db, "sqlite")
	if err != nil {
		t.Fatalf("sqldb open: %v", err)
	}
	s, err := New(Deps{DB: handle, Now: fixedClock})
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	return s, db
}

// seedAtomicGrant credits one user through the real store (admin_grant) and
// returns the migrated database with the store on top of it.
func seedAtomicGrant(t *testing.T, userID string, amount int64) (*S, *sql.DB) {
	t.Helper()
	s, db := openAtomicSQLite(t)
	entry := api.LedgerEntry{
		ID: "seed-grant", UserID: userID, EntryType: "admin_grant",
		ReferenceKey: "seed:grant", AmountMicrocredits: bigOf(amount), CreatedAt: fixedAt,
	}
	if _, applied, err := s.Apply(context.Background(), entry, bigOf(amount), big.Int{}); err != nil || !applied {
		t.Fatalf("seed grant applied=%v err=%v", applied, err)
	}
	return s, db
}

// barrierOrders wraps the real store for the concurrency tests. The order
// facade's persistence port is satisfied structurally; Get blocks the first
// `wait` callers until all of them have loaded their order, so every racer is
// past load() before any of them reaches CommitTransition.
type barrierOrders struct {
	inner *S
	mu    sync.Mutex
	armed bool
	wait  int
	seen  int
	gate  chan struct{}
}

func newBarrierOrders(inner *S) *barrierOrders {
	return &barrierOrders{inner: inner, gate: make(chan struct{})}
}

// arm opens a fresh gate for the next `wait` Get calls.
func (b *barrierOrders) arm(wait int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.armed = true
	b.wait = wait
	b.seen = 0
	b.gate = make(chan struct{})
}

func (b *barrierOrders) Get(ctx context.Context, orderID string) (api.Order, error) {
	order, err := b.inner.Get(ctx, orderID)
	b.mu.Lock()
	if !b.armed {
		b.mu.Unlock()
		return order, err
	}
	b.seen++
	if b.seen == b.wait {
		b.armed = false
		close(b.gate)
	}
	gate := b.gate
	b.mu.Unlock()
	<-gate
	return order, err
}

func (b *barrierOrders) Update(ctx context.Context, order api.Order, expectedStatus string) (api.Order, error) {
	return b.inner.Update(ctx, order, expectedStatus)
}

func (b *barrierOrders) CommitNew(ctx context.Context, order api.Order, entries []api.LedgerEntry) (api.Order, bool, error) {
	return b.inner.CommitNew(ctx, order, entries)
}

func (b *barrierOrders) CommitNewThen(ctx context.Context, order api.Order, entries []api.LedgerEntry, then func(tx.Tx) error) (api.Order, bool, error) {
	return b.inner.CommitNewThen(ctx, order, entries, then)
}

func (b *barrierOrders) CommitTransition(ctx context.Context, currentStatus string, order api.Order, entries []api.LedgerEntry) (api.Order, error) {
	return b.inner.CommitTransition(ctx, currentStatus, order, entries)
}

func (b *barrierOrders) CommitTransitionThen(ctx context.Context, currentStatus string, order api.Order, entries []api.LedgerEntry, then func(tx.Tx) error) (api.Order, error) {
	return b.inner.CommitTransitionThen(ctx, currentStatus, order, entries, then)
}

// newAtomicOrderFacade wires the real order facade to the real store, or to
// the barrier wrapper around it. The persistence port of the order package is
// unexported, so the concrete wrappers are selected here.
func newAtomicOrderFacade(t *testing.T, orders any, s *S) *billingorder.T {
	t.Helper()
	var seq atomic.Int64
	return newAtomicOrderFacadeWithNewID(t, orders, s, func() (string, error) {
		return fmt.Sprintf("atomic-order-%04d", seq.Add(1)), nil
	})
}

// newAtomicOrderFacadeWithNewID is newAtomicOrderFacade with an injected id
// source, for the ledger-order regressions that need production UUIDv7 ids or
// a scripted id inversion.
func newAtomicOrderFacadeWithNewID(t *testing.T, orders any, s *S, newID func() (string, error)) *billingorder.T {
	t.Helper()
	deps := billingorder.Deps{Ledger: s, Inspector: s, Now: fixedClock, NewID: newID}
	switch typed := orders.(type) {
	case *S:
		deps.Orders = typed
	case *barrierOrders:
		deps.Orders = typed
	default:
		t.Fatalf("newAtomicOrderFacade: unsupported orders port %T", orders)
	}
	inner, err := billingorder.New(deps)
	if err != nil {
		t.Fatalf("order facade: %v", err)
	}
	return inner
}

// reserveAtomicOrder places one 300..500 hold through the real facade. The
// default output price is one microcredit per token so settle tests can pick
// the actual by picking OutputTokens.
func reserveAtomicOrder(t *testing.T, inner *billingorder.T, key string, amount int64, mutate func(*billingorder.Command)) api.Order {
	t.Helper()
	cmd := billingorder.Command{
		Kind: "reserve", UserID: "u1", Capability: "text", IdempotencyKey: key,
		Microcredits: bigOf(amount), OutputTokenPriceMicrocredits: bigOf(1),
	}
	if mutate != nil {
		mutate(&cmd)
	}
	order, err := inner.Apply(context.Background(), cmd)
	if err != nil {
		t.Fatalf("reserve %s: %v", key, err)
	}
	return order
}

// mustExecSQL runs one fixture/trigger statement directly on SQLite.
func mustExecSQL(t *testing.T, db *sql.DB, statement string) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(), statement); err != nil {
		t.Fatalf("exec %q: %v", statement, err)
	}
}

// atomicAccount reads one account through the real store.
func atomicAccount(t *testing.T, s *S, userID string) (int64, int64) {
	t.Helper()
	account, err := s.Account(context.Background(), userID)
	if err != nil {
		t.Fatalf("account %s: %v", userID, err)
	}
	return account.AvailableMicrocredits.Int64(), account.ReservedMicrocredits.Int64()
}

// orderStatusRow reads the money/status columns straight from SQLite.
func orderStatusRow(t *testing.T, db *sql.DB, orderID string) (status string, actual, refunded int64, settledAt, refundedAt string) {
	t.Helper()
	if err := db.QueryRow(
		`SELECT status, actual_microcredits, refunded_microcredits, COALESCE(settled_at, ''), COALESCE(refunded_at, '')
		 FROM billing_orders WHERE id = ?`, orderID,
	).Scan(&status, &actual, &refunded, &settledAt, &refundedAt); err != nil {
		t.Fatalf("read order %s: %v", orderID, err)
	}
	return status, actual, refunded, settledAt, refundedAt
}

// orderRefundRow reads the refund fingerprint columns straight from SQLite.
func orderRefundRow(t *testing.T, db *sql.DB, orderID string) (status string, refunded int64, key, refundedAt string) {
	t.Helper()
	if err := db.QueryRow(
		`SELECT status, refunded_microcredits, refund_idempotency_key, COALESCE(refunded_at, '') FROM billing_orders WHERE id = ?`, orderID,
	).Scan(&status, &refunded, &key, &refundedAt); err != nil {
		t.Fatalf("read refund columns of %s: %v", orderID, err)
	}
	return status, refunded, key, refundedAt
}

// entryDeltas reads one ledger row's amount and stored deltas straight from SQL.
func entryDeltas(t *testing.T, db *sql.DB, referenceKey string) (amount, availableDelta, reservedDelta int64) {
	t.Helper()
	if err := db.QueryRow(
		`SELECT amount_microcredits, available_delta_microcredits, reserved_delta_microcredits
		 FROM credit_ledger_entries WHERE reference_key = ?`, referenceKey,
	).Scan(&amount, &availableDelta, &reservedDelta); err != nil {
		t.Fatalf("read ledger row %s: %v", referenceKey, err)
	}
	return amount, availableDelta, reservedDelta
}

// TestReserve_RollbackLeavesNoOrderAndNoHold proves the reservation is one
// transaction: a ledger failure after the order INSERT must leave neither the
// order row nor the hold, and an order INSERT failure must leave no ledger row.
func TestReserve_RollbackLeavesNoOrderAndNoHold(t *testing.T) {
	ctx := context.Background()

	t.Run("a failing ledger entry rolls the order insert back", func(t *testing.T) {
		s, db := seedAtomicGrant(t, "u1", 1_000_000)
		inner := newAtomicOrderFacade(t, s, s)
		mustExecSQL(t, db, `CREATE TRIGGER fail_reserve_ledger
			BEFORE INSERT ON credit_ledger_entries
			WHEN NEW.entry_type = 'order_reserve'
			BEGIN SELECT RAISE(ABORT, 'injected reserve ledger failure'); END`)

		_, err := inner.Apply(ctx, billingorder.Command{
			Kind: "reserve", UserID: "u1", Capability: "text", IdempotencyKey: "reserve-ledger-fail",
			Microcredits: bigOf(300), OutputTokenPriceMicrocredits: bigOf(1),
		})
		if !errors.Is(err, api.ErrStoreUnavailable) {
			t.Fatalf("reserve err = %v, want ErrStoreUnavailable", err)
		}
		if got := countRows(t, db, `SELECT COUNT(*) FROM billing_orders WHERE user_id = ? AND idempotency_key = ?`, "u1", "reserve-ledger-fail"); got != 0 {
			t.Fatalf("billing_orders rows after rollback = %d, want 0", got)
		}
		if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE entry_type = 'order_reserve'`); got != 0 {
			t.Fatalf("order_reserve rows after rollback = %d, want 0", got)
		}
		if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries`); got != 1 {
			t.Fatalf("ledger rows after rollback = %d, want 1 (only the seed grant)", got)
		}
		if available, reserved := atomicAccount(t, s, "u1"); available != 1_000_000 || reserved != 0 {
			t.Fatalf("account after rollback = %d/%d, want 1000000/0", available, reserved)
		}

		// The rollback left no replay poison: without the trigger the same key
		// creates the order and places the hold once.
		mustExecSQL(t, db, `DROP TRIGGER fail_reserve_ledger`)
		order := reserveAtomicOrder(t, inner, "reserve-ledger-fail", 300, nil)
		if order.Status != "reserved" {
			t.Fatalf("status after retry = %q, want reserved", order.Status)
		}
		if got := countRows(t, db, `SELECT COUNT(*) FROM billing_orders`); got != 1 {
			t.Fatalf("billing_orders rows after retry = %d, want 1", got)
		}
		if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE order_id = ?`, order.ID); got != 1 {
			t.Fatalf("order ledger rows after retry = %d, want 1", got)
		}
		amount, availableDelta, reservedDelta := entryDeltas(t, db, "order:"+order.ID+":reserve")
		if amount != 300 || availableDelta != -300 || reservedDelta != 300 {
			t.Fatalf("reserve row = amount %d deltas %d/%d, want 300 -300/300", amount, availableDelta, reservedDelta)
		}
		if available, reserved := atomicAccount(t, s, "u1"); available != 999_700 || reserved != 300 {
			t.Fatalf("account after retry = %d/%d, want 999700/300", available, reserved)
		}
	})

	t.Run("a failing order insert leaves no ledger entry", func(t *testing.T) {
		s, db := seedAtomicGrant(t, "u1", 1_000_000)
		inner := newAtomicOrderFacade(t, s, s)
		mustExecSQL(t, db, `CREATE TRIGGER fail_reserve_order
			BEFORE INSERT ON billing_orders
			WHEN NEW.status = 'reserved'
			BEGIN SELECT RAISE(ABORT, 'injected reserve order failure'); END`)

		_, err := inner.Apply(ctx, billingorder.Command{
			Kind: "reserve", UserID: "u1", Capability: "text", IdempotencyKey: "reserve-order-fail",
			Microcredits: bigOf(300), OutputTokenPriceMicrocredits: bigOf(1),
		})
		if !errors.Is(err, api.ErrStoreUnavailable) {
			t.Fatalf("reserve err = %v, want ErrStoreUnavailable", err)
		}
		if got := countRows(t, db, `SELECT COUNT(*) FROM billing_orders`); got != 0 {
			t.Fatalf("billing_orders rows after failed insert = %d, want 0", got)
		}
		if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE entry_type = 'order_reserve'`); got != 0 {
			t.Fatalf("order_reserve rows after failed insert = %d, want 0", got)
		}
		if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries`); got != 1 {
			t.Fatalf("ledger rows after failed insert = %d, want 1 (only the seed grant)", got)
		}
		if available, reserved := atomicAccount(t, s, "u1"); available != 1_000_000 || reserved != 0 {
			t.Fatalf("account after failed insert = %d/%d, want 1000000/0", available, reserved)
		}

		mustExecSQL(t, db, `DROP TRIGGER fail_reserve_order`)
		order := reserveAtomicOrder(t, inner, "reserve-order-fail", 300, nil)
		if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE order_id = ?`, order.ID); got != 1 {
			t.Fatalf("order ledger rows after retry = %d, want 1", got)
		}
		if available, reserved := atomicAccount(t, s, "u1"); available != 999_700 || reserved != 300 {
			t.Fatalf("account after retry = %d/%d, want 999700/300", available, reserved)
		}
	})
}

// TestReserve_SameKeyReplayAppliesOnce drives the real store's CommitNew replay
// path through the facade: a second Reserve with the same idempotency key
// returns the stored order, writes no second ledger row, holds the credits once
// and consumes no sequence number.
func TestReserve_SameKeyReplayAppliesOnce(t *testing.T) {
	ctx := context.Background()
	s, db := seedAtomicGrant(t, "u1", 1_000_000)
	inner := newAtomicOrderFacade(t, s, s)
	first := reserveAtomicOrder(t, inner, "commit-new-replay", 300, nil)
	second, err := inner.Apply(ctx, billingorder.Command{
		Kind: "reserve", UserID: "u1", Capability: "text", IdempotencyKey: "commit-new-replay",
		Microcredits: bigOf(300), OutputTokenPriceMicrocredits: bigOf(1),
	})
	if err != nil {
		t.Fatalf("replay reserve: %v", err)
	}
	if second.ID != first.ID {
		t.Fatalf("replay minted a second order: %s vs %s", second.ID, first.ID)
	}
	if second.Status != "reserved" || second.ReservedMicrocredits.Int64() != 300 {
		t.Fatalf("replayed order = %+v, want the stored reserved/300 order", second)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM billing_orders`); got != 1 {
		t.Fatalf("billing_orders rows after replay = %d, want 1", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE entry_type = 'order_reserve'`); got != 1 {
		t.Fatalf("order_reserve rows after replay = %d, want 1", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries`); got != 2 {
		t.Fatalf("ledger rows after replay = %d, want 2 (grant + one hold)", got)
	}
	if available, reserved := atomicAccount(t, s, "u1"); available != 999_700 || reserved != 300 {
		t.Fatalf("account after replay = %d/%d, want 999700/300", available, reserved)
	}
	// Seed grant is entry_seq 1 and the single reserve is entry_seq 2: the
	// replay allocated nothing because the INSERT conflict path returns before
	// the ledger apply.
	if got := intValue(t, db, `SELECT entry_seq FROM credit_ledger_entries WHERE reference_key = ?`, "order:"+first.ID+":reserve"); got != 2 {
		t.Fatalf("reserve entry_seq = %d, want 2", got)
	}
	if got := intValue(t, db, `SELECT COALESCE(MAX(entry_seq), 0) FROM credit_ledger_entries`); got != 2 {
		t.Fatalf("max entry_seq after replay = %d, want 2", got)
	}
}

// TestSettle_OrderWriteFailureLeavesLedgerUntouched makes the order UPDATE fail
// (a trigger aborts reserved -> settled): the settle and settle-refund rows
// must not be written, the order must stay reserved and the hold untouched.
func TestSettle_OrderWriteFailureLeavesLedgerUntouched(t *testing.T) {
	ctx := context.Background()
	s, db := seedAtomicGrant(t, "u1", 1_000_000)
	inner := newAtomicOrderFacade(t, s, s)
	order := reserveAtomicOrder(t, inner, "settle-order-fail", 500, nil)
	mustExecSQL(t, db, `CREATE TRIGGER fail_settle_order
		BEFORE UPDATE ON billing_orders
		WHEN OLD.status IN ('reserved', 'running', 'uncertain') AND NEW.status = 'settled'
		BEGIN SELECT RAISE(ABORT, 'injected settle order failure'); END`)

	_, err := inner.Apply(ctx, billingorder.Command{Kind: "settle", OrderID: order.ID, OutputTokens: 200})
	if !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("settle err = %v, want ErrStoreUnavailable", err)
	}
	status, actual, refunded, settledAt, _ := orderStatusRow(t, db, order.ID)
	if status != "reserved" || actual != 0 || refunded != 0 || settledAt != "" {
		t.Fatalf("order after failed settle = %s/%d/%d/%q, want reserved/0/0/empty", status, actual, refunded, settledAt)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE order_id = ?`, order.ID); got != 1 {
		t.Fatalf("order ledger rows after failed settle = %d, want 1 (only the reserve)", got)
	}
	for _, reference := range []string{"order:" + order.ID + ":settle", "order:" + order.ID + ":settle-refund"} {
		if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE reference_key = ?`, reference); got != 0 {
			t.Fatalf("ledger rows for %s = %d, want 0", reference, got)
		}
	}
	if available, reserved := atomicAccount(t, s, "u1"); available != 999_500 || reserved != 500 {
		t.Fatalf("account after failed settle = %d/%d, want 999500/500", available, reserved)
	}

	// Removing the injected failure lets the same settle commit both rows.
	mustExecSQL(t, db, `DROP TRIGGER fail_settle_order`)
	settled, err := inner.Apply(ctx, billingorder.Command{Kind: "settle", OrderID: order.ID, OutputTokens: 200})
	if err != nil {
		t.Fatalf("settle after dropping the trigger: %v", err)
	}
	if settled.Status != "settled" || settled.ActualMicrocredits.Int64() != 200 || settled.RefundedMicrocredits.Int64() != 300 {
		t.Fatalf("settled order = %+v, want settled 200/300", settled)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE order_id = ?`, order.ID); got != 3 {
		t.Fatalf("order ledger rows after settle = %d, want 3", got)
	}
	if available, reserved := atomicAccount(t, s, "u1"); available != 999_800 || reserved != 0 {
		t.Fatalf("account after settle = %d/%d, want 999800/0", available, reserved)
	}
}

// TestSettleRollbackLeavesHoldIntact makes the second ledger row (the
// settle-refund difference) fail after the order UPDATE and the settle row
// already ran inside the transaction: the whole commit must roll back, leaving
// the order reserved and the original hold intact.
func TestSettleRollbackLeavesHoldIntact(t *testing.T) {
	ctx := context.Background()
	s, db := seedAtomicGrant(t, "u1", 1_000_000)
	inner := newAtomicOrderFacade(t, s, s)
	order := reserveAtomicOrder(t, inner, "settle-refund-fail", 500, nil)
	mustExecSQL(t, db, `CREATE TRIGGER fail_settle_refund
		BEFORE INSERT ON credit_ledger_entries
		WHEN NEW.reference_key LIKE '%:settle-refund'
		BEGIN SELECT RAISE(ABORT, 'injected settle-refund ledger failure'); END`)

	// 200 output tokens at 1 microcredit: actual 200, difference 300 -> the
	// commit writes the settle row first and then the settle-refund row.
	_, err := inner.Apply(ctx, billingorder.Command{Kind: "settle", OrderID: order.ID, OutputTokens: 200})
	if !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("settle err = %v, want ErrStoreUnavailable", err)
	}
	status, actual, refunded, settledAt, _ := orderStatusRow(t, db, order.ID)
	if status != "reserved" || actual != 0 || refunded != 0 || settledAt != "" {
		t.Fatalf("order after rolled-back settle = %s/%d/%d/%q, want reserved/0/0/empty", status, actual, refunded, settledAt)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE order_id = ?`, order.ID); got != 1 {
		t.Fatalf("order ledger rows after rolled-back settle = %d, want 1 (only the reserve)", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE entry_type IN ('order_settle', 'order_refund')`); got != 0 {
		t.Fatalf("settle/settle-refund rows after rollback = %d, want 0", got)
	}
	if amount, availableDelta, reservedDelta := entryDeltas(t, db, "order:"+order.ID+":reserve"); amount != 500 || availableDelta != -500 || reservedDelta != 500 {
		t.Fatalf("reserve row after rollback = amount %d deltas %d/%d, want 500 -500/500", amount, availableDelta, reservedDelta)
	}
	if available, reserved := atomicAccount(t, s, "u1"); available != 999_500 || reserved != 500 {
		t.Fatalf("account after rolled-back settle = %d/%d, want 999500/500", available, reserved)
	}

	// Without the second-row failure the same settle commits everything once,
	// with the exact stored deltas that let VerifyChain verify the split.
	mustExecSQL(t, db, `DROP TRIGGER fail_settle_refund`)
	settled, err := inner.Apply(ctx, billingorder.Command{Kind: "settle", OrderID: order.ID, OutputTokens: 200})
	if err != nil {
		t.Fatalf("settle after dropping the trigger: %v", err)
	}
	if settled.Status != "settled" || settled.ActualMicrocredits.Int64() != 200 || settled.RefundedMicrocredits.Int64() != 300 {
		t.Fatalf("settled order = %+v, want settled 200/300", settled)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE order_id = ?`, order.ID); got != 3 {
		t.Fatalf("order ledger rows after retry = %d, want 3", got)
	}
	if amount, availableDelta, reservedDelta := entryDeltas(t, db, "order:"+order.ID+":settle"); amount != 200 || availableDelta != 0 || reservedDelta != -200 {
		t.Fatalf("settle row = amount %d deltas %d/%d, want 200 0/-200", amount, availableDelta, reservedDelta)
	}
	if amount, availableDelta, reservedDelta := entryDeltas(t, db, "order:"+order.ID+":settle-refund"); amount != 300 || availableDelta != 300 || reservedDelta != -300 {
		t.Fatalf("settle-refund row = amount %d deltas %d/%d, want 300 300/-300", amount, availableDelta, reservedDelta)
	}
	if available, reserved := atomicAccount(t, s, "u1"); available != 999_800 || reserved != 0 {
		t.Fatalf("account after retry = %d/%d, want 999800/0", available, reserved)
	}
}

// TestRefund_OrderWriteFailureLeavesLedgerUntouched makes the refunded status
// UPDATE fail: no order_refund row may be written, the order stays reserved and
// the hold is untouched.
func TestRefund_OrderWriteFailureLeavesLedgerUntouched(t *testing.T) {
	ctx := context.Background()
	s, db := seedAtomicGrant(t, "u1", 1_000_000)
	inner := newAtomicOrderFacade(t, s, s)
	order := reserveAtomicOrder(t, inner, "refund-order-fail", 300, nil)
	mustExecSQL(t, db, `CREATE TRIGGER fail_refund_order
		BEFORE UPDATE ON billing_orders
		WHEN NEW.status = 'refunded'
		BEGIN SELECT RAISE(ABORT, 'injected refund order failure'); END`)

	_, err := inner.Refund(ctx, order.ID, bigOf(300), "admin", "release", "refund-fail-key")
	if !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("refund err = %v, want ErrStoreUnavailable", err)
	}
	status, refunded, key, refundedAt := orderRefundRow(t, db, order.ID)
	if status != "reserved" || refunded != 0 || key != "" || refundedAt != "" {
		t.Fatalf("order after failed refund = %s/%d/%q/%q, want reserved/0/empty/empty", status, refunded, key, refundedAt)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE order_id = ?`, order.ID); got != 1 {
		t.Fatalf("order ledger rows after failed refund = %d, want 1 (only the reserve)", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE entry_type = 'order_refund'`); got != 0 {
		t.Fatalf("order_refund rows after failed refund = %d, want 0", got)
	}
	if available, reserved := atomicAccount(t, s, "u1"); available != 999_700 || reserved != 300 {
		t.Fatalf("account after failed refund = %d/%d, want 999700/300", available, reserved)
	}

	mustExecSQL(t, db, `DROP TRIGGER fail_refund_order`)
	refundedOrder, err := inner.Refund(ctx, order.ID, bigOf(300), "admin", "release", "refund-fail-key")
	if err != nil {
		t.Fatalf("refund after dropping the trigger: %v", err)
	}
	if refundedOrder.Status != "refunded" || refundedOrder.RefundedMicrocredits.Int64() != 300 {
		t.Fatalf("refunded order = %+v, want refunded 300", refundedOrder)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE order_id = ? AND entry_type = 'order_refund'`, order.ID); got != 1 {
		t.Fatalf("order_refund rows after retry = %d, want 1", got)
	}
	if amount, availableDelta, reservedDelta := entryDeltas(t, db, "order:"+order.ID+":refund:refund-fail-key"); amount != 300 || availableDelta != 300 || reservedDelta != -300 {
		t.Fatalf("refund row = amount %d deltas %d/%d, want 300 300/-300", amount, availableDelta, reservedDelta)
	}
	if available, reserved := atomicAccount(t, s, "u1"); available != 1_000_000 || reserved != 0 {
		t.Fatalf("account after refund = %d/%d, want 1000000/0", available, reserved)
	}
}

// TestRestore_OrderWriteFailureLeavesLedgerUntouched makes the refunded ->
// settled UPDATE fail: no restore row may be written and the order must stay
// refunded with its refund fingerprint intact.
func TestRestore_OrderWriteFailureLeavesLedgerUntouched(t *testing.T) {
	ctx := context.Background()
	s, db := seedAtomicGrant(t, "u1", 1_000_000)
	inner := newAtomicOrderFacade(t, s, s)
	order := reserveAtomicOrder(t, inner, "restore-order-fail", 500, func(cmd *billingorder.Command) {
		cmd.ChargeLimitSet = true
		cmd.ChargeLimitMicrocredits = bigOf(200)
	})
	if _, err := inner.Refund(ctx, order.ID, bigOf(500), "admin", "whole", "restore-fail-key"); err != nil {
		t.Fatalf("refund: %v", err)
	}
	mustExecSQL(t, db, `CREATE TRIGGER fail_restore_order
		BEFORE UPDATE ON billing_orders
		WHEN OLD.status = 'refunded' AND NEW.status = 'settled'
		BEGIN SELECT RAISE(ABORT, 'injected restore order failure'); END`)

	// 300 output tokens at 1 microcredit, truncated to the 200 charge limit.
	_, err := inner.Apply(ctx, billingorder.Command{Kind: "restore", OrderID: order.ID, ActorUserID: "admin", OutputTokens: 300})
	if !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("restore err = %v, want ErrStoreUnavailable", err)
	}
	status, actual, refunded, settledAt, refundedAt := orderStatusRow(t, db, order.ID)
	if status != "refunded" || actual != 0 || refunded != 500 || settledAt != "" || refundedAt == "" {
		t.Fatalf("order after failed restore = %s/%d/%d settled=%q refunded=%q, want refunded/0/500 with refunded_at set",
			status, actual, refunded, settledAt, refundedAt)
	}
	if _, _, key, _ := orderRefundRow(t, db, order.ID); key != "restore-fail-key" {
		t.Fatalf("refund key after failed restore = %q, want restore-fail-key", key)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE reference_key = ?`, "order:"+order.ID+":restore"); got != 0 {
		t.Fatalf("restore rows after failed restore = %d, want 0", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE order_id = ?`, order.ID); got != 2 {
		t.Fatalf("order ledger rows after failed restore = %d, want 2 (reserve + refund)", got)
	}
	if available, reserved := atomicAccount(t, s, "u1"); available != 1_000_000 || reserved != 0 {
		t.Fatalf("account after failed restore = %d/%d, want 1000000/0", available, reserved)
	}

	mustExecSQL(t, db, `DROP TRIGGER fail_restore_order`)
	restored, err := inner.Apply(ctx, billingorder.Command{Kind: "restore", OrderID: order.ID, ActorUserID: "admin", OutputTokens: 300})
	if err != nil {
		t.Fatalf("restore after dropping the trigger: %v", err)
	}
	if restored.Status != "settled" || restored.ActualMicrocredits.Int64() != 200 || restored.RefundedMicrocredits.Int64() != 300 {
		t.Fatalf("restored order = %+v, want settled 200/300", restored)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE order_id = ?`, order.ID); got != 3 {
		t.Fatalf("order ledger rows after restore = %d, want 3", got)
	}
	if amount, availableDelta, reservedDelta := entryDeltas(t, db, "order:"+order.ID+":restore"); amount != 200 || availableDelta != -200 || reservedDelta != 0 {
		t.Fatalf("restore row = amount %d deltas %d/%d, want 200 -200/0", amount, availableDelta, reservedDelta)
	}
	if available, reserved := atomicAccount(t, s, "u1"); available != 999_800 || reserved != 0 {
		t.Fatalf("account after restore = %d/%d, want 999800/0", available, reserved)
	}
}

// newRefundRaceCase seeds the exact C-1 shape: two 300 holds on one account
// (available 400 / reserved 600), so a second refund could pass the
// account-level reserved>=amount guard if two different-key refunds both
// reached the ledger. The barrier facade is armed just before the race.
func newRefundRaceCase(t *testing.T) (*S, *sql.DB, *billingorder.T, *barrierOrders, api.Order, api.Order) {
	t.Helper()
	s, db := seedAtomicGrant(t, "u1", 1000)
	barrier := newBarrierOrders(s)
	inner := newAtomicOrderFacade(t, barrier, s)
	a := reserveAtomicOrder(t, inner, "race-order-a", 300, nil)
	b := reserveAtomicOrder(t, inner, "race-order-b", 300, nil)
	if available, reserved := atomicAccount(t, s, "u1"); available != 400 || reserved != 600 {
		t.Fatalf("pre-race account = %d/%d, want 400/600", available, reserved)
	}
	return s, db, inner, barrier, a, b
}

// assertRefundAppliedOnce checks the money invariants after a concurrent
// refund race: one order_refund row for A, A refunded once at 300, B's hold
// still reserved, and the account moved only by A's 300.
func assertRefundAppliedOnce(t *testing.T, s *S, db *sql.DB, orderID, otherOrderID string, allowedKeys ...string) {
	t.Helper()
	status, refunded, key, refundedAt := orderRefundRow(t, db, orderID)
	if status != "refunded" || refunded != 300 || refundedAt == "" {
		t.Fatalf("order A = %s/%d refundedAt=%q, want refunded/300/set", status, refunded, refundedAt)
	}
	matched := false
	for _, candidate := range allowedKeys {
		if key == candidate {
			matched = true
		}
	}
	if !matched {
		t.Fatalf("stored refund key = %q, want one of %v", key, allowedKeys)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE order_id = ? AND entry_type = 'order_refund'`, orderID); got != 1 {
		t.Fatalf("order_refund rows for order A = %d, want exactly 1", got)
	}
	if got := countRows(t, db, `SELECT COALESCE(SUM(amount_microcredits), 0) FROM credit_ledger_entries WHERE order_id = ? AND entry_type = 'order_refund'`, orderID); got != 300 {
		t.Fatalf("sum of order_refund amounts for order A = %d, want 300", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE order_id = ?`, orderID); got != 2 {
		t.Fatalf("ledger rows for order A = %d, want 2 (reserve + one refund)", got)
	}
	if amount, availableDelta, reservedDelta := entryDeltas(t, db, "order:"+orderID+":refund:"+key); amount != 300 || availableDelta != 300 || reservedDelta != -300 {
		t.Fatalf("refund row = amount %d deltas %d/%d, want 300 300/-300", amount, availableDelta, reservedDelta)
	}
	if available, reserved := atomicAccount(t, s, "u1"); available != 700 || reserved != 300 {
		t.Fatalf("account after the race = %d/%d, want 700/300 (B's hold must stay reserved)", available, reserved)
	}
	if otherStatus := textValue(t, db, `SELECT status FROM billing_orders WHERE id = ?`, otherOrderID); otherStatus != "reserved" {
		t.Fatalf("order B status = %q, want reserved", otherStatus)
	}
}

// TestRefund_ConcurrentTwiceAppliesOnce is the C-1 regression: two refunds of
// the same order race past load() with the barrier, the account holds another
// order's 300 so the ledger's reserved>=amount guard alone would let both
// order_refund rows land. With the conditional UPDATE and the ledger insert in
// one transaction, only one caller can move the order to refunded: the same key
// replays idempotently, two different keys apply exactly once and the loser
// gets ErrIllegalTransition.
func TestRefund_ConcurrentTwiceAppliesOnce(t *testing.T) {
	ctx := context.Background()

	t.Run("same idempotency key replays idempotently", func(t *testing.T) {
		s, db, inner, barrier, a, b := newRefundRaceCase(t)
		barrier.arm(2)
		errs := make([]error, 2)
		var wg sync.WaitGroup
		wg.Add(2)
		for i := 0; i < 2; i++ {
			go func(i int) {
				defer wg.Done()
				_, errs[i] = inner.Refund(ctx, a.ID, bigOf(300), "admin", fmt.Sprintf("same key retry %d", i), "race-same-key")
			}(i)
		}
		wg.Wait()
		for i, err := range errs {
			if err != nil {
				t.Fatalf("same-key caller %d err = %v, want nil (idempotent replay)", i, err)
			}
		}
		assertRefundAppliedOnce(t, s, db, a.ID, b.ID, "race-same-key")
	})

	t.Run("different idempotency keys apply once", func(t *testing.T) {
		s, db, inner, barrier, a, b := newRefundRaceCase(t)
		barrier.arm(2)
		keys := []string{"race-key-1", "race-key-2"}
		errs := make([]error, 2)
		var wg sync.WaitGroup
		wg.Add(2)
		for i := 0; i < 2; i++ {
			go func(i int) {
				defer wg.Done()
				_, errs[i] = inner.Refund(ctx, a.ID, bigOf(300), "admin", "race "+keys[i], keys[i])
			}(i)
		}
		wg.Wait()
		winners, losers := 0, 0
		for i, err := range errs {
			switch {
			case err == nil:
				winners++
			case errors.Is(err, api.ErrIllegalTransition):
				losers++
			default:
				t.Fatalf("different-key caller %d err = %v, want nil or ErrIllegalTransition", i, err)
			}
		}
		if winners != 1 || losers != 1 {
			t.Fatalf("winners=%d losers=%d (errs=%v), want exactly 1 winner and 1 ErrIllegalTransition", winners, losers, errs)
		}
		assertRefundAppliedOnce(t, s, db, a.ID, b.ID, keys[0], keys[1])
	})
}

// TestRestore_ConcurrentTwiceChargesOnce forces two restores of the same
// refunded order past load(): only the winner's conditional update and restore
// row commit, the loser re-reads the settled row and returns it, and available
// is charged once.
func TestRestore_ConcurrentTwiceChargesOnce(t *testing.T) {
	ctx := context.Background()
	s, db, inner, barrier, a, b := newRefundRaceCase(t)
	// Refund order A alone, then race two restores at 200 output tokens (200
	// microcredits at the default price of 1).
	if _, err := inner.Refund(ctx, a.ID, bigOf(300), "admin", "whole", "restore-race-key"); err != nil {
		t.Fatalf("pre-race refund: %v", err)
	}
	barrier.arm(2)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	wg.Add(2)
	for i := 0; i < 2; i++ {
		go func(i int) {
			defer wg.Done()
			_, errs[i] = inner.Apply(ctx, billingorder.Command{
				Kind: "restore", OrderID: a.ID, ActorUserID: "admin", OutputTokens: 200,
			})
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("restore caller %d err = %v, want nil (idempotent settled replay)", i, err)
		}
	}
	status, actual, refunded, settledAt, refundedAt := orderStatusRow(t, db, a.ID)
	// The restore recomputes Refunded = R - A = 300 - 200 = 100 on the 300 hold.
	if status != "settled" || actual != 200 || refunded != 100 || settledAt == "" || refundedAt != "" {
		t.Fatalf("order after concurrent restores = %s/%d/%d settled=%q refunded=%q, want settled/200/100 with settled_at set",
			status, actual, refunded, settledAt, refundedAt)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE reference_key = ?`, "order:"+a.ID+":restore"); got != 1 {
		t.Fatalf("restore ledger rows = %d, want 1", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE order_id = ?`, a.ID); got != 3 {
		t.Fatalf("ledger rows for order A = %d, want 3 (reserve + refund + one restore)", got)
	}
	if amount, availableDelta, reservedDelta := entryDeltas(t, db, "order:"+a.ID+":restore"); amount != 200 || availableDelta != -200 || reservedDelta != 0 {
		t.Fatalf("restore row = amount %d deltas %d/%d, want 200 -200/0", amount, availableDelta, reservedDelta)
	}
	// Before the race: 700/300 (A refunded, B held). After charging 200 once:
	// 500/300.
	if available, reserved := atomicAccount(t, s, "u1"); available != 500 || reserved != 300 {
		t.Fatalf("account after concurrent restores = %d/%d, want 500/300", available, reserved)
	}
	if otherStatus := textValue(t, db, `SELECT status FROM billing_orders WHERE id = ?`, b.ID); otherStatus != "reserved" {
		t.Fatalf("order B status = %q, want reserved (untouched by A's restore)", otherStatus)
	}
}

// TestSettle_ConcurrentTwiceAppliesOnce forces two settles of the same held
// order past load(): the winner commits the order UPDATE, the settle row and
// the settle-refund row together; the loser applies nothing. Same actual is an
// idempotent replay; a different actual is refused like a sequential replay.
func TestSettle_ConcurrentTwiceAppliesOnce(t *testing.T) {
	ctx := context.Background()

	t.Run("same actual replays idempotently", func(t *testing.T) {
		s, db := seedAtomicGrant(t, "u1", 1_000_000)
		barrier := newBarrierOrders(s)
		inner := newAtomicOrderFacade(t, barrier, s)
		order := reserveAtomicOrder(t, inner, "settle-race-same", 500, nil)
		barrier.arm(2)
		errs := make([]error, 2)
		var wg sync.WaitGroup
		wg.Add(2)
		for i := 0; i < 2; i++ {
			go func(i int) {
				defer wg.Done()
				_, errs[i] = inner.Apply(ctx, billingorder.Command{Kind: "settle", OrderID: order.ID, OutputTokens: 200})
			}(i)
		}
		wg.Wait()
		for i, err := range errs {
			if err != nil {
				t.Fatalf("settle caller %d err = %v, want nil (same-actual replay)", i, err)
			}
		}
		status, actual, refunded, settledAt, _ := orderStatusRow(t, db, order.ID)
		if status != "settled" || actual != 200 || refunded != 300 || settledAt == "" {
			t.Fatalf("order after concurrent settles = %s/%d/%d settled=%q, want settled/200/300", status, actual, refunded, settledAt)
		}
		if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE order_id = ?`, order.ID); got != 3 {
			t.Fatalf("ledger rows after concurrent settles = %d, want 3", got)
		}
		if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE reference_key = ?`, "order:"+order.ID+":settle-refund"); got != 1 {
			t.Fatalf("settle-refund rows = %d, want 1", got)
		}
		if available, reserved := atomicAccount(t, s, "u1"); available != 999_800 || reserved != 0 {
			t.Fatalf("account after concurrent settles = %d/%d, want 999800/0", available, reserved)
		}
	})

	t.Run("different actuals leave one consistent settlement", func(t *testing.T) {
		s, db := seedAtomicGrant(t, "u1", 1_000_000)
		barrier := newBarrierOrders(s)
		inner := newAtomicOrderFacade(t, barrier, s)
		order := reserveAtomicOrder(t, inner, "settle-race-different", 500, nil)
		barrier.arm(2)
		errs := make([]error, 2)
		var wg sync.WaitGroup
		wg.Add(2)
		for i, tokens := range []int64{200, 250} {
			go func(i int, tokens int64) {
				defer wg.Done()
				_, errs[i] = inner.Apply(ctx, billingorder.Command{Kind: "settle", OrderID: order.ID, OutputTokens: tokens})
			}(i, tokens)
		}
		wg.Wait()
		winners, losers := 0, 0
		for i, err := range errs {
			switch {
			case err == nil:
				winners++
			case errors.Is(err, api.ErrIllegalTransition):
				losers++
			default:
				t.Fatalf("settle caller %d err = %v, want nil or ErrIllegalTransition", i, err)
			}
		}
		if winners != 1 || losers != 1 {
			t.Fatalf("winners=%d losers=%d (errs=%v), want exactly 1 winner and 1 ErrIllegalTransition", winners, losers, errs)
		}
		status, actual, refunded, _, _ := orderStatusRow(t, db, order.ID)
		if status != "settled" || (actual != 200 && actual != 250) || refunded != 500-actual {
			t.Fatalf("order after conflicting settles = %s/%d/%d, want settled at 200 or 250 with the difference refunded", status, actual, refunded)
		}
		// Exactly one settle row and at most one difference-refund row: the
		// loser applied no ledger entry, so the ledger matches the winning actual.
		if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE reference_key = ?`, "order:"+order.ID+":settle"); got != 1 {
			t.Fatalf("settle rows = %d, want 1", got)
		}
		wantRefundRows := int64(1)
		if refunded == 0 {
			wantRefundRows = 0
		}
		if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE reference_key = ?`, "order:"+order.ID+":settle-refund"); got != wantRefundRows {
			t.Fatalf("settle-refund rows = %d, want %d for actual %d", got, wantRefundRows, actual)
		}
		if available, reserved := atomicAccount(t, s, "u1"); available != 1_000_000-actual || reserved != 0 {
			t.Fatalf("account after conflicting settles = %d/%d, want %d/0", available, reserved, 1_000_000-actual)
		}
		if amount, availableDelta, reservedDelta := entryDeltas(t, db, "order:"+order.ID+":settle"); amount != actual || availableDelta != 0 || reservedDelta != -actual {
			t.Fatalf("settle row = amount %d deltas %d/%d, want %d 0/%d", amount, availableDelta, reservedDelta, actual, -actual)
		}
	})
}
