//go:build pg_live

package store

// PostgreSQL live proof for the structured unique-conflict classification of
// the payment order trade_no index. Run against a dedicated test database (the
// test resets the public schema):
//
//	BASHART_TEST_PG_DSN=postgres://postgres:postgres@127.0.0.1:5432/bashart_slice1_test?sslmode=disable \
//	  go test -tags pg_live ./capability/payment/store -run '^TestPG_Live_PaymentUniqueConflictClassification$' -count=1 -v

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
	"bashart/backend/foundation/sqltext"
	"bashart/backend/migrations"
)

func TestPG_Live_PaymentUniqueConflictClassification(t *testing.T) {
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
	now := fixedClock.Format(time.RFC3339Nano)
	if _, err := db.ExecContext(ctx,
		sqltext.Rebind(`INSERT INTO topup_products (id, name, amount_microcredits, price_cents, currency, stock, active, kind, storage_bytes, storage_days, per_user_limit, created_at, updated_at)
		 VALUES (?, ?, 1000000, 100, 'CNY', ?, TRUE, 'credits', 0, 0, 0, ?, ?)`, "postgres"),
		"prod-1", "prod-1", int64(10), now, now); err != nil {
		t.Fatalf("seed product prod-1 on postgres: %v", err)
	}

	handle, err := sqldb.Open(db, "postgres")
	if err != nil {
		t.Fatalf("sqldb open: %v", err)
	}
	store, err := New(Deps{DB: handle, Now: func() time.Time { return fixedClock }})
	if err != nil {
		t.Fatalf("payment store: %v", err)
	}

	first := api.PaymentOrder{
		ID: "order-1", UserID: "u1", ProductID: "prod-1", Provider: "testpay",
		AmountCents: 100, Currency: "CNY", Status: "pending", StockReserved: true,
		IdempotencyKey: "k1", CreatedAt: fixedClock, UpdatedAt: fixedClock,
	}
	if _, _, err := store.Create(ctx, first); err != nil {
		t.Fatalf("create first payment order on postgres: %v", err)
	}
	paid := first
	paid.Status, paid.TradeNo, paid.PaidCents, paid.ProviderOrderID, paid.StockReserved, paid.UpdatedAt =
		"paid", "trade-1", 100, "prov-1", false, fixedClock
	if _, err := store.AdvanceThen(ctx, paid, "pending", nil); err != nil {
		t.Fatalf("first AdvanceThen on postgres: %v", err)
	}

	second := first
	second.ID, second.IdempotencyKey = "order-2", "k2"
	if _, _, err := store.Create(ctx, second); err != nil {
		t.Fatalf("create second payment order on postgres: %v", err)
	}
	secondPaid := second
	secondPaid.Status, secondPaid.TradeNo, secondPaid.PaidCents, secondPaid.ProviderOrderID, secondPaid.StockReserved, secondPaid.UpdatedAt =
		"paid", "trade-1", 100, "prov-2", false, fixedClock
	_, err = store.AdvanceThen(ctx, secondPaid, "pending", nil)
	if !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("duplicate trade_no on PG = %v, want ErrInvalidRequest (structured SQLSTATE 23505)", err)
	}
	if errors.Is(err, api.ErrIllegalTransition) {
		t.Fatalf("duplicate trade_no on PG was classified as a state transition: %v", err)
	}

	var status, tradeNo string
	if err := db.QueryRowContext(ctx, `SELECT status, COALESCE(trade_no, '') FROM payment_orders WHERE id = $1`, "order-2").Scan(&status, &tradeNo); err != nil {
		t.Fatalf("read second order after rollback: %v", err)
	}
	if status != "pending" || tradeNo != "" {
		t.Fatalf("second order after duplicate trade_no: status=%q trade_no=%q, want pending/empty", status, tradeNo)
	}
}
