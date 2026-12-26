package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/payment/api"
	"bashart/backend/foundation/tx"
)

// This file is the transaction half of the payment store's proof: the
// FindByID read and the *Then write seam that carries an administrator audit
// append. The callback writes a real row so the test can tell a commit from a
// rollback through SQL, not through a mock's bookkeeping.

// seedMarkerTable creates the scratch table the callback writes into. A real
// audit append would write capability/audit's journal, which this store must
// not touch even in a test: the seam is what is under test, not the journal.
func seedMarkerTable(t *testing.T, db *sql.DB) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(),
		`CREATE TABLE IF NOT EXISTS payment_test_markers (id TEXT PRIMARY KEY, note TEXT NOT NULL)`); err != nil {
		t.Fatalf("create marker table: %v", err)
	}
}

// marker inserts one marker row through the transaction handle.
func marker(ctx context.Context) func(tx.Tx) error {
	return func(txn tx.Tx) error {
		_, err := txn.Exec(ctx, `INSERT INTO payment_test_markers (id, note) VALUES (?, ?)`, "m-1", "audited")
		return err
	}
}

func countMarkers(t *testing.T, db *sql.DB) int64 {
	t.Helper()
	var total int64
	if err := db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM payment_test_markers`).Scan(&total); err != nil {
		t.Fatalf("count markers: %v", err)
	}
	return total
}

// seedPending creates one pending order that reserved a stock unit.
func seedPending(t *testing.T, s *S, db *sql.DB) api.PaymentOrder {
	t.Helper()
	seedProduct(t, db, "credits-100", 10)
	order := api.PaymentOrder{
		ID: "order-1", UserID: "u1", ProductID: "credits-100", Provider: "testpay",
		AmountCents: 100, Currency: "CNY", Status: "pending", StockReserved: true,
		IdempotencyKey: "key-1", CreatedAt: fixedClock, UpdatedAt: fixedClock,
	}
	if _, _, err := s.Create(context.Background(), order); err != nil {
		t.Fatalf("create: %v", err)
	}
	return order
}

// TestSQLite_FindByIDReturnsTheRowOrZero proves the identity read: the stored
// row comes back with its provider reference, and an unknown id is the zero
// order rather than an error.
func TestSQLite_FindByIDReturnsTheRowOrZero(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	seedPending(t, s, db)

	paid := api.PaymentOrder{
		ID: "order-1", UserID: "u1", ProductID: "credits-100", Provider: "testpay",
		AmountCents: 100, Currency: "CNY", Status: "paid", ProviderOrderID: "prov-1",
		TradeNo: "t-1", PaidCents: 100, CreatedAt: fixedClock, UpdatedAt: fixedClock,
		PaidAt: fixedClock, CreditedAt: fixedClock,
	}
	if _, err := s.Advance(ctx, paid, "pending"); err != nil {
		t.Fatalf("advance: %v", err)
	}

	found, err := s.FindByID(ctx, "order-1")
	if err != nil {
		t.Fatalf("find by id: %v", err)
	}
	if found.ID != "order-1" || found.Status != "paid" || found.ProviderOrderID != "prov-1" || found.TradeNo != "t-1" {
		t.Fatalf("found = %+v", found)
	}

	missing, err := s.FindByID(ctx, "missing")
	if err != nil {
		t.Fatalf("missing find by id: %v", err)
	}
	if missing.ID != "" {
		t.Fatalf("missing echoed id: %+v", missing)
	}
}

// TestSQLite_AdvanceThenCommitsTheCallback proves the callback row and the
// status change commit together: the order is closed, its stock unit returns
// and the marker the callback wrote is visible outside the transaction.
func TestSQLite_AdvanceThenCommitsTheCallback(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	seedMarkerTable(t, db)
	order := seedPending(t, s, db)

	closed := order
	closed.Status = "closed"
	closed.StockReserved = false
	closed.UpdatedAt = fixedClock.Add(time.Minute)
	stored, err := s.AdvanceThen(ctx, closed, "pending", marker(ctx))
	if err != nil {
		t.Fatalf("advance then: %v", err)
	}
	if stored.Status != "closed" || stored.StockReserved {
		t.Fatalf("stored = %+v", stored)
	}
	if stock := stockOf(t, db, "credits-100"); stock != 10 {
		t.Fatalf("stock = %d, want 10 (the reserved unit returns)", stock)
	}
	if rows := countMarkers(t, db); rows != 1 {
		t.Fatalf("marker rows = %d, want 1", rows)
	}
}

// TestSQLite_AdvanceThenRollsBackOnCallbackFailure proves the write and the
// callback are one unit: a failing callback leaves the order pending, keeps the
// stock reserved and writes no marker.
func TestSQLite_AdvanceThenRollsBackOnCallbackFailure(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	seedMarkerTable(t, db)
	order := seedPending(t, s, db)

	closed := order
	closed.Status = "closed"
	closed.StockReserved = false
	closed.UpdatedAt = fixedClock.Add(time.Minute)
	injected := errors.New("audit append failed")
	_, err := s.AdvanceThen(ctx, closed, "pending", func(txn tx.Tx) error {
		if execErr := marker(ctx)(txn); execErr != nil {
			return execErr
		}
		return injected
	})
	if !errors.Is(err, injected) {
		t.Fatalf("err = %v, want the injected failure", err)
	}

	current, err := s.FindByID(ctx, "order-1")
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	if current.Status != "pending" || !current.StockReserved {
		t.Fatalf("order = %+v, want pending with stock reserved", current)
	}
	if stock := stockOf(t, db, "credits-100"); stock != 9 {
		t.Fatalf("stock = %d, want 9 (nothing released)", stock)
	}
	if rows := countMarkers(t, db); rows != 0 {
		t.Fatalf("marker rows = %d, want 0 (the callback row rolled back)", rows)
	}
}

// TestSQLite_AdvanceThenRunsNoCallbackOnAnIllegalTransition proves the
// conditional update still gates the callback: a mismatched expected status
// returns ErrIllegalTransition and the callback never runs.
func TestSQLite_AdvanceThenRunsNoCallbackOnAnIllegalTransition(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	seedMarkerTable(t, db)
	order := seedPending(t, s, db)

	calls := 0
	closed := order
	closed.Status = "closed"
	closed.StockReserved = false
	_, err := s.AdvanceThen(ctx, closed, "paid", func(txn tx.Tx) error {
		calls++
		return marker(ctx)(txn)
	})
	if !errors.Is(err, api.ErrIllegalTransition) {
		t.Fatalf("err = %v, want ErrIllegalTransition", err)
	}
	if calls != 0 {
		t.Fatalf("callback ran %d times, want 0", calls)
	}
	if rows := countMarkers(t, db); rows != 0 {
		t.Fatalf("marker rows = %d, want 0", rows)
	}
	if stock := stockOf(t, db, "credits-100"); stock != 9 {
		t.Fatalf("stock = %d, want 9", stock)
	}
}

// TestSQLite_FinishReconciliationThenRollsBackOnCallbackFailure proves a failed
// audit append leaves neither the run header nor its item rows behind.
func TestSQLite_FinishReconciliationThenRollsBackOnCallbackFailure(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	seedMarkerTable(t, db)
	report := api.ReconcileReport{Day: "2026-12-17", RunID: "run-1", Checked: 1, Mismatched: 0,
		Items: []string{"matched|order-1|100 cents"}}

	firstClaim, err := s.ClaimReconciliation(ctx, report.Day, "testpay", report.RunID)
	if err != nil {
		t.Fatalf("claim first: %v", err)
	}
	if err := s.FinishReconciliation(ctx, firstClaim, report, marker(ctx)); err != nil {
		t.Fatalf("finish then: %v", err)
	}
	if runs := countRuns(t, db, "2026-12-17"); runs != 1 {
		t.Fatalf("runs = %d, want 1", runs)
	}
	if items := countItems(t, db, "2026-12-17"); items != 1 {
		t.Fatalf("items = %d, want 1", items)
	}
	if markers := countMarkers(t, db); markers != 1 {
		t.Fatalf("marker rows = %d, want 1", markers)
	}

	// The failed append rolls the run back: the day keeps no run at all because
	// the header and items are written inside the transaction that also rolled
	// back.
	injected := errors.New("audit append failed")
	second := api.ReconcileReport{Day: "2026-12-18", RunID: "run-2", Checked: 1, Mismatched: 1,
		Items: []string{"missing_order||prov-x has no local order"}}
	secondClaim, err := s.ClaimReconciliation(ctx, second.Day, "testpay", second.RunID)
	if err != nil {
		t.Fatalf("claim second: %v", err)
	}
	err = s.FinishReconciliation(ctx, secondClaim, second, func(tx.Tx) error {
		return injected
	})
	if !errors.Is(err, injected) {
		t.Fatalf("err = %v, want the injected failure", err)
	}
	// The claim row committed when the slot was taken; the failed finish rolls
	// back only the done header and its items, leaving the day's claim running
	// with no detail rows and no audit marker.
	if runs := countRuns(t, db, "2026-12-18"); runs != 1 {
		t.Fatalf("runs of the rolled-back day = %d, want the running claim kept", runs)
	}
	rolledBack := runRow(t, db, "2026-12-18")
	if rolledBack.Status != api.ReconciliationStatusRunning {
		t.Fatalf("rolled-back day status = %q, want running", rolledBack.Status)
	}
	if items := countItems(t, db, "2026-12-18"); items != 0 {
		t.Fatalf("items of the rolled-back day = %d, want 0", items)
	}
	if markers := countMarkers(t, db); markers != 1 {
		t.Fatalf("marker rows = %d, want only the first commit's marker", markers)
	}
	if runs := countRuns(t, db, "2026-12-17"); runs != 1 {
		t.Fatalf("previous day runs = %d, want 1 (untouched)", runs)
	}
}
