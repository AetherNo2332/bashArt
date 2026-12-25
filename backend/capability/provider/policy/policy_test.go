package policy

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/provider/api"
	"bashart/backend/capability/provider/policy/internal"
)

type fakeStore struct {
	policy     api.ProviderPolicy
	rev        int64
	loadErr    error
	saveErr    error
	resetErr   error
	loadCalls  int
	saveCalls  int
	resetCalls int
	saved      api.ProviderPolicy
	savedActor string
	savedRev   int64
}

func (f *fakeStore) Load(context.Context) (api.ProviderPolicy, int64, error) {
	f.loadCalls++
	if f.loadErr != nil {
		return api.ProviderPolicy{}, 0, f.loadErr
	}
	return f.policy, f.rev, nil
}

func (f *fakeStore) Save(_ context.Context, actorID string, policy api.ProviderPolicy, expectedRevision int64) (int64, error) {
	f.saveCalls++
	f.saved = policy
	f.savedActor = actorID
	f.savedRev = expectedRevision
	if f.saveErr != nil {
		return 0, f.saveErr
	}
	f.policy = policy
	f.rev = expectedRevision + 1
	return f.rev, nil
}

func (f *fakeStore) Reset(_ context.Context, _ string, expectedRevision int64) (int64, error) {
	f.resetCalls++
	if f.resetErr != nil {
		return 0, f.resetErr
	}
	f.policy = internal.DefaultPolicy()
	f.rev = expectedRevision + 1
	return f.rev, nil
}

// TestDefaultPolicyMatchesLegacyCaliber pins the built-in default to the legacy
// runtime_policy request-group value: 300 seconds within [10, 600].
func TestDefaultPolicyMatchesLegacyCaliber(t *testing.T) {
	if api.KeyProviderPolicy != "provider.policy" {
		t.Fatalf("policy key = %q, want provider.policy", api.KeyProviderPolicy)
	}
	policy := DefaultPolicy()
	want := api.ProviderPolicy{UpstreamRequestTimeoutSeconds: 300, MaxErrorBodyKB: 64}
	if policy != want {
		t.Fatalf("default policy = %+v, want %+v", policy, want)
	}
	if policy != internal.DefaultPolicy() {
		t.Fatalf("facade default drifted from internal default")
	}
}

// TestProviderPolicyJSONShape pins the snake_case wire shape of the document.
func TestProviderPolicyJSONShape(t *testing.T) {
	encoded, err := json.Marshal(DefaultPolicy())
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	want := "{\"upstream_request_timeout_seconds\":300,\"max_error_body_kb\":64}"
	if string(encoded) != want {
		t.Fatalf("json = %s, want %s", encoded, want)
	}
	var decoded api.ProviderPolicy
	if err := json.Unmarshal([]byte(want), &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if decoded != DefaultPolicy() {
		t.Fatalf("round trip = %+v, want %+v", decoded, DefaultPolicy())
	}
}

// TestValidateBoundaries pins range validation: a zero leaf is absent and
// accepted, in-range leaves pass, and negative, below-floor or over-ceiling
// leaves are rejected with ErrInvalidPolicy.
func TestValidateBoundaries(t *testing.T) {
	cases := []struct {
		name    string
		policy  api.ProviderPolicy
		wantErr bool
	}{
		{"all zero is absent", api.ProviderPolicy{}, false},
		{"defaults are valid", internal.DefaultPolicy(), false},
		{"min", api.ProviderPolicy{UpstreamRequestTimeoutSeconds: 10}, false},
		{"max", api.ProviderPolicy{UpstreamRequestTimeoutSeconds: 600}, false},
		{"negative", api.ProviderPolicy{UpstreamRequestTimeoutSeconds: -1}, true},
		{"below floor", api.ProviderPolicy{UpstreamRequestTimeoutSeconds: 9}, true},
		{"over ceiling", api.ProviderPolicy{UpstreamRequestTimeoutSeconds: 601}, true},
		{"max_error_body_kb min", api.ProviderPolicy{MaxErrorBodyKB: 4}, false},
		{"max_error_body_kb max", api.ProviderPolicy{MaxErrorBodyKB: 1024}, false},
		{"max_error_body_kb below floor", api.ProviderPolicy{MaxErrorBodyKB: 3}, true},
		{"max_error_body_kb over ceiling", api.ProviderPolicy{MaxErrorBodyKB: 1025}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := internal.Validate(tc.policy)
			if tc.wantErr {
				if !errors.Is(err, api.ErrInvalidPolicy) {
					t.Fatalf("err = %v, want ErrInvalidPolicy", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
		})
	}
}

// TestNormalizeFallsBack proves an absent or out-of-range leaf falls back to
// the built-in default while a valid leaf keeps its configured value.
func TestNormalizeFallsBack(t *testing.T) {
	defaults := internal.DefaultPolicy()
	cases := []struct {
		name string
		in   api.ProviderPolicy
		want api.ProviderPolicy
	}{
		{"zero", api.ProviderPolicy{}, defaults},
		{"negative", api.ProviderPolicy{UpstreamRequestTimeoutSeconds: -5}, defaults},
		{"below floor", api.ProviderPolicy{UpstreamRequestTimeoutSeconds: 9}, defaults},
		{"over ceiling", api.ProviderPolicy{UpstreamRequestTimeoutSeconds: 601}, defaults},
		{"min kept", api.ProviderPolicy{UpstreamRequestTimeoutSeconds: 10}, api.ProviderPolicy{UpstreamRequestTimeoutSeconds: 10, MaxErrorBodyKB: 64}},
		{"configured kept", api.ProviderPolicy{UpstreamRequestTimeoutSeconds: 120, MaxErrorBodyKB: 128}, api.ProviderPolicy{UpstreamRequestTimeoutSeconds: 120, MaxErrorBodyKB: 128}},
		{"max kept", api.ProviderPolicy{UpstreamRequestTimeoutSeconds: 600}, api.ProviderPolicy{UpstreamRequestTimeoutSeconds: 600, MaxErrorBodyKB: 64}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := internal.Normalize(tc.in); got != tc.want {
				t.Fatalf("normalize(%+v) = %+v, want %+v", tc.in, got, tc.want)
			}
		})
	}
}

// TestUpstreamRequestTimeoutResolution proves the duration resolver uses the
// configured seconds and falls back to 300s for absent/out-of-range leaves.
func TestUpstreamRequestTimeoutResolution(t *testing.T) {
	cases := []struct {
		name   string
		policy api.ProviderPolicy
		want   time.Duration
	}{
		{"configured", api.ProviderPolicy{UpstreamRequestTimeoutSeconds: 120}, 120 * time.Second},
		{"min", api.ProviderPolicy{UpstreamRequestTimeoutSeconds: 10}, 10 * time.Second},
		{"max", api.ProviderPolicy{UpstreamRequestTimeoutSeconds: 600}, 600 * time.Second},
		{"absent", api.ProviderPolicy{}, 300 * time.Second},
		{"negative", api.ProviderPolicy{UpstreamRequestTimeoutSeconds: -1}, 300 * time.Second},
		{"over ceiling", api.ProviderPolicy{UpstreamRequestTimeoutSeconds: 601}, 300 * time.Second},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := internal.UpstreamRequestTimeout(tc.policy); got != tc.want {
				t.Fatalf("timeout(%+v) = %v, want %v", tc.policy, got, tc.want)
			}
		})
	}
}

// TestFacadeNilStoreServesDefaults proves the un-injected fallback behaves like
// the built-in default policy through the facade.
func TestFacadeNilStoreServesDefaults(t *testing.T) {
	facade, err := New(Deps{})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	ctx := context.Background()
	policy, revision, err := facade.Policy(ctx)
	if err != nil || revision != 0 {
		t.Fatalf("policy = (%+v, %d, %v)", policy, revision, err)
	}
	if policy != internal.DefaultPolicy() {
		t.Fatalf("policy = %+v, want defaults", policy)
	}
	if d, err := facade.UpstreamRequestTimeout(ctx); err != nil || d != 300*time.Second {
		t.Fatalf("timeout = (%v, %v), want 300s", d, err)
	}
	if _, err := facade.SavePolicy(ctx, "admin-1", policy, 0); !errors.Is(err, api.ErrPolicyStoreUnavailable) {
		t.Fatalf("save nil store = %v, want ErrPolicyStoreUnavailable", err)
	}
	if _, err := facade.ResetPolicy(ctx, "admin-1", 0); !errors.Is(err, api.ErrPolicyStoreUnavailable) {
		t.Fatalf("reset nil store = %v, want ErrPolicyStoreUnavailable", err)
	}
}

// TestFacadeSaveValidatesThenNormalizes proves an invalid document is refused
// before the store is touched and a partial valid document is normalized
// before it is persisted with the caller's actor and expected revision.
func TestFacadeSaveValidatesThenNormalizes(t *testing.T) {
	store := &fakeStore{rev: 3}
	facade, err := New(Deps{Store: store})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	ctx := context.Background()

	if _, err := facade.SavePolicy(ctx, "admin-1", api.ProviderPolicy{UpstreamRequestTimeoutSeconds: 5}, 3); !errors.Is(err, api.ErrInvalidPolicy) {
		t.Fatalf("invalid save = %v, want ErrInvalidPolicy", err)
	}
	if store.saveCalls != 0 {
		t.Fatalf("invalid policy reached the store")
	}

	rev, err := facade.SavePolicy(ctx, "admin-1", api.ProviderPolicy{}, 3)
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if rev != 4 || store.savedRev != 3 || store.savedActor != "admin-1" {
		t.Fatalf("rev=%d expected=%d actor=%q", rev, store.savedRev, store.savedActor)
	}
	if store.saved != internal.DefaultPolicy() {
		t.Fatalf("persisted = %+v, want defaults", store.saved)
	}
}

// TestFacadeEvaluatesStoredPolicy proves the facade evaluates the injected
// document, falls back to defaults on a load failure and normalizes an invalid
// stored document.
func TestFacadeEvaluatesStoredPolicy(t *testing.T) {
	ctx := context.Background()

	store := &fakeStore{policy: api.ProviderPolicy{UpstreamRequestTimeoutSeconds: 90}, rev: 7}
	facade, err := New(Deps{Store: store})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	policy, rev, err := facade.Policy(ctx)
	if err != nil || rev != 7 {
		t.Fatalf("policy = (%+v, %d, %v)", policy, rev, err)
	}
	if policy.UpstreamRequestTimeoutSeconds != 90 {
		t.Fatalf("policy = %+v, want 90", policy)
	}
	if d, err := facade.UpstreamRequestTimeout(ctx); err != nil || d != 90*time.Second {
		t.Fatalf("timeout = (%v, %v), want 90s", d, err)
	}

	store.loadErr = errors.New("store down")
	policy, rev, err = facade.Policy(ctx)
	if err != nil || rev != 0 || policy != internal.DefaultPolicy() {
		t.Fatalf("load failure policy = (%+v, %d, %v), want defaults at rev 0", policy, rev, err)
	}
	if d, err := facade.UpstreamRequestTimeout(ctx); err != nil || d != 300*time.Second {
		t.Fatalf("load failure timeout = (%v, %v), want 300s", d, err)
	}

	store.loadErr = nil
	store.policy = api.ProviderPolicy{UpstreamRequestTimeoutSeconds: 10000}
	if d, err := facade.UpstreamRequestTimeout(ctx); err != nil || d != 300*time.Second {
		t.Fatalf("out-of-range stored timeout = (%v, %v), want default 300s", d, err)
	}
}

// TestFacadeResetForwardsToStore proves reset restores through the injected
// store and reports its error unchanged.
func TestFacadeResetForwardsToStore(t *testing.T) {
	store := &fakeStore{policy: api.ProviderPolicy{UpstreamRequestTimeoutSeconds: 120}, rev: 2}
	facade, err := New(Deps{Store: store})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	rev, err := facade.ResetPolicy(context.Background(), "admin-1", 2)
	if err != nil || rev != 3 || store.resetCalls != 1 {
		t.Fatalf("reset = (%d, %v) calls=%d", rev, err, store.resetCalls)
	}
	policy, _, err := facade.Policy(context.Background())
	if err != nil || policy != internal.DefaultPolicy() {
		t.Fatalf("policy after reset = (%+v, %v), want defaults", policy, err)
	}
	store.resetErr = errors.New("reset failed")
	if _, err := facade.ResetPolicy(context.Background(), "admin-1", 3); err == nil {
		t.Fatal("reset error was swallowed")
	}
}

// TestFacadePassesThroughStoreCASConflict proves a CAS conflict from the
// injected store is forwarded unchanged (the store owns the revision error).
func TestFacadePassesThroughStoreCASConflict(t *testing.T) {
	conflict := errors.New("setting revision conflict")
	store := &fakeStore{rev: 5, saveErr: conflict}
	facade, err := New(Deps{Store: store})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if _, err := facade.SavePolicy(context.Background(), "admin-1", api.ProviderPolicy{UpstreamRequestTimeoutSeconds: 60}, 2); !errors.Is(err, conflict) {
		t.Fatalf("stale save err = %v, want store conflict unchanged", err)
	}
}
