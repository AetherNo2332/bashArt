package provider

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/provider/api"
	"bashart/backend/capability/provider/api/contracttest"
)

// fakePolicyStore is the in-memory policy.Store used by module-level tests.
type fakePolicyStore struct {
	policy     api.ProviderPolicy
	revision   int64
	loadErr    error
	saveErr    error
	resetErr   error
	saveCalls  int
	resetCalls int
	saved      api.ProviderPolicy
	savedActor string
	savedRev   int64
}

func (f *fakePolicyStore) Load(context.Context) (api.ProviderPolicy, int64, error) {
	if f.loadErr != nil {
		return api.ProviderPolicy{}, 0, f.loadErr
	}
	return f.policy, f.revision, nil
}

func (f *fakePolicyStore) Save(_ context.Context, actorID string, policy api.ProviderPolicy, expectedRevision int64) (int64, error) {
	f.saveCalls++
	f.saved = policy
	f.savedActor = actorID
	f.savedRev = expectedRevision
	if f.saveErr != nil {
		return 0, f.saveErr
	}
	f.policy = policy
	f.revision = expectedRevision + 1
	return f.revision, nil
}

func (f *fakePolicyStore) Reset(_ context.Context, _ string, expectedRevision int64) (int64, error) {
	f.resetCalls++
	if f.resetErr != nil {
		return 0, f.resetErr
	}
	f.policy = api.ProviderPolicy{UpstreamRequestTimeoutSeconds: api.DefaultUpstreamRequestTimeoutSeconds}
	f.revision = expectedRevision + 1
	return f.revision, nil
}

// TestModulePolicyNilStoreFallsBackToDefault proves the un-injected policy
// store serves the built-in 300s default on reads and refuses writes.
func TestModulePolicyNilStoreFallsBackToDefault(t *testing.T) {
	module, err := New(contracttest.DepsWithFetch(&contracttest.MemoryFetch{Body: []byte(`{}`)}))
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	ctx := context.Background()
	policy, revision, err := module.GetProviderPolicy(ctx)
	if err != nil || revision != 0 || policy.UpstreamRequestTimeoutSeconds != api.DefaultUpstreamRequestTimeoutSeconds {
		t.Fatalf("policy = (%+v, %d, %v), want default at rev 0", policy, revision, err)
	}
	timeout, err := module.UpstreamRequestTimeout(ctx)
	if err != nil || timeout != 300*time.Second {
		t.Fatalf("timeout = (%v, %v), want 300s", timeout, err)
	}
	if _, err := module.SaveProviderPolicy(ctx, "admin-1", policy, 0); !errors.Is(err, api.ErrPolicyStoreUnavailable) {
		t.Fatalf("save nil store = %v, want ErrPolicyStoreUnavailable", err)
	}
	if _, err := module.ResetProviderPolicy(ctx, "admin-1", 0); !errors.Is(err, api.ErrPolicyStoreUnavailable) {
		t.Fatalf("reset nil store = %v, want ErrPolicyStoreUnavailable", err)
	}
}

// TestModulePolicyReadsInjectedStore proves the module resolves the configured
// timeout from the injected store and fails closed to 300s on load errors.
func TestModulePolicyReadsInjectedStore(t *testing.T) {
	ctx := context.Background()
	store := &fakePolicyStore{policy: api.ProviderPolicy{UpstreamRequestTimeoutSeconds: 120}, revision: 4}
	module, err := New(contracttest.DepsWithPolicy(&contracttest.MemoryFetch{Body: []byte(`{}`)}, store))
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	policy, revision, err := module.GetProviderPolicy(ctx)
	if err != nil || revision != 4 || policy.UpstreamRequestTimeoutSeconds != 120 {
		t.Fatalf("policy = (%+v, %d, %v), want 120 at rev 4", policy, revision, err)
	}
	timeout, err := module.UpstreamRequestTimeout(ctx)
	if err != nil || timeout != 120*time.Second {
		t.Fatalf("timeout = (%v, %v), want 120s", timeout, err)
	}

	store.loadErr = errors.New("store down")
	policy, revision, err = module.GetProviderPolicy(ctx)
	if err != nil || revision != 0 || policy.UpstreamRequestTimeoutSeconds != 300 {
		t.Fatalf("load failure policy = (%+v, %d, %v), want default 300 at rev 0", policy, revision, err)
	}
	timeout, err = module.UpstreamRequestTimeout(ctx)
	if err != nil || timeout != 300*time.Second {
		t.Fatalf("load failure timeout = (%v, %v), want 300s", timeout, err)
	}
}

// TestModulePolicySaveNormalizesAndValidates proves a zero leaf is normalized
// to 300 before persistence, out-of-range values are refused before the store
// is touched and store CAS conflicts are forwarded unchanged.
func TestModulePolicySaveNormalizesAndValidates(t *testing.T) {
	ctx := context.Background()
	store := &fakePolicyStore{revision: 2}
	module, err := New(contracttest.DepsWithPolicy(&contracttest.MemoryFetch{Body: []byte(`{}`)}, store))
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if _, err := module.SaveProviderPolicy(ctx, "admin-1", api.ProviderPolicy{UpstreamRequestTimeoutSeconds: 9}, 2); !errors.Is(err, api.ErrInvalidPolicy) {
		t.Fatalf("below-floor save = %v, want ErrInvalidPolicy", err)
	}
	if store.saveCalls != 0 {
		t.Fatalf("invalid policy reached the store")
	}
	revision, err := module.SaveProviderPolicy(ctx, "admin-1", api.ProviderPolicy{}, 2)
	if err != nil || revision != 3 || store.savedRev != 2 || store.savedActor != "admin-1" {
		t.Fatalf("save = (%d, %v), expected=%d actor=%q", revision, err, store.savedRev, store.savedActor)
	}
	if store.saved.UpstreamRequestTimeoutSeconds != 300 {
		t.Fatalf("persisted = %+v, want default 300", store.saved)
	}

	conflict := errors.New("setting revision conflict")
	store.saveErr = conflict
	if _, err := module.SaveProviderPolicy(ctx, "admin-1", api.ProviderPolicy{UpstreamRequestTimeoutSeconds: 60}, 1); !errors.Is(err, conflict) {
		t.Fatalf("stale save = %v, want store conflict unchanged", err)
	}

	revision, err = module.ResetProviderPolicy(ctx, "admin-1", 3)
	if err != nil || revision != 4 || store.resetCalls != 1 {
		t.Fatalf("reset = (%d, %v) calls=%d", revision, err, store.resetCalls)
	}
	timeout, err := module.UpstreamRequestTimeout(ctx)
	if err != nil || timeout != 300*time.Second {
		t.Fatalf("timeout after reset = (%v, %v), want 300s", timeout, err)
	}
}

// TestModuleProviderPolicyAdminAliasesForward proves the ProviderPolicyAdmin method forms route
// through the same provider policy facade.
func TestModuleProviderPolicyAdminAliasesForward(t *testing.T) {
	ctx := context.Background()
	store := &fakePolicyStore{policy: api.ProviderPolicy{UpstreamRequestTimeoutSeconds: 45}, revision: 1}
	module, err := New(contracttest.DepsWithPolicy(&contracttest.MemoryFetch{Body: []byte(`{}`)}, store))
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	policy, revision, err := module.GetPolicy(ctx)
	if err != nil || revision != 1 || policy.UpstreamRequestTimeoutSeconds != 45 {
		t.Fatalf("get = (%+v, %d, %v), want 45 at rev 1", policy, revision, err)
	}
	revision, err = module.SavePolicy(ctx, "admin-2", api.ProviderPolicy{UpstreamRequestTimeoutSeconds: 600}, 1)
	if err != nil || revision != 2 || store.saved.UpstreamRequestTimeoutSeconds != 600 {
		t.Fatalf("save = (%d, %v) saved=%+v", revision, err, store.saved)
	}
	revision, err = module.ResetPolicy(ctx, "admin-2", 2)
	if err != nil || revision != 3 || store.resetCalls != 1 {
		t.Fatalf("reset = (%d, %v)", revision, err)
	}
}
