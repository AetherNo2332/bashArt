package store

// Real-database proof of the paid top-up reversal landing point. These tests
// open a migrated SQLite file, drive the real store through the ReverseThen
// port and read the account and ledger rows back from SQL. The fail-closed
// balance, the same-body replay, the different-body conflict, the rollback with
// no residue and the concurrency guard are all exercised against the real
// transaction and unique index, not a fake returning a sentinel.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"sync"
	"sync/atomic"
	"testing"

	"bashart/backend/capability/billing/api"
	"bashart/backend/foundation/tx"
)

func reversalEntry(id, userID, orderID, reference string, amount int64) api.LedgerEntry {
	return api.LedgerEntry{
		ID:                 id,
		UserID:             userID,
		OrderID:            orderID,
		EntryType:          api.EntryTypePaymentTopupReversal,
		ReferenceKey:       reference,
		ActorUserID:        "payment",
		AmountMicrocredits: amount,
		CreatedAt:          fixedAt,
	}
}

// reversalRows counts ledger rows carrying one reference key.
func reversalRows(t *testing.T, db *sql.DB, referenceKey string) int64 {
	t.Helper()
	return intValue(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE reference_key = ?`, referenceKey)
}

// TestReversal_AppliesAndDeductsAvailable commits one whole reversal: the
// available balance drops by the magnitude, the row stores the reversal type
// and the (-amount, 0) deltas, and the audit callback runs once in the same
// transaction.
func TestReversal_AppliesAndDeductsAvailable(t *testing.T) {
	ctx := context.Background()
	s, db := seedAtomicGrant(t, "u1", 1_000_000)
	calls := 0
	entry := reversalEntry("rev-1", "u1", "ord-1", "payment_reversal:ord-1", 300_000)
	account, applied, err := s.ReverseThen(ctx, entry, -300_000, 0, func(tx.Tx) error { calls++; return nil })
	if err != nil {
		t.Fatalf("reversal: %v", err)
	}
	if !applied {
		t.Fatal("first reversal must apply")
	}
	if account.AvailableMicrocredits != 700_000 {
		t.Fatalf("available = %d, want 700000", account.AvailableMicrocredits)
	}
	if calls != 1 {
		t.Fatalf("audit callback ran %d times, want 1", calls)
	}
	if available := intValue(t, db, `SELECT available_microcredits FROM credit_accounts WHERE user_id = ?`, "u1"); available != 700_000 {
		t.Fatalf("persisted available = %d, want 700000", available)
	}
	var entryType, orderID, actor string
	var amount, availableDelta, reservedDelta int64
	err = db.QueryRow(`SELECT entry_type, order_id, actor_user_id, amount_microcredits,
		available_delta_microcredits, reserved_delta_microcredits
		FROM credit_ledger_entries WHERE reference_key = ?`, "payment_reversal:ord-1").
		Scan(&entryType, &orderID, &actor, &amount, &availableDelta, &reservedDelta)
	if err != nil {
		t.Fatalf("read reversal row: %v", err)
	}
	if entryType != api.EntryTypePaymentTopupReversal {
		t.Fatalf("entry type = %q, want %q", entryType, api.EntryTypePaymentTopupReversal)
	}
	if orderID != "ord-1" || actor != "payment" {
		t.Fatalf("order/actor = %q/%q", orderID, actor)
	}
	if amount != 300_000 || availableDelta != -300_000 || reservedDelta != 0 {
		t.Fatalf("amount/deltas = %d/%d/%d, want 300000/-300000/0", amount, availableDelta, reservedDelta)
	}
}

// TestReversal_ReplaySameBodyAppliesOnce verifies the idempotent reference key:
// the second same-body call applies nothing a second time, reports applied=false
// with the current snapshot, and leaves exactly one ledger row.
func TestReversal_ReplaySameBodyAppliesOnce(t *testing.T) {
	ctx := context.Background()
	s, db := seedAtomicGrant(t, "u1", 1_000_000)
	entry := reversalEntry("rev-1", "u1", "ord-1", "payment_reversal:ord-1", 300_000)
	if _, _, err := s.ReverseThen(ctx, entry, -300_000, 0, nil); err != nil {
		t.Fatalf("first reversal: %v", err)
	}
	second, applied, err := s.ReverseThen(ctx, entry, -300_000, 0, nil)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if applied {
		t.Fatal("replay must not apply a second row")
	}
	if second.AvailableMicrocredits != 700_000 {
		t.Fatalf("available = %d, want 700000", second.AvailableMicrocredits)
	}
	if got := reversalRows(t, db, "payment_reversal:ord-1"); got != 1 {
		t.Fatalf("reversal rows = %d, want 1", got)
	}
	if available := intValue(t, db, `SELECT available_microcredits FROM credit_accounts WHERE user_id = ?`, "u1"); available != 700_000 {
		t.Fatalf("persisted available = %d, want 700000", available)
	}
}

// TestReversal_ConflictDifferentBody pins the fingerprint check: the same
// reference key with another user, order or amount returns ErrReferenceKeyConflict
// and leaves the stored row and balance untouched.
func TestReversal_ConflictDifferentBody(t *testing.T) {
	ctx := context.Background()
	s, db := seedAtomicGrant(t, "u1", 1_000_000)
	first := reversalEntry("rev-1", "u1", "ord-1", "payment_reversal:ord-1", 300_000)
	if _, _, err := s.ReverseThen(ctx, first, -300_000, 0, nil); err != nil {
		t.Fatalf("first reversal: %v", err)
	}

	otherAmount := first
	otherAmount.AmountMicrocredits = 200_000
	if _, _, err := s.ReverseThen(ctx, otherAmount, -200_000, 0, nil); !errors.Is(err, api.ErrReferenceKeyConflict) {
		t.Fatalf("amount conflict = %v, want ErrReferenceKeyConflict", err)
	}
	otherOrder := first
	otherOrder.OrderID = "ord-2"
	if _, _, err := s.ReverseThen(ctx, otherOrder, -300_000, 0, nil); !errors.Is(err, api.ErrReferenceKeyConflict) {
		t.Fatalf("order conflict = %v, want ErrReferenceKeyConflict", err)
	}
	otherUser := first
	otherUser.UserID = "u2"
	if _, _, err := s.ReverseThen(ctx, otherUser, -300_000, 0, nil); !errors.Is(err, api.ErrReferenceKeyConflict) {
		t.Fatalf("user conflict = %v, want ErrReferenceKeyConflict", err)
	}
	if got := reversalRows(t, db, "payment_reversal:ord-1"); got != 1 {
		t.Fatalf("reversal rows = %d, want 1", got)
	}
}

// TestReversal_InsufficientRollsBackWithNoResidue verifies the fail-closed
// balance: a reversal above the available balance refuses the whole write,
// leaves no ledger row and no audit invocation, and the account balance stays
// put.
func TestReversal_InsufficientRollsBackWithNoResidue(t *testing.T) {
	ctx := context.Background()
	s, db := seedAtomicGrant(t, "u1", 100)
	calls := 0
	entry := reversalEntry("rev-1", "u1", "ord-1", "payment_reversal:ord-1", 101)
	if _, _, err := s.ReverseThen(ctx, entry, -101, 0, func(tx.Tx) error { calls++; return nil }); !errors.Is(err, api.ErrInsufficientCredits) {
		t.Fatalf("err = %v, want ErrInsufficientCredits", err)
	}
	if calls != 0 {
		t.Fatalf("audit callback ran %d times, want 0", calls)
	}
	if got := reversalRows(t, db, "payment_reversal:ord-1"); got != 0 {
		t.Fatalf("reversal rows = %d, want 0", got)
	}
	if available := intValue(t, db, `SELECT available_microcredits FROM credit_accounts WHERE user_id = ?`, "u1"); available != 100 {
		t.Fatalf("persisted available = %d, want 100", available)
	}
}

// TestReversal_ConcurrentDoubleReversalLeavesNoNegative balances two distinct
// keys racing against the same balance. Exactly one reversal lands; every
// other runner is refused, and the account never goes negative.
func TestReversal_ConcurrentDoubleReversalLeavesNoNegative(t *testing.T) {
	ctx := context.Background()
	s, db := seedAtomicGrant(t, "u1", 300)
	const runners = 4
	var success int64
	var wg sync.WaitGroup
	errs := make(chan error, runners)
	for i := 0; i < runners; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			entry := reversalEntry(
				fmt.Sprintf("rev-concurrent-%d", i), "u1", "ord-1",
				fmt.Sprintf("payment_reversal:ord-1-%d", i), 300,
			)
			_, applied, err := s.ReverseThen(ctx, entry, -300, 0, nil)
			if err != nil {
				errs <- err
				return
			}
			if applied {
				atomic.AddInt64(&success, 1)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if !errors.Is(err, api.ErrInsufficientCredits) {
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if success != 1 {
		t.Fatalf("successful reversals = %d, want 1", success)
	}
	available := intValue(t, db, `SELECT available_microcredits FROM credit_accounts WHERE user_id = ?`, "u1")
	if available != 0 {
		t.Fatalf("available = %d, want 0", available)
	}
	if available < 0 {
		t.Fatalf("balance went negative: %d", available)
	}
}

// TestReversal_DoesNotUnderflowAtInt64Boundary checks the checked arithmetic at
// the upper bound: a reversal of the whole MaxInt64 balance deducts exactly
// that magnitude and lands at zero without wrapping or truncating.
func TestReversal_DoesNotUnderflowAtInt64Boundary(t *testing.T) {
	ctx := context.Background()
	s, db := seedAtomicGrant(t, "u1", math.MaxInt64)
	entry := reversalEntry("rev-max", "u1", "ord-max", "payment_reversal:ord-max", math.MaxInt64)
	account, applied, err := s.ReverseThen(ctx, entry, -math.MaxInt64, 0, nil)
	if err != nil {
		t.Fatalf("reversal: %v", err)
	}
	if !applied {
		t.Fatal("boundary reversal must apply")
	}
	if account.AvailableMicrocredits != 0 {
		t.Fatalf("available = %d, want 0", account.AvailableMicrocredits)
	}
	if available := intValue(t, db, `SELECT available_microcredits FROM credit_accounts WHERE user_id = ?`, "u1"); available != 0 {
		t.Fatalf("persisted available = %d, want 0", available)
	}
}
