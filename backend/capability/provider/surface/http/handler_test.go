package http

// Administrator provider-policy HTTP contract: GET/PUT on
// /provider/admin/policy and POST on /provider/admin/policy/reset. The tests pin
// the wire shape {"policy", "revision"}, the CAS conflict and validation
// mapping, the admin gate (403 before any port call), the unwired-port 503 and
// the forwarded actor.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bashart/backend/capability/provider/api"
	"bashart/backend/foundation/errclass"
)

type fakeProviderPolicyAdmin struct {
	policy   api.ProviderPolicy
	revision int64

	getCalls   int
	saveCalls  int
	resetCalls int

	getErr   error
	saveErr  error
	resetErr error

	lastSaveActor     string
	lastSavePolicy    api.ProviderPolicy
	lastSaveExpected  int64
	lastResetActor    string
	lastResetExpected int64
}

func (f *fakeProviderPolicyAdmin) GetPolicy(context.Context) (api.ProviderPolicy, int64, error) {
	f.getCalls++
	if f.getErr != nil {
		return api.ProviderPolicy{}, 0, f.getErr
	}
	return f.policy, f.revision, nil
}

func (f *fakeProviderPolicyAdmin) SavePolicy(_ context.Context, actorID string, policy api.ProviderPolicy, expectedRevision int64) (int64, error) {
	f.saveCalls++
	f.lastSaveActor, f.lastSavePolicy, f.lastSaveExpected = actorID, policy, expectedRevision
	if f.saveErr != nil {
		return 0, f.saveErr
	}
	f.policy = policy
	f.revision = expectedRevision + 1
	return f.revision, nil
}

func (f *fakeProviderPolicyAdmin) ResetPolicy(_ context.Context, actorID string, expectedRevision int64) (int64, error) {
	f.resetCalls++
	f.lastResetActor, f.lastResetExpected = actorID, expectedRevision
	if f.resetErr != nil {
		return 0, f.resetErr
	}
	f.policy = defaultProviderPolicy()
	f.revision = expectedRevision + 1
	return f.revision, nil
}

func (f *fakeProviderPolicyAdmin) calls() int {
	return f.getCalls + f.saveCalls + f.resetCalls
}

func defaultProviderPolicy() api.ProviderPolicy {
	return api.ProviderPolicy{UpstreamRequestTimeoutSeconds: api.DefaultUpstreamRequestTimeoutSeconds}
}

// newTestHandler builds the surface with the given policy port and admin gate.
func newTestHandler(t *testing.T, policy api.ProviderPolicyAdmin, actor string, actorErr error) *Handler {
	t.Helper()
	handler, err := New(Deps{
		Policy:     policy,
		AdminActor: func(*http.Request) (string, error) { return actor, actorErr },
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return handler
}

func serve(handler http.Handler, method, target, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

type errorEnvelope struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func decodeError(t *testing.T, rec *httptest.ResponseRecorder) errorEnvelope {
	t.Helper()
	var env errorEnvelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode error body %q: %v", rec.Body.String(), err)
	}
	return env
}

type policyEnvelope struct {
	Policy   api.ProviderPolicy `json:"policy"`
	Revision int64              `json:"revision"`
}

func decodePolicy(t *testing.T, rec *httptest.ResponseRecorder) policyEnvelope {
	t.Helper()
	var env policyEnvelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode policy body %q: %v", rec.Body.String(), err)
	}
	return env
}

// conflictErr mirrors the classified conflict the policysettings-backed store
// raises on a stale expected revision.
func conflictErr() error {
	return errclass.Wrap(errclass.ClassConflict, "policysettings.conflict", "setting revision conflict", errors.New("stale"))
}

func TestNew_RequiresAdminActor(t *testing.T) {
	if _, err := New(Deps{Policy: &fakeProviderPolicyAdmin{}}); err == nil {
		t.Fatal("nil AdminActor accepted")
	}
	// A nil policy port is a wiring gap that answers 503, not a construction
	// failure.
	if _, err := New(Deps{AdminActor: func(*http.Request) (string, error) { return "admin-1", nil }}); err != nil {
		t.Fatalf("nil Policy rejected at construction: %v", err)
	}
}

func TestProviderPolicy_Get(t *testing.T) {
	t.Run("missing row returns the built-in default at revision 0", func(t *testing.T) {
		spy := &fakeProviderPolicyAdmin{policy: defaultProviderPolicy()}
		rec := serve(newTestHandler(t, spy, "admin-1", nil), http.MethodGet, AdminPolicyRoute, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d want=200 body=%s", rec.Code, rec.Body.String())
		}
		env := decodePolicy(t, rec)
		if env.Revision != 0 {
			t.Fatalf("revision=%d want=0", env.Revision)
		}
		if env.Policy.UpstreamRequestTimeoutSeconds != api.DefaultUpstreamRequestTimeoutSeconds {
			t.Fatalf("timeout=%d want=%d", env.Policy.UpstreamRequestTimeoutSeconds, api.DefaultUpstreamRequestTimeoutSeconds)
		}
		if spy.getCalls != 1 {
			t.Fatalf("getCalls=%d want=1", spy.getCalls)
		}
	})

	t.Run("stored row projects the value and revision, trailing slash tolerated", func(t *testing.T) {
		spy := &fakeProviderPolicyAdmin{policy: api.ProviderPolicy{UpstreamRequestTimeoutSeconds: 45}, revision: 7}
		rec := serve(newTestHandler(t, spy, "admin-1", nil), http.MethodGet, AdminPolicyRoute+"/", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d want=200 body=%s", rec.Code, rec.Body.String())
		}
		env := decodePolicy(t, rec)
		if env.Revision != 7 || env.Policy.UpstreamRequestTimeoutSeconds != 45 {
			t.Fatalf("envelope=%+v want 45 at rev 7", env)
		}
	})

	t.Run("store failure is classified, not leaked", func(t *testing.T) {
		spy := &fakeProviderPolicyAdmin{getErr: errclass.Wrap(errclass.ClassUnavailable, "policysettings.unavailable", "store unavailable", nil)}
		rec := serve(newTestHandler(t, spy, "admin-1", nil), http.MethodGet, AdminPolicyRoute, "")
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("status=%d want=503 body=%s", rec.Code, rec.Body.String())
		}
		if env := decodeError(t, rec); env.Code != "provider.unavailable" {
			t.Fatalf("code=%q want=provider.unavailable", env.Code)
		}
	})
}

func TestProviderPolicy_Put(t *testing.T) {
	const body = `{"policy":{"upstream_request_timeout_seconds":120},"expected_revision":3}`

	t.Run("success returns the stored policy and the new revision", func(t *testing.T) {
		spy := &fakeProviderPolicyAdmin{policy: defaultProviderPolicy(), revision: 3}
		rec := serve(newTestHandler(t, spy, "admin-1", nil), http.MethodPut, AdminPolicyRoute, body)
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d want=200 body=%s", rec.Code, rec.Body.String())
		}
		if spy.saveCalls != 1 || spy.lastSaveActor != "admin-1" || spy.lastSaveExpected != 3 {
			t.Fatalf("save args = calls=%d actor=%q expected=%d", spy.saveCalls, spy.lastSaveActor, spy.lastSaveExpected)
		}
		if spy.lastSavePolicy.UpstreamRequestTimeoutSeconds != 120 {
			t.Fatalf("forwarded policy=%+v want 120", spy.lastSavePolicy)
		}
		env := decodePolicy(t, rec)
		if env.Revision != 4 || env.Policy.UpstreamRequestTimeoutSeconds != 120 {
			t.Fatalf("envelope=%+v want 120 at rev 4", env)
		}
	})

	t.Run("invalid policy is 400", func(t *testing.T) {
		spy := &fakeProviderPolicyAdmin{saveErr: errclass.Wrap(errclass.ClassInvalid, "provider.invalid_policy", "invalid policy", api.ErrInvalidPolicy)}
		rec := serve(newTestHandler(t, spy, "admin-1", nil), http.MethodPut, AdminPolicyRoute, body)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status=%d want=400 body=%s", rec.Code, rec.Body.String())
		}
		if env := decodeError(t, rec); env.Code != "provider.invalid_policy" {
			t.Fatalf("code=%q want=provider.invalid_policy", env.Code)
		}
	})

	t.Run("bare invalid-policy sentinel is 400", func(t *testing.T) {
		spy := &fakeProviderPolicyAdmin{saveErr: api.ErrInvalidPolicy}
		rec := serve(newTestHandler(t, spy, "admin-1", nil), http.MethodPut, AdminPolicyRoute, body)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status=%d want=400 body=%s", rec.Code, rec.Body.String())
		}
		if env := decodeError(t, rec); env.Code != "provider.invalid_policy" {
			t.Fatalf("code=%q want=provider.invalid_policy", env.Code)
		}
	})

	t.Run("stale CAS is 409", func(t *testing.T) {
		spy := &fakeProviderPolicyAdmin{saveErr: conflictErr()}
		rec := serve(newTestHandler(t, spy, "admin-1", nil), http.MethodPut, AdminPolicyRoute, body)
		if rec.Code != http.StatusConflict {
			t.Fatalf("status=%d want=409 body=%s", rec.Code, rec.Body.String())
		}
		if env := decodeError(t, rec); env.Code != "provider.revision_conflict" {
			t.Fatalf("code=%q want=provider.revision_conflict", env.Code)
		}
	})

	t.Run("malformed body is 400 before the port", func(t *testing.T) {
		cases := []string{
			`{`,
			"",
			`{"policy":{},"expected_revision":0} {}`,
			`{"policy":{},"expected_revision":0,"extra":1}`,
			`{"policy":{"upstream_request_timeout_seconds":"120"},"expected_revision":0}`,
		}
		for _, raw := range cases {
			spy := &fakeProviderPolicyAdmin{}
			rec := serve(newTestHandler(t, spy, "admin-1", nil), http.MethodPut, AdminPolicyRoute, raw)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("body %q status=%d want=400", raw, rec.Code)
			}
			if env := decodeError(t, rec); env.Code != "provider.body" {
				t.Fatalf("body %q code=%q want=provider.body", raw, env.Code)
			}
			if spy.calls() != 0 {
				t.Fatalf("body %q reached the policy port", raw)
			}
		}
	})
}

func TestProviderPolicy_Reset(t *testing.T) {
	t.Run("explicit expected revision restores the defaults", func(t *testing.T) {
		spy := &fakeProviderPolicyAdmin{policy: api.ProviderPolicy{UpstreamRequestTimeoutSeconds: 20}, revision: 2}
		rec := serve(newTestHandler(t, spy, "admin-1", nil), http.MethodPost, AdminPolicyResetRoute, `{"expected_revision":2}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d want=200 body=%s", rec.Code, rec.Body.String())
		}
		if spy.resetCalls != 1 || spy.lastResetActor != "admin-1" || spy.lastResetExpected != 2 {
			t.Fatalf("reset args = calls=%d actor=%q expected=%d", spy.resetCalls, spy.lastResetActor, spy.lastResetExpected)
		}
		env := decodePolicy(t, rec)
		if env.Revision != 3 || env.Policy.UpstreamRequestTimeoutSeconds != api.DefaultUpstreamRequestTimeoutSeconds {
			t.Fatalf("envelope=%+v want defaults at rev 3", env)
		}
	})

	t.Run("empty body defaults expected revision to 0", func(t *testing.T) {
		spy := &fakeProviderPolicyAdmin{policy: defaultProviderPolicy()}
		rec := serve(newTestHandler(t, spy, "admin-1", nil), http.MethodPost, AdminPolicyResetRoute, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d want=200 body=%s", rec.Code, rec.Body.String())
		}
		if spy.lastResetActor != "admin-1" || spy.lastResetExpected != 0 {
			t.Fatalf("reset args = actor=%q expected=%d", spy.lastResetActor, spy.lastResetExpected)
		}
	})

	t.Run("stale CAS is 409", func(t *testing.T) {
		spy := &fakeProviderPolicyAdmin{resetErr: conflictErr()}
		rec := serve(newTestHandler(t, spy, "admin-1", nil), http.MethodPost, AdminPolicyResetRoute, `{"expected_revision":1}`)
		if rec.Code != http.StatusConflict {
			t.Fatalf("status=%d want=409 body=%s", rec.Code, rec.Body.String())
		}
		if env := decodeError(t, rec); env.Code != "provider.revision_conflict" {
			t.Fatalf("code=%q want=provider.revision_conflict", env.Code)
		}
	})

	t.Run("malformed body is 400 before the port", func(t *testing.T) {
		spy := &fakeProviderPolicyAdmin{}
		rec := serve(newTestHandler(t, spy, "admin-1", nil), http.MethodPost, AdminPolicyResetRoute, `{"expected_revision":`)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status=%d want=400 body=%s", rec.Code, rec.Body.String())
		}
		if env := decodeError(t, rec); env.Code != "provider.body" {
			t.Fatalf("code=%q want=provider.body", env.Code)
		}
		if spy.calls() != 0 {
			t.Fatalf("malformed body reached the policy port")
		}
	})
}

func TestProviderPolicy_Forbidden(t *testing.T) {
	endpoints := []struct {
		method string
		target string
		body   string
	}{
		{http.MethodGet, AdminPolicyRoute, ""},
		{http.MethodPut, AdminPolicyRoute, `{"policy":{},"expected_revision":0}`},
		{http.MethodPost, AdminPolicyResetRoute, `{"expected_revision":0}`},
	}
	gates := []struct {
		name     string
		actor    string
		actorErr error
	}{
		{"gate error", "", errors.New("not an administrator")},
		{"blank actor", "   ", nil},
	}
	for _, gate := range gates {
		t.Run(gate.name, func(t *testing.T) {
			for _, ep := range endpoints {
				spy := &fakeProviderPolicyAdmin{}
				rec := serve(newTestHandler(t, spy, gate.actor, gate.actorErr), ep.method, ep.target, ep.body)
				if rec.Code != http.StatusForbidden {
					t.Fatalf("%s %s status=%d want=403 body=%s", ep.method, ep.target, rec.Code, rec.Body.String())
				}
				if env := decodeError(t, rec); env.Code != "provider.forbidden" {
					t.Fatalf("%s %s code=%q want=provider.forbidden", ep.method, ep.target, env.Code)
				}
				if spy.calls() != 0 {
					t.Fatalf("%s %s reached the policy port", ep.method, ep.target)
				}
			}
		})
	}
}

func TestProviderPolicy_MethodNotAllowed(t *testing.T) {
	cases := []struct {
		method string
		target string
		allow  string
	}{
		{http.MethodPost, AdminPolicyRoute, "GET, PUT"},
		{http.MethodDelete, AdminPolicyRoute, "GET, PUT"},
		{http.MethodGet, AdminPolicyResetRoute, "POST"},
		{http.MethodPut, AdminPolicyResetRoute, "POST"},
	}
	for _, tc := range cases {
		spy := &fakeProviderPolicyAdmin{}
		rec := serve(newTestHandler(t, spy, "admin-1", nil), tc.method, tc.target, "")
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s %s status=%d want=405 body=%s", tc.method, tc.target, rec.Code, rec.Body.String())
		}
		if allow := rec.Header().Get("Allow"); allow != tc.allow {
			t.Fatalf("%s %s Allow=%q want=%q", tc.method, tc.target, allow, tc.allow)
		}
		if env := decodeError(t, rec); env.Code != "provider.method" {
			t.Fatalf("%s %s code=%q want=provider.method", tc.method, tc.target, env.Code)
		}
		if spy.calls() != 0 {
			t.Fatalf("%s %s reached the policy port", tc.method, tc.target)
		}
	}
}

func TestProviderPolicy_UnknownRoute(t *testing.T) {
	targets := []string{
		"/provider/admin",
		"/provider/admin/policy/extra",
		"/provider/admin/policy/reset/extra",
		"/provider/other",
		"/",
	}
	for _, target := range targets {
		rec := serve(newTestHandler(t, &fakeProviderPolicyAdmin{}, "admin-1", nil), http.MethodGet, target, "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s status=%d want=404 body=%s", target, rec.Code, rec.Body.String())
		}
		if env := decodeError(t, rec); env.Code != "provider.route" {
			t.Fatalf("%s code=%q want=provider.route", target, env.Code)
		}
	}

	// The route table is resolved before the admin gate: an unknown path is 404
	// even for a caller the gate would reject.
	rec := serve(newTestHandler(t, &fakeProviderPolicyAdmin{}, "", errors.New("not an administrator")), http.MethodGet, "/provider/other", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown path status=%d want=404", rec.Code)
	}
}

func TestProviderPolicy_UnwiredFailsClosed(t *testing.T) {
	endpoints := []struct {
		method string
		target string
		body   string
	}{
		{http.MethodGet, AdminPolicyRoute, ""},
		{http.MethodPut, AdminPolicyRoute, `{"policy":{},"expected_revision":0}`},
		{http.MethodPost, AdminPolicyResetRoute, `{"expected_revision":0}`},
	}
	for _, ep := range endpoints {
		rec := serve(newTestHandler(t, nil, "admin-1", nil), ep.method, ep.target, ep.body)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s %s status=%d want=503 body=%s", ep.method, ep.target, rec.Code, rec.Body.String())
		}
		if env := decodeError(t, rec); env.Code != "provider.unavailable" {
			t.Fatalf("%s %s code=%q want=provider.unavailable", ep.method, ep.target, env.Code)
		}
	}

	// The admin gate still runs first: an unauthorized caller is 403, not 503.
	rec := serve(newTestHandler(t, nil, "", errors.New("not an administrator")), http.MethodGet, AdminPolicyRoute, "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("unauthorized with nil policy status=%d want=403", rec.Code)
	}
}

func TestProviderPolicy_ClassifiesErrors(t *testing.T) {
	const body = `{"policy":{"upstream_request_timeout_seconds":120},"expected_revision":0}`
	cases := []struct {
		name       string
		err        error
		status     int
		code       string
		leakMarker string
	}{
		{"invalid policy", api.ErrInvalidPolicy, http.StatusBadRequest, "provider.invalid_policy", ""},
		{"store unavailable sentinel", api.ErrPolicyStoreUnavailable, http.StatusServiceUnavailable, "provider.unavailable", ""},
		{"store unavailable class", errclass.Wrap(errclass.ClassUnavailable, "policysettings.unavailable", "store unavailable", nil), http.StatusServiceUnavailable, "provider.unavailable", ""},
		{"revision conflict", conflictErr(), http.StatusConflict, "provider.revision_conflict", ""},
		{"internal", errors.New("driver exploded"), http.StatusInternalServerError, "provider.internal", "driver exploded"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spy := &fakeProviderPolicyAdmin{saveErr: tc.err}
			rec := serve(newTestHandler(t, spy, "admin-1", nil), http.MethodPut, AdminPolicyRoute, body)
			if rec.Code != tc.status {
				t.Fatalf("status=%d want=%d body=%s", rec.Code, tc.status, rec.Body.String())
			}
			env := decodeError(t, rec)
			if env.Code != tc.code {
				t.Fatalf("code=%q want=%q", env.Code, tc.code)
			}
			if tc.leakMarker != "" && strings.Contains(env.Message, tc.leakMarker) {
				t.Fatalf("internal error detail leaked: %q", env.Message)
			}
		})
	}

	t.Run("read failure after save is classified", func(t *testing.T) {
		spy := &fakeProviderPolicyAdmin{getErr: errors.New("driver exploded")}
		rec := serve(newTestHandler(t, spy, "admin-1", nil), http.MethodPut, AdminPolicyRoute, body)
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status=%d want=500 body=%s", rec.Code, rec.Body.String())
		}
		if env := decodeError(t, rec); env.Code != "provider.internal" {
			t.Fatalf("code=%q want=provider.internal", env.Code)
		}
	})
}
