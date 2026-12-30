//go:build pg_live

package migrations

import (
	"context"
	"database/sql"
	"os"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// TestChannelAdminMigration_00094Postgres is the live PostgreSQL counterpart of
// TestChannelAdminMigration_00094CostColumns. Run only with
// BASHART_TEST_PG_DSN set; it resets the public schema first and applies the
// full migration set twice through the real postgres dialect runner.
func TestChannelAdminMigration_00094Postgres(t *testing.T) {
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

	var configured bool
	var unit, input, output, cached, cacheWrite int64
	if err := db.QueryRowContext(ctx, `SELECT cost_configured, cost_unit_price_microcredits,
		cost_input_token_price_microcredits, cost_output_token_price_microcredits,
		cost_cached_token_price_microcredits, cost_cache_write_token_price_microcredits
		FROM channel_model_price_tiers WHERE false`).
		Scan(&configured, &unit, &input, &output, &cached, &cacheWrite); err != sql.ErrNoRows {
		t.Fatalf("posterior 00094 postgres cost column query = %v, want ErrNoRows", err)
	}

	var ledgerRows int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = '00094'`).
		Scan(&ledgerRows); err != nil || ledgerRows != 1 {
		t.Fatalf("00094 postgres ledger rows = %d err %v, want 1", ledgerRows, err)
	}
}
