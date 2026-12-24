package commission

import (
	"context"
	"errors"
	"math/big"
	"testing"
	"time"

	"bashart/backend/capability/affiliate/api"
)

type fakeBindings struct {
	promoter string
	bps      int64
	err      error
}

func (f *fakeBindings) Binding(_ context.Context, _ string) (string, int64, error) {
	return f.promoter, f.bps, f.err
}

type fakeStore struct {
	records []api.CommissionRecord
	failErr error
}

func (f *fakeStore) Record(_ context.Context, record api.CommissionRecord) (bool, error) {
	if f.failErr != nil {
		return false, f.failErr
	}
	for _, existing := range f.records {
		if existing.ReferenceKey == record.ReferenceKey {
			return false, nil
		}
	}
	f.records = append(f.records, record)
	return true, nil
}

type fakeLedger struct {
	requests []api.CreditRequest
	applied  []bool
	err      error
}

func (f *fakeLedger) CreditCommission(_ context.Context, req api.CreditRequest) (api.CreditResult, error) {
	if f.err != nil {
		return api.CreditResult{}, f.err
	}
	f.requests = append(f.requests, req)
	applied := true
	if len(f.applied) > 0 {
		applied = f.applied[0]
		f.applied = f.applied[1:]
	}
	return api.CreditResult{Applied: applied}, nil
}

type fakePolicy struct {
	settings api.Settings
	err      error
}

func (f *fakePolicy) AffiliateSettings(_ context.Context) (api.Settings, error) {
	return f.settings, f.err
}

type fakePromoters struct {
	approved map[string]bool
	err      error
}

func (f *fakePromoters) IsPromoter(_ context.Context, userID string) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	return f.approved[userID], nil
}

type harness struct {
	inner     *T
	bindings  *fakeBindings
	store     *fakeStore
	ledger    *fakeLedger
	policy    *fakePolicy
	promoters *fakePromoters
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{
		bindings:  &fakeBindings{promoter: "referrer-1", bps: 1500},
		store:     &fakeStore{},
		ledger:    &fakeLedger{},
		policy:    &fakePolicy{settings: api.Settings{Enabled: true, Mode: api.ModeAll, RateBPS: 1000}},
		promoters: &fakePromoters{approved: map[string]bool{"referrer-1": true}},
	}
	seq := 0
	inner, err := New(Deps{
		Bindings:  h.bindings,
		Store:     h.store,
		Ledger:    h.ledger,
		Policy:    h.policy,
		Promoters: h.promoters,
		Now:       func() time.Time { return time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC) },
		NewID: func() (string, error) {
			seq++
			return "id-" + string(rune('0'+seq)), nil
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	h.inner = inner
	return h
}

func TestCommissionForOrderComputesAndCreditsOnce(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	amount, err := h.inner.CommissionForOrder(ctx, api.CommissionForOrderRequest{
		OrderID: "order-1", ReferredUserID: "u1", BaseMicrocredits: *big.NewInt(500),
	})
	if err != nil {
		t.Fatalf("CommissionForOrder: %v", err)
	}
	if amount.Microcredits.Int64() != 75 || !amount.Applied || amount.ReferenceKey != "referral_commission:order-1" {
		t.Fatalf("amount = %+v, want 75 applied", amount)
	}
	if len(h.store.records) != 1 || len(h.ledger.requests) != 1 {
		t.Fatalf("records=%d credits=%d, want 1 each", len(h.store.records), len(h.ledger.requests))
	}
	// Write-time snapshot: the stored row pins the order credits and the applied
	// rate; a later policy change never rewrites an old row's snapshot columns.
	snapshot := h.store.records[0]
	if snapshot.OrderCreditsMicrocredits.Int64() != 500 || snapshot.RateBPS != 1500 {
		t.Fatalf("snapshot = credits=%d bps=%d, want 500/1500", snapshot.OrderCreditsMicrocredits.Int64(), snapshot.RateBPS)
	}
	if h.ledger.requests[0].AmountMicrocredits.Int64() != 75 || h.ledger.requests[0].UserID != "referrer-1" {
		t.Fatalf("credit request = %+v", h.ledger.requests[0])
	}
	// A replayed callback finds the ledger reference already applied.
	h.ledger.applied = []bool{false}
	replay, err := h.inner.CommissionForOrder(ctx, api.CommissionForOrderRequest{
		OrderID: "order-1", ReferredUserID: "u1", BaseMicrocredits: *big.NewInt(500),
	})
	if err != nil || replay.Applied {
		t.Fatalf("replay = %+v, %v; want applied=false", replay, err)
	}
	if len(h.store.records) != 1 {
		t.Fatalf("records after replay = %d, want 1", len(h.store.records))
	}
}

func TestCommissionForOrderUsesPolicyRateWhenProfileHasNoOverride(t *testing.T) {
	h := newHarness(t)
	h.bindings.bps = 0
	h.policy.settings.RateBPS = 2000
	amount, err := h.inner.CommissionForOrder(context.Background(), api.CommissionForOrderRequest{
		OrderID: "order-2", ReferredUserID: "u1", BaseMicrocredits: *big.NewInt(500),
	})
	if err != nil || amount.Microcredits.Int64() != 100 {
		t.Fatalf("amount = %+v, err %v; want 100", amount, err)
	}
	// The policy fallback rate is snapshotted onto the row at write time.
	rec := h.store.records[0]
	if rec.RateBPS != 2000 || rec.OrderCreditsMicrocredits.Int64() != 500 {
		t.Fatalf("fallback snapshot = bps=%d credits=%d, want 2000/500", rec.RateBPS, rec.OrderCreditsMicrocredits.Int64())
	}
}

func TestCommissionForOrderGates(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*harness)
	}{
		{"disabled", func(h *harness) { h.policy.settings.Enabled = false }},
		{"unbound", func(h *harness) { h.bindings.promoter = "" }},
		{"self-bound", func(h *harness) { h.bindings.promoter = "u1" }},
		{"assigned non-promoter", func(h *harness) {
			h.policy.settings.Mode = api.ModeAssigned
			h.promoters.approved = map[string]bool{}
		}},
		{"zero rate", func(h *harness) { h.bindings.bps = 0; h.policy.settings.RateBPS = 0 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			tc.setup(h)
			amount, err := h.inner.CommissionForOrder(context.Background(), api.CommissionForOrderRequest{
				OrderID: "order-3", ReferredUserID: "u1", BaseMicrocredits: *big.NewInt(500),
			})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if amount.Microcredits.Sign() != 0 || len(h.store.records) != 0 || len(h.ledger.requests) != 0 {
				t.Fatalf("expected no-op, got amount=%+v records=%d credits=%d", amount, len(h.store.records), len(h.ledger.requests))
			}
		})
	}
}

func TestCommissionForOrderAssignedModeApprovedPromoter(t *testing.T) {
	h := newHarness(t)
	h.policy.settings.Mode = api.ModeAssigned
	amount, err := h.inner.CommissionForOrder(context.Background(), api.CommissionForOrderRequest{
		OrderID: "order-4", ReferredUserID: "u1", BaseMicrocredits: *big.NewInt(500),
	})
	if err != nil || amount.Microcredits.Int64() != 75 {
		t.Fatalf("amount = %+v, err %v; want 75", amount, err)
	}
}

func TestEligiblePredicate(t *testing.T) {
	h := newHarness(t)
	cases := []struct {
		name     string
		settings api.Settings
		approved bool
		want     bool
	}{
		{"disabled all", api.Settings{Enabled: false, Mode: api.ModeAll, RateBPS: 1000}, true, false},
		{"disabled assigned", api.Settings{Enabled: false, Mode: api.ModeAssigned}, false, false},
		{"all mode ignores approved", api.Settings{Enabled: true, Mode: api.ModeAll}, false, true},
		{"assigned approved", api.Settings{Enabled: true, Mode: api.ModeAssigned}, true, true},
		{"assigned unapproved", api.Settings{Enabled: true, Mode: api.ModeAssigned}, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := h.inner.Eligible(tc.settings, tc.approved); got != tc.want {
				t.Fatalf("Eligible = %v, want %v", got, tc.want)
			}
			// The predicate is pure: the same input must yield the same verdict.
			if h.inner.Eligible(tc.settings, tc.approved) != h.inner.Eligible(tc.settings, tc.approved) {
				t.Fatal("predicate not deterministic")
			}
		})
	}
}

func TestCommissionValidationAndFailures(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	if _, err := h.inner.Commission(ctx, api.CommissionRequest{
		ReferrerUserID: "u1", ReferredUserID: "u1", OrderID: "o", BaseMicrocredits: *big.NewInt(100), CommissionBPS: 100,
	}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("self commission error = %v, want ErrInvalidRequest", err)
	}
	if _, err := h.inner.CommissionForOrder(ctx, api.CommissionForOrderRequest{
		OrderID: "o", ReferredUserID: "", BaseMicrocredits: *big.NewInt(100),
	}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("blank referred error = %v, want ErrInvalidRequest", err)
	}
	h.policy.err = errors.New("policy down")
	if _, err := h.inner.CommissionForOrder(ctx, api.CommissionForOrderRequest{
		OrderID: "o", ReferredUserID: "u1", BaseMicrocredits: *big.NewInt(100),
	}); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("policy error = %v, want ErrStoreUnavailable", err)
	}
	h.policy.err = nil
	h.ledger.err = errors.New("ledger down")
	if _, err := h.inner.CommissionForOrder(ctx, api.CommissionForOrderRequest{
		OrderID: "o", ReferredUserID: "u1", BaseMicrocredits: *big.NewInt(100),
	}); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("ledger error = %v, want ErrStoreUnavailable", err)
	}
	if _, err := New(Deps{}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("New error = %v, want ErrInvalidRequest", err)
	}
}