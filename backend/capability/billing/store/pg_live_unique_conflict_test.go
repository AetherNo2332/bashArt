//go:build pg_live

package store

// PostgreSQL live proof for the structured unique-conflict classification of
// CommitPaid's trade_no index. Run against a dedicated test database (the test
// resets the public schema):
//
//	BASHART_TEST_PG_DSN=postgres://postgres:postgres@127.0.0.1:5432/bashart_slice1_test?sslmode=disable \
//	  go test -tags pg_live ./capability/billing/store -run '^TestPG_Live_BillingUniqueConflictClassification$' -count=1 -v

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"

	"bashart/backend/capability/billing/api"
	"bashart/backend/migrations"
)

func TestPG_Live_BillingUniqueConflictClassification(t *testing.T) {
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
	if _, err := db.ExecContext(ctx, `INSERT INTO topup_products (id, name, amount_microcredits, price_cents, currency, stock, active, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, TRUE, $7, $8)`,
		"prod-1", "credits", int64(500), int64(1000), "CNY", int64(10), queryTime(fixedAt), queryTime(fixedAt)); err != nil {
		t.Fatalf("seed topup product: %v", err)
	}
	store, err := New(Deps{DB: WrapSQL(db), Dialect: Postgres, Now: fixedClock})
	if err != nil {
		t.Fatalf("billing store: %v", err)
	}

	draft := api.PaymentOrder{
		ID: "pay-1", UserID: "u1", ProductID: "prod-1", Provider: "testpay",
		AmountCents: 1000, Currency: "CNY", Status: "pending", IdempotencyKey: "k1",
		CreatedAt: fixedAt, UpdatedAt: fixedAt,
	}
	draft.CreditedMicrocredits = bigOf(500)
	order, created, err := store.Create(ctx, draft)
	if err != nil || !created {
		t.Fatalf("create first payment order on postgres: created=%v err=%v", created, err)
	}
	entry := api.LedgerEntry{
		ID: "e1", UserID: "u1", EntryType: "payment_topup", ReferenceKey: "payment:" + order.ID,
		OrderID: order.ID, Memo: "payment", CreatedAt: fixedAt,
	}
	entry.AmountMicrocredits = bigOf(500)
	entry.AvailableDeltaMicrocredits = bigOf(500)
	paid := order
	paid.Status, paid.TradeNo, paid.PaidCents, paid.PayURL, paid.UpdatedAt = "paid", "trade-1", 1000, "https://pay.example/pay-1", fixedAt
	if _, err := store.CommitPaid(ctx, paid, "pending", entry); err != nil {
		t.Fatalf("first CommitPaid on postgres: %v", err)
	}

	second := draft
	second.ID, second.IdempotencyKey = "pay-2", "k2"
	if _, created, err := store.Create(ctx, second); err != nil || !created {
		t.Fatalf("create second payment order on postgres: created=%v err=%v", created, err)
	}
	secondEntry := entry
	secondEntry.ID, secondEntry.OrderID, secondEntry.ReferenceKey = "e2", "pay-2", "payment:pay-2"
	secondPaid := second
	secondPaid.Status, secondPaid.TradeNo, secondPaid.PaidCents, secondPaid.UpdatedAt = "paid", "trade-1", 1000, fixedAt
	_, err = store.CommitPaid(ctx, secondPaid, "pending", secondEntry)
	if !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("duplicate trade_no on PG = %v, want ErrInvalidRequest (structured SQLSTATE 23505)", err)
	}
	if errors.Is(err, api.ErrIllegalTransition) {
		t.Fatalf("duplicate trade_no on PG was classified as a state transition: %v", err)
	}
	var status, tradeNo string
	if err := db.QueryRowContext(ctx, `SELECT status, COALESCE(trade_no, '') FROM payment_orders WHERE id = $1`, "pay-2").Scan(&status, &tradeNo); err != nil {
		t.Fatalf("read second order after rollback: %v", err)
	}
	if status != "pending" || tradeNo != "" {
		t.Fatalf("second order after duplicate trade_no: status=%q trade_no=%q, want pending/empty", status, tradeNo)
	}
}
