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

// overviewSpy records the totals call and serves a controlled projection or
// error, so the surface test proves the handler projects the DTO without
// adding policy of its own.
type overviewSpy struct {
	calls  int
	result api.UserOverviewTotals
	err    error
}

func (s *overviewSpy) UserOverviewTotals(_ context.Context) (api.UserOverviewTotals, error) {
	s.calls++
	return s.result, s.err
}

func newOverviewTestHandler(t *testing.T, spy *overviewSpy, authorize func(context.Context, *http.Request) (string, error)) *Handler {
	t.Helper()
	handler, err := New(Deps{
		Auth:           &fakeAuth{},
		Issuer:         fakeIssuer{},
		Avatars:        newFakeAvatars(),
		PublicSettings: &fakeSettings{settings: defaultPublicSettings()},
		Admin:          fakeAdmin{},
		Policy:         fakeIdentityPolicyAdmin{},
		Overview:       spy,
		Authorize:      authorize,
	})
	if err != nil {
		t.Fatalf("new handler: %v", err)
	}
	return handler
}

func TestAdminOverview_GetProjectsTotalsWireShape(t *testing.T) {
	spy := &overviewSpy{result: api.UserOverviewTotals{
		TotalUsers:    4,
		ActiveUsers:   3,
		DisabledUsers: 1,
		Admins:        2,
	}}
	handler := newOverviewTestHandler(t, spy, allowAdmin)

	rec := request(t, handler, http.MethodGet, "/identity/admin/overview", "", "")
	if rec.Code != http.StatusOK || spy.calls != 1 {
		t.Fatalf("status=%d calls=%d body=%s", rec.Code, spy.calls, rec.Body)
	}
	body := rec.Body.String()
	for _, key := range []string{"total_users", "active_users", "disabled_users", "admins"} {
		if !strings.Contains(body, `"`+key+`"`) {
			t.Fatalf("wire missing %q: %s", key, body)
		}
	}
	for _, leaked := range []string{"TotalUsers", "ActiveUsers", "DisabledUsers", "Admins"} {
		if strings.Contains(body, leaked) {
			t.Fatalf("wire leaked Go field name %q: %s", leaked, body)
		}
	}

	var decoded map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &decoded); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	want := map[string]float64{
		"total_users":    4,
		"active_users":   3,
		"disabled_users": 1,
		"admins":         2,
	}
	for key, v := range want {
		if decoded[key].(float64) != v {
			t.Fatalf("wire %s = %v, want %v", key, decoded[key], v)
		}
	}
}

func TestAdminOverview_EmptyTotalsServeZeros(t *testing.T) {
	spy := &overviewSpy{result: api.UserOverviewTotals{}}
	handler := newOverviewTestHandler(t, spy, allowAdmin)
	rec := request(t, handler, http.MethodGet, "/identity/admin/overview", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}
	for _, key := range []string{"total_users", "active_users", "disabled_users", "admins"} {
		if !strings.Contains(rec.Body.String(), `"`+key+`":0`) {
			t.Fatalf("empty zero missing %q: %s", key, rec.Body)
		}
	}
}

func TestAdminOverview_AuthorizationFailsClosed(t *testing.T) {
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
			spy := &overviewSpy{}
			handler := newOverviewTestHandler(t, spy, tc.authorize)
			rec := request(t, handler, http.MethodGet, "/identity/admin/overview", "", "")
			if rec.Code != tc.want {
				t.Fatalf("status=%d want=%d body=%s", rec.Code, tc.want, rec.Body)
			}
			if spy.calls != 0 {
				t.Fatal("refused request reached the overview reader")
			}
		})
	}
}

func TestAdminOverview_MethodNotAllowed(t *testing.T) {
	spy := &overviewSpy{}
	handler := newOverviewTestHandler(t, spy, allowAdmin)
	rec := request(t, handler, http.MethodPost, "/identity/admin/overview", "{}", "")
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}
	if rec.Header().Get("Allow") != "GET" {
		t.Fatalf("Allow=%q, want GET", rec.Header().Get("Allow"))
	}
	if spy.calls != 0 {
		t.Fatal("POST reached the overview reader")
	}
}

func TestAdminOverview_ReaderFailureIsUnavailable(t *testing.T) {
	spy := &overviewSpy{err: api.ErrUnavailable}
	handler := newOverviewTestHandler(t, spy, allowAdmin)
	rec := request(t, handler, http.MethodGet, "/identity/admin/overview", "", "")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}
}

// TestAdminOverview_UnwiredReaderIsUnavailable pins the wiring-gap posture:
// a nil overview reader answers 503 rather than fabricating an empty projection.
func TestAdminOverview_UnwiredReaderIsUnavailable(t *testing.T) {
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
	rec := request(t, handler, http.MethodGet, "/identity/admin/overview", "", "")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}
}
