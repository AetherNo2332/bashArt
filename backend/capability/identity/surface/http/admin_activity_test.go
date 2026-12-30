package http

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"bashart/backend/capability/identity/api"
)

// activitySpy records the metrics call and serves a controlled projection or
// error, so the surface test proves the handler projects the DTO without
// adding policy of its own.
type activitySpy struct {
	calls     int
	lastQuery api.UserActivityQuery
	result    api.UserActivityMetricsResult
	err       error
}

func (s *activitySpy) UserActivityMetrics(_ context.Context, query api.UserActivityQuery) (api.UserActivityMetricsResult, error) {
	s.calls++
	s.lastQuery = query
	return s.result, s.err
}

func newActivityTestHandler(t *testing.T, spy *activitySpy, authorize func(context.Context, *http.Request) (string, error)) *Handler {
	t.Helper()
	handler, err := New(Deps{
		Auth:           &fakeAuth{},
		Issuer:         fakeIssuer{},
		Avatars:        newFakeAvatars(),
		PublicSettings: &fakeSettings{settings: defaultPublicSettings()},
		Admin:          fakeAdmin{},
		Policy:         fakeIdentityPolicyAdmin{},
		Activity:       spy,
		Authorize:      authorize,
	})
	if err != nil {
		t.Fatalf("new handler: %v", err)
	}
	return handler
}

func TestAdminActivity_GetProjectsMetricsWireShape(t *testing.T) {
	bps := int64(10000)
	spy := &activitySpy{result: api.UserActivityMetricsResult{
		AsOf:       "2026-12-14",
		Scope:      api.ActivityScopeLoginActive,
		WindowDays: 30,
		DAU:        api.ActivityMetricPeriod{Current: 2, Previous: 1, Delta: 1, RateBPS: &bps},
		WAU:        api.ActivityMetricPeriod{Current: 2, Previous: 0},
		MAU:        api.ActivityMetricPeriod{Current: 2, Previous: 0},
		Trend:      []api.ActivityTrendDay{{Day: "2026-12-14", ActiveUsers: 2, Logins: 3}},
	}}
	handler := newActivityTestHandler(t, spy, allowAdmin)

	rec := request(t, handler, http.MethodGet, "/identity/admin/activity?days=30", "", "")
	if rec.Code != http.StatusOK || spy.calls != 1 {
		t.Fatalf("status=%d calls=%d body=%s", rec.Code, spy.calls, rec.Body)
	}
	if spy.lastQuery.TrendDays != 30 {
		t.Fatalf("query = %+v", spy.lastQuery)
	}
	body := rec.Body.String()
	for _, key := range []string{"as_of", "scope", "window_days", "dau", "wau", "mau", "trend"} {
		if !strings.Contains(body, `"`+key+`"`) {
			t.Fatalf("wire missing %q: %s", key, body)
		}
	}
	for _, key := range []string{"current", "previous", "delta", "rate_bps", "day", "active_users", "logins"} {
		if !strings.Contains(body, `"`+key+`"`) {
			t.Fatalf("wire missing nested %q: %s", key, body)
		}
	}
	for _, leaked := range []string{"Current", "Previous", "ActiveUsers", "WindowDays", "RateBPS"} {
		if strings.Contains(body, leaked) {
			t.Fatalf("wire leaked Go field name %q: %s", leaked, body)
		}
	}

	var decoded map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &decoded); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	dau := decoded["dau"].(map[string]any)
	if dau["current"].(float64) != 2 || dau["previous"].(float64) != 1 || dau["delta"].(float64) != 1 {
		t.Fatalf("dau wire = %+v", dau)
	}
	trend := decoded["trend"].([]any)
	if len(trend) != 1 || trend[0].(map[string]any)["active_users"].(float64) != 2 {
		t.Fatalf("trend wire = %+v", trend)
	}
}

func TestAdminActivity_EmptyLedgerServesZeros(t *testing.T) {
	spy := &activitySpy{result: api.UserActivityMetricsResult{
		AsOf: "2026-12-14", Scope: api.ActivityScopeLoginActive, WindowDays: 30,
		Trend: []api.ActivityTrendDay{{Day: "2026-12-14"}},
	}}
	handler := newActivityTestHandler(t, spy, allowAdmin)
	rec := request(t, handler, http.MethodGet, "/identity/admin/activity", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), `"current":0`) {
		t.Fatalf("empty zeros missing: %s", rec.Body)
	}
}

func TestAdminActivity_AuthorizationFailsClosed(t *testing.T) {
	authorizers := []struct {
		name      string
		authorize func(context.Context, *http.Request) (string, error)
		want      int
	}{
		{"unauthenticated", func(context.Context, *http.Request) (string, error) {
			return "", fmt.Errorf("%w: no session", api.ErrUnauthenticated)
		}, http.StatusUnauthorized},
		{"denied", func(context.Context, *http.Request) (string, error) {
			return "", fmt.Errorf("%w: not an administrator", api.ErrDenied)
		}, http.StatusForbidden},
		{"gate resolves no actor", func(context.Context, *http.Request) (string, error) {
			return "", nil
		}, http.StatusForbidden},
	}
	for _, tc := range authorizers {
		t.Run(tc.name, func(t *testing.T) {
			spy := &activitySpy{}
			handler := newActivityTestHandler(t, spy, tc.authorize)
			rec := request(t, handler, http.MethodGet, "/identity/admin/activity", "", "")
			if rec.Code != tc.want {
				t.Fatalf("status=%d want=%d body=%s", rec.Code, tc.want, rec.Body)
			}
			if spy.calls != 0 {
				t.Fatal("refused request reached the activity reader")
			}
		})
	}
}

func TestAdminActivity_MethodNotAllowed(t *testing.T) {
	spy := &activitySpy{}
	handler := newActivityTestHandler(t, spy, allowAdmin)
	rec := request(t, handler, http.MethodPost, "/identity/admin/activity", "{}", "")
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}
	if rec.Header().Get("Allow") != "GET" {
		t.Fatalf("Allow=%q, want GET", rec.Header().Get("Allow"))
	}
	if spy.calls != 0 {
		t.Fatal("POST reached the activity reader")
	}
}

func TestAdminActivity_InvalidDaysAreBadRequest(t *testing.T) {
	cases := []string{"days=abc", "days=91", "days=0"}
	for _, raw := range cases {
		spy := &activitySpy{}
		handler := newActivityTestHandler(t, spy, allowAdmin)
		// days=0 defaults to 30 at the module, so it is a 200, not a 400.
		want := http.StatusBadRequest
		if raw == "days=0" {
			want = http.StatusOK
		}
		rec := request(t, handler, http.MethodGet, "/identity/admin/activity?"+raw, "", "")
		if rec.Code != want {
			t.Fatalf("%s status=%d want=%d body=%s", raw, rec.Code, want, rec.Body)
		}
	}
}

func TestAdminActivity_ReaderFailureIsUnavailable(t *testing.T) {
	spy := &activitySpy{err: api.ErrUnavailable}
	handler := newActivityTestHandler(t, spy, allowAdmin)
	rec := request(t, handler, http.MethodGet, "/identity/admin/activity", "", "")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}
}

// TestAdminActivity_UnwiredReaderIsUnavailable pins the wiring-gap posture:
// a nil activity reader answers 503 rather than fabricating an empty projection.
func TestAdminActivity_UnwiredReaderIsUnavailable(t *testing.T) {
	handler, err := New(Deps{
		Auth:           &fakeAuth{},
		Issuer:         fakeIssuer{},
		Avatars:        newFakeAvatars(),
		PublicSettings: &fakeSettings{settings: defaultPublicSettings()},
		Admin:          fakeAdmin{},
		Policy:         fakeIdentityPolicyAdmin{},
		Authorize:      allowAdmin,
	})
	if err != nil {
		t.Fatalf("new handler: %v", err)
	}
	rec := request(t, handler, http.MethodGet, "/identity/admin/activity", "", "")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}
}
