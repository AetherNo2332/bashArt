package store

// CR-1 regression: the explicit per-user entry_seq is what orders a ledger
// page. created_at is variable-width RFC3339Nano TEXT and production UUIDv7 ids
// are random within one millisecond, so a settle plus its settle-refund (which
// share one created_at) could sort either way before entry_seq existed: about
// half of production settles made the wallet reject a healthy page. These tests
// run a real SQLite file, the real store, the real order facade and the real
// wallet facade (whose Ledger read runs VerifyChain).

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"math/big"
	"testing"
	"time"

	"bashart/backend/capability/billing/api"
	billingorder "bashart/backend/capability/billing/order"
	"bashart/backend/capability/billing/wallet"
	"bashart/backend/foundation/id"
	"bashart/backend/foundation/tx"
)

// walletShopStub satisfies the wallet's redeem-code port; these tests only read
// the ledger, so no code is ever claimed or published.
type walletShopStub struct{}

func (walletShopStub) ClaimCode(context.Context, string, string, time.Time) (api.RedeemClaim, error) {
	return api.RedeemClaim{}, errors.New("walletShopStub: no redeem codes in the ledger-order test")
}

func (walletShopStub) PublishBatch(context.Context, api.RedeemBatch) error {
	return errors.New("walletShopStub: no redeem batches in the ledger-order test")
}

func (walletShopStub) PublishBatchThen(context.Context, api.RedeemBatch, func(tx.Tx) error) error {
	return errors.New("walletShopStub: no redeem batches in the ledger-order test")
}

// newLedgerOrderWallet builds the real wallet facade over the real store. Its
// Ledger read is what runs VerifyChain on the unfiltered first page.
func newLedgerOrderWallet(t *testing.T, s *S) *wallet.T {
	t.Helper()
	inner, err := wallet.New(wallet.Deps{
		Ledger: s, Shop: walletShopStub{}, Now: fixedClock,
		NewID: func() (string, error) { return "unused-wallet-id", nil },
	})
	if err != nil {
		t.Fatalf("wallet facade: %v", err)
	}
	return inner
}

// seedAtomicGrantAt credits one user with a chosen created_at and returns the
// store + database. The CR-1 cases need the seed grant earlier than the order
// rows so the only same-created_at rows are the order movements themselves.
func seedAtomicGrantAt(t *testing.T, userID string, amount int64, at time.Time) (*S, *sql.DB) {
	t.Helper()
	s, db := openAtomicSQLite(t)
	entry := api.LedgerEntry{
		ID: "seed-grant", UserID: userID, EntryType: "admin_grant",
		ReferenceKey: "seed:grant", AmountMicrocredits: bigOf(amount), CreatedAt: at,
	}
	if _, applied, err := s.Apply(context.Background(), entry, bigOf(amount), big.Int{}); err != nil || !applied {
		t.Fatalf("seed grant applied=%v err=%v", applied, err)
	}
	return s, db
}

// ledgerSeq reads one row's entry_seq straight from SQLite.
func ledgerSeq(t *testing.T, db *sql.DB, referenceKey string) int64 {
	t.Helper()
	return intValue(t, db, `SELECT entry_seq FROM credit_ledger_entries WHERE reference_key = ?`, referenceKey)
}

// TestLedgerOrder_SameTimestampInvertedIDsStillChains is the deterministic
// CR-1 regression. The settle row gets a lexicographically larger id than its
// settle-refund row while both share created_at (the shape production UUIDv7
// low bits produce about half the time). The page must still be refund-first
// and the wallet must accept the healthy page.
func TestLedgerOrder_SameTimestampInvertedIDsStillChains(t *testing.T) {
	ctx := context.Background()
	s, db := seedAtomicGrantAt(t, "u1", 1_000_000, fixedAt.Add(-time.Hour))
	ids := []string{
		"00000000-0000-7000-8000-000000000001", // reserve order id
		"00000000-0000-7000-8000-000000000002", // order_reserve entry
		"00000000-0000-7000-8000-000000000009", // order_settle entry (larger id)
		"00000000-0000-7000-8000-000000000003", // settle-refund entry (smaller id)
	}
	next := 0
	inner := newAtomicOrderFacadeWithNewID(t, s, s, func() (string, error) {
		if next >= len(ids) {
			t.Fatalf("unexpected extra id request")
		}
		value := ids[next]
		next++
		return value, nil
	})
	order := reserveAtomicOrder(t, inner, "uuidv7-inversion", 500, nil)
	settled, err := inner.Apply(ctx, billingorder.Command{Kind: "settle", OrderID: order.ID, OutputTokens: 200})
	if err != nil {
		t.Fatalf("settle: %v", err)
	}
	if settled.Status != "settled" || settled.ActualMicrocredits.Int64() != 200 || settled.RefundedMicrocredits.Int64() != 300 {
		t.Fatalf("settled = %+v, want settled 200/300", settled)
	}

	settleRef := "order:" + order.ID + ":settle"
	refundRef := "order:" + order.ID + ":settle-refund"
	var settleAt, refundAt, settleID, refundID string
	if err := db.QueryRow(`SELECT created_at, id FROM credit_ledger_entries WHERE reference_key = ?`, settleRef).Scan(&settleAt, &settleID); err != nil {
		t.Fatalf("read settle row: %v", err)
	}
	if err := db.QueryRow(`SELECT created_at, id FROM credit_ledger_entries WHERE reference_key = ?`, refundRef).Scan(&refundAt, &refundID); err != nil {
		t.Fatalf("read settle-refund row: %v", err)
	}
	if settleAt != refundAt {
		t.Fatalf("test setup: settle and settle-refund created_at differ: %q vs %q", settleAt, refundAt)
	}
	if settleID <= refundID {
		t.Fatalf("test setup: ids are not inverted: settle=%s refund=%s", settleID, refundID)
	}

	// entry_seq records the write order: grant=1, reserve=2, settle=3, refund=4.
	for reference, want := range map[string]int64{
		"seed:grant":                     1,
		"order:" + order.ID + ":reserve": 2,
		settleRef:                        3,
		refundRef:                        4,
	} {
		if got := ledgerSeq(t, db, reference); got != want {
			t.Fatalf("entry_seq of %s = %d, want %d", reference, got, want)
		}
	}

	walletFacade := newLedgerOrderWallet(t, s)
	entries, total, err := walletFacade.Ledger(ctx, "u1", "", 100, 0)
	if err != nil {
		t.Fatalf("wallet.Ledger rejected the healthy page: %v", err)
	}
	if total != 4 || len(entries) != 4 {
		t.Fatalf("ledger page = %d/%d, want 4", len(entries), total)
	}
	wantOrder := []string{refundRef, settleRef, "order:" + order.ID + ":reserve", "seed:grant"}
	for i, want := range wantOrder {
		if entries[i].ReferenceKey != want {
			t.Fatalf("page[%d] = %s, want %s (refund must come before its settle)", i, entries[i].ReferenceKey, want)
		}
	}
	// A first page that ends at the settle row still verifies: its stored delta
	// is checked on the page boundary instead of being inferred.
	head, _, err := walletFacade.Ledger(ctx, "u1", "", 2, 0)
	if err != nil {
		t.Fatalf("wallet.Ledger rejected the 2-row head page: %v", err)
	}
	if len(head) != 2 || head[0].ReferenceKey != refundRef || head[1].ReferenceKey != settleRef {
		t.Fatalf("head page = %+v, want [settle-refund, settle]", head)
	}
}

// TestLedgerOrder_ProductionUUIDv7SameMillisecondChains reproduces the review's
// production shape: settle + settle-refund share one created_at while the
// facade's ids come from foundation/id's production UUIDv7 (time.Now +
// crypto/rand, random low bits within a millisecond). Every round must page
// refund-first and pass wallet.Ledger's VerifyChain, regardless of which id
// happens to be larger.
func TestLedgerOrder_ProductionUUIDv7SameMillisecondChains(t *testing.T) {
	ctx := context.Background()
	generator, err := id.New(id.Deps{Now: time.Now, Rand: rand.Reader})
	if err != nil {
		t.Fatalf("id generator: %v", err)
	}
	const rounds = 16
	inversions := 0
	for round := 0; round < rounds; round++ {
		s, db := seedAtomicGrantAt(t, "u1", 1_000_000, fixedAt.Add(-time.Hour))
		inner := newAtomicOrderFacadeWithNewID(t, s, s, generator.UUIDv7)
		order := reserveAtomicOrder(t, inner, fmt.Sprintf("uuidv7-round-%02d", round), 500, nil)
		settled, err := inner.Apply(ctx, billingorder.Command{Kind: "settle", OrderID: order.ID, OutputTokens: 200})
		if err != nil {
			t.Fatalf("round %d: settle: %v", round, err)
		}
		if settled.Status != "settled" || settled.ActualMicrocredits.Int64() != 200 || settled.RefundedMicrocredits.Int64() != 300 {
			t.Fatalf("round %d: settled = %+v, want settled 200/300", round, settled)
		}

		settleRef := "order:" + order.ID + ":settle"
		refundRef := "order:" + order.ID + ":settle-refund"
		var settleAt, refundAt string
		if err := db.QueryRow(`SELECT created_at FROM credit_ledger_entries WHERE reference_key = ?`, settleRef).Scan(&settleAt); err != nil {
			t.Fatalf("round %d: read settle created_at: %v", round, err)
		}
		if err := db.QueryRow(`SELECT created_at FROM credit_ledger_entries WHERE reference_key = ?`, refundRef).Scan(&refundAt); err != nil {
			t.Fatalf("round %d: read settle-refund created_at: %v", round, err)
		}
		if settleAt != refundAt {
			t.Fatalf("round %d: test setup: created_at differ %q vs %q", round, settleAt, refundAt)
		}
		settleID := textValue(t, db, `SELECT id FROM credit_ledger_entries WHERE reference_key = ?`, settleRef)
		refundID := textValue(t, db, `SELECT id FROM credit_ledger_entries WHERE reference_key = ?`, refundRef)
		if settleID > refundID {
			inversions++
		}
		if got := ledgerSeq(t, db, settleRef); got != 3 {
			t.Fatalf("round %d: settle entry_seq = %d, want 3", round, got)
		}
		if got := ledgerSeq(t, db, refundRef); got != 4 {
			t.Fatalf("round %d: settle-refund entry_seq = %d, want 4", round, got)
		}

		walletFacade := newLedgerOrderWallet(t, s)
		entries, total, err := walletFacade.Ledger(ctx, "u1", "", 100, 0)
		if err != nil {
			t.Fatalf("round %d: wallet.Ledger rejected the healthy page: %v (settleID=%s refundID=%s)", round, err, settleID, refundID)
		}
		if total != 4 || len(entries) != 4 {
			t.Fatalf("round %d: ledger page = %d/%d, want 4", round, len(entries), total)
		}
		if entries[0].ReferenceKey != refundRef || entries[1].ReferenceKey != settleRef {
			t.Fatalf("round %d: page order = [%s, %s], want [settle-refund, settle] (settleID=%s refundID=%s)",
				round, entries[0].ReferenceKey, entries[1].ReferenceKey, settleID, refundID)
		}
	}
	t.Logf("production UUIDv7 rounds=%d, same-millisecond id inversions observed=%d, all ledger pages verified", rounds, inversions)
}
