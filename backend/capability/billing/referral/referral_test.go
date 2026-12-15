package referral

import (
	"context"
	"errors"
	"math/big"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/billing/api"
)

// fake is a zero-IO implementation of the two referral ports.
type fake struct {
	mu          sync.Mutex
	profiles    map[string]profile
	bindings    map[string]string
	commissions map[string]api.CommissionRequest
	refs        map[string]bool
	entries     []api.LedgerEntry
	available   int64
}

type profile struct {
	userID string
	bps    int64
}

func newFake() *fake {
	return &fake{
		profiles:    map[string]profile{},
		bindings:    map[string]string{},
		commissions: map[string]api.CommissionRequest{},
		refs:        map[string]bool{},
	}
}

func (f *fake) Lookup(_ context.Context, code string) (string, int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	row, ok := f.profiles[code]
	if !ok {
		return "", 0, nil
	}
	return row.userID, row.bps, nil
}

func (f *fake) Bind(_ context.Context, code, referredUserID string, _ time.Time) (string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	row, ok := f.profiles[code]
	if !ok {
		return "", false, nil
	}
	if _, bound := f.bindings[referredUserID]; bound {
		return row.userID, false, nil
	}
	f.bindings[referredUserID] = row.userID
	return row.userID, true, nil
}

func (f *fake) Binding(_ context.Context, referredUserID string) (string, int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	referrer, ok := f.bindings[referredUserID]
	if !ok {
		return "", 0, nil
	}
	for _, row := range f.profiles {
		if row.userID == referrer {
			return referrer, row.bps, nil
		}
	}
	return referrer, 0, nil
}

func (f *fake) Record(_ context.Context, commission api.CommissionRequest) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, exists := f.commissions[commission.ReferenceKey]; exists {
		return false, nil
	}
	f.commissions[commission.ReferenceKey] = commission
	return true, nil
}

func (f *fake) Apply(_ context.Context, entry api.LedgerEntry, availableDelta, _ big.Int) (api.Account, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refs[entry.ReferenceKey] {
		return api.Account{}, false, nil
	}
	f.refs[entry.ReferenceKey] = true
	f.available += availableDelta.Int64()
	entry.AvailableAfterMicrocredits = bigOf(f.available)
	f.entries = append(f.entries, entry)
	return api.Account{AvailableMicrocredits: bigOf(f.available)}, true, nil
}

func bigOf(value int64) big.Int {
	var out big.Int
	out.SetInt64(value)
	return out
}

func newReferral(t *testing.T) (*T, *fake) {
	t.Helper()
	f := newFake()
	var seq int
	var mu sync.Mutex
	inner, err := New(Deps{
		Profiles: f,
		Ledger:   f,
		Now:      func() time.Time { return time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC) },
		NewID: func() (string, error) {
			mu.Lock()
			defer mu.Unlock()
			seq++
			return "ref-" + string(rune('a'+seq)), nil
		},
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return inner, f
}

// TestBind_IsIdempotentPerReferredUser pins the unique referred_user_id index.
func TestBind_IsIdempotentPerReferredUser(t *testing.T) {
	inner, f := newReferral(t)
	f.mu.Lock()
	f.profiles["promo"] = profile{userID: "referrer", bps: 1500} // codes are stored normalized
	f.mu.Unlock()
	referrer, err := inner.Bind(context.Background(), BindRequest{Code: " promo ", ReferredUserID: "friend"})
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	if referrer != "referrer" {
		t.Fatalf("referrer = %q", referrer)
	}
	second, err := inner.Bind(context.Background(), BindRequest{Code: "PROMO", ReferredUserID: "friend"})
	if err != nil {
		t.Fatalf("rebind: %v", err)
	}
	if second != "referrer" {
		t.Fatalf("second bind = %q", second)
	}
	if _, err := inner.Bind(context.Background(), BindRequest{Code: "UNKNOWN", ReferredUserID: "x"}); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	if _, err := inner.Bind(context.Background(), BindRequest{Code: "", ReferredUserID: "x"}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("want ErrInvalidRequest, got %v", err)
	}
}

// TestCommission_WritesOneLedgerEntryPerOrder is the shared-ledger invariant.
func TestCommission_WritesOneLedgerEntryPerOrder(t *testing.T) {
	inner, f := newReferral(t)
	request := CommissionRequest{
		ReferrerUserID:   "referrer",
		ReferredUserID:   "friend",
		OrderID:          "order-1",
		BaseMicrocredits: bigOf(10_000),
		CommissionBPS:    1500,
	}
	first, err := inner.Commission(context.Background(), request)
	if err != nil {
		t.Fatalf("commission: %v", err)
	}
	if first.Microcredits.Int64() != 1500 {
		t.Fatalf("commission = %s, want 1500", first.Microcredits.String())
	}
	if !first.Applied {
		t.Fatal("first commission was not applied")
	}
	second, err := inner.Commission(context.Background(), request)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if second.Microcredits.Int64() != 1500 {
		t.Fatalf("replay amount = %s", second.Microcredits.String())
	}
	if len(f.entries) != 1 {
		t.Fatalf("ledger rows = %d, want exactly 1", len(f.entries))
	}
	if f.entries[0].EntryType != "referral_commission" {
		t.Fatalf("entry type = %q", f.entries[0].EntryType)
	}
	if f.available != 1500 {
		t.Fatalf("balance = %d, want 1500", f.available)
	}
}

// TestCommission_RejectsBadRequests keeps the guard rails.
func TestCommission_RejectsBadRequests(t *testing.T) {
	inner, _ := newReferral(t)
	cases := []CommissionRequest{
		{ReferrerUserID: "", ReferredUserID: "f", OrderID: "o", CommissionBPS: 100},
		{ReferrerUserID: "r", ReferredUserID: "", OrderID: "o", CommissionBPS: 100},
		{ReferrerUserID: "r", ReferredUserID: "f", OrderID: "", CommissionBPS: 100},
		{ReferrerUserID: "r", ReferredUserID: "r", OrderID: "o", CommissionBPS: 100},
		{ReferrerUserID: "r", ReferredUserID: "f", OrderID: "o", CommissionBPS: 10001},
		{ReferrerUserID: "r", ReferredUserID: "f", OrderID: "o", CommissionBPS: -1},
	}
	for i, request := range cases {
		if _, err := inner.Commission(context.Background(), request); !errors.Is(err, api.ErrInvalidRequest) {
			t.Errorf("case %d: want ErrInvalidRequest, got %v", i, err)
		}
	}
}

// TestCommission_ZeroBPSWritesNothing keeps a 0% profile cheap.
func TestCommission_ZeroBPSWritesNothing(t *testing.T) {
	inner, f := newReferral(t)
	amount, err := inner.Commission(context.Background(), CommissionRequest{
		ReferrerUserID: "r", ReferredUserID: "f", OrderID: "o",
		BaseMicrocredits: bigOf(1000), CommissionBPS: 0,
	})
	if err != nil {
		t.Fatalf("commission: %v", err)
	}
	if amount.Microcredits.Sign() != 0 || len(f.entries) != 0 {
		t.Fatalf("a zero commission moved money: %+v", amount)
	}
}

// TestNew_RequiresPorts proves the constructor fails closed.
func TestNew_RequiresPorts(t *testing.T) {
	if _, err := New(Deps{}); err == nil {
		t.Fatal("empty Deps accepted")
	}
	if _, err := New(Deps{Profiles: newFake()}); err == nil {
		t.Fatal("missing ledger accepted")
	}
}

// TestBind_RejectsSelfAndConflictingReferrer pins the binding rules: a user
// cannot bind their own code, a rebind to another referrer is refused while
// the same binding replays idempotently.
func TestBind_RejectsSelfAndConflictingReferrer(t *testing.T) {
	inner, f := newReferral(t)
	f.mu.Lock()
	f.profiles["promo"] = profile{userID: "referrer", bps: 1500}
	f.profiles["other"] = profile{userID: "other-referrer", bps: 2000}
	f.mu.Unlock()
	if _, err := inner.Bind(context.Background(), BindRequest{Code: "promo", ReferredUserID: "referrer"}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("self-bind: want ErrInvalidRequest, got %v", err)
	}
	if reference, err := inner.Bind(context.Background(), BindRequest{Code: "promo", ReferredUserID: "friend"}); err != nil || reference != "referrer" {
		t.Fatalf("bind = %q, %v", reference, err)
	}
	if reference, err := inner.Bind(context.Background(), BindRequest{Code: "PROMO", ReferredUserID: "friend"}); err != nil || reference != "referrer" {
		t.Fatalf("same-binding replay = %q, %v", reference, err)
	}
	if _, err := inner.Bind(context.Background(), BindRequest{Code: "other", ReferredUserID: "friend"}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("conflicting referrer: want ErrInvalidRequest, got %v", err)
	}
	if f.bindings["friend"] != "referrer" {
		t.Fatalf("binding changed to %q", f.bindings["friend"])
	}
}

// TestCommissionForOrderUsesBindingAndCreditsOnce is the payment callback's
// referral path: the binding fixes referrer and rate, the commission is
// credited once per order and an unbound user is a no-op.
func TestCommissionForOrderUsesBindingAndCreditsOnce(t *testing.T) {
	inner, f := newReferral(t)
	f.mu.Lock()
	f.profiles["promo"] = profile{userID: "referrer", bps: 1500}
	f.bindings["friend"] = "referrer"
	f.mu.Unlock()
	ctx := context.Background()
	if err := inner.CommissionForOrder(ctx, "order-1", "friend", bigOf(10_000)); err != nil {
		t.Fatalf("commission: %v", err)
	}
	if err := inner.CommissionForOrder(ctx, "order-1", "friend", bigOf(10_000)); err != nil {
		t.Fatalf("commission replay: %v", err)
	}
	if f.available != 1500 || len(f.entries) != 1 {
		t.Fatalf("commission credited available=%d entries=%d, want 1500/1", f.available, len(f.entries))
	}
	if err := inner.CommissionForOrder(ctx, "order-2", "stranger", bigOf(10_000)); err != nil {
		t.Fatalf("unbound commission: %v", err)
	}
	if f.available != 1500 || len(f.entries) != 1 {
		t.Fatalf("unbound user moved money: available=%d entries=%d", f.available, len(f.entries))
	}
}
