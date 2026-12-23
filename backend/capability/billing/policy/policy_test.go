package policy

import (
	"context"
	"errors"
	"testing"

	"bashart/backend/capability/billing/api"
	"bashart/backend/capability/billing/policy/internal"
	"bashart/backend/foundation/errclass"
)

func TestDefaultPolicy(t *testing.T) {
	got := DefaultPolicy()
	if got.SignupBonusMicrocredits != 0 {
		t.Fatalf("signup bonus = %d, want 0", got.SignupBonusMicrocredits)
	}
	if got.CheckinBonusMicrocredits != 0 {
		t.Fatalf("checkin bonus = %d, want 0", got.CheckinBonusMicrocredits)
	}
	if !got.Enabled {
		t.Fatal("default Enabled = false, want true")
	}
	if got.DailyCheckinEnabled {
		t.Fatal("default DailyCheckinEnabled = true, want false")
	}
}

func TestValidateAndNormalize(t *testing.T) {
	cases := []struct {
		name   string
		policy api.CreditPolicy
	}{
		{"negative signup bonus", api.CreditPolicy{SignupBonusMicrocredits: -1, Enabled: true}},
		{"negative checkin bonus", api.CreditPolicy{CheckinBonusMicrocredits: -5, Enabled: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := internal.Validate(tc.policy); !errors.Is(err, api.ErrInvalidRequest) {
				t.Fatalf("validate err = %v, want ErrInvalidRequest", err)
			}
		})
	}

	// Explicit false for Enabled is valid and must survive Normalize untouched.
	disabled := api.CreditPolicy{
		SignupBonusMicrocredits:  500,
		CheckinBonusMicrocredits: 0,
		Enabled:                  false,
		DailyCheckinEnabled:      true,
	}
	if err := internal.Validate(disabled); err != nil {
		t.Fatalf("validate disabled policy: %v", err)
	}
	norm := internal.Normalize(disabled)
	if norm != disabled {
		t.Fatalf("normalize altered valid disabled policy: got %+v, want %+v", norm, disabled)
	}

	// Read-side normalization clamps negative numbers without flipping booleans.
	clamped := internal.Normalize(api.CreditPolicy{
		SignupBonusMicrocredits:  -10,
		CheckinBonusMicrocredits: -20,
		Enabled:                  false,
		DailyCheckinEnabled:      true,
	})
	if clamped.SignupBonusMicrocredits != 0 || clamped.CheckinBonusMicrocredits != 0 {
		t.Fatalf("clamped amounts = %d/%d, want 0/0", clamped.SignupBonusMicrocredits, clamped.CheckinBonusMicrocredits)
	}
	if clamped.Enabled || !clamped.DailyCheckinEnabled {
		t.Fatalf("normalize altered booleans: %+v", clamped)
	}
}

func TestNilStoreServesSafeDefaultAndFailsWrites(t *testing.T) {
	facade, err := New(Deps{})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	got, rev, err := facade.CreditPolicy(context.Background())
	if err != nil || rev != 0 {
		t.Fatalf("CreditPolicy = (%+v, %d, %v), want default rev 0", got, rev, err)
	}
	if got != DefaultPolicy() {
		t.Fatalf("CreditPolicy = %+v, want %+v", got, DefaultPolicy())
	}
	if _, err := facade.SaveCreditPolicy(context.Background(), "admin-1", got, 0); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("SaveCreditPolicy nil store err = %v, want ErrStoreUnavailable", err)
	}
	if _, err := facade.ResetCreditPolicy(context.Background(), "admin-1", 0); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("ResetCreditPolicy nil store err = %v, want ErrStoreUnavailable", err)
	}
}

func TestSaveValidateBeforeNormalizeAndCAS(t *testing.T) {
	store := &fakeStore{policy: DefaultPolicy(), rev: 0}
	facade, err := New(Deps{Store: store})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	ctx := context.Background()

	// Negative amounts must fail before calling store.Save (never clamped silently).
	if _, err := facade.SaveCreditPolicy(ctx, "admin-1", api.CreditPolicy{SignupBonusMicrocredits: -1, Enabled: true}, 0); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("negative signup err = %v, want ErrInvalidRequest", err)
	}
	if store.saveCalls != 0 {
		t.Fatalf("store.Save called %d times on invalid policy, want 0", store.saveCalls)
	}

	// Valid CAS save bumps revision and preserves explicit Enabled=false.
	saved := api.CreditPolicy{
		SignupBonusMicrocredits:  1000,
		CheckinBonusMicrocredits: 250,
		Enabled:                  false,
		DailyCheckinEnabled:      true,
	}
	rev, err := facade.SaveCreditPolicy(ctx, "admin-1", saved, 0)
	if err != nil {
		t.Fatalf("SaveCreditPolicy: %v", err)
	}
	if rev != 1 || store.lastActor != "admin-1" {
		t.Fatalf("after save rev=%d actor=%q, want 1 / admin-1", rev, store.lastActor)
	}
	got, readRev, err := facade.CreditPolicy(ctx)
	if err != nil || readRev != 1 || got != saved {
		t.Fatalf("CreditPolicy = (%+v, %d, %v), want (%+v, 1, nil)", got, readRev, err, saved)
	}

	// Stale revision fails with the store's conflict error.
	if _, err := facade.SaveCreditPolicy(ctx, "admin-1", saved, 0); !errors.Is(err, errConflict) {
		t.Fatalf("stale save err = %v, want conflict", err)
	}
	if _, err := facade.ResetCreditPolicy(ctx, "admin-2", 0); !errors.Is(err, errConflict) {
		t.Fatalf("stale reset err = %v, want conflict", err)
	}

	// Matching revision reset restores default and bumps revision.
	rev, err = facade.ResetCreditPolicy(ctx, "admin-2", 1)
	if err != nil || rev != 2 || store.lastActor != "admin-2" {
		t.Fatalf("ResetCreditPolicy = (rev=%d, actor=%q, err=%v), want 2 / admin-2 / nil", rev, store.lastActor, err)
	}
	got, readRev, err = facade.CreditPolicy(ctx)
	if err != nil || readRev != 2 || got != DefaultPolicy() {
		t.Fatalf("after reset CreditPolicy = (%+v, %d, %v), want default rev 2", got, readRev, err)
	}
}

func TestLoadFailureFallsBackToDefault(t *testing.T) {
	store := &fakeStore{loadErr: errors.New("db down")}
	facade, err := New(Deps{Store: store})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	got, rev, err := facade.CreditPolicy(context.Background())
	if err != nil || rev != 0 || got != DefaultPolicy() {
		t.Fatalf("CreditPolicy on load error = (%+v, %d, %v), want default rev 0", got, rev, err)
	}
}

var errConflict = errclass.NewError(errclass.ClassConflict, "test.revision_conflict", "revision conflict")

type fakeStore struct {
	policy    api.CreditPolicy
	rev       int64
	loadErr   error
	saveCalls int
	lastActor string
}

func (f *fakeStore) Load(context.Context) (api.CreditPolicy, int64, error) {
	if f.loadErr != nil {
		return api.CreditPolicy{}, 0, f.loadErr
	}
	return f.policy, f.rev, nil
}

func (f *fakeStore) Save(_ context.Context, actorID string, policy api.CreditPolicy, expectedRevision int64) (int64, error) {
	f.saveCalls++
	f.lastActor = actorID
	if expectedRevision != f.rev {
		return 0, errConflict
	}
	f.policy = policy
	f.rev++
	return f.rev, nil
}

func (f *fakeStore) Reset(_ context.Context, actorID string, expectedRevision int64) (int64, error) {
	f.lastActor = actorID
	if expectedRevision != f.rev {
		return 0, errConflict
	}
	f.policy = DefaultPolicy()
	f.rev++
	return f.rev, nil
}
