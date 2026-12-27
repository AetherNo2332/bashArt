package http

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bashart/backend/capability/identity/api"
)

// policyAdminSpy is an in-memory administrator policy port: it records every
// call so the surface tests can prove which handler ran, with which actor and
// expected revision, and that refused requests never reached the capability.
type policyAdminSpy struct {
	policy   api.IdentityPolicy
	revision int64

	getCalls   int
	saveCalls  int
	resetCalls int

	getErr   error
	saveErr  error
	resetErr error

	lastSaveActor     string
	lastSavePolicy    api.IdentityPolicy
	lastSaveExpected  int64
	lastResetActor    string
	lastResetExpected int64
}

func (s *policyAdminSpy) GetPolicy(context.Context) (api.IdentityPolicy, int64, error) {
	s.getCalls++
	if s.getErr != nil {
		return api.IdentityPolicy{}, 0, s.getErr
	}
	return s.policy, s.revision, nil
}

func (s *policyAdminSpy) SavePolicy(_ context.Context, actorID string, policy api.IdentityPolicy, expectedRevision int64) (int64, error) {
	s.saveCalls++
	s.lastSaveActor, s.lastSavePolicy, s.lastSaveExpected = actorID, policy, expectedRevision
	if s.saveErr != nil {
		return 0, s.saveErr
	}
	s.policy = policy
	s.revision = expectedRevision + 1
	return s.revision, nil
}

func (s *policyAdminSpy) ResetPolicy(_ context.Context, actorID string, expectedRevision int64) (int64, error) {
	s.resetCalls++
	s.lastResetActor, s.lastResetExpected = actorID, expectedRevision
	if s.resetErr != nil {
		return 0, s.resetErr
	}
	s.policy = defaultIdentityPolicy()
	s.revision = expectedRevision + 1
	return s.revision, nil
}

func defaultIdentityPolicy() api.IdentityPolicy {
	return api.IdentityPolicy{
		RegisterPerHour:           api.DefaultRegisterPerHour,
		EmailCodePerHour:          api.DefaultEmailCodePerHour,
		LoginIPPerTenMinutes:      api.DefaultLoginIPPerTenMinutes,
		LoginAccountPerTenMinutes: api.DefaultLoginAccountPerTenMinutes,
	}
}

func newPolicyTestHandler(t *testing.T, policy api.IdentityPolicyAdmin, authorize func(context.Context, *http.Request) (string, error)) *Handler {
	t.Helper()
	handler, err := New(Deps{
		Auth: &fakeAuth{}, Issuer: fakeIssuer{}, Avatars: newFakeAvatars(),
		PublicSettings: &fakeSettings{settings: defaultPublicSettings()},
		Admin:          fakeAdmin{}, Policy: policy, Authorize: authorize,
	})
	if err != nil {
		t.Fatalf("new policy handler: %v", err)
	}
	return handler
}

func TestNew_RequiresPolicy(t *testing.T) {
	if _, err := New(Deps{
		Auth: &fakeAuth{}, Issuer: fakeIssuer{},
		PublicSettings: &fakeSettings{settings: defaultPublicSettings()},
		Admin:          fakeAdmin{}, Authorize: allowAdmin,
	}); err == nil {
		t.Fatal("missing Policy port accepted")
	}
}

func TestAdminPolicy_RequiresAuthenticationThenAdministrator(t *testing.T) {
	endpoints := []struct {
		method, target, body string
	}{
		{http.MethodGet, "/identity/admin/policy", ""},
		{http.MethodPut, "/identity/admin/policy", `{"policy":{"register_per_hour":30,"email_code_per_hour":60,"login_ip_per_ten_minutes":50,"login_account_per_ten_minutes":10},"expected_revision":0}`},
		{http.MethodPost, "/identity/admin/policy/reset", `{"expected_revision":0}`},
	}

	// Anonymous caller: no resolvable session, so 401 before the admin gate.
	anonSpy := &policyAdminSpy{}
	anonHandler := newPolicyTestHandler(t, anonSpy, allowAdmin)
	for _, ep := range endpoints {
		rec := request(t, anonHandler, ep.method, ep.target, ep.body, "")
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("anonymous %s %s status=%d want=401 body=%s", ep.method, ep.target, rec.Code, rec.Body)
		}
		if !strings.Contains(rec.Body.String(), "identity.unauthenticated") {
			t.Fatalf("anonymous %s %s code body=%s", ep.method, ep.target, rec.Body)
		}
	}
	if anonSpy.getCalls+anonSpy.saveCalls+anonSpy.resetCalls != 0 {
		t.Fatalf("anonymous request reached the policy port: %+v", anonSpy)
	}

	// Signed-in non-administrator: authentication passes, the admin gate denies.
	deny := func(context.Context, *http.Request) (string, error) { return "", api.ErrDenied }
	denySpy := &policyAdminSpy{}
	denyHandler := newPolicyTestHandler(t, denySpy, deny)
	for _, ep := range endpoints {
		rec := request(t, denyHandler, ep.method, ep.target, ep.body, "good")
		if rec.Code != http.StatusForbidden {
			t.Fatalf("non-admin %s %s status=%d want=403 body=%s", ep.method, ep.target, rec.Code, rec.Body)
		}
		if !strings.Contains(rec.Body.String(), "identity.denied") {
			t.Fatalf("non-admin %s %s code body=%s", ep.method, ep.target, rec.Body)
		}
	}
	if denySpy.getCalls+denySpy.saveCalls+denySpy.resetCalls != 0 {
		t.Fatalf("non-admin request reached the policy port: %+v", denySpy)
	}

	// Gate that resolves no actor id is refused as forbidden, never allowed.
	empty := func(context.Context, *http.Request) (string, error) { return "", nil }
	emptySpy := &policyAdminSpy{}
	emptyHandler := newPolicyTestHandler(t, emptySpy, empty)
	rec := request(t, emptyHandler, http.MethodGet, "/identity/admin/policy", "", "good")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("empty actor status=%d want=403 body=%s", rec.Code, rec.Body)
	}
	if emptySpy.getCalls != 0 {
		t.Fatalf("empty actor reached the policy port: %+v", emptySpy)
	}

	// Gate reporting an unauthenticated error stays 401 even after a session.
	unauth := func(context.Context, *http.Request) (string, error) { return "", api.ErrUnauthenticated }
	unauthSpy := &policyAdminSpy{}
	unauthHandler := newPolicyTestHandler(t, unauthSpy, unauth)
	rec = request(t, unauthHandler, http.MethodGet, "/identity/admin/policy", "", "good")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated gate status=%d want=401 body=%s", rec.Code, rec.Body)
	}
	if unauthSpy.getCalls != 0 {
		t.Fatalf("unauthenticated gate reached the policy port: %+v", unauthSpy)
	}
}

func TestAdminPolicy_GetDefaultAndExistingRow(t *testing.T) {
	// Missing row: the capability's default policy at revision 0, never 404.
	spy := &policyAdminSpy{policy: defaultIdentityPolicy(), revision: 0}
	handler := newPolicyTestHandler(t, spy, allowAdmin)
	rec := request(t, handler, http.MethodGet, "/identity/admin/policy", "", "good")
	if rec.Code != http.StatusOK {
		t.Fatalf("default GET status=%d body=%s", rec.Code, rec.Body)
	}
	body := decodeObject(t, rec.Body.Bytes())
	for _, key := range []string{"policy", "revision"} {
		if _, ok := body[key]; !ok {
			t.Fatalf("GET wire missing %q: %s", key, rec.Body)
		}
	}
	var envelope struct {
		Policy   map[string]int64 `json:"policy"`
		Revision int64            `json:"revision"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode GET body: %v", err)
	}
	if envelope.Revision != 0 {
		t.Fatalf("default revision=%d want=0", envelope.Revision)
	}
	wantPolicy := map[string]int64{
		"register_per_hour":             api.DefaultRegisterPerHour,
		"email_code_per_hour":           api.DefaultEmailCodePerHour,
		"login_ip_per_ten_minutes":      api.DefaultLoginIPPerTenMinutes,
		"login_account_per_ten_minutes": api.DefaultLoginAccountPerTenMinutes,
	}
	for key, want := range wantPolicy {
		if envelope.Policy[key] != want {
			t.Fatalf("default policy[%q]=%d want=%d (body=%s)", key, envelope.Policy[key], want, rec.Body)
		}
	}
	if spy.getCalls != 1 {
		t.Fatalf("getCalls=%d want=1", spy.getCalls)
	}

	// Existing row: the persisted values and revision are projected verbatim.
	spy.policy = api.IdentityPolicy{
		RegisterPerHour: 7, EmailCodePerHour: 8,
		LoginIPPerTenMinutes: 9, LoginAccountPerTenMinutes: 10,
	}
	spy.revision = 4
	rec = request(t, handler, http.MethodGet, "/identity/admin/policy", "", "good")
	if rec.Code != http.StatusOK {
		t.Fatalf("existing GET status=%d body=%s", rec.Code, rec.Body)
	}
	envelope = struct {
		Policy   map[string]int64 `json:"policy"`
		Revision int64            `json:"revision"`
	}{}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode GET body: %v", err)
	}
	if envelope.Revision != 4 || envelope.Policy["register_per_hour"] != 7 ||
		envelope.Policy["login_account_per_ten_minutes"] != 10 {
		t.Fatalf("existing GET body=%s", rec.Body)
	}
}

func TestAdminPolicy_PutSuccessConflictInvalid(t *testing.T) {
	validBody := `{"policy":{"register_per_hour":7,"email_code_per_hour":8,"login_ip_per_ten_minutes":9,"login_account_per_ten_minutes":10},"expected_revision":3}`

	// Success: the gate actor and expected revision reach SavePolicy, and the
	// response carries the new revision plus the persisted policy.
	spy := &policyAdminSpy{policy: defaultIdentityPolicy(), revision: 3}
	handler := newPolicyTestHandler(t, spy, allowAdmin)
	rec := request(t, handler, http.MethodPut, "/identity/admin/policy", validBody, "good")
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT success status=%d body=%s", rec.Code, rec.Body)
	}
	if spy.saveCalls != 1 || spy.lastSaveActor != "admin-1" || spy.lastSaveExpected != 3 {
		t.Fatalf("save args = calls %d actor %q expected %d", spy.saveCalls, spy.lastSaveActor, spy.lastSaveExpected)
	}
	wantPolicy := api.IdentityPolicy{RegisterPerHour: 7, EmailCodePerHour: 8, LoginIPPerTenMinutes: 9, LoginAccountPerTenMinutes: 10}
	if spy.lastSavePolicy != wantPolicy {
		t.Fatalf("saved policy = %+v want %+v", spy.lastSavePolicy, wantPolicy)
	}
	var envelope struct {
		Policy   map[string]int64 `json:"policy"`
		Revision int64            `json:"revision"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode PUT body: %v", err)
	}
	if envelope.Revision != 4 || envelope.Policy["register_per_hour"] != 7 {
		t.Fatalf("PUT response = %s", rec.Body)
	}

	// Invalid policy: 400 identity.invalid.
	spy.saveErr = api.ErrInvalid
	rec = request(t, handler, http.MethodPut, "/identity/admin/policy", validBody, "good")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "identity.invalid") {
		t.Fatalf("invalid PUT status=%d body=%s", rec.Code, rec.Body)
	}

	// Stale CAS: 409 identity.conflict.
	spy.saveErr = api.ErrConflict
	rec = request(t, handler, http.MethodPut, "/identity/admin/policy", validBody, "good")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "identity.conflict") {
		t.Fatalf("conflict PUT status=%d body=%s", rec.Code, rec.Body)
	}

	// Malformed JSON: 400 before persistence.
	spy.saveErr = nil
	before := spy.saveCalls
	rec = request(t, handler, http.MethodPut, "/identity/admin/policy", `{"policy":`, "good")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("malformed PUT status=%d body=%s", rec.Code, rec.Body)
	}
	if spy.saveCalls != before {
		t.Fatalf("malformed body reached SavePolicy: calls=%d", spy.saveCalls)
	}
}

func TestAdminPolicy_Reset(t *testing.T) {
	spy := &policyAdminSpy{
		policy:   api.IdentityPolicy{RegisterPerHour: 7, EmailCodePerHour: 8, LoginIPPerTenMinutes: 9, LoginAccountPerTenMinutes: 10},
		revision: 2,
	}
	handler := newPolicyTestHandler(t, spy, allowAdmin)

	// Explicit expected revision: reset forwards the actor and revision and
	// returns the default policy at the new revision.
	rec := request(t, handler, http.MethodPost, "/identity/admin/policy/reset", `{"expected_revision":2}`, "good")
	if rec.Code != http.StatusOK {
		t.Fatalf("reset status=%d body=%s", rec.Code, rec.Body)
	}
	if spy.resetCalls != 1 || spy.lastResetActor != "admin-1" || spy.lastResetExpected != 2 {
		t.Fatalf("reset args = calls %d actor %q expected %d", spy.resetCalls, spy.lastResetActor, spy.lastResetExpected)
	}
	var envelope struct {
		Policy   map[string]int64 `json:"policy"`
		Revision int64            `json:"revision"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode reset body: %v", err)
	}
	if envelope.Revision != 3 || envelope.Policy["register_per_hour"] != api.DefaultRegisterPerHour ||
		envelope.Policy["login_account_per_ten_minutes"] != api.DefaultLoginAccountPerTenMinutes {
		t.Fatalf("reset response = %s", rec.Body)
	}

	// Empty body: expected revision defaults to 0.
	rec = request(t, handler, http.MethodPost, "/identity/admin/policy/reset", "", "good")
	if rec.Code != http.StatusOK {
		t.Fatalf("empty reset status=%d body=%s", rec.Code, rec.Body)
	}
	if spy.lastResetExpected != 0 {
		t.Fatalf("empty reset expected=%d want=0", spy.lastResetExpected)
	}

	// Stale CAS: 409 identity.conflict.
	spy.resetErr = api.ErrConflict
	rec = request(t, handler, http.MethodPost, "/identity/admin/policy/reset", `{"expected_revision":1}`, "good")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "identity.conflict") {
		t.Fatalf("conflict reset status=%d body=%s", rec.Code, rec.Body)
	}
}

func TestAdminPolicy_MethodsAndBearerSession(t *testing.T) {
	spy := &policyAdminSpy{policy: defaultIdentityPolicy(), revision: 1}
	handler := newPolicyTestHandler(t, spy, allowAdmin)

	// Wrong methods are refused with the route's Allow header.
	cases := []struct {
		method, target, allow string
		want                  int
	}{
		{http.MethodDelete, "/identity/admin/policy", "GET, PUT", http.StatusMethodNotAllowed},
		{http.MethodPost, "/identity/admin/policy", "GET, PUT", http.StatusMethodNotAllowed},
		{http.MethodGet, "/identity/admin/policy/reset", "POST", http.StatusMethodNotAllowed},
		{http.MethodPut, "/identity/admin/policy/reset", "POST", http.StatusMethodNotAllowed},
	}
	for _, tc := range cases {
		rec := request(t, handler, tc.method, tc.target, "", "good")
		if rec.Code != tc.want || rec.Header().Get("Allow") != tc.allow {
			t.Fatalf("%s %s status=%d allow=%q body=%s", tc.method, tc.target, rec.Code, rec.Header().Get("Allow"), rec.Body)
		}
	}
	if spy.getCalls+spy.saveCalls+spy.resetCalls != 0 {
		t.Fatalf("wrong-method request reached the policy port: %+v", spy)
	}

	// Bearer authentication resolves the session without a cookie.
	req := httptest.NewRequest(http.MethodGet, "/identity/admin/policy", nil)
	req.Header.Set("Authorization", "Bearer good")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("bearer GET status=%d body=%s", rec.Code, rec.Body)
	}

	// Unknown path under the admin policy prefix is 404.
	rec = request(t, handler, http.MethodGet, "/identity/admin/policy/extra", "", "good")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown route status=%d body=%s", rec.Code, rec.Body)
	}
}
