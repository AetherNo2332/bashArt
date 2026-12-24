package wallet

import (
	"context"
	"errors"
	"math/big"
	"strings"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/billing/api"
	"bashart/backend/foundation/tx"
)

// fakeLedger is a zero-IO api.Ledger: it keeps the snapshot chain the wallet
// verifies, and records the filter it was asked for.
type fakeLedger struct {
	mu        sync.Mutex
	available int64
	reserved  int64
	version   int64
	refs      map[string]bool
	entries   []api.LedgerEntry
	lastTypes []string
	fail      error
}

func newFakeLedger() *fakeLedger { return &fakeLedger{refs: map[string]bool{}} }

func (f *fakeLedger) Apply(_ context.Context, entry api.LedgerEntry, availableDelta, reservedDelta big.Int) (api.Account, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return api.Account{}, false, f.fail
	}
	if f.refs[entry.ReferenceKey] {
		return f.snapshot(), false, nil
	}
	nextAvailable := f.available + availableDelta.Int64()
	nextReserved := f.reserved + reservedDelta.Int64()
	if nextAvailable < 0 || nextReserved < 0 {
		return f.snapshot(), false, api.ErrInsufficientCredits
	}
	f.available = nextAvailable
	f.reserved = nextReserved
	f.version++
	f.refs[entry.ReferenceKey] = true
	entry.AvailableDeltaMicrocredits = availableDelta
	entry.ReservedDeltaMicrocredits = reservedDelta
	entry.AvailableAfterMicrocredits = bigOf(nextAvailable)
	entry.ReservedAfterMicrocredits = bigOf(nextReserved)
	f.entries = append(f.entries, entry)
	return f.snapshot(), true, nil
}

func (f *fakeLedger) ApplyThen(ctx context.Context, entry api.LedgerEntry, availableDelta, reservedDelta big.Int, then func(tx.Tx) error) (api.Account, bool, error) {
	account, applied, err := f.Apply(ctx, entry, availableDelta, reservedDelta)
	if err != nil {
		return api.Account{}, false, err
	}
	if applied && then != nil {
		if err := then(walletFakeTx{}); err != nil {
			return api.Account{}, false, err
		}
	}
	return account, applied, nil
}

func (f *fakeLedger) Account(_ context.Context, userID string) (api.Account, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	account := f.snapshot()
	account.UserID = userID
	return account, nil
}

func (f *fakeLedger) Entries(_ context.Context, _ string, entryTypes []string, limit, offset int) ([]api.LedgerEntry, int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastTypes = entryTypes
	filtered := make([]api.LedgerEntry, 0, len(f.entries))
	for i := len(f.entries) - 1; i >= 0; i-- {
		if len(entryTypes) > 0 && !contains(entryTypes, f.entries[i].EntryType) {
			continue
		}
		filtered = append(filtered, f.entries[i])
	}
	total := int64(len(filtered))
	if offset >= len(filtered) {
		return nil, total, nil
	}
	filtered = filtered[offset:]
	if limit > 0 && len(filtered) > limit {
		filtered = filtered[:limit]
	}
	return filtered, total, nil
}

func (f *fakeLedger) snapshot() api.Account {
	return api.Account{
		AvailableMicrocredits: bigOf(f.available),
		ReservedMicrocredits:  bigOf(f.reserved),
		Version:               f.version,
	}
}

// fakeShop stores codes and their value.
type fakeShop struct {
	mu     sync.Mutex
	codes  map[string]int64
	amount int64
}

func (f *fakeShop) ClaimCode(_ context.Context, code, _ string, _ time.Time) (api.RedeemClaim, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	amount, ok := f.codes[code]
	if !ok {
		return api.RedeemClaim{}, api.ErrNotFound
	}
	delete(f.codes, code)
	suffix := code
	if len(suffix) > 6 {
		suffix = suffix[len(suffix)-6:]
	}
	return api.RedeemClaim{
		AmountMicrocredits: bigOf(amount),
		CodeHash:           "hash-" + suffix,
		CodeSuffix:         suffix,
	}, nil
}

func (f *fakeShop) PublishBatch(_ context.Context, batch api.RedeemBatch) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, code := range batch.Codes {
		f.codes[code] = batch.Microcredits.Int64()
	}
	return nil
}

func (f *fakeShop) PublishBatchThen(ctx context.Context, batch api.RedeemBatch, then func(tx.Tx) error) error {
	if err := f.PublishBatch(ctx, batch); err != nil {
		return err
	}
	if then != nil {
		return then(walletFakeTx{})
	}
	return nil
}

// walletFakeTx is the non-nil transaction token the wallet fakes hand callbacks.
type walletFakeTx struct{}

func (walletFakeTx) Exec(context.Context, string, ...any) (int64, error) { return 0, nil }
func (walletFakeTx) Query(context.Context, string, ...any) (tx.Rows, error) {
	return nil, errors.New("wallet fake: no query expected")
}

func newWallet(t *testing.T) (*T, *fakeLedger, *fakeShop) {
	t.Helper()
	ledger := newFakeLedger()
	shop := &fakeShop{codes: map[string]int64{}}
	var seq int
	var mu sync.Mutex
	inner, err := New(Deps{
		Ledger: ledger,
		Shop:   shop,
		Now:    func() time.Time { return time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC) },
		NewID: func() (string, error) {
			mu.Lock()
			defer mu.Unlock()
			seq++
			return strings.Repeat("a", 30) + string(rune('a'+seq%26)) + string(rune('0'+seq%10)), nil
		},
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return inner, ledger, shop
}

func bigOf(value int64) big.Int {
	var out big.Int
	out.SetInt64(value)
	return out
}

func contains(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}

// TestLedger_IncomeFilterReturnsTheSevenCreditTypes is the documented "income"
// fix: the aggregate must include payment_topup and referral_commission and must
// never leak an expense type.
func TestLedger_IncomeFilterReturnsTheSevenCreditTypes(t *testing.T) {
	inner, ledger, _ := newWallet(t)
	income := []string{
		"redeem", "admin_grant", "admin_adjustment", "signup_bonus",
		"checkin_bonus", "payment_topup", "referral_commission",
	}
	expense := []struct {
		entryType string
		available int64
		reserved  int64
		amount    int64
	}{
		{"order_reserve", -100, 100, 100},
		{"order_settle", 0, -1, 1},
		{"order_refund", 1, -1, 1},
	}
	ctx := context.Background()
	ledger.available = 1_000_000
	for i, entryType := range income {
		if _, _, err := ledger.Apply(ctx, api.LedgerEntry{
			ID: "income-" + entryType, UserID: "u1", EntryType: entryType,
			ReferenceKey: "seed:in:" + entryType, AmountMicrocredits: bigOf(int64(10 + i)),
		}, bigOf(int64(10+i)), big.Int{}); err != nil {
			t.Fatalf("seed %s: %v", entryType, err)
		}
	}
	for _, row := range expense {
		if _, _, err := ledger.Apply(ctx, api.LedgerEntry{
			ID: "expense-" + row.entryType, UserID: "u1", EntryType: row.entryType,
			ReferenceKey: "seed:ex:" + row.entryType, AmountMicrocredits: bigOf(row.amount),
		}, bigOf(row.available), bigOf(row.reserved)); err != nil {
			t.Fatalf("seed %s: %v", row.entryType, err)
		}
	}

	entries, total, err := inner.Ledger(ctx, "u1", "income", 100, 0)
	if err != nil {
		t.Fatalf("ledger: %v", err)
	}
	if total != 7 || len(entries) != 7 {
		t.Fatalf("income page = %d/%d entries, want 7", total, len(entries))
	}
	if len(ledger.lastTypes) != 7 {
		t.Fatalf("the store was asked for %d types, want the 7 type aggregate: %v", len(ledger.lastTypes), ledger.lastTypes)
	}
	seen := map[string]bool{}
	for _, entry := range entries {
		if !contains(income, entry.EntryType) {
			t.Fatalf("expense type %q leaked into the income filter", entry.EntryType)
		}
		seen[entry.EntryType] = true
	}
	for _, entryType := range income {
		if !seen[entryType] {
			t.Fatalf("income type %q is missing from the page", entryType)
		}
	}

	all, allTotal, err := inner.Ledger(ctx, "u1", "", 100, 0)
	if err != nil {
		t.Fatalf("ledger all: %v", err)
	}
	if allTotal != 10 || len(all) != 10 {
		t.Fatalf("unfiltered page = %d/%d, want 10", allTotal, len(all))
	}
	if ledger.lastTypes != nil {
		t.Fatalf("an unfiltered page must pass a nil filter, got %v", ledger.lastTypes)
	}
}

// TestLedger_IncomeFilterNeverReturnsAnExpenseTypeOnlyPage guards the negative.
func TestLedger_IncomeFilterNeverReturnsAnExpenseTypeOnlyPage(t *testing.T) {
	inner, ledger, _ := newWallet(t)
	ctx := context.Background()
	ledger.available = 100
	if _, _, err := ledger.Apply(ctx, api.LedgerEntry{
		ID: "e1", UserID: "u1", EntryType: "order_reserve", ReferenceKey: "r1", AmountMicrocredits: bigOf(5),
	}, bigOf(-5), bigOf(5)); err != nil {
		t.Fatalf("seed: %v", err)
	}
	entries, total, err := inner.Ledger(ctx, "u1", "income", 100, 0)
	if err != nil {
		t.Fatalf("ledger: %v", err)
	}
	if total != 0 || len(entries) != 0 {
		t.Fatalf("income page returned expense rows: %+v", entries)
	}
}

// TestAdminGrant_ClassifiesPositiveAndNegativeAdjustments pins the vocabulary.
func TestAdminGrant_ClassifiesPositiveAndNegativeAdjustments(t *testing.T) {
	inner, ledger, _ := newWallet(t)
	ctx := context.Background()
	if _, err := inner.Apply(ctx, api.WalletCommand{Kind: "grant", UserID: "u1", ActorUserID: "admin", Microcredits: bigOf(500)}); err != nil {
		t.Fatalf("grant: %v", err)
	}
	if _, err := inner.Apply(ctx, api.WalletCommand{Kind: "grant", UserID: "u1", ActorUserID: "admin", Microcredits: bigOf(-200)}); err != nil {
		t.Fatalf("dock: %v", err)
	}
	types := []string{}
	for _, entry := range ledger.entries {
		types = append(types, entry.EntryType)
	}
	if len(types) != 2 || types[0] != "admin_grant" || types[1] != "admin_adjustment" {
		t.Fatalf("entry types = %v", types)
	}
	account, _ := inner.Account(ctx, "u1")
	if account.AvailableMicrocredits.Int64() != 300 {
		t.Fatalf("balance = %s, want 300", account.AvailableMicrocredits.String())
	}
}

// TestCreateRedeemBatch_BoundsAndCodeShape covers 32 characters and the 5000 cap.
func TestCreateRedeemBatch_BoundsAndCodeShape(t *testing.T) {
	inner, ledger, _ := newWallet(t)
	ctx := context.Background()
	if _, err := inner.Apply(ctx, api.WalletCommand{Kind: "batch", ActorUserID: "admin", Microcredits: bigOf(10), Count: 5001}); !errors.Is(err, api.ErrLimitExceeded) {
		t.Fatalf("5001 codes accepted: %v", err)
	}
	result, err := inner.Apply(ctx, api.WalletCommand{Kind: "batch", ActorUserID: "admin", Microcredits: bigOf(250), Count: 3})
	if err != nil {
		t.Fatalf("batch: %v", err)
	}
	if len(result.Batch.Codes) != 3 {
		t.Fatalf("codes = %d", len(result.Batch.Codes))
	}
	for _, code := range result.Batch.Codes {
		if len(code) != RedeemCodeLength {
			t.Fatalf("code %q has %d characters, want %d", code, len(code), RedeemCodeLength)
		}
	}
	if _, err := inner.Apply(ctx, api.WalletCommand{Kind: "redeem", UserID: "u1", Code: result.Batch.Codes[0]}); err != nil {
		t.Fatalf("redeem: %v", err)
	}
	redeemEntry := ledger.entries[len(ledger.entries)-1]
	codeSuffix := result.Batch.Codes[0][len(result.Batch.Codes[0])-6:]
	if redeemEntry.ReferenceKey != "redeem:hash-"+codeSuffix {
		t.Fatalf("redeem reference key = %q, want the store hash, not the plaintext", redeemEntry.ReferenceKey)
	}
	if strings.Contains(redeemEntry.ReferenceKey, result.Batch.Codes[0]) || strings.Contains(redeemEntry.Memo, result.Batch.Codes[0]) {
		t.Fatalf("redeem ledger row leaked the plaintext code: %+v", redeemEntry)
	}
	if _, err := inner.Apply(ctx, api.WalletCommand{Kind: "redeem", UserID: "u1", Code: "short"}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("short code accepted: %v", err)
	}
}

// TestCreateRedeemBatch_Expiry pins the optional batch expiry rule and that a
// future instant reaches the published batch unchanged.
func TestCreateRedeemBatch_Expiry(t *testing.T) {
	inner, _, _ := newWallet(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	if _, err := inner.Apply(ctx, api.WalletCommand{
		Kind: "batch", ActorUserID: "admin", Microcredits: bigOf(10), Count: 1, ExpiresAt: now.Add(-time.Second),
	}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("past expires_at accepted: %v", err)
	}
	if _, err := inner.Apply(ctx, api.WalletCommand{
		Kind: "batch", ActorUserID: "admin", Microcredits: bigOf(10), Count: 1, ExpiresAt: now,
	}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("expires_at == now accepted: %v", err)
	}
	expiresAt := now.Add(2 * time.Hour)
	result, err := inner.Apply(ctx, api.WalletCommand{
		Kind: "batch", ActorUserID: "admin", Microcredits: bigOf(10), Count: 1, ExpiresAt: expiresAt,
	})
	if err != nil {
		t.Fatalf("future expires_at rejected: %v", err)
	}
	if !result.Batch.ExpiresAt.Equal(expiresAt) {
		t.Fatalf("batch ExpiresAt = %v, want %v", result.Batch.ExpiresAt, expiresAt)
	}
	forever, err := inner.Apply(ctx, api.WalletCommand{Kind: "batch", ActorUserID: "admin", Microcredits: bigOf(10), Count: 1})
	if err != nil || !forever.Batch.ExpiresAt.IsZero() {
		t.Fatalf("no-expiry batch = %+v err %v", forever.Batch, err)
	}
}

// TestNew_RequiresPorts proves the constructor fails closed.
func TestNew_RequiresPorts(t *testing.T) {
	if _, err := New(Deps{}); err == nil {
		t.Fatal("empty Deps accepted")
	}
	if _, err := New(Deps{Ledger: newFakeLedger()}); err == nil {
		t.Fatal("missing shop accepted")
	}
}

// TestLedger_RejectsAnImbalancedChain is the double-balance invariant: a
// snapshot that does not chain into the account must not be served silently.
func TestLedger_RejectsAnImbalancedChain(t *testing.T) {
	inner, ledger, _ := newWallet(t)
	ctx := context.Background()
	if _, err := inner.Apply(ctx, api.WalletCommand{Kind: "grant", UserID: "u1", ActorUserID: "admin", Microcredits: bigOf(100)}); err != nil {
		t.Fatalf("grant: %v", err)
	}
	ledger.entries[0].AvailableAfterMicrocredits = bigOf(999)
	if _, _, err := inner.Ledger(ctx, "u1", "", 10, 0); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("imbalanced chain accepted: %v", err)
	}
	ledger.entries[0].AvailableAfterMicrocredits = bigOf(100)
	if _, _, err := inner.Ledger(ctx, "u1", "", 10, 0); err != nil {
		t.Fatalf("balanced chain rejected: %v", err)
	}
}

// TestCreditBonus_AppliesOnceAndKeepsTheBonusEntryType pins the marketing grant
// seam: a replay under the same referenceKey applies no second row, the balance
// moves once, and the entry type is a bonus type that is never the payment_topup
// recharge class.
func TestCreditBonus_AppliesOnceAndKeepsTheBonusEntryType(t *testing.T) {
	inner, ledger, _ := newWallet(t)
	ctx := context.Background()
	req := api.BonusCreditRequest{
		EntryID:            "e1",
		UserID:             "u1",
		ReferenceKey:       "signup:u1",
		ActorUserID:        "u1",
		Memo:               "affiliate signup bonus",
		AmountMicrocredits: bigOf(500),
	}
	first, err := inner.CreditBonus(ctx, req)
	if err != nil {
		t.Fatalf("first credit: %v", err)
	}
	if !first.Applied {
		t.Fatal("first credit must apply")
	}
	second, err := inner.CreditBonus(ctx, req)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if second.Applied {
		t.Fatal("replay must not apply a second row")
	}
	if len(ledger.entries) != 1 {
		t.Fatalf("ledger rows = %d, want 1", len(ledger.entries))
	}
	entry := ledger.entries[0]
	if entry.EntryType != api.EntryTypeSignupBonus {
		t.Fatalf("entry type = %q, want %q", entry.EntryType, api.EntryTypeSignupBonus)
	}
	if entry.EntryType == api.EntryTypePaymentTopup {
		t.Fatal("bonus row must not be counted as a recharge")
	}
	account, err := inner.Account(ctx, "u1")
	if err != nil {
		t.Fatalf("account: %v", err)
	}
	if account.AvailableMicrocredits.Int64() != 500 {
		t.Fatalf("balance = %s, want 500", account.AvailableMicrocredits.String())
	}

	// The check-in prefix selects the second bonus entry type and adds once.
	checkin := req
	checkin.EntryID = "e2"
	checkin.ReferenceKey = "checkin:u1:2026-12-24"
	checkin.AmountMicrocredits = bigOf(100)
	if _, err := inner.CreditBonus(ctx, checkin); err != nil {
		t.Fatalf("checkin credit: %v", err)
	}
	if got := ledger.entries[1].EntryType; got != api.EntryTypeCheckinBonus {
		t.Fatalf("checkin entry type = %q, want %q", got, api.EntryTypeCheckinBonus)
	}
	account, _ = inner.Account(ctx, "u1")
	if account.AvailableMicrocredits.Int64() != 600 {
		t.Fatalf("balance after checkin = %s, want 600", account.AvailableMicrocredits.String())
	}
}

// TestCreditBonus_RejectsUnknownPrefixAndNonPositive pins validation before the
// ledger is touched.
func TestCreditBonus_RejectsUnknownPrefixAndNonPositive(t *testing.T) {
	inner, ledger, _ := newWallet(t)
	ctx := context.Background()
	base := api.BonusCreditRequest{EntryID: "e1", UserID: "u1", ReferenceKey: "referral:u1", AmountMicrocredits: bigOf(100)}
	if _, err := inner.CreditBonus(ctx, base); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("unknown prefix accepted: %v", err)
	}
	zero := base
	zero.ReferenceKey = "signup:u1"
	zero.AmountMicrocredits = big.Int{}
	if _, err := inner.CreditBonus(ctx, zero); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("zero amount accepted: %v", err)
	}
	if len(ledger.entries) != 0 {
		t.Fatalf("refused bonuses wrote %d ledger rows", len(ledger.entries))
	}
}

// TestLedgerPage_Caps are the pagination bounds.
func TestLedgerPage_Caps(t *testing.T) {
	inner, _, _ := newWallet(t)
	if _, _, err := inner.Ledger(context.Background(), "u1", "", 101, 0); !errors.Is(err, api.ErrLimitExceeded) {
		t.Fatalf("limit 101 accepted: %v", err)
	}
	if _, _, err := inner.Ledger(context.Background(), "u1", "", 10, -1); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("negative offset accepted: %v", err)
	}
	if _, err := inner.Account(context.Background(), " "); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("empty user accepted: %v", err)
	}
}
