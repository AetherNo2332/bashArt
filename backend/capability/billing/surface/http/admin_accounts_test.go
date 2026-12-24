package http

import (
	"context"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bashart/backend/capability/billing/api"
	"bashart/backend/foundation/errclass"
)

// fakeAdminAccounts is the administrator account-snapshot port spy: it records
// the exact user IDs the handler projected and returns a canned account map.
type fakeAdminAccounts struct {
	accounts map[string]api.Account
	err      error
	ids      []string
	calls    int
}

func (f *fakeAdminAccounts) AdminAccounts(_ context.Context, userIDs []string) (map[string]api.Account, error) {
	f.calls++
	f.ids = append([]string(nil), userIDs...)
	return f.accounts, f.err
}

func (f *fakeAdminAccounts) AdminTotalsByUserIDs(_ context.Context, userIDs []string) (map[string]api.AdminUserTotals, error) {
	f.calls++
	return make(map[string]api.AdminUserTotals, len(userIDs)), f.err
}

func accountJSON(userID string, available, reserved int64, version int64) api.Account {
	var a, r big.Int
	a.SetInt64(available)
	r.SetInt64(reserved)
	return api.Account{
		UserID:                userID,
		AvailableMicrocredits: a,
		ReservedMicrocredits:  r,
		Version:               version,
	}
}

// TestBillingHTTP_AdminAccountsRequiresAdmin pins the shared administrator gate:
// anonymous and non-admin sessions are refused with 403 before the port runs,
// even with a forged actor_user_id query parameter.
func TestBillingHTTP_AdminAccountsRequiresAdmin(t *testing.T) {
	port := &fakeAdminAccounts{accounts: map[string]api.Account{"u1": accountJSON("u1", 10, 0, 1)}}
	handler := newHandler(t, &fakeWallet{}, &fakeOrders{})
	handler.adminAccountsReader = port

	for _, tc := range []struct {
		name    string
		request *http.Request
	}{
		{"anonymous", httptest.NewRequest(http.MethodGet, "/billing/admin/accounts?user_ids=u1", nil)},
		{"non-admin", asUser(httptest.NewRequest(http.MethodGet, "/billing/admin/accounts?user_ids=u1", nil), userOneID)},
		{"forged actor", asUser(httptest.NewRequest(http.MethodGet, "/billing/admin/accounts?user_ids=u1&actor_user_id="+adminUserID, nil), userOneID)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := serve(handler, tc.request)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403 (body=%s)", rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), `"code":"billing.forbidden"`) {
				t.Fatalf("body = %s", rec.Body.String())
			}
			if strings.Contains(rec.Body.String(), "AvailableMicrocredits") {
				t.Fatalf("forbidden response leaked account data: %s", rec.Body.String())
			}
		})
	}
	if port.calls != 0 {
		t.Fatalf("forbidden requests reached the admin accounts port %d times", port.calls)
	}
}

// TestBillingHTTP_AdminAccountsMethodAndInputValidation pins GET-only and the
// required, non-blank user_ids query parameter.
func TestBillingHTTP_AdminAccountsMethodAndInputValidation(t *testing.T) {
	port := &fakeAdminAccounts{}
	handler := newHandler(t, &fakeWallet{}, &fakeOrders{})
	handler.adminAccountsReader = port

	nonGet := serve(handler, adminRequest(http.MethodPost, "/billing/admin/accounts?user_ids=u1", ""))
	if nonGet.Code != http.StatusMethodNotAllowed || nonGet.Header().Get("Allow") != "GET" {
		t.Fatalf("POST status = %d allow = %q, want 405 GET", nonGet.Code, nonGet.Header().Get("Allow"))
	}
	for _, target := range []string{
		"/billing/admin/accounts",
		"/billing/admin/accounts?user_ids=",
		"/billing/admin/accounts?user_ids=%20%20",
		"/billing/admin/accounts?user_ids=,%20,,",
	} {
		rec := serve(handler, adminRequest(http.MethodGet, target, ""))
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"billing.admin.accounts"`) {
			t.Fatalf("%s: status = %d body=%s, want 400 billing.admin.accounts", target, rec.Code, rec.Body.String())
		}
	}
	if port.calls != 0 {
		t.Fatalf("invalid requests reached the admin accounts port %d times", port.calls)
	}
}

// TestBillingHTTP_AdminAccountsBatchProjection proves the comma-separated IDs
// are trimmed and forwarded, and that the response envelope carries real
// microcredit amounts rather than empty big.Int objects.
func TestBillingHTTP_AdminAccountsBatchProjection(t *testing.T) {
	port := &fakeAdminAccounts{accounts: map[string]api.Account{
		"u1": accountJSON("u1", 1200, 300, 4),
		"u2": accountJSON("u2", 0, 5, 1),
	}}
	handler := newHandler(t, &fakeWallet{}, &fakeOrders{})
	handler.adminAccountsReader = port

	rec := serve(handler, adminRequest(http.MethodGet, "/billing/admin/accounts?user_ids=%20u1%2C%20u2%2C%20u1%2C%20", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if port.calls != 1 || len(port.ids) != 3 || port.ids[0] != "u1" || port.ids[1] != "u2" || port.ids[2] != "u1" {
		t.Fatalf("forwarded IDs = %v (calls=%d), want trimmed u1,u2,u1", port.ids, port.calls)
	}
	var body struct {
		Accounts map[string]struct {
			UserID                string `json:"UserID"`
			AvailableMicrocredits int64  `json:"AvailableMicrocredits"`
			ReservedMicrocredits  int64  `json:"ReservedMicrocredits"`
			Version               int64  `json:"Version"`
		} `json:"accounts"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response %s: %v", rec.Body.String(), err)
	}
	if len(body.Accounts) != 2 {
		t.Fatalf("accounts = %+v, want 2", body.Accounts)
	}
	if got := body.Accounts["u1"]; got.UserID != "u1" || got.AvailableMicrocredits != 1200 ||
		got.ReservedMicrocredits != 300 || got.Version != 4 {
		t.Fatalf("u1 = %+v, want full balance snapshot", got)
	}
	if got := body.Accounts["u2"]; got.UserID != "u2" || got.AvailableMicrocredits != 0 ||
		got.ReservedMicrocredits != 5 || got.Version != 1 {
		t.Fatalf("u2 = %+v, want full balance snapshot", got)
	}
}

// TestBillingHTTP_AdminAccountsOmitsMissingAccounts pins that a partial result
// from the reader is returned as-is: absent accounts are omitted, never filled
// with a fabricated zero balance.
func TestBillingHTTP_AdminAccountsOmitsMissingAccounts(t *testing.T) {
	port := &fakeAdminAccounts{accounts: map[string]api.Account{
		"u1": accountJSON("u1", 50, 0, 1),
	}}
	handler := newHandler(t, &fakeWallet{}, &fakeOrders{})
	handler.adminAccountsReader = port

	rec := serve(handler, adminRequest(http.MethodGet, "/billing/admin/accounts?user_ids=u1,u-missing", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Accounts map[string]json.RawMessage `json:"accounts"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response %s: %v", rec.Body.String(), err)
	}
	if len(body.Accounts) != 1 || body.Accounts["u1"] == nil {
		t.Fatalf("accounts = %+v, want only u1 and no u-missing", body.Accounts)
	}
	if _, present := body.Accounts["u-missing"]; present {
		t.Fatalf("missing account was fabricated: %s", rec.Body.String())
	}
}

// TestBillingHTTP_AdminAccountsMapsClassifiedErrors proves unavailable store
// failures become 503 and an over-cap request becomes 400 through writeClassified.
func TestBillingHTTP_AdminAccountsMapsClassifiedErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		status int
	}{
		{"store unavailable", errclass.Wrap(errclass.ClassUnavailable, "billing.store", "billing admin accounts unavailable", api.ErrStoreUnavailable), http.StatusServiceUnavailable},
		{"sentinel unavailable", api.ErrStoreUnavailable, http.StatusServiceUnavailable},
		{"over cap", errclass.NewError(errclass.ClassInvalid, "billing.admin.accounts", "too many user IDs"), http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			port := &fakeAdminAccounts{err: tc.err}
			handler := newHandler(t, &fakeWallet{}, &fakeOrders{})
			handler.adminAccountsReader = port
			rec := serve(handler, adminRequest(http.MethodGet, "/billing/admin/accounts?user_ids=u1", ""))
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d (body=%s)", rec.Code, tc.status, rec.Body.String())
			}
		})
	}
}
