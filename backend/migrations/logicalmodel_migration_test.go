package migrations

import (
	"context"
	"testing"
)

// TestLogicalModelMigration_00092TokenPriceColumns runs the full migration set
// twice on a real SQLite database. 00092 renames the four logical_models token
// price columns to the *_token_price_microcredits vocabulary; unit_price stays
// unchanged. The double apply must be idempotent, the ledger must record 00092
// exactly once, and a row written through the renamed columns must read back.
func TestLogicalModelMigration_00092TokenPriceColumns(t *testing.T) {
	ctx := context.Background()

	embedded := map[string]bool{}
	for _, migration := range mustAll(t) {
		if migration.Name == "logicalmodel" {
			embedded[migration.Version] = true
		}
	}
	if !embedded["00092"] {
		t.Fatal("00092_logicalmodel.sql is not embedded in All()")
	}

	db := openSQLite(t)
	for run := 1; run <= 2; run++ {
		if err := ApplyDialect(ctx, db, "sqlite"); err != nil {
			t.Fatalf("ApplyDialect run %d: %v", run, err)
		}
	}

	cols := billingRedeemColumns(t, ctx, db, "logical_models")
	for _, want := range []string{
		"unit_price_microcredits",
		"input_token_price_microcredits",
		"output_token_price_microcredits",
		"cached_token_price_microcredits",
		"cache_write_token_price_microcredits",
	} {
		if !cols[want] {
			t.Fatalf("logical_models columns = %v, want renamed %q", cols, want)
		}
	}
	for _, old := range []string{
		"input_price_microcredits",
		"output_price_microcredits",
		"cached_price_microcredits",
		"cache_write_price_microcredits",
	} {
		if cols[old] {
			t.Fatalf("old price column %q still present after 00092: %v", old, cols)
		}
	}

	// A pre-existing row keeps its facts under the renamed columns.
	if _, err := db.ExecContext(ctx, `INSERT INTO logical_models
		(id, code, name, capability, enabled, unit_price_microcredits,
		 input_token_price_microcredits, output_token_price_microcredits,
		 cached_token_price_microcredits, cache_write_token_price_microcredits,
		 legacy_model_ids_json, created_at, updated_at)
		VALUES ('m1','video-x','Video X','video',1,42000,11,22,33,44,'[]','2026-12-25T00:00:00Z','2026-12-25T00:00:00Z')`); err != nil {
		t.Fatalf("insert row with renamed columns: %v", err)
	}
	var unit, input, output, cached, cacheWrite int64
	if err := db.QueryRowContext(ctx, `SELECT unit_price_microcredits,
		input_token_price_microcredits, output_token_price_microcredits,
		cached_token_price_microcredits, cache_write_token_price_microcredits
		FROM logical_models WHERE id = 'm1'`).
		Scan(&unit, &input, &output, &cached, &cacheWrite); err != nil {
		t.Fatalf("read renamed columns: %v", err)
	}
	if unit != 42000 || input != 11 || output != 22 || cached != 33 || cacheWrite != 44 {
		t.Fatalf("renamed column values = %d/%d/%d/%d/%d, want 42000/11/22/33/44",
			unit, input, output, cached, cacheWrite)
	}

	var ledgerRows int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = '00092'`).
		Scan(&ledgerRows); err != nil || ledgerRows != 1 {
		t.Fatalf("00092 ledger rows = %d err %v, want 1", ledgerRows, err)
	}
}
