//go:build pg_live

package store

// PostgreSQL live proof for the refund terminal write: a paid order moves
// paid -> refunding -> refunded, the refunded_at/by/reason facts persist on the
// real PG dialect, and a second terminal transition off the refunded row is an
// illegal transition. Run against a dedicated test database (the test resets the
// public schema):
//
//	BASHART_TEST_PG_DSN=postgres://postgres:postgres@127.0.0.1:5432/bashart_slice1_test?sslmode=disable \
//	  go test -tags pg_live ./capability/payment/store -run '^TestPG_Live_AdvanceRefundedPersistsRefundFacts$' -count=1 -v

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
	"bashart/backend/migrations"
)

func TestPG_Live_AdvanceRefundedPersistsRefundFacts(t *testing.T) {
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
		t.Fatalf("apply migrations: %v", err)
	}

	handle, err := sqldb.Open(db, "postgres")
	if err != nil {
		t.Fatalf("sqldb open: %v", err)
	}
	store, err := New(Deps{DB: handle, Now: func() time.Time { return fixedClock }})
	if err != nil {
		t.Fatalf("payment store: %v", err)
	}

	if _, err := db.ExecContext(ctx,
		`INSERT INTO payment_orders (id, user_id, product_id, product_name, provider, amount_cents, currency, status, paid_cents, paid_at, created_at, updated_at)
		 VALUES ('order-1', 'u1', 'p-storage', 'Storage Pack', 'testpay', 100, 'CNY', 'paid', 100, $1, $1, $1)`,
		sqldb.TimeText(fixedClock)); err != nil {
		t.Fatalf("seed paid order: %v", err)
	}

	paid, err := store.FindByID(ctx, "order-1")
	if err != nil {
		t.Fatalf("find: %v", err)
	}

	refunding := paid
	refunding.Status = "refunding"
	refunding.UpdatedAt = fixedClock.Add(time.Minute)
	if _, err := store.AdvanceThen(ctx, refunding, "paid", nil); err != nil {
		t.Fatalf("advance refunding: %v", err)
	}

	finished := refunding
	finished.Status = "refunded"
	finished.RefundedAt = fixedClock.Add(2 * time.Minute)
	finished.RefundedBy = "admin-1"
	finished.RefundReason = "operator reversal"
	finished.UpdatedAt = fixedClock.Add(2 * time.Minute)
	stored, err := store.AdvanceRefunded(ctx, finished, "refunding", nil)
	if err != nil {
		t.Fatalf("advance refunded: %v", err)
	}
	if stored.Status != "refunded" || stored.RefundedBy != "admin-1" ||
		stored.RefundReason != "operator reversal" || stored.RefundedAt.IsZero() {
		t.Fatalf("stored = %+v", stored)
	}

	var refundedAt, refundedBy, refundReason string
	if err := db.QueryRowContext(ctx,
		`SELECT refunded_at, refunded_by, refund_reason FROM payment_orders WHERE id = 'order-1'`).
		Scan(&refundedAt, &refundedBy, &refundReason); err != nil {
		t.Fatalf("sql read: %v", err)
	}
	if refundedAt == "" || refundedBy != "admin-1" || refundReason != "operator reversal" {
		t.Fatalf("sql refund facts = at %q by %q reason %q", refundedAt, refundedBy, refundReason)
	}

	// A second terminal transition off the refunded row is an illegal transition.
	_, err = store.AdvanceRefunded(ctx, finished, "refunding", nil)
	if !errors.Is(err, api.ErrIllegalTransition) {
		t.Fatalf("second transition err = %v, want ErrIllegalTransition", err)
	}
}
