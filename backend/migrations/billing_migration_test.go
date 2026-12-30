package migrations

import (
	"context"
	"testing"
)

// TestBillingMigration_00093ActualQuantity pins the 00093 migration on a real
// SQLite database: the migration is embedded, ApplyDialect run twice is a
// no-op, the actual_quantity column exists, a legacy row seeded without the
// fact reads back the 0 default, and the fact is writable and readable.
func TestBillingMigration_00093ActualQuantity(t *testing.T) {
	ctx := context.Background()

	all := mustAll(t)
	embedded := false
	for _, migration := range all {
		if migration.Version == "00093" {
			embedded = true
		}
	}
	if !embedded {
		t.Fatal("00093 migration is not embedded")
	}

	db := openSQLite(t)
	for run := 1; run <= 2; run++ {
		if err := ApplyDialect(ctx, db, "sqlite"); err != nil {
			t.Fatalf("ApplyDialect run %d: %v", run, err)
		}
	}
	var ledgerRows int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = '00093'`).Scan(&ledgerRows); err != nil {
		t.Fatalf("ledger count: %v", err)
	}
	if ledgerRows != 1 {
		t.Fatalf("00093 ledger rows = %d, want exactly 1 after a double apply", ledgerRows)
	}

	columns := billingRedeemColumns(t, ctx, db, "billing_orders")
	if !columns["actual_quantity"] {
		t.Fatalf("billing_orders columns = %v, want actual_quantity", columns)
	}

	// Legacy row seeded without the new fact reads back 0.
	if _, err := db.ExecContext(ctx, `INSERT INTO billing_orders
		(id, user_id, capability, status, multiplier_basis_points, charge_limit_set,
		 charge_limit_microcredits, reserved_microcredits, actual_microcredits, refunded_microcredits,
		 created_at, updated_at)
		VALUES ('legacy-aq','u1','image','reserved',10000,FALSE,0,300,0,0,'2026-12-14T00:00:00Z','2026-12-14T00:00:00Z')`); err != nil {
		t.Fatalf("insert legacy row: %v", err)
	}
	var legacy int64
	if err := db.QueryRowContext(ctx, `SELECT actual_quantity FROM billing_orders WHERE id = 'legacy-aq'`).Scan(&legacy); err != nil {
		t.Fatalf("read legacy actual_quantity: %v", err)
	}
	if legacy != 0 {
		t.Fatalf("legacy actual_quantity = %d, want 0 default", legacy)
	}

	// The reported actual quantity is writable and readable.
	if _, err := db.ExecContext(ctx, `UPDATE billing_orders SET actual_quantity = 4 WHERE id = 'legacy-aq'`); err != nil {
		t.Fatalf("update actual_quantity: %v", err)
	}
	var got int64
	if err := db.QueryRowContext(ctx, `SELECT actual_quantity FROM billing_orders WHERE id = 'legacy-aq'`).Scan(&got); err != nil {
		t.Fatalf("read updated actual_quantity: %v", err)
	}
	if got != 4 {
		t.Fatalf("actual_quantity = %d, want 4", got)
	}
}
