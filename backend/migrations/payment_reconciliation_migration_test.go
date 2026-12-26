package migrations

import (
	"context"
	"strings"
	"testing"
)

// TestPaymentReconciliationMigration_00095ColumnsAndIndexes runs the full
// migration set twice on a real SQLite database. 00095 appends the claim/lease/
// failure lifecycle columns to payment_reconciliation_runs. The double apply is
// idempotent, the six new columns exist, the pre-existing per-day unique index
// is retained, the new (status, day) query index exists, and a row written
// through the new columns reads back.
func TestPaymentReconciliationMigration_00095ColumnsAndIndexes(t *testing.T) {
	ctx := context.Background()

	embedded := map[string]bool{}
	for _, migration := range mustAll(t) {
		if migration.Version == "00095" {
			embedded[migration.Version] = true
		}
	}
	if !embedded["00095"] {
		t.Fatal("00095_payment.sql is not embedded in All()")
	}

	db := openSQLite(t)
	for run := 1; run <= 2; run++ {
		if err := ApplyDialect(ctx, db, "sqlite"); err != nil {
			t.Fatalf("ApplyDialect run %d: %v", run, err)
		}
	}

	cols := billingRedeemColumns(t, ctx, db, "payment_reconciliation_runs")
	for _, want := range []string{
		"attempt_count", "started_at", "lease_expires_at",
		"finished_at", "failure_code", "failure_summary",
	} {
		if !cols[want] {
			t.Fatalf("payment_reconciliation_runs columns = %v, want %q", cols, want)
		}
	}

	// The per-day mutex is still the unique day index; the (status, day) index
	// backs the administrator list filter and newest-day ordering.
	dayIndex := billingIndexSQL(t, ctx, db, "idx_payment_reconciliation_runs_day")
	if dayIndex == "" {
		t.Fatal("idx_payment_reconciliation_runs_day was dropped by 00095")
	}
	if !strings.Contains(dayIndex, "UNIQUE") {
		t.Fatalf("day index = %q, want a UNIQUE index on (day)", dayIndex)
	}
	statusIndex := billingIndexSQL(t, ctx, db, "idx_payment_reconciliation_runs_status_day")
	if statusIndex == "" {
		t.Fatal("idx_payment_reconciliation_runs_status_day is missing after 00095")
	}
	if !strings.Contains(statusIndex, "status") || !strings.Contains(statusIndex, "day") {
		t.Fatalf("status_day index = %q, want columns (status, day)", statusIndex)
	}

	// A row written through the lifecycle columns reads back unchanged.
	if _, err := db.ExecContext(ctx, `INSERT INTO payment_reconciliation_runs
		(id, day, provider, status, checked, mismatched, attempt_count, started_at,
		 lease_expires_at, finished_at, failure_code, failure_summary, created_at)
		VALUES ('r1', '2026-12-25', 'testpay', 'done', 3, 1, 2,
		 '2026-12-25T10:00:00Z', '', '2026-12-25T10:05:00Z', '', '', '2026-12-25T09:55:00Z')`); err != nil {
		t.Fatalf("insert reconciliation run: %v", err)
	}
	var (
		attempt                     int64
		started, lease, finished    string
		failureCode, failureSummary string
	)
	if err := db.QueryRowContext(ctx, `SELECT attempt_count, started_at, lease_expires_at,
		finished_at, failure_code, failure_summary FROM payment_reconciliation_runs WHERE id = 'r1'`).
		Scan(&attempt, &started, &lease, &finished, &failureCode, &failureSummary); err != nil {
		t.Fatalf("read lifecycle columns: %v", err)
	}
	if attempt != 2 || started != "2026-12-25T10:00:00Z" || finished != "2026-12-25T10:05:00Z" ||
		lease != "" || failureCode != "" || failureSummary != "" {
		t.Fatalf("written lifecycle = attempt %d started %q lease %q finished %q code %q summary %q",
			attempt, started, lease, finished, failureCode, failureSummary)
	}

	var ledgerRows int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = '00095'`).
		Scan(&ledgerRows); err != nil || ledgerRows != 1 {
		t.Fatalf("00095 ledger rows = %d err %v, want 1", ledgerRows, err)
	}
}

// TestPaymentReconciliationMigration_00095LegacyRowBackfill applies the migrations
// before 00095 first, writes a legacy finished run row, then applies 00095. The
// backfill must mark the legacy row as one finished attempt: started_at and
// finished_at copy created_at, attempt_count is 1, and the lease and failure
// columns stay empty.
func TestPaymentReconciliationMigration_00095LegacyRowBackfill(t *testing.T) {
	ctx := context.Background()
	db := openSQLite(t)
	if _, err := db.ExecContext(ctx, createLedgerSQL); err != nil {
		t.Fatalf("create ledger: %v", err)
	}

	appliedNew := false
	for _, migration := range mustAll(t) {
		if migration.Version >= "00095" {
			appliedNew = true
			continue
		}
		if _, err := applySQLiteMigration(ctx, db, migration); err != nil {
			t.Fatalf("apply pre-00095 %s: %v", migration.File, err)
		}
	}
	if !appliedNew {
		t.Fatal("00095 migration is not embedded")
	}

	// A row written before the lifecycle columns existed: finished, one attempt.
	if _, err := db.ExecContext(ctx, `INSERT INTO payment_reconciliation_runs
		(id, day, provider, status, checked, mismatched, created_at)
		VALUES ('legacy-1', '2026-12-24', 'testpay', 'done', 4, 0, '2026-12-24T08:30:00Z')`); err != nil {
		t.Fatalf("insert legacy run: %v", err)
	}

	if err := ApplyDialect(ctx, db, "sqlite"); err != nil {
		t.Fatalf("ApplyDialect after legacy row: %v", err)
	}

	var (
		attempt                     int64
		started, finished, lease    string
		failureCode, failureSummary string
	)
	if err := db.QueryRowContext(ctx, `SELECT attempt_count, started_at, finished_at,
		lease_expires_at, failure_code, failure_summary
		FROM payment_reconciliation_runs WHERE id = 'legacy-1'`).
		Scan(&attempt, &started, &finished, &lease, &failureCode, &failureSummary); err != nil {
		t.Fatalf("read backfilled legacy row: %v", err)
	}
	if attempt != 1 {
		t.Fatalf("legacy attempt_count = %d, want 1", attempt)
	}
	if started != "2026-12-24T08:30:00Z" || finished != "2026-12-24T08:30:00Z" {
		t.Fatalf("legacy started/finished = %q/%q, want both copied from created_at", started, finished)
	}
	if lease != "" || failureCode != "" || failureSummary != "" {
		t.Fatalf("legacy lease/failure = %q/%q/%q, want all empty", lease, failureCode, failureSummary)
	}
}
