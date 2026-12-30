package migrations

import (
	"context"
	"testing"
)

// TestChannelAdminMigration_00094CostColumns runs the full migration set twice
// on a real SQLite database. 00094 appends the five upstream-cost legs and the
// cost_configured flag to channel_model_price_tiers. The double apply must be
// idempotent, the ledger must record 00094 exactly once, pre-existing rows
// default to cost_configured=false with zero legs, and a row written through
// the new columns must read back.
func TestChannelAdminMigration_00094CostColumns(t *testing.T) {
	ctx := context.Background()

	embedded := map[string]bool{}
	for _, migration := range mustAll(t) {
		if migration.Name == "channeladmin" {
			embedded[migration.Version] = true
		}
	}
	if !embedded["00094"] {
		t.Fatal("00094_channeladmin.sql is not embedded in All()")
	}

	db := openSQLite(t)
	for run := 1; run <= 2; run++ {
		if err := ApplyDialect(ctx, db, "sqlite"); err != nil {
			t.Fatalf("ApplyDialect run %d: %v", run, err)
		}
	}

	cols := billingRedeemColumns(t, ctx, db, "channel_model_price_tiers")
	for _, want := range []string{
		"cost_unit_price_microcredits",
		"cost_input_token_price_microcredits",
		"cost_output_token_price_microcredits",
		"cost_cached_token_price_microcredits",
		"cost_cache_write_token_price_microcredits",
		"cost_configured",
	} {
		if !cols[want] {
			t.Fatalf("channel_model_price_tiers columns = %v, want %q", cols, want)
		}
	}

	// A pre-existing row keeps the unknown-cost default: false flag and zero legs.
	if _, err := db.ExecContext(ctx, `INSERT INTO channel_model_price_tiers
		(id, channel_model_id, selector_key, selector_json, created_at, updated_at)
		VALUES ('t0','m1','{}','{}','2026-12-26T00:00:00Z','2026-12-26T00:00:00Z')`); err != nil {
		t.Fatalf("insert pre-existing tier: %v", err)
	}
	var configured bool
	var unit, input, output, cached, cacheWrite int64
	if err := db.QueryRowContext(ctx, `SELECT cost_configured, cost_unit_price_microcredits,
		cost_input_token_price_microcredits, cost_output_token_price_microcredits,
		cost_cached_token_price_microcredits, cost_cache_write_token_price_microcredits
		FROM channel_model_price_tiers WHERE id = 't0'`).
		Scan(&configured, &unit, &input, &output, &cached, &cacheWrite); err != nil {
		t.Fatalf("read default cost columns: %v", err)
	}
	if configured || unit != 0 || input != 0 || output != 0 || cached != 0 || cacheWrite != 0 {
		t.Fatalf("default cost = %v/%d/%d/%d/%d/%d, want false/0/0/0/0/0",
			configured, unit, input, output, cached, cacheWrite)
	}

	// A row written through the new cost columns reads back unchanged.
	if _, err := db.ExecContext(ctx, `UPDATE channel_model_price_tiers SET
		cost_unit_price_microcredits=500, cost_input_token_price_microcredits=11,
		cost_output_token_price_microcredits=22, cost_cached_token_price_microcredits=33,
		cost_cache_write_token_price_microcredits=44, cost_configured=TRUE
		WHERE id='t0'`); err != nil {
		t.Fatalf("write cost columns: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT cost_configured, cost_unit_price_microcredits,
		cost_input_token_price_microcredits, cost_output_token_price_microcredits,
		cost_cached_token_price_microcredits, cost_cache_write_token_price_microcredits
		FROM channel_model_price_tiers WHERE id = 't0'`).
		Scan(&configured, &unit, &input, &output, &cached, &cacheWrite); err != nil {
		t.Fatalf("read written cost columns: %v", err)
	}
	if !configured || unit != 500 || input != 11 || output != 22 || cached != 33 || cacheWrite != 44 {
		t.Fatalf("written cost = %v/%d/%d/%d/%d/%d, want true/500/11/22/33/44",
			configured, unit, input, output, cached, cacheWrite)
	}

	var ledgerRows int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = '00094'`).
		Scan(&ledgerRows); err != nil || ledgerRows != 1 {
		t.Fatalf("00094 ledger rows = %d err %v, want 1", ledgerRows, err)
	}
}
