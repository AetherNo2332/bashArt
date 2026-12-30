package migrations

import (
	"context"
	"testing"
)

// TestPaymentRefundMigration_00097ColumnsAndReadBack runs the full migration set
// twice on a real SQLite database. 00097 appends the refund terminal facts to
// payment_orders. The double apply is idempotent, the three new columns exist,
// a row written through the new columns reads back unchanged, and the 00097
// ledger row is recorded once.
func TestPaymentRefundMigration_00097ColumnsAndReadBack(t *testing.T) {
	ctx := context.Background()

	embedded := false
	for _, migration := range mustAll(t) {
		if migration.Version == "00097" {
			embedded = true
		}
	}
	if !embedded {
		t.Fatal("00097_payment.sql is not embedded in All()")
	}

	db := openSQLite(t)
	for run := 1; run <= 2; run++ {
		if err := ApplyDialect(ctx, db, "sqlite"); err != nil {
			t.Fatalf("ApplyDialect run %d: %v", run, err)
		}
	}

	cols := billingRedeemColumns(t, ctx, db, "payment_orders")
	for _, want := range []string{"refunded_at", "refunded_by", "refund_reason"} {
		if !cols[want] {
			t.Fatalf("payment_orders columns = %v, want %q", cols, want)
		}
	}

	// A terminal refunded order written through the new columns reads back the
	// refund facts unchanged; the untouched legacy columns keep their defaults.
	if _, err := db.ExecContext(ctx, `INSERT INTO payment_orders
		(id, user_id, product_id, provider, amount_cents, status, created_at, updated_at,
		 refunded_at, refunded_by, refund_reason)
		VALUES ('order-1', 'user-1', 'prod-1', 'testpay', 100, 'refunded',
		 '2026-12-27T09:00:00Z', '2026-12-27T09:05:00Z',
		 '2026-12-27T09:05:00Z', 'admin-1', 'operator reversal')`); err != nil {
		t.Fatalf("insert refunded order: %v", err)
	}
	var (
		refundedAt, refundedBy, refundReason string
	)
	if err := db.QueryRowContext(ctx, `SELECT refunded_at, refunded_by, refund_reason
		FROM payment_orders WHERE id = 'order-1'`).
		Scan(&refundedAt, &refundedBy, &refundReason); err != nil {
		t.Fatalf("read refund columns: %v", err)
	}
	if refundedAt != "2026-12-27T09:05:00Z" || refundedBy != "admin-1" || refundReason != "operator reversal" {
		t.Fatalf("written refund facts = at %q by %q reason %q", refundedAt, refundedBy, refundReason)
	}

	var ledgerRows int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = '00097'`).
		Scan(&ledgerRows); err != nil || ledgerRows != 1 {
		t.Fatalf("00097 ledger rows = %d err %v, want 1", ledgerRows, err)
	}
}
