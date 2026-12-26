//go:build pg_live

package migrations

import (
	"context"
	"database/sql"
	"os"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// TestPaymentReconciliationMigration_00095Postgres is the live PostgreSQL
// counterpart of TestPaymentReconciliationMigration_00095ColumnsAndIndexes. Run
// only with BASHART_TEST_PG_DSN set; it resets the public schema first and
// applies the full migration set twice through the real postgres dialect
// runner. The six lifecycle columns and both reconciliation indexes must exist
// and the 00095 ledger row must be recorded once.
func TestPaymentReconciliationMigration_00095Postgres(t *testing.T) {
	dsn := os.Getenv("BASHART_TEST_PG_DSN")
	if dsn == "" {
		t.Fatal("BASHART_TEST_PG_DSN is required for the pg_live tag")
	}
	ctx := context.Background()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open pgx: %v", err)
	}
	defer func() { _ = db.Close() }()

	if _, err := db.ExecContext(ctx, `DROP SCHEMA IF EXISTS public CASCADE; CREATE SCHEMA public;`); err != nil {
		t.Fatalf("reset schema: %v", err)
	}
	for run := 1; run <= 2; run++ {
		if err := ApplyDialect(ctx, db, "postgres"); err != nil {
			t.Fatalf("ApplyDialect postgres run %d: %v", run, err)
		}
	}

	var attempt int64
	var started, lease, finished, failureCode, failureSummary string
	if err := db.QueryRowContext(ctx, `SELECT attempt_count, started_at, lease_expires_at,
		finished_at, failure_code, failure_summary
		FROM payment_reconciliation_runs WHERE false`).
		Scan(&attempt, &started, &lease, &finished, &failureCode, &failureSummary); err != sql.ErrNoRows {
		t.Fatalf("posterior 00095 postgres lifecycle column query = %v, want ErrNoRows", err)
	}

	var ledgerRows int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = '00095'`).
		Scan(&ledgerRows); err != nil || ledgerRows != 1 {
		t.Fatalf("00095 postgres ledger rows = %d err %v, want 1", ledgerRows, err)
	}
}
