package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/payment/api"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
)

// This file keeps the trade_no collision contract that moved here from
// capability/billing when payment orders were extracted: a failed status UPDATE
// is classified from the driver's structured error only. PostgreSQL SQLSTATE
// 23505 and SQLite's unique extended code both become ErrInvalidRequest; a
// plain-text lookalike or a non-unique constraint must not be reported as a
// duplicate trade number.

type paymentPGError struct {
	state string
	text  string
}

func (e *paymentPGError) Error() string    { return e.text }
func (e *paymentPGError) SQLState() string { return e.state }

type paymentSQLiteError struct {
	code int
	text string
}

func (e *paymentSQLiteError) Error() string { return e.text }
func (e *paymentSQLiteError) Code() int     { return e.code }

// execFailTx fails the status UPDATE with the injected driver error; every
// other statement (the row lock read, the stock release) reaches the real
// transaction. Dialect() is promoted so the store's LockRow gate sees the real
// handle dialect instead of falling back to Postgres.
type execFailTx struct {
	tx.Tx
	err     error
	dialect sqldb.Dialect
}

func (t execFailTx) Dialect() sqldb.Dialect { return t.dialect }

func (t execFailTx) Exec(ctx context.Context, statement string, args ...any) (int64, error) {
	if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(statement)), "UPDATE") {
		return 0, t.err
	}
	return t.Tx.Exec(ctx, statement, args...)
}

// execFailDB hands the failing transaction wrapper to the store's Atomic.
type execFailDB struct {
	tx.DB
	err     error
	dialect sqldb.Dialect
}

func (d execFailDB) Atomic(ctx context.Context, run func(tx.Tx) error) error {
	return d.DB.Atomic(ctx, func(t tx.Tx) error {
		return run(execFailTx{Tx: t, err: d.err, dialect: d.dialect})
	})
}

func TestAdvanceThen_ClassifiesStructuredUniqueViolation(t *testing.T) {
	cases := []struct {
		name       string
		execErr    error
		wantUnique bool
	}{
		{name: "postgres unique_violation", execErr: &paymentPGError{state: "23505", text: "duplicate key value violates unique constraint"}, wantUnique: true},
		{name: "postgres wrapped unique_violation", execErr: fmt.Errorf("update payment: %w", &paymentPGError{state: "23505", text: "duplicate"}), wantUnique: true},
		{name: "sqlite unique", execErr: &paymentSQLiteError{code: 2067, text: "UNIQUE constraint failed: payment_orders.trade_no"}, wantUnique: true},
		{name: "sqlite unique wrapped", execErr: fmt.Errorf("update payment: %w", &paymentSQLiteError{code: 2067, text: "UNIQUE constraint failed"}), wantUnique: true},
		{name: "sqlite not null", execErr: &paymentSQLiteError{code: 1299, text: "NOT NULL constraint failed: payment_orders.trade_no"}},
		{name: "postgres foreign key", execErr: &paymentPGError{state: "23503", text: "violates foreign key constraint"}},
		{name: "text lookalike only", execErr: errors.New("UNIQUE constraint failed: payment_orders.trade_no; duplicate key value violates unique constraint; SQLSTATE 23505")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			seeded, sqlDB := openSQLite(t)
			order := seedPending(t, seeded, sqlDB)
			handle, err := sqldb.Open(sqlDB, "sqlite")
			if err != nil {
				t.Fatalf("sqldb open: %v", err)
			}
			failing, err := New(Deps{
				DB:  execFailDB{DB: handle, err: tc.execErr, dialect: sqldb.SQLite},
				Now: func() time.Time { return fixedClock },
			})
			if err != nil {
				t.Fatalf("new store: %v", err)
			}
			next := order
			next.Status = "paid"
			next.TradeNo = "trade-1"
			_, err = failing.AdvanceThen(context.Background(), next, "pending", nil)
			if err == nil {
				t.Fatal("AdvanceThen accepted a failing UPDATE")
			}
			if tc.wantUnique {
				if !errors.Is(err, api.ErrInvalidRequest) {
					t.Fatalf("duplicate trade_no = %v, want ErrInvalidRequest", err)
				}
				if errors.Is(err, api.ErrIllegalTransition) {
					t.Fatalf("unique violation was classified as a state transition: %v", err)
				}
				return
			}
			if errors.Is(err, api.ErrInvalidRequest) {
				t.Fatalf("non-unique failure was classified as ErrInvalidRequest: %v", err)
			}
			if !errors.Is(err, tc.execErr) {
				t.Fatalf("non-unique failure was not preserved: got %v, want %v", err, tc.execErr)
			}
		})
	}
}
