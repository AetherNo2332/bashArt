package identity

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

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

// newBudgetModule builds the module over the in-memory backend with an injected
// rate-limit policy so a test can pin the budgets it exercises.
func newBudgetModule(t *testing.T, limits api.IdentityPolicy) (*Module, *memoryBackend) {
	t.Helper()
	backend := newBackend()
	deps := backend.deps()
	deps.RatePolicy = &fakeRatePolicyStore{policy: limits}
	module, err := New(deps)
	if err != nil {
		t.Fatalf("new module: %v", err)
	}
	return module, backend
}

// TestRequestCode_ChargesEmailCodeBudgetPerPeer proves email_code_per_hour has
// an execution point on the anonymous send path: one peer address spends one
// budget across every purpose, a second address keeps its own, the window
// expiring restores the budget, and an in-process caller without a peer address
// is not charged at all.
func TestRequestCode_ChargesEmailCodeBudgetPerPeer(t *testing.T) {
	ctx := context.Background()
	module, backend := newBudgetModule(t, api.IdentityPolicy{
		RegisterPerHour:           30,
		EmailCodePerHour:          2,
		LoginIPPerTenMinutes:      50,
		LoginAccountPerTenMinutes: 10,
	})
	peer := api.RequestFingerprint{IP: "203.0.113.7"}
	for attempt, target := range []string{"one@example.com", "two@example.com"} {
		if _, err := module.RequestCode(ctx, target, "email", "login", peer); err != nil {
			t.Fatalf("send %d from the peer = %v, want a code", attempt+1, err)
		}
	}
	if _, err := module.RequestCode(ctx, "three@example.com", "email", "login", peer); !errors.Is(err, api.ErrRateLimited) {
		t.Fatalf("send beyond email_code_per_hour = %v, want ErrRateLimited", err)
	}
	// The budget belongs to the peer, not to one purpose: a reset code from the
	// spent address is refused before the purpose is even dispatched.
	if _, err := module.RequestCode(ctx, "ghost@example.com", "email", "reset_password", peer); !errors.Is(err, api.ErrRateLimited) {
		t.Fatalf("reset send from the spent peer = %v, want ErrRateLimited", err)
	}
	if _, err := module.RequestCode(ctx, "four@example.com", "email", "login", api.RequestFingerprint{IP: "198.51.100.9"}); err != nil {
		t.Fatalf("send from another peer = %v, want a code", err)
	}
	backend.now = backend.now.Add(emailCodeAttemptWindow + time.Second)
	if _, err := module.RequestCode(ctx, "five@example.com", "email", "login", peer); err != nil {
		t.Fatalf("send after the window = %v, want the budget restored", err)
	}
	// A caller with no transport request (empty IP) skips the per-peer dimension.
	for i := 0; i < 3; i++ {
		if _, err := module.RequestCode(ctx, fmt.Sprintf("inprocess-%d@example.com", i), "email", "login", api.RequestFingerprint{}); err != nil {
			t.Fatalf("in-process send %d = %v, want a code", i+1, err)
		}
	}
}

// TestRequestAccountCode_ChargesEmailCodeBudgetPerPeer proves the account-bound
// send path charges the same per-peer email_code_per_hour budget.
func TestRequestAccountCode_ChargesEmailCodeBudgetPerPeer(t *testing.T) {
	ctx := context.Background()
	module, _ := newBudgetModule(t, api.IdentityPolicy{
		RegisterPerHour:           30,
		EmailCodePerHour:          1,
		LoginIPPerTenMinutes:      50,
		LoginAccountPerTenMinutes: 10,
	})
	alice, err := module.Register(ctx, "alice", "alice@example.com", "alice-password-1", "Alice")
	if err != nil {
		t.Fatalf("register alice: %v", err)
	}
	bob, err := module.Register(ctx, "bob", "bob@example.com", "bob-password-1", "Bob")
	if err != nil {
		t.Fatalf("register bob: %v", err)
	}
	peer := api.RequestFingerprint{IP: "203.0.113.7"}
	if _, err := module.RequestAccountCode(ctx, alice.UserID, alice.ID, "", "email", "verify_email", "", peer); err != nil {
		t.Fatalf("account send from the peer = %v, want a code", err)
	}
	if _, err := module.RequestAccountCode(ctx, bob.UserID, bob.ID, "", "email", "verify_email", "", peer); !errors.Is(err, api.ErrRateLimited) {
		t.Fatalf("account send beyond email_code_per_hour = %v, want ErrRateLimited", err)
	}
	if _, err := module.RequestAccountCode(ctx, bob.UserID, bob.ID, "", "email", "verify_email", "", api.RequestFingerprint{IP: "198.51.100.9"}); err != nil {
		t.Fatalf("account send from another peer = %v, want a code", err)
	}
}

// TestLogin_ChargesLoginIPBudgetPerPeer proves login_ip_per_ten_minutes has an
// execution point on the password login: the peer address is charged before the
// account budget, a second address keeps its own, the ten-minute window
// expiring restores the budget and a caller without a peer address skips it.
func TestLogin_ChargesLoginIPBudgetPerPeer(t *testing.T) {
	ctx := context.Background()
	module, backend := newBudgetModule(t, api.IdentityPolicy{
		RegisterPerHour:           30,
		EmailCodePerHour:          60,
		LoginIPPerTenMinutes:      2,
		LoginAccountPerTenMinutes: 100,
	})
	if _, err := module.Register(ctx, "alice", "alice@example.com", "alice-password-1", "Alice"); err != nil {
		t.Fatalf("register: %v", err)
	}
	peer := api.RequestFingerprint{IP: "203.0.113.7"}
	for attempt := 1; attempt <= 2; attempt++ {
		if _, err := module.Login(ctx, "alice", "wrong-horse", peer); !errors.Is(err, api.ErrUnauthenticated) {
			t.Fatalf("attempt %d from the peer = %v, want ErrUnauthenticated", attempt, err)
		}
	}
	if _, err := module.Login(ctx, "alice", "alice-password-1", peer); !errors.Is(err, api.ErrRateLimited) {
		t.Fatalf("login beyond login_ip_per_ten_minutes = %v, want ErrRateLimited", err)
	}
	if _, err := module.Login(ctx, "alice", "alice-password-1", api.RequestFingerprint{}); err != nil {
		t.Fatalf("login without a peer address = %v, want the account budget only", err)
	}
	if _, err := module.Login(ctx, "alice", "alice-password-1", api.RequestFingerprint{IP: "198.51.100.9"}); err != nil {
		t.Fatalf("login from another peer = %v, want a session", err)
	}
	backend.now = backend.now.Add(loginAttemptWindow + time.Second)
	if _, err := module.Login(ctx, "alice", "alice-password-1", peer); err != nil {
		t.Fatalf("login after the window = %v, want the budget restored", err)
	}
}

// TestLoginWithCode_ChargesLoginIPBudgetPerPeer proves the code login charges
// the same per-peer login_ip_per_ten_minutes budget before redeeming anything:
// the second attempt from a spent address is a rate limit, not the spent-code
// answer, and the ten-minute window expiring restores the budget.
func TestLoginWithCode_ChargesLoginIPBudgetPerPeer(t *testing.T) {
	ctx := context.Background()
	module, backend := newBudgetModule(t, api.IdentityPolicy{
		RegisterPerHour:           30,
		EmailCodePerHour:          60,
		LoginIPPerTenMinutes:      1,
		LoginAccountPerTenMinutes: 10,
	})
	if _, err := module.Register(ctx, "alice", "alice@example.com", "alice-password-1", "Alice"); err != nil {
		t.Fatalf("register: %v", err)
	}
	peer := api.RequestFingerprint{IP: "203.0.113.7"}
	sender := api.RequestFingerprint{IP: "198.51.100.9"}
	if _, err := module.RequestCode(ctx, "alice@example.com", "email", "login", sender); err != nil {
		t.Fatalf("request login code: %v", err)
	}
	code := codeFor(t, backend, "alice@example.com", "login")
	if _, err := module.LoginWithCode(ctx, "alice@example.com", "email", code, peer); err != nil {
		t.Fatalf("code login from the peer = %v, want a session", err)
	}
	if _, err := module.LoginWithCode(ctx, "alice@example.com", "email", code, peer); !errors.Is(err, api.ErrRateLimited) {
		t.Fatalf("code login beyond login_ip_per_ten_minutes = %v, want ErrRateLimited", err)
	}
	if _, err := module.LoginWithCode(ctx, "alice@example.com", "email", code, sender); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("code login from another peer = %v, want the spent-code answer", err)
	}
	backend.now = backend.now.Add(loginAttemptWindow + time.Second)
	if _, err := module.RequestCode(ctx, "alice@example.com", "email", "login", sender); err != nil {
		t.Fatalf("request a fresh login code: %v", err)
	}
	code = codeFor(t, backend, "alice@example.com", "login")
	if _, err := module.LoginWithCode(ctx, "alice@example.com", "email", code, peer); err != nil {
		t.Fatalf("code login after the window = %v, want the budget restored", err)
	}
}
