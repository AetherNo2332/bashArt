//go:build pg_live

package store

// PostgreSQL live proof for the reconciliation latest-attempt-per-day rollback
// boundary: a finished batch A is overwritten by the same-day claim B; a finish
// whose audit callback fails rolls back only the done header, counts and items,
// leaving B running as attempt 2 with no restored previous batch. The claim is
// retaken after the lease expires and finishes cleanly. Run against a dedicated
// test database (the test resets the public schema):
//
//	BASHART_TEST_PG_DSN=postgres://postgres:postgres@127.0.0.1:5432/bashart_slice1_test?sslmode=disable \
//	  go test -tags pg_live ./capability/payment/store -run '^TestPG_Live_RerunFinishFailureKeepsRunningClaim$' -count=1 -v

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"bashart/backend/capability/payment/api"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
	"bashart/backend/migrations"
)

func TestPG_Live_RerunFinishFailureKeepsRunningClaim(t *testing.T) {
	ctx := context.Background()
	dsn := os.Getenv("BASHART_TEST_PG_DSN")
	if dsn == "" {
		t.Fatal("BASHART_TEST_PG_DSN is required for the pg_live tag")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open pgx: %v", err)
	}
	db.SetMaxOpenConns(4)
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.ExecContext(ctx, `DROP SCHEMA IF EXISTS public CASCADE; CREATE SCHEMA public;`); err != nil {
		t.Fatalf("reset schema: %v", err)
	}
	if err := migrations.ApplyDialect(ctx, db, "postgres"); err != nil {
		t.Fatalf("apply migrations on postgres: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		`CREATE TABLE IF NOT EXISTS payment_test_markers (id TEXT PRIMARY KEY, note TEXT NOT NULL)`); err != nil {
		t.Fatalf("create marker table: %v", err)
	}

	handle, err := sqldb.Open(db, "postgres")
	if err != nil {
		t.Fatalf("sqldb open: %v", err)
	}
	store, err := New(Deps{DB: handle, Now: func() time.Time { return fixedClock }})
	if err != nil {
		t.Fatalf("payment store: %v", err)
	}

	// Batch A: a successful finished run.
	claimA, err := store.ClaimReconciliation(ctx, "2026-12-17", "testpay", "run-a")
	if err != nil {
		t.Fatalf("claim A: %v", err)
	}
	reportA := api.ReconcileReport{Day: "2026-12-17", RunID: "run-a", Checked: 1, Mismatched: 0,
		Items: []string{"matched|order-1|100 cents"}}
	markerA := func(txn tx.Tx) error {
		_, err := txn.Exec(ctx, `INSERT INTO payment_test_markers (id, note) VALUES (?, ?)`, "m-1", "audited")
		return err
	}
	if err := store.FinishReconciliation(ctx, claimA, reportA, markerA); err != nil {
		t.Fatalf("finish A: %v", err)
	}

	// Claim B overwrites A in its own committed transaction; its finish audit
	// append fails.
	claimB, err := store.ClaimReconciliation(ctx, "2026-12-17", "testpay", "run-b")
	if err != nil {
		t.Fatalf("claim B: %v", err)
	}
	reportB := api.ReconcileReport{Day: "2026-12-17", RunID: "run-b", Checked: 1, Mismatched: 1,
		Items: []string{"missing_order||prov-x has no local order"}}
	injected := errors.New("audit append failed")
	if err := store.FinishReconciliation(ctx, claimB, reportB, func(txn tx.Tx) error {
		return injected
	}); !errors.Is(err, injected) {
		t.Fatalf("finish B err = %v, want the injected failure", err)
	}

	// Residual: B stays running as attempt 2, counts and failure record cleared,
	// A's batch and its items are gone, and no second marker row was written.
	residual, err := store.FindReconciliationRun(ctx, "run-b")
	if err != nil {
		t.Fatalf("find residual run: %v", err)
	}
	if residual.ID != "run-b" || residual.Status != api.ReconciliationStatusRunning || residual.AttemptCount != 2 {
		t.Fatalf("residual run = %+v, want run-b running attempt 2", residual)
	}
	if residual.Checked != 0 || residual.Mismatched != 0 || !residual.FinishedAt.IsZero() || residual.FailureCode != "" {
		t.Fatalf("residual run = %+v, want cleared counts and failure record", residual)
	}
	if old, err := store.FindReconciliationRun(ctx, "run-a"); err != nil || old.ID != "" {
		t.Fatalf("FindReconciliationRun(run-a) = %+v, err %v, want the zero run", old, err)
	}
	if items := countDayItems(t, db, "2026-12-17"); items != 0 {
		t.Fatalf("items = %d, want 0 (neither A's nor B's detail)", items)
	}
	if markers := countDayMarkers(t, db); markers != 1 {
		t.Fatalf("markers = %d, want only A's commit marker", markers)
	}

	// Lapse B's lease: the next claimant retakes the row and finishes cleanly.
	past := fixedClock.Add(-time.Minute).Format(time.RFC3339Nano)
	if _, err := db.ExecContext(ctx,
		`UPDATE payment_reconciliation_runs SET lease_expires_at = $1 WHERE day = $2`, past, "2026-12-17"); err != nil {
		t.Fatalf("lapse lease: %v", err)
	}
	claimC, err := store.ClaimReconciliation(ctx, "2026-12-17", "testpay", "run-c")
	if err != nil {
		t.Fatalf("claim takeover: %v", err)
	}
	reportC := api.ReconcileReport{Day: "2026-12-17", RunID: "run-c", Checked: 1, Mismatched: 0,
		Items: []string{"matched|order-2|100 cents"}}
	markerC := func(txn tx.Tx) error {
		_, err := txn.Exec(ctx, `INSERT INTO payment_test_markers (id, note) VALUES (?, ?)`, "m-c", "audited")
		return err
	}
	if err := store.FinishReconciliation(ctx, claimC, reportC, markerC); err != nil {
		t.Fatalf("finish takeover claim: %v", err)
	}
	finished, err := store.FindReconciliationRun(ctx, "run-c")
	if err != nil {
		t.Fatalf("find finished run: %v", err)
	}
	if finished.ID != "run-c" || finished.Status != api.ReconciliationStatusDone || finished.AttemptCount != 3 ||
		finished.Checked != 1 || finished.Mismatched != 0 {
		t.Fatalf("finished takeover run = %+v, want done attempt 3", finished)
	}
	if items := countDayItems(t, db, "2026-12-17"); items != 1 {
		t.Fatalf("items = %d, want C's one item", items)
	}
	if markers := countDayMarkers(t, db); markers != 2 {
		t.Fatalf("markers = %d, want A's and C's commit markers", markers)
	}
}

// countDayItems counts the detail rows attached to the day's current run.
func countDayItems(t *testing.T, db *sql.DB, day string) int64 {
	t.Helper()
	var total int64
	if err := db.QueryRowContext(context.Background(),
		`SELECT COUNT(*) FROM payment_reconciliation_items WHERE run_id IN (SELECT id FROM payment_reconciliation_runs WHERE day = $1)`, day).Scan(&total); err != nil {
		t.Fatalf("count items: %v", err)
	}
	return total
}

// countDayMarkers counts the scratch audit-marker rows written through the finish
// callback seam.
func countDayMarkers(t *testing.T, db *sql.DB) int64 {
	t.Helper()
	var total int64
	if err := db.QueryRowContext(context.Background(),
		`SELECT COUNT(*) FROM payment_test_markers`).Scan(&total); err != nil {
		t.Fatalf("count markers: %v", err)
	}
	return total
}
