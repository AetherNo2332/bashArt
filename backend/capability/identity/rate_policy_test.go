package identity

import (
	"context"
	"errors"
	"testing"

	"bashart/backend/capability/identity/api"
)

// fakeRatePolicyStore is the injected policy.Store for module-level tests.
type fakeRatePolicyStore struct {
	policy   api.IdentityPolicy
	revision int64
	loadErr  error
}

func (s *fakeRatePolicyStore) Load(context.Context) (api.IdentityPolicy, int64, error) {
	if s.loadErr != nil {
		return api.IdentityPolicy{}, 0, s.loadErr
	}
	return s.policy, s.revision, nil
}

func (s *fakeRatePolicyStore) Save(_ context.Context, _ string, p api.IdentityPolicy, expectedRevision int64) (int64, error) {
	s.policy = p
	s.revision = expectedRevision + 1
	return s.revision, nil
}

func (s *fakeRatePolicyStore) Reset(_ context.Context, _ string, expectedRevision int64) (int64, error) {
	s.policy = api.IdentityPolicy{
		RegisterPerHour:           api.DefaultRegisterPerHour,
		EmailCodePerHour:          api.DefaultEmailCodePerHour,
		LoginIPPerTenMinutes:      api.DefaultLoginIPPerTenMinutes,
		LoginAccountPerTenMinutes: api.DefaultLoginAccountPerTenMinutes,
	}
	s.revision = expectedRevision + 1
	return s.revision, nil
}

func TestLogin_ConsumesIdentityPolicyStore(t *testing.T) {
	ctx := context.Background()
	store := &fakeRatePolicyStore{policy: api.IdentityPolicy{
		RegisterPerHour:           30,
		EmailCodePerHour:          60,
		LoginIPPerTenMinutes:      50,
		LoginAccountPerTenMinutes: 2,
	}}
	backend := newBackend()
	deps := backend.deps()
	deps.RatePolicy = store
	module, err := New(deps)
	if err != nil {
		t.Fatalf("new module: %v", err)
	}
	if _, err := module.Register(ctx, "alice", "alice@example.com", "correct-horse", "Alice"); err != nil {
		t.Fatalf("register: %v", err)
	}
	for attempt := 1; attempt <= 2; attempt++ {
		if _, err := module.Login(ctx, "alice", "wrong-horse", api.RequestFingerprint{}); !errors.Is(err, api.ErrUnauthenticated) {
			t.Fatalf("failed login %d = %v, want ErrUnauthenticated", attempt, err)
		}
	}
	if _, err := module.Login(ctx, "alice", "correct-horse", api.RequestFingerprint{}); !errors.Is(err, api.ErrRateLimited) {
		t.Fatalf("login beyond custom budget = %v, want ErrRateLimited", err)
	}
}

func TestRegister_ConsumesIdentityPolicyStore(t *testing.T) {
	ctx := context.Background()
	store := &fakeRatePolicyStore{policy: api.IdentityPolicy{
		RegisterPerHour:           2,
		EmailCodePerHour:          60,
		LoginIPPerTenMinutes:      50,
		LoginAccountPerTenMinutes: 10,
	}}
	backend := newBackend()
	deps := backend.deps()
	deps.RatePolicy = store
	// The first account bootstraps the administrator; later accounts go through
	// the self-registration switch and the per-target attempt budget.
	deps.RegistrationGate = func(context.Context) (bool, error) { return true, nil }
	module, err := New(deps)
	if err != nil {
		t.Fatalf("new module: %v", err)
	}
	if _, err := module.Register(ctx, "admin", "admin@example.com", "admin-password-1", "Admin"); err != nil {
		t.Fatalf("register admin: %v", err)
	}
	for attempt := 1; attempt <= 2; attempt++ {
		if _, err := module.RegisterVerified(ctx, "target", "target@example.com", "target-password-1", "", "000000", true); !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("registration attempt %d = %v, want ErrInvalid", attempt, err)
		}
	}
	if _, err := module.RegisterVerified(ctx, "target", "target@example.com", "target-password-1", "", "000000", true); !errors.Is(err, api.ErrRateLimited) {
		t.Fatalf("registration beyond custom budget = %v, want ErrRateLimited", err)
	}
}
