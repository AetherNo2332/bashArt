package store_test

import (
	"context"
	"testing"
	"time"

	"bashart/backend/capability/storagequota"
	"bashart/backend/capability/storagequota/api"
	"bashart/backend/capability/storagequota/api/contracttest"
	"bashart/backend/foundation/sqldb"
)

// fakePolicyStore is an in-memory PolicyStore test double for the module-over
// SQLite wiring. The real adapter is assembled by assembly over policysettings.
type fakePolicyStore struct {
	policy api.StorageQuotaPolicy
	rev    int64
}

func (f *fakePolicyStore) Load(_ context.Context) (api.StorageQuotaPolicy, int64, error) {
	return f.policy, f.rev, nil
}

func (f *fakePolicyStore) Save(_ context.Context, _ string, _ api.StorageQuotaPolicy, expected int64) (int64, error) {
	return expected + 1, nil
}

func (f *fakePolicyStore) Reset(_ context.Context, _ string, expected int64) (int64, error) {
	return expected + 1, nil
}

func defaultPolicyDoc() api.StorageQuotaPolicy {
	return api.StorageQuotaPolicy{
		DefaultBaseBytes: api.DefaultBaseBytes,
		GracePeriodDays:  api.DefaultGracePeriodDays,
		DailyUploadBytes: api.DefaultDailyUploadBytes,
		MaxUploadBytes:   api.DefaultMaxUploadBytes,
		MaxUserBytes:     api.DefaultMaxUserBytes,
		Plans:            []api.PlanCapacity{},
		Overrides:        []api.UserCapacityOverride{},
	}
}

// TestModule_PolicyDrivesBaseEffectiveAndGrace wires the module over a real
// SQLite table: no injection keeps the built-in default; a plan tier resolves
// the base; a per-user override replaces the base and tightens the ceiling; the
// grace window follows the configured days.
func TestModule_PolicyDrivesBaseEffectiveAndGrace(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	fx := newFixture(t)
	adapter := fx.store

	// Case A: no policy injected → built-in default, base = default, no grants.
	modDefault, err := storagequota.New(contracttest.Deps{Store: adapter, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatalf("new default module: %v", err)
	}
	st, err := modDefault.Status(ctx, "u1")
	if err != nil {
		t.Fatalf("default status: %v", err)
	}
	if st.BaseBytes != api.DefaultBaseBytes || st.EffectiveBytes != api.DefaultBaseBytes {
		t.Fatalf("default status = %+v, want base/effective %d", st, api.DefaultBaseBytes)
	}

	// Issue a 10 GiB active grant through the module.
	if _, err := modDefault.IssueGrant(ctx, api.IssueGrantRequest{
		UserID: "u1", Bytes: 10 << 30, DurationDays: 0, CreatedBy: "test",
	}); err != nil {
		t.Fatalf("issue grant: %v", err)
	}

	// Case B: plan tier "pro" = 50 GiB; the resolver returns pro for u1.
	planPolicy := defaultPolicyDoc()
	planPolicy.Plans = []api.PlanCapacity{{PlanCode: "pro", BaseBytes: 50 << 30}}
	modPlan, err := storagequota.New(contracttest.Deps{
		Store: adapter, Now: func() time.Time { return now },
		Policy:       &fakePolicyStore{policy: planPolicy, rev: 1},
		PlanResolver: func(_ context.Context, _ string) (string, error) { return "pro", nil },
	})
	if err != nil {
		t.Fatalf("new plan module: %v", err)
	}
	st, err = modPlan.Status(ctx, "u1")
	if err != nil {
		t.Fatalf("plan status: %v", err)
	}
	// base 50 GiB + active grant 10 GiB = 60 GiB, under the max user ceiling.
	if st.BaseBytes != 50<<30 || st.EffectiveBytes != 60<<30 {
		t.Fatalf("plan status = %+v, want base 50 GiB effective 60 GiB", st)
	}

	// Case C: per-user override base 40 GiB, max 45 GiB; the 10 GiB grant stacks
	// on the override base and is capped at the per-user max.
	overrideBase := int64(40 << 30)
	overrideMax := int64(45 << 30)
	overridePolicy := defaultPolicyDoc()
	overridePolicy.Overrides = []api.UserCapacityOverride{
		{UserID: "u1", BaseBytes: &overrideBase, MaxBytes: &overrideMax},
	}
	modOverride, err := storagequota.New(contracttest.Deps{
		Store: adapter, Now: func() time.Time { return now },
		Policy:       &fakePolicyStore{policy: overridePolicy, rev: 1},
		PlanResolver: func(_ context.Context, _ string) (string, error) { return "pro", nil },
	})
	if err != nil {
		t.Fatalf("new override module: %v", err)
	}
	st, err = modOverride.Status(ctx, "u1")
	if err != nil {
		t.Fatalf("override status: %v", err)
	}
	if st.BaseBytes != 40<<30 {
		t.Fatalf("override base = %d, want 40 GiB", st.BaseBytes)
	}
	if st.EffectiveBytes != 45<<30 {
		t.Fatalf("override effective = %d, want capped 45 GiB", st.EffectiveBytes)
	}

	// Case D: the grace window follows the configured days. Seed a breach 10 days
	// old on u2: inside a 14-day grace it stays admitted; past the built-in 7-day
	// grace it is read-only.
	if _, err := adapter.CommitUsage(ctx, "u2", 30<<30, now); err != nil {
		t.Fatalf("commit u2: %v", err)
	}
	if _, err := fx.db.Exec(
		`UPDATE user_storage_states SET over_limit_since = ? WHERE user_id = ?`,
		sqldb.TimeText(now.Add(-10*24*time.Hour)), "u2",
	); err != nil {
		t.Fatalf("backdate over-limit clock: %v", err)
	}

	gracePolicy := defaultPolicyDoc()
	gracePolicy.GracePeriodDays = 14
	modGrace, err := storagequota.New(contracttest.Deps{
		Store: adapter, Now: func() time.Time { return now },
		Policy: &fakePolicyStore{policy: gracePolicy, rev: 1},
	})
	if err != nil {
		t.Fatalf("new grace module: %v", err)
	}
	st, err = modGrace.Status(ctx, "u2")
	if err != nil {
		t.Fatalf("14-day grace status: %v", err)
	}
	if st.ReadOnly || st.GraceExpired {
		t.Fatalf("14-day grace status = %+v, want admitted", st)
	}

	st, err = modDefault.Status(ctx, "u2")
	if err != nil {
		t.Fatalf("default grace status: %v", err)
	}
	if !st.ReadOnly || !st.GraceExpired {
		t.Fatalf("7-day grace status = %+v, want read-only", st)
	}
}
