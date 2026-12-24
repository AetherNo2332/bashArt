package policy

import (
	"context"
	"errors"
	"testing"

	"bashart/backend/capability/affiliate/api"
)

type fakeStore struct {
	policy        api.BonusPolicy
	revision      int64
	loadErr       error
	saveErr       error
	saved         api.BonusPolicy
	savedRevision int64
	resetCalled   bool
}

func (f *fakeStore) Load(_ context.Context) (api.BonusPolicy, int64, error) {
	return f.policy, f.revision, f.loadErr
}

func (f *fakeStore) Save(_ context.Context, _ string, policy api.BonusPolicy, expectedRevision int64) (int64, error) {
	f.saved = policy
	f.savedRevision = expectedRevision
	return f.revision + 1, f.saveErr
}

func (f *fakeStore) Reset(_ context.Context, _ string, _ int64) (int64, error) {
	f.resetCalled = true
	return 0, f.saveErr
}

func TestPolicyFallsBackToDefaultWithoutStore(t *testing.T) {
	inner, err := New(Deps{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	policy, err := inner.Policy(context.Background())
	if err != nil {
		t.Fatalf("Policy: %v", err)
	}
	if policy.SignupBonusMicrocredits != 0 || policy.CheckinBonusMicrocredits != 0 || policy.Revision != 0 {
		t.Fatalf("default policy = %+v", policy)
	}
}

func TestPolicyFallsBackOnLoadError(t *testing.T) {
	store := &fakeStore{loadErr: errors.New("policy down")}
	inner, err := New(Deps{Store: store})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	policy, err := inner.Policy(context.Background())
	if err != nil {
		t.Fatalf("Policy: %v", err)
	}
	if policy.SignupBonusMicrocredits != 0 || policy.CheckinBonusMicrocredits != 0 {
		t.Fatalf("fallback policy = %+v", policy)
	}
}

func TestSavePolicyRejectsOutOfRangeAndNormalizes(t *testing.T) {
	store := &fakeStore{}
	inner, err := New(Deps{Store: store})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := inner.SavePolicy(context.Background(), "admin-1",
		api.BonusPolicy{SignupBonusMicrocredits: -1, CheckinBonusMicrocredits: 20}, 0); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("negative signup error = %v, want ErrInvalidRequest", err)
	}
	if _, err := inner.SavePolicy(context.Background(), "admin-1",
		api.BonusPolicy{SignupBonusMicrocredits: 10, CheckinBonusMicrocredits: api.MaxBonusMicrocredits + 1}, 0); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("over-ceiling checkin error = %v, want ErrInvalidRequest", err)
	}
	if _, err := inner.SavePolicy(context.Background(), "admin-1",
		api.BonusPolicy{SignupBonusMicrocredits: 120, CheckinBonusMicrocredits: 30}, 3); err != nil {
		t.Fatalf("SavePolicy: %v", err)
	}
	if store.saved.SignupBonusMicrocredits != 120 || store.saved.CheckinBonusMicrocredits != 30 || store.savedRevision != 3 {
		t.Fatalf("saved = %+v revision=%d", store.saved, store.savedRevision)
	}
}

func TestResetPolicyDelegates(t *testing.T) {
	store := &fakeStore{}
	inner, err := New(Deps{Store: store})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := inner.ResetPolicy(context.Background(), "admin-1", 4); err != nil {
		t.Fatalf("ResetPolicy: %v", err)
	}
	if !store.resetCalled {
		t.Fatal("store.Reset not called")
	}
}
