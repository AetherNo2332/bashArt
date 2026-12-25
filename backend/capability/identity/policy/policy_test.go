package policy

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"bashart/backend/capability/identity/api"
	"bashart/backend/capability/identity/policy/internal"
)

type fakeStore struct {
	policy        api.IdentityPolicy
	revision      int64
	loadErr       error
	saveErr       error
	resetErr      error
	saveCalls     int
	resetCalls    int
	saved         api.IdentityPolicy
	savedActor    string
	savedRevision int64
	resetActor    string
	resetRevision int64
}

func (f *fakeStore) Load(context.Context) (api.IdentityPolicy, int64, error) {
	if f.loadErr != nil {
		return api.IdentityPolicy{}, 0, f.loadErr
	}
	return f.policy, f.revision, nil
}

func (f *fakeStore) Save(_ context.Context, actorID string, policy api.IdentityPolicy, expectedRevision int64) (int64, error) {
	f.saveCalls++
	f.savedActor = actorID
	f.savedRevision = expectedRevision
	if f.saveErr != nil {
		return 0, f.saveErr
	}
	f.saved = policy
	f.policy = policy
	f.revision = expectedRevision + 1
	return f.revision, nil
}

func (f *fakeStore) Reset(_ context.Context, actorID string, expectedRevision int64) (int64, error) {
	f.resetCalls++
	f.resetActor = actorID
	f.resetRevision = expectedRevision
	if f.resetErr != nil {
		return 0, f.resetErr
	}
	f.policy = DefaultPolicy()
	f.revision = expectedRevision + 1
	return f.revision, nil
}

// TestDefaultPolicyMatchesLegacyDefaults pins the built-in defaults to the
// legacy runtime_policy request group: 30 registrations/hour, 60 email codes/
// hour, 50 logins/IP/10m and 10 logins/(IP+account)/10m. It also pins the
// snake_case JSON contract of the single policy document.
func TestDefaultPolicyMatchesLegacyDefaults(t *testing.T) {
	got := DefaultPolicy()
	want := api.IdentityPolicy{
		RegisterPerHour:           30,
		EmailCodePerHour:          60,
		LoginIPPerTenMinutes:      50,
		LoginAccountPerTenMinutes: 10,
	}
	if got != want {
		t.Fatalf("default policy = %+v, want %+v", got, want)
	}
	if got.RegisterPerHour != api.DefaultRegisterPerHour ||
		got.EmailCodePerHour != api.DefaultEmailCodePerHour ||
		got.LoginIPPerTenMinutes != api.DefaultLoginIPPerTenMinutes ||
		got.LoginAccountPerTenMinutes != api.DefaultLoginAccountPerTenMinutes {
		t.Fatalf("default policy %+v disagrees with api defaults", got)
	}

	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal default policy: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal default policy: %v", err)
	}
	if len(decoded) != 4 {
		t.Fatalf("json fields = %d, want 4: %s", len(decoded), raw)
	}
	for _, key := range []string{
		"register_per_hour",
		"email_code_per_hour",
		"login_ip_per_ten_minutes",
		"login_account_per_ten_minutes",
	} {
		if _, ok := decoded[key]; !ok {
			t.Fatalf("json document missing %q: %s", key, raw)
		}
	}
	if api.KeyIdentityPolicy != "identity.policy" {
		t.Fatalf("KeyIdentityPolicy = %q, want identity.policy", api.KeyIdentityPolicy)
	}
}

// TestValidateBoundaries pins the inclusive [1, 999999] range for every leaf.
func TestValidateBoundaries(t *testing.T) {
	cases := []struct {
		name   string
		policy api.IdentityPolicy
		wantOK bool
	}{
		{"defaults", DefaultPolicy(), true},
		{"minimum", api.IdentityPolicy{RegisterPerHour: 1, EmailCodePerHour: 1, LoginIPPerTenMinutes: 1, LoginAccountPerTenMinutes: 1}, true},
		{"maximum", api.IdentityPolicy{RegisterPerHour: 999999, EmailCodePerHour: 999999, LoginIPPerTenMinutes: 999999, LoginAccountPerTenMinutes: 999999}, true},
		{"register zero", api.IdentityPolicy{RegisterPerHour: 0, EmailCodePerHour: 1, LoginIPPerTenMinutes: 1, LoginAccountPerTenMinutes: 1}, false},
		{"register negative", api.IdentityPolicy{RegisterPerHour: -1, EmailCodePerHour: 1, LoginIPPerTenMinutes: 1, LoginAccountPerTenMinutes: 1}, false},
		{"register above max", api.IdentityPolicy{RegisterPerHour: 1000000, EmailCodePerHour: 1, LoginIPPerTenMinutes: 1, LoginAccountPerTenMinutes: 1}, false},
		{"email code zero", api.IdentityPolicy{RegisterPerHour: 1, EmailCodePerHour: 0, LoginIPPerTenMinutes: 1, LoginAccountPerTenMinutes: 1}, false},
		{"email code above max", api.IdentityPolicy{RegisterPerHour: 1, EmailCodePerHour: 1000000, LoginIPPerTenMinutes: 1, LoginAccountPerTenMinutes: 1}, false},
		{"login ip zero", api.IdentityPolicy{RegisterPerHour: 1, EmailCodePerHour: 1, LoginIPPerTenMinutes: 0, LoginAccountPerTenMinutes: 1}, false},
		{"login ip above max", api.IdentityPolicy{RegisterPerHour: 1, EmailCodePerHour: 1, LoginIPPerTenMinutes: 1000000, LoginAccountPerTenMinutes: 1}, false},
		{"login account negative", api.IdentityPolicy{RegisterPerHour: 1, EmailCodePerHour: 1, LoginIPPerTenMinutes: 1, LoginAccountPerTenMinutes: -1}, false},
		{"login account above max", api.IdentityPolicy{RegisterPerHour: 1, EmailCodePerHour: 1, LoginIPPerTenMinutes: 1, LoginAccountPerTenMinutes: 1000000}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := internal.Validate(tc.policy)
			if tc.wantOK && err != nil {
				t.Fatalf("Validate(%+v) = %v, want nil", tc.policy, err)
			}
			if !tc.wantOK && !errors.Is(err, api.ErrInvalid) {
				t.Fatalf("Validate(%+v) = %v, want ErrInvalid", tc.policy, err)
			}
		})
	}
}

func TestFacadeNilStoreServesDefault(t *testing.T) {
	facade, err := New(Deps{})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	got, revision, err := facade.Policy(context.Background())
	if err != nil || revision != 0 {
		t.Fatalf("policy = (%+v, %d, %v), want default at revision 0", got, revision, err)
	}
	if got != DefaultPolicy() {
		t.Fatalf("policy = %+v, want default", got)
	}
	if _, err := facade.SavePolicy(context.Background(), "admin", DefaultPolicy(), 0); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("save without store = %v, want ErrUnavailable", err)
	}
	if _, err := facade.ResetPolicy(context.Background(), "admin", 0); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("reset without store = %v, want ErrUnavailable", err)
	}
}

func TestFacadeReadsAndNormalizesStorePolicy(t *testing.T) {
	store := &fakeStore{
		policy: api.IdentityPolicy{
			RegisterPerHour:           5,
			EmailCodePerHour:          0,
			LoginIPPerTenMinutes:      -2,
			LoginAccountPerTenMinutes: 7,
		},
		revision: 4,
	}
	facade, err := New(Deps{Store: store})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	got, revision, err := facade.Policy(context.Background())
	if err != nil {
		t.Fatalf("policy: %v", err)
	}
	want := api.IdentityPolicy{RegisterPerHour: 5, EmailCodePerHour: 60, LoginIPPerTenMinutes: 50, LoginAccountPerTenMinutes: 7}
	if got != want || revision != 4 {
		t.Fatalf("policy = (%+v, %d), want (%+v, 4)", got, revision, want)
	}
}

func TestFacadeStoreLoadFailureFallsBackToDefault(t *testing.T) {
	store := &fakeStore{loadErr: errors.New("settings down")}
	facade, err := New(Deps{Store: store})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	got, revision, err := facade.Policy(context.Background())
	if err != nil || revision != 0 || got != DefaultPolicy() {
		t.Fatalf("policy = (%+v, %d, %v), want default at revision 0", got, revision, err)
	}
}

func TestSavePolicyValidatesBeforeNormalize(t *testing.T) {
	store := &fakeStore{}
	facade, err := New(Deps{Store: store})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if _, err := facade.SavePolicy(context.Background(), "admin", api.IdentityPolicy{}, 0); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("save zero policy = %v, want ErrInvalid", err)
	}
	if store.saveCalls != 0 {
		t.Fatalf("invalid policy reached the store (%d save calls)", store.saveCalls)
	}

	input := api.IdentityPolicy{
		RegisterPerHour:           1,
		EmailCodePerHour:          999999,
		LoginIPPerTenMinutes:      50,
		LoginAccountPerTenMinutes: 10,
	}
	revision, err := facade.SavePolicy(context.Background(), "admin-1", input, 3)
	if err != nil || revision != 4 {
		t.Fatalf("save = (%d, %v), want revision 4", revision, err)
	}
	if store.saveCalls != 1 || store.savedActor != "admin-1" || store.savedRevision != 3 {
		t.Fatalf("store save args = calls %d actor %q revision %d", store.saveCalls, store.savedActor, store.savedRevision)
	}
	if store.saved != input {
		t.Fatalf("saved policy = %+v, want %+v", store.saved, input)
	}

	saveErr := errors.New("cas conflict")
	store.saveErr = saveErr
	if _, err := facade.SavePolicy(context.Background(), "admin-1", input, 4); !errors.Is(err, saveErr) {
		t.Fatalf("store save error = %v, want %v", err, saveErr)
	}
}

func TestResetPolicyForwardsUnderCAS(t *testing.T) {
	store := &fakeStore{revision: 2}
	facade, err := New(Deps{Store: store})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	revision, err := facade.ResetPolicy(context.Background(), "admin-2", 2)
	if err != nil || revision != 3 {
		t.Fatalf("reset = (%d, %v), want revision 3", revision, err)
	}
	if store.resetCalls != 1 || store.resetActor != "admin-2" || store.resetRevision != 2 {
		t.Fatalf("store reset args = calls %d actor %q revision %d", store.resetCalls, store.resetActor, store.resetRevision)
	}

	resetErr := errors.New("cas conflict")
	store.resetErr = resetErr
	if _, err := facade.ResetPolicy(context.Background(), "admin-2", 3); !errors.Is(err, resetErr) {
		t.Fatalf("store reset error = %v, want %v", err, resetErr)
	}
}
