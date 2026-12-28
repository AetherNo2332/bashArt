//go:build pg_live

package store

// PostgreSQL live proof for the paid top-up reversal landing point. The
// deduction, the same-body replay, the different-body conflict, the
// insufficient-balance rollback and the concurrent deduction guard run against
// the real PG dialect and its row locks. Run against a dedicated test database
// (the test resets the public schema):
//
//	BASHART_TEST_PG_DSN=postgres://postgres:postgres@127.0.0.1:5432/bashart_slice1_test?sslmode=disable \
//	  go test -tags pg_live ./capability/billing/store -run '^TestPG_Live_Reversal' -count=1 -v

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"os"
	"sync"
	"sync/atomic"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"

	"bashart/backend/capability/billing/api"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
)

func newPGBillingStore(t *testing.T) (*S, *sql.DB) {
	t.Helper()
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
	ctx := context.Background()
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
	s, err := New(Deps{DB: handle, Now: fixedClock})
	if err != nil {
		t.Fatalf("billing store: %v", err)
	}
	return s, db
}

func pgSeedGrant(t *testing.T, s *S, userID string, amount int64) {
	t.Helper()
	entry := api.LedgerEntry{
		ID: "seed-grant", UserID: userID, EntryType: "admin_grant",
		ReferenceKey: "seed:grant", AmountMicrocredits: bigOf(amount), CreatedAt: fixedAt,
	}
	if _, applied, err := s.Apply(context.Background(), entry, bigOf(amount), 0); err != nil || !applied {
		t.Fatalf("seed grant applied=%v err=%v", applied, err)
	}
}

// reversalRowCount counts reversal rows for one user through the read port, so
// the pg_live test speaks no raw SQL placeholder dialect of its own.
func reversalRowCount(t *testing.T, s *S, userID string) int64 {
	t.Helper()
	_, total, err := s.Entries(context.Background(), userID, []string{api.EntryTypePaymentTopupReversal}, 100, 0)
	if err != nil {
		t.Fatalf("ledger entries: %v", err)
	}
	return total
}

// TestPG_Live_ReversalDeductsReplaysAndConflicts covers the happy deduction, the
// same-body replay, the different-body conflict and the insufficient-balance
// refusal on the real PG dialect.
func TestPG_Live_ReversalDeductsReplaysAndConflicts(t *testing.T) {
	ctx := context.Background()
	s, _ := newPGBillingStore(t)
	pgSeedGrant(t, s, "u1", 1_000_000)

	entry := reversalEntry("rev-1", "u1", "ord-1", "payment_reversal:ord-1", 300_000)
	account, applied, err := s.ReverseThen(ctx, entry, -300_000, 0, nil)
	if err != nil {
		t.Fatalf("reversal: %v", err)
	}
	if !applied || account.AvailableMicrocredits != 700_000 {
		t.Fatalf("first reversal applied=%v available=%d, want true/700000", applied, account.AvailableMicrocredits)
	}
	if got := reversalRowCount(t, s, "u1"); got != 1 {
		t.Fatalf("reversal rows = %d, want 1", got)
	}

	// Same-body replay applies nothing a second time.
	second, applied, err := s.ReverseThen(ctx, entry, -300_000, 0, nil)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if applied || second.AvailableMicrocredits != 700_000 {
		t.Fatalf("replay applied=%v available=%d, want false/700000", applied, second.AvailableMicrocredits)
	}
	if got := reversalRowCount(t, s, "u1"); got != 1 {
		t.Fatalf("reversal rows = %d, want 1", got)
	}

	// Different body is a classified conflict, not a second row.
	conflict := entry
	conflict.AmountMicrocredits = 200_000
	if _, _, err := s.ReverseThen(ctx, conflict, -200_000, 0, nil); !errors.Is(err, api.ErrReferenceKeyConflict) {
		t.Fatalf("conflict = %v, want ErrReferenceKeyConflict", err)
	}

	// Insufficient balance refuses the whole write with no residue.
	exceed := reversalEntry("rev-exceed", "u1", "ord-exceed", "payment_reversal:ord-exceed", 700_001)
	if _, _, err := s.ReverseThen(ctx, exceed, -700_001, 0, nil); !errors.Is(err, api.ErrInsufficientCredits) {
		t.Fatalf("insufficient = %v, want ErrInsufficientCredits", err)
	}
	if got := reversalRowCount(t, s, "u1"); got != 1 {
		t.Fatalf("reversal rows = %d, want 1 (refused reversal wrote none)", got)
	}
	after, err := s.Account(ctx, "u1")
	if err != nil {
		t.Fatalf("account: %v", err)
	}
	if after.AvailableMicrocredits != 700_000 {
		t.Fatalf("available = %d, want 700000", after.AvailableMicrocredits)
	}
}

// TestPG_Live_ReversalConcurrentDeductsOnce races distinct keys against the same
// balance: the PG row lock serializes the writes, exactly one lands, and the
// account never goes negative.
func TestPG_Live_ReversalConcurrentDeductsOnce(t *testing.T) {
	ctx := context.Background()
	s, _ := newPGBillingStore(t)
	pgSeedGrant(t, s, "u1", 300)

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
	account, err := s.Account(ctx, "u1")
	if err != nil {
		t.Fatalf("account: %v", err)
	}
	if account.AvailableMicrocredits != 0 || account.AvailableMicrocredits < 0 {
		t.Fatalf("available = %d, want 0 and non-negative", account.AvailableMicrocredits)
	}
}

// TestPG_Live_ReversalDoesNotUnderflowAtBoundary checks the checked arithmetic
// against the MaxInt64 bound on PG: the reversal of the whole balance lands at
// zero without wrapping.
func TestPG_Live_ReversalDoesNotUnderflowAtBoundary(t *testing.T) {
	ctx := context.Background()
	s, _ := newPGBillingStore(t)
	pgSeedGrant(t, s, "u1", math.MaxInt64)
	entry := reversalEntry("rev-max", "u1", "ord-max", "payment_reversal:ord-max", math.MaxInt64)
	account, applied, err := s.ReverseThen(ctx, entry, -math.MaxInt64, 0, nil)
	if err != nil {
		t.Fatalf("reversal: %v", err)
	}
	if !applied || account.AvailableMicrocredits != 0 {
		t.Fatalf("applied=%v available=%d, want true/0", applied, account.AvailableMicrocredits)
	}
	after, err := s.Account(ctx, "u1")
	if err != nil {
		t.Fatalf("account: %v", err)
	}
	if after.AvailableMicrocredits != 0 {
		t.Fatalf("persisted available = %d, want 0", after.AvailableMicrocredits)
	}
}
