package store

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"bashart/backend/capability/billing/api"
)

type billingPGError struct {
	state string
	text  string
}

func (e *billingPGError) Error() string    { return e.text }
func (e *billingPGError) SQLState() string { return e.state }

type billingSQLiteError struct {
	code int
	text string
}

func (e *billingSQLiteError) Error() string { return e.text }
func (e *billingSQLiteError) Code() int     { return e.code }

// CommitPaid classifies a trade_no collision from the driver's structured code
// only. PostgreSQL SQLSTATE 23505 and SQLite's unique extended code both become
// ErrInvalidRequest; a plain-text lookalike or a non-unique constraint must not
// be treated as a duplicate trade number.
func TestCommitPaid_ClassifiesStructuredUniqueViolation(t *testing.T) {
	order := api.PaymentOrder{
		ID: "pay-1", UserID: "u1", Status: "paid", TradeNo: "trade-1",
		CreditedMicrocredits: bigOf(500),
	}
	entry := api.LedgerEntry{
		ID: "e1", UserID: "u1", EntryType: "payment_topup", OrderID: "pay-1",
		ReferenceKey: "payment:pay-1",
	}
	entry.AmountMicrocredits = bigOf(500)
	entry.AvailableDeltaMicrocredits = bigOf(500)

	cases := []struct {
		name       string
		execErr    error
		wantUnique bool
	}{
		{name: "postgres unique_violation", execErr: &billingPGError{state: "23505", text: "duplicate key value violates unique constraint"}, wantUnique: true},
		{name: "postgres wrapped unique_violation", execErr: fmt.Errorf("update payment: %w", &billingPGError{state: "23505", text: "duplicate"}), wantUnique: true},
		{name: "sqlite unique", execErr: &billingSQLiteError{code: 2067, text: "UNIQUE constraint failed: payment_orders.trade_no"}, wantUnique: true},
		{name: "sqlite unique wrapped", execErr: fmt.Errorf("update payment: %w", &billingSQLiteError{code: 2067, text: "UNIQUE constraint failed"}), wantUnique: true},
		{name: "sqlite not null", execErr: &billingSQLiteError{code: 1299, text: "NOT NULL constraint failed: payment_orders.trade_no"}},
		{name: "postgres foreign key", execErr: &billingPGError{state: "23503", text: "violates foreign key constraint"}},
		{name: "text lookalike only", execErr: errors.New("UNIQUE constraint failed: payment_orders.trade_no; duplicate key value violates unique constraint; SQLSTATE 23505")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, db := newStore(t)
			db.execErr = tc.execErr
			_, err := s.CommitPaid(context.Background(), order, "pending", entry)
			if err == nil {
				t.Fatal("CommitPaid accepted a failing UPDATE")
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
