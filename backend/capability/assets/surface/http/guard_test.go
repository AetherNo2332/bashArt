package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"bashart/backend/capability/assets/api"
)

type fakeQuota struct {
	status api.QuotaStatus
	err    error
	calls  int
}

func (f *fakeQuota) Status(_ context.Context, userID string) (api.QuotaStatus, error) {
	f.calls++
	if f.err != nil {
		return api.QuotaStatus{}, f.err
	}
	status := f.status
	status.UserID = userID
	return status, nil
}

func newGuard(t *testing.T, quota *fakeQuota) *Guard {
	t.Helper()
	guard, err := NewGuard(GuardDeps{
		Quota: quota,
		UserID: func(r *http.Request) (string, bool) {
			user := r.Header.Get("X-User-ID")
			return user, user != ""
		},
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return guard
}

// emptyRouteRequest builds exactly the request the old guard exempted: no path,
// no pattern, no route. Nothing but the method and the quota may decide.
func emptyRouteRequest(method string) *http.Request {
	req := &http.Request{
		Method: method,
		URL:    &url.URL{},
		Header: http.Header{"X-User-Id": []string{"u1"}},
	}
	return req
}

func TestNewGuard_RequiresQuotaAndUserResolver(t *testing.T) {
	if _, err := NewGuard(GuardDeps{}); err == nil {
		t.Fatal("empty Deps accepted")
	}
	if _, err := NewGuard(GuardDeps{Quota: &fakeQuota{}}); err == nil {
		t.Fatal("missing user resolver accepted")
	}
}

// Hard behaviour 1: an unmatched write is still refused after the grace window.
func TestGuard_RejectsEmptyRouteWriteWhenGraceExpired(t *testing.T) {
	quota := &fakeQuota{status: api.QuotaStatus{OverLimit: true, GraceExpired: true}}
	guard := newGuard(t, quota)
	called := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true })
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch} {
		t.Run(method, func(t *testing.T) {
			called = false
			rec := httptest.NewRecorder()
			guard.Wrap(next).ServeHTTP(rec, emptyRouteRequest(method))
			if rec.Code != StatusInsufficientStorage {
				t.Fatalf("status = %d, want %d", rec.Code, StatusInsufficientStorage)
			}
			if called {
				t.Fatal("handler reached: the empty route was exempted")
			}
		})
	}
}

// DELETE is the explicit exception: an account over its grant must still be able
// to free storage, so the guard never consults the quota or blocks the request.
func TestGuard_AllowsDeleteWhenGraceExpired(t *testing.T) {
	quota := &fakeQuota{status: api.QuotaStatus{OverLimit: true, GraceExpired: true}}
	guard := newGuard(t, quota)
	called := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true })
	rec := httptest.NewRecorder()
	guard.Wrap(next).ServeHTTP(rec, emptyRouteRequest(http.MethodDelete))
	if !called || rec.Code != http.StatusOK {
		t.Fatalf("DELETE blocked after the grace window: called=%v status=%d", called, rec.Code)
	}
	if quota.calls != 0 {
		t.Fatalf("DELETE consulted the quota %d times", quota.calls)
	}
}

func TestGuard_AllowsEmptyRouteWriteInsideGraceOrUnderLimit(t *testing.T) {
	cases := []struct {
		name   string
		status api.QuotaStatus
	}{
		{name: "inside_grace", status: api.QuotaStatus{OverLimit: true, GraceExpired: false}},
		{name: "under_limit", status: api.QuotaStatus{OverLimit: false, GraceExpired: false}},
		{name: "stale_grace_flag_without_over_limit", status: api.QuotaStatus{OverLimit: false, GraceExpired: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			guard := newGuard(t, &fakeQuota{status: tc.status})
			called := false
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true })
			rec := httptest.NewRecorder()
			guard.Wrap(next).ServeHTTP(rec, emptyRouteRequest(http.MethodPost))
			if !called || rec.Code != http.StatusOK {
				t.Fatalf("write blocked inside grace: called=%v status=%d", called, rec.Code)
			}
		})
	}
}

// The historical shape: a mux that does not match the path used to hand the
// request to the guard with an empty route and get a free pass.
func TestGuard_RejectsWriteThatMatchesNoRoute(t *testing.T) {
	quota := &fakeQuota{status: api.QuotaStatus{OverLimit: true, GraceExpired: true}}
	guard := newGuard(t, quota)
	mux := http.NewServeMux()
	mux.HandleFunc("/assets/upload", func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("unmatched request reached a route handler")
	})
	rec := httptest.NewRecorder()
	guard.Wrap(mux).ServeHTTP(rec, emptyRouteRequest(http.MethodPost))
	if rec.Code != StatusInsufficientStorage {
		t.Fatalf("status = %d, want %d", rec.Code, StatusInsufficientStorage)
	}
	if quota.calls != 1 {
		t.Fatalf("quota checks = %d, want 1: the unmatched request skipped the guard", quota.calls)
	}
}

func TestGuard_ReadOnlyMethodsAlwaysPass(t *testing.T) {
	quota := &fakeQuota{status: api.QuotaStatus{OverLimit: true, GraceExpired: true}}
	guard := newGuard(t, quota)
	for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodOptions} {
		t.Run(method, func(t *testing.T) {
			called := false
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true })
			rec := httptest.NewRecorder()
			guard.Wrap(next).ServeHTTP(rec, emptyRouteRequest(method))
			if !called {
				t.Fatalf("%s was blocked", method)
			}
			if quota.calls != 0 {
				t.Fatalf("%s consulted the quota", method)
			}
		})
	}
}

func TestGuard_RequiresAnAuthenticatedUserForWrites(t *testing.T) {
	guard := newGuard(t, &fakeQuota{})
	req := emptyRouteRequest(http.MethodPost)
	req.Header.Del("X-User-Id")
	rec := httptest.NewRecorder()
	guard.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("anonymous write reached the handler")
	})).ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

func TestGuard_FailsClosedWhenQuotaIsUnavailable(t *testing.T) {
	guard := newGuard(t, &fakeQuota{err: errors.New("db down")})
	rec := httptest.NewRecorder()
	guard.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("write passed while the quota was unknown")
	})).ServeHTTP(rec, emptyRouteRequest(http.MethodPost))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	if body["code"] != "assets.quota_unavailable" {
		t.Fatalf("body = %v", body)
	}
}

// TestWriteClassified_MapsTheCapabilityErrors pins the public wire contract:
// each sentinel keeps its status and code, whether passed directly or wrapped.
// The offload-budget refusal is the assets-local ClassQuotaExceeded case and
// maps to 507; the injected quota port failing closed maps to 503. The account
// quota ledger itself lives in storagequota.
func TestWriteClassified_MapsTheCapabilityErrors(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"invalid input", api.ErrInvalidInput, http.StatusBadRequest, "assets.invalid_input"},
		{"not found", api.ErrNotFound, http.StatusNotFound, "assets.not_found"},
		{"referenced", api.ErrReferenced, http.StatusConflict, "assets.referenced"},
		{"offload budget exceeded", api.ErrOffloadBudgetExceeded, StatusInsufficientStorage, "assets.offload_budget_exceeded"},
		{"quota unavailable", api.ErrQuotaUnavailable, http.StatusServiceUnavailable, "assets.quota_unavailable"},
		{"too many sessions", api.ErrTooManySessions, http.StatusTooManyRequests, "assets.too_many_sessions"},
		{"store unavailable", api.ErrStoreUnavailable, http.StatusServiceUnavailable, "assets.unavailable"},
		{"policy revision conflict", api.ErrRevisionConflict, http.StatusConflict, "assets.revision_conflict"},
		{"invalid assets policy", api.ErrInvalidPolicy, http.StatusBadRequest, "assets.invalid_policy"},
	}
	for _, tc := range cases {
		for _, variant := range []struct {
			name string
			err  error
		}{
			{"direct", tc.err},
			{"wrapped", fmt.Errorf("assets: %w: detail", tc.err)},
			{"joined", errors.Join(tc.err, errors.New("detail"))},
		} {
			t.Run(tc.name+"/"+variant.name, func(t *testing.T) {
				rec := httptest.NewRecorder()
				WriteClassified(rec, variant.err)
				if rec.Code != tc.status {
					t.Fatalf("%v mapped to %d, want %d", variant.err, rec.Code, tc.status)
				}
				var body map[string]string
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
					t.Fatalf("body is not JSON: %v", err)
				}
				if body["code"] != tc.code {
					t.Fatalf("code = %q, want %q (body=%v)", body["code"], tc.code, body)
				}
			})
		}
	}
}

// A joined sentinel keeps the capability's stable wire code: the classified
// sentinel supplies "assets.invalid_input" through errclass.Code, so joining a
// detail error does not collapse the wire code to the fallback.
func TestWriteClassified_InvalidInputCarriesAStableCode(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteClassified(rec, errors.Join(api.ErrInvalidInput, errors.New("total_size must be positive")))
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	if body["code"] != "assets.invalid_input" {
		t.Fatalf("code = %q, want assets.invalid_input (body=%v)", body["code"], body)
	}
}
