package http

import (
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bashart/backend/capability/billing/api"
)

func newMetricsHandler(t *testing.T, metrics *fakeMetrics) *Handler {
	t.Helper()
	handler, err := New(Deps{
		Wallet:         &fakeWallet{},
		Orders:         &fakeOrders{},
		Admin:          &fakeAdmin{},
		AdminAccounts:  &fakeAdminAccounts{},
		MetricsReader:  metrics,
		OverviewReader: &fakeAdminOverview{},
		UserID: func(r *http.Request) (string, bool) {
			id, _ := r.Context().Value(callerKey{}).(string)
			return id, id != ""
		},
		AdminActor: func(r *http.Request) (string, error) {
			id, _ := r.Context().Value(adminKey{}).(string)
			if id == "" {
				return "", errors.New("administrator authorization is required")
			}
			return id, nil
		},
	})
	if err != nil {
		t.Fatalf("new handler: %v", err)
	}
	return handler
}

func cannedMetricsResult() api.OrderMetricsResult {
	return api.OrderMetricsResult{
		Total: api.OrderMetricsBucket{
			Orders:              6,
			SettledOrders:       3,
			RevenueMicrocredits: *big.NewInt(4500),
			KnownCostOrders:     2,
			UnknownCostOrders:   1,
			CostMicrocredits:    *big.NewInt(560),
			ProfitMicrocredits:  *big.NewInt(1940),
			ProfitMarginBPS:     7760,
			CostCoverageBPS:     6666,
			CostCurrencies:      []string{"USD"},
		},
		Groups: []api.OrderMetricsGroup{{
			Capability: "text",
			OrderMetricsBucket: api.OrderMetricsBucket{
				Orders:              5,
				RevenueMicrocredits: *big.NewInt(3000),
			},
		}},
		ModelGroups: []api.OrderMetricsModelGroup{{
			ModelKey:  "mk-1",
			ModelCode: "code-1",
			ModelName: "Model 1",
			OrderMetricsBucket: api.OrderMetricsBucket{
				Orders:              2,
				RevenueMicrocredits: *big.NewInt(2000),
			},
		}},
	}
}

// TestBillingHTTP_AdminOrderMetricsRoute pins the GET metrics route: admin-only,
// forwards the from/to/capability query, and projects the snake_case wire shape.
func TestBillingHTTP_AdminOrderMetricsRoute(t *testing.T) {
	metrics := &fakeMetrics{result: cannedMetricsResult()}
	handler := newMetricsHandler(t, metrics)

	rec := serve(handler, adminRequest(http.MethodGet,
		"/billing/admin/orders/metrics?from=2026-12-01&to=2026-12-25&capability=text", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("metrics status = %d body=%s", rec.Code, rec.Body.String())
	}
	if metrics.calls != 1 {
		t.Fatalf("metrics port calls = %d, want 1", metrics.calls)
	}
	wantQuery := api.OrderMetricsQuery{Capability: "text", From: "2026-12-01", To: "2026-12-25"}
	if metrics.lastQuery != wantQuery {
		t.Fatalf("metrics query = %+v", metrics.lastQuery)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`"orders":6`, `"settled_orders":3`, `"revenue_microcredits":4500`,
		`"known_cost_orders":2`, `"unknown_cost_orders":1`,
		`"cost_microcredits":560`, `"profit_microcredits":1940`,
		`"profit_margin_bps":7760`, `"cost_coverage_bps":6666`, `"capability":"text"`,
		`"model_groups"`, `"model_key":"mk-1"`, `"model_code":"code-1"`, `"model_name":"Model 1"`,
		`"cost_currencies":["USD"]`, `"mixed_currencies":false`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("body = %s, want %s", body, want)
		}
	}
}

// TestBillingHTTP_AdminOrderMetricsAuth pins the shared admin gate and GET-only
// method: anonymous and non-admin callers are refused before the port is hit.
func TestBillingHTTP_AdminOrderMetricsAuth(t *testing.T) {
	metrics := &fakeMetrics{}
	handler := newMetricsHandler(t, metrics)

	cases := []struct {
		name    string
		request *http.Request
		status  int
	}{
		{"anonymous", httptest.NewRequest(http.MethodGet, "/billing/admin/orders/metrics", nil), http.StatusForbidden},
		{"non-admin", asUser(httptest.NewRequest(http.MethodGet, "/billing/admin/orders/metrics", nil), userOneID), http.StatusForbidden},
		{"post", adminRequest(http.MethodPost, "/billing/admin/orders/metrics", ""), http.StatusMethodNotAllowed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := serve(handler, tc.request)
			if rec.Code != tc.status {
				t.Fatalf("%s status = %d, want %d (body=%s)", tc.name, rec.Code, tc.status, rec.Body.String())
			}
		})
	}
	if metrics.calls != 0 {
		t.Fatalf("refused requests reached the metrics port: %d calls", metrics.calls)
	}
}

// TestBillingHTTP_AdminOrderMetricsNilPortFailsClosed pins that MetricsReader is
// an optional port: a nil handler still constructs in New, the admin gate runs
// first (non-admin 403), and an administrator on the unwired metrics route
// fails closed with 503 without touching any store or port.
func TestBillingHTTP_AdminOrderMetricsNilPortFailsClosed(t *testing.T) {
	handler, err := New(Deps{
		Wallet:        &fakeWallet{},
		Orders:        &fakeOrders{},
		Admin:         &fakeAdmin{},
		AdminAccounts: &fakeAdminAccounts{},
		// MetricsReader intentionally omitted: the optional port is not wired.
		OverviewReader: &fakeAdminOverview{},
		UserID: func(r *http.Request) (string, bool) {
			id, _ := r.Context().Value(callerKey{}).(string)
			return id, id != ""
		},
		AdminActor: func(r *http.Request) (string, error) {
			id, _ := r.Context().Value(adminKey{}).(string)
			if id == "" {
				return "", errors.New("administrator authorization is required")
			}
			return id, nil
		},
	})
	if err != nil {
		t.Fatalf("new handler without MetricsReader: %v", err)
	}

	// Administrator, but the port is unwired: 503, no port reached.
	rec := serve(handler, adminRequest(http.MethodGet, "/billing/admin/orders/metrics", ""))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil-port admin status = %d, want 503 (body=%s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"billing.unavailable"`) {
		t.Fatalf("body = %s", rec.Body.String())
	}

	// Non-admin is refused by the shared gate before the nil-port 503.
	rec = serve(handler, asUser(httptest.NewRequest(http.MethodGet, "/billing/admin/orders/metrics", nil), userOneID))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("nil-port non-admin status = %d, want 403 (body=%s)", rec.Code, rec.Body.String())
	}
}

// TestBillingHTTP_AdminOrderMetricsErrors maps the classified reader errors onto
// their HTTP status: invalid range -> 400, store unavailable -> 503.
func TestBillingHTTP_AdminOrderMetricsErrors(t *testing.T) {
	t.Run("invalid range", func(t *testing.T) {
		metrics := &fakeMetrics{err: api.ErrInvalidRequest}
		handler := newMetricsHandler(t, metrics)
		rec := serve(handler, adminRequest(http.MethodGet, "/billing/admin/orders/metrics?from=bad", ""))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid metrics status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"billing.invalid_request"`) {
			t.Fatalf("body = %s", rec.Body.String())
		}
	})

	t.Run("store unavailable", func(t *testing.T) {
		metrics := &fakeMetrics{err: api.ErrStoreUnavailable}
		handler := newMetricsHandler(t, metrics)
		rec := serve(handler, adminRequest(http.MethodGet, "/billing/admin/orders/metrics", ""))
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("unavailable metrics status = %d, want 503 (body=%s)", rec.Code, rec.Body.String())
		}
	})
}
