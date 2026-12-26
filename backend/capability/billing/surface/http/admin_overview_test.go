package http

import (
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bashart/backend/capability/billing/api"
)

// newOverviewHandler wires the shared fakes behind a handler whose overview port
// is the given spy. The other admin read ports stay on their default fakes.
func newOverviewHandler(t *testing.T, overview *fakeAdminOverview) *Handler {
	t.Helper()
	handler := newHandler(t, &fakeWallet{}, &fakeOrders{})
	handler.overviewReader = overview
	return handler
}

// TestBillingHTTP_AdminOverviewRoute pins the GET /billing/admin/overview
// projection: administrator-only, forwards the read to the OverviewReader once,
// and emits the snake_case available balance field as a whole microcredit number.
func TestBillingHTTP_AdminOverviewRoute(t *testing.T) {
	overview := &fakeAdminOverview{total: big.NewInt(680)}
	handler := newOverviewHandler(t, overview)

	rec := serve(handler, adminRequest(http.MethodGet, "/billing/admin/overview", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("overview status = %d body=%s", rec.Code, rec.Body.String())
	}
	if overview.calls != 1 {
		t.Fatalf("overview port calls = %d, want 1", overview.calls)
	}
	var body struct {
		AvailableMicrocredits int64 `json:"available_microcredits"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response %s: %v", rec.Body.String(), err)
	}
	if body.AvailableMicrocredits != 680 {
		t.Fatalf("available_microcredits = %d, want 680", body.AvailableMicrocredits)
	}
	if !strings.Contains(rec.Body.String(), `"available_microcredits":680`) {
		t.Fatalf("body = %s, want available_microcredits:680", rec.Body.String())
	}
	// The internal big.Int shape and any reserved field must not leak on the wire.
	for _, leak := range []string{`"AvailableMicrocredits"`, `"ReservedMicrocredits"`, `"reserved"`} {
		if strings.Contains(rec.Body.String(), leak) {
			t.Fatalf("internal field leaked on wire: %s in %s", leak, rec.Body.String())
		}
	}
}

// TestBillingHTTP_AdminOverviewEmptyIsZero pins that an empty account table yields
// zero, not an empty big.Int object or a fabricated balance.
func TestBillingHTTP_AdminOverviewEmptyIsZero(t *testing.T) {
	overview := &fakeAdminOverview{}
	handler := newOverviewHandler(t, overview)

	rec := serve(handler, adminRequest(http.MethodGet, "/billing/admin/overview", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("overview status = %d body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		AvailableMicrocredits int64 `json:"available_microcredits"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response %s: %v", rec.Body.String(), err)
	}
	if body.AvailableMicrocredits != 0 {
		t.Fatalf("available_microcredits = %d, want 0", body.AvailableMicrocredits)
	}
	if !strings.Contains(rec.Body.String(), `"available_microcredits":0`) {
		t.Fatalf("body = %s, want available_microcredits:0", rec.Body.String())
	}
}

// TestBillingHTTP_AdminOverviewAuth pins the shared administrator gate: anonymous
// and non-admin sessions are refused with 403 before the overview port runs,
// even with a forged actor query parameter.
func TestBillingHTTP_AdminOverviewAuth(t *testing.T) {
	overview := &fakeAdminOverview{total: big.NewInt(100)}
	handler := newOverviewHandler(t, overview)

	cases := []struct {
		name    string
		request *http.Request
	}{
		{"anonymous", httptest.NewRequest(http.MethodGet, "/billing/admin/overview", nil)},
		{"non-admin", asUser(httptest.NewRequest(http.MethodGet, "/billing/admin/overview", nil), userOneID)},
		{"forged actor", asUser(httptest.NewRequest(http.MethodGet, "/billing/admin/overview?actor_user_id="+adminUserID, nil), userOneID)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := serve(handler, tc.request)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("%s status = %d, want 403 (body=%s)", tc.name, rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), `"code":"billing.forbidden"`) {
				t.Fatalf("body = %s", rec.Body.String())
			}
		})
	}
	if overview.calls != 0 {
		t.Fatalf("forbidden requests reached the overview port %d times", overview.calls)
	}
}

// TestBillingHTTP_AdminOverviewMethod pins GET-only: another verb is refused with
// 405 and the Allow header naming GET, before any read runs.
func TestBillingHTTP_AdminOverviewMethod(t *testing.T) {
	overview := &fakeAdminOverview{total: big.NewInt(100)}
	handler := newOverviewHandler(t, overview)

	rec := serve(handler, adminRequest(http.MethodPost, "/billing/admin/overview", ""))
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET" {
		t.Fatalf("POST status = %d allow = %q, want 405 GET", rec.Code, rec.Header().Get("Allow"))
	}
	if overview.calls != 0 {
		t.Fatalf("non-GET request reached the overview port %d times", overview.calls)
	}
}

// TestBillingHTTP_AdminOverviewErrors maps the classified reader errors onto
// their HTTP status: invalid request -> 400, store unavailable -> 503.
func TestBillingHTTP_AdminOverviewErrors(t *testing.T) {
	t.Run("invalid request", func(t *testing.T) {
		overview := &fakeAdminOverview{err: api.ErrInvalidRequest}
		handler := newOverviewHandler(t, overview)
		rec := serve(handler, adminRequest(http.MethodGet, "/billing/admin/overview", ""))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid overview status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"billing.invalid_request"`) {
			t.Fatalf("body = %s", rec.Body.String())
		}
	})

	t.Run("store unavailable", func(t *testing.T) {
		overview := &fakeAdminOverview{err: api.ErrStoreUnavailable}
		handler := newOverviewHandler(t, overview)
		rec := serve(handler, adminRequest(http.MethodGet, "/billing/admin/overview", ""))
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("unavailable overview status = %d, want 503 (body=%s)", rec.Code, rec.Body.String())
		}
	})
}
