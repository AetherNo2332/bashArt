package policy

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/storagequota/api"
	"bashart/backend/capability/storagequota/policy/internal"
)

func ptr[T int64](v T) *T { return &v }

// TestDefaultPolicyMatchesLegacyCaliber pins the built-in defaults to the
// legacy hard-coded figures: 20 GiB base, 7-day grace, 20 GiB daily budget,
// 50 MiB single-file ceiling, 1 PiB max user capacity.
func TestDefaultPolicyMatchesLegacyCaliber(t *testing.T) {
	policy := DefaultPolicy()
	if policy.DefaultBaseBytes != api.DefaultBaseBytes {
		t.Fatalf("default base = %d, want %d", policy.DefaultBaseBytes, api.DefaultBaseBytes)
	}
	if policy.GracePeriodDays != api.DefaultGracePeriodDays {
		t.Fatalf("grace days = %d, want %d", policy.GracePeriodDays, api.DefaultGracePeriodDays)
	}
	if policy.DailyUploadBytes != api.DefaultDailyUploadBytes {
		t.Fatalf("daily upload = %d, want %d", policy.DailyUploadBytes, api.DefaultDailyUploadBytes)
	}
	if policy.MaxUploadBytes != api.DefaultMaxUploadBytes {
		t.Fatalf("max upload = %d, want %d", policy.MaxUploadBytes, api.DefaultMaxUploadBytes)
	}
	if policy.MaxUserBytes != api.DefaultMaxUserBytes {
		t.Fatalf("max user = %d, want %d", policy.MaxUserBytes, api.DefaultMaxUserBytes)
	}
	if len(policy.Plans) != 0 || len(policy.Overrides) != 0 {
		t.Fatalf("default plans/overrides = %v / %v", policy.Plans, policy.Overrides)
	}
}

// TestResolveBaseOrder verifies the user override wins over the plan tier,
// which wins over the default base; an override with only MaxBytes keeps the
// plan base.
func TestResolveBaseOrder(t *testing.T) {
	policy := api.StorageQuotaPolicy{
		DefaultBaseBytes: 10 << 30,
		Plans: []api.PlanCapacity{
			{PlanCode: "pro", BaseBytes: 30 << 30},
		},
		Overrides: []api.UserCapacityOverride{
			{UserID: "vip", BaseBytes: ptr(60 << 30), MaxBytes: ptr(80 << 30)},
			{UserID: "tight", MaxBytes: ptr(5 << 30)},
		},
	}

	base, maxOverride := resolve(policy, "pro", "vip")
	if base != 60<<30 || maxOverride == nil || *maxOverride != 80<<30 {
		t.Fatalf("vip = (%d, %v), want 60GiB / 80GiB", base, maxOverride)
	}

	base, maxOverride = resolve(policy, "pro", "tight")
	if base != 30<<30 || maxOverride == nil || *maxOverride != 5<<30 {
		t.Fatalf("tight = (%d, %v), want plan base 30GiB / max 5GiB", base, maxOverride)
	}

	base, _ = resolve(policy, "pro", "plain")
	if base != 30<<30 {
		t.Fatalf("plain = %d, want plan base 30GiB", base)
	}

	base, _ = resolve(policy, "", "plain")
	if base != 10<<30 {
		t.Fatalf("plain no plan = %d, want default 10GiB", base)
	}
}

// TestEffectiveLimitStacksGrantsAndAppliesCeiling: base + active grants are
// added, then capped at MaxUserBytes and the per-user MaxBytes override.
func TestEffectiveLimitStacksGrantsAndAppliesCeiling(t *testing.T) {
	policy := api.StorageQuotaPolicy{MaxUserBytes: 100 << 30}

	got := effective(policy, 20<<30, 10<<30, nil)
	if got != 30<<30 {
		t.Fatalf("effective = %d, want 30GiB", got)
	}

	got = effective(policy, 90<<30, 30<<30, nil)
	if got != 100<<30 {
		t.Fatalf("effective = %d, want MaxUserBytes 100GiB", got)
	}

	got = effective(policy, 20<<30, 10<<30, ptr(25<<30))
	if got != 25<<30 {
		t.Fatalf("effective = %d, want override max 25GiB", got)
	}
}

// TestGracePeriodIsConfigurable: the configured days translate to a duration,
// and an out-of-range value falls back to the built-in default.
func TestGracePeriodIsConfigurable(t *testing.T) {
	policy := api.StorageQuotaPolicy{GracePeriodDays: 14}
	if got := grace(policy); got != 14*24*time.Hour {
		t.Fatalf("grace = %v, want 14 days", got)
	}

	policy = api.StorageQuotaPolicy{GracePeriodDays: 0}
	if got := grace(policy); got != 7*24*time.Hour {
		t.Fatalf("grace zero = %v, want 7 days", got)
	}

	policy = api.StorageQuotaPolicy{GracePeriodDays: 400}
	if got := grace(policy); got != 365*24*time.Hour {
		t.Fatalf("grace oversized = %v, want 365 days", got)
	}
}

// TestValidateRejectsOutOfRangeAndDuplicates pins the validation boundaries.
func TestValidateRejectsOutOfRangeAndDuplicates(t *testing.T) {
	valid := DefaultPolicy()
	if err := validatePolicy(valid); err != nil {
		t.Fatalf("default policy invalid: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(*api.StorageQuotaPolicy)
	}{
		{"negative base", func(p *api.StorageQuotaPolicy) { p.DefaultBaseBytes = -1 }},
		{"negative daily", func(p *api.StorageQuotaPolicy) { p.DailyUploadBytes = -1 }},
		{"negative max upload", func(p *api.StorageQuotaPolicy) { p.MaxUploadBytes = -1 }},
		{"negative max user", func(p *api.StorageQuotaPolicy) { p.MaxUserBytes = -1 }},
		{"grace below zero", func(p *api.StorageQuotaPolicy) { p.GracePeriodDays = -1 }},
		{"grace above cap", func(p *api.StorageQuotaPolicy) { p.GracePeriodDays = api.MaxGracePeriodDays + 1 }},
		{"max upload above max user", func(p *api.StorageQuotaPolicy) { p.MaxUploadBytes = 1 << 50; p.MaxUserBytes = 1 << 40 }},
		{"empty plan code", func(p *api.StorageQuotaPolicy) { p.Plans = []api.PlanCapacity{{PlanCode: "", BaseBytes: 1}} }},
		{"duplicate plan code", func(p *api.StorageQuotaPolicy) {
			p.Plans = []api.PlanCapacity{{PlanCode: "pro", BaseBytes: 1}, {PlanCode: "pro", BaseBytes: 2}}
		}},
		{"negative plan base", func(p *api.StorageQuotaPolicy) { p.Plans = []api.PlanCapacity{{PlanCode: "pro", BaseBytes: -1}} }},
		{"empty override user", func(p *api.StorageQuotaPolicy) { p.Overrides = []api.UserCapacityOverride{{UserID: ""}} }},
		{"duplicate override user", func(p *api.StorageQuotaPolicy) {
			p.Overrides = []api.UserCapacityOverride{{UserID: "u"}, {UserID: "u"}}
		}},
		{"negative override base", func(p *api.StorageQuotaPolicy) {
			p.Overrides = []api.UserCapacityOverride{{UserID: "u", BaseBytes: ptr(-1)}}
		}},
		{"override max below base", func(p *api.StorageQuotaPolicy) {
			p.Overrides = []api.UserCapacityOverride{{UserID: "u", BaseBytes: ptr(10), MaxBytes: ptr(5)}}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			policy := DefaultPolicy()
			tc.mutate(&policy)
			err := validatePolicy(policy)
			if !errors.Is(err, api.ErrInvalidPolicy) {
				t.Fatalf("err = %v, want ErrInvalidPolicy", err)
			}
		})
	}
}

// TestFacadeNilStoreServesDefault proves the injected-free fallback behaves
// like the default policy through the facade.
func TestFacadeNilStoreServesDefault(t *testing.T) {
	facade, err := New(Deps{})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	policy, revision, err := facade.Policy(context.Background())
	if err != nil || revision != 0 {
		t.Fatalf("policy = (%+v, %d, %v)", policy, revision, err)
	}
	if policy.DefaultBaseBytes != api.DefaultBaseBytes {
		t.Fatalf("base = %d, want default", policy.DefaultBaseBytes)
	}

	base, _, _, err := facade.ResolveBase(context.Background(), "any")
	if err != nil || base != api.DefaultBaseBytes {
		t.Fatalf("resolve = (%d, %v)", base, err)
	}

	if _, err := facade.SavePolicy(context.Background(), "admin", policy, 0); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("save nil store = %v, want ErrStoreUnavailable", err)
	}
	if _, err := facade.ResetPolicy(context.Background(), "admin", 0); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("reset nil store = %v, want ErrStoreUnavailable", err)
	}
}

// TestFacadePlanResolverFeedsTheTierTable wires a fake plan resolver through the
// facade and proves its code drives the plan match.
func TestFacadePlanResolverFeedsTheTierTable(t *testing.T) {
	store := &fakeStore{policy: api.StorageQuotaPolicy{
		DefaultBaseBytes: 5 << 30,
		Plans:            []api.PlanCapacity{{PlanCode: "pro", BaseBytes: 25 << 30}},
	}}
	facade, err := New(Deps{Store: store, PlanResolver: func(_ context.Context, _ string) (string, error) {
		return "pro", nil
	}})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	base, planCode, _, err := facade.ResolveBase(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if planCode != "pro" || base != 25<<30 {
		t.Fatalf("resolve = (%d, %q), want 25GiB / pro", base, planCode)
	}
}

// The pure helpers are reached through the internal package; the facade is
// exercised separately in the facade-level tests.
func resolve(policy api.StorageQuotaPolicy, planCode, userID string) (int64, *int64) {
	return internal.ResolveBase(policy, planCode, userID)
}

func effective(policy api.StorageQuotaPolicy, base, granted int64, maxOverride *int64) int64 {
	return internal.EffectiveLimit(policy, base, granted, maxOverride)
}

func grace(policy api.StorageQuotaPolicy) time.Duration {
	return internal.GracePeriod(policy)
}

func validatePolicy(policy api.StorageQuotaPolicy) error {
	return internal.Validate(policy)
}

type fakeStore struct {
	policy  api.StorageQuotaPolicy
	rev     int64
	saveErr error
}

func (f *fakeStore) Load(context.Context) (api.StorageQuotaPolicy, int64, error) {
	return f.policy, f.rev, nil
}

func (f *fakeStore) Save(_ context.Context, _ string, policy api.StorageQuotaPolicy, expected int64) (int64, error) {
	if f.saveErr != nil {
		return 0, f.saveErr
	}
	f.policy = policy
	f.rev = expected + 1
	return f.rev, nil
}

func (f *fakeStore) Reset(_ context.Context, _ string, expected int64) (int64, error) {
	f.policy = DefaultPolicy()
	f.rev = expected + 1
	return f.rev, nil
}
