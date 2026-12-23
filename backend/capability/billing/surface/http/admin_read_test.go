package http

import (
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/billing/api"
)

func newAdminReadHandler(t *testing.T) (*Handler, *fakeAdmin, *fakeWallet) {
	t.Helper()
	admin := &fakeAdmin{
		ledgerPage: api.LedgerPage{
			Entries:  []api.LedgerEntry{{ID: "e1", UserID: "u1", EntryType: "admin_grant"}},
			Total:    1,
			Page:     1,
			PageSize: 30,
		},
		batchPage: api.RedeemBatchPage{
			Batches: []api.RedeemBatch{{
				ID: "b1", CreatedBy: adminUserID, Count: 2, RedeemedCount: 1,
				Status: api.RedeemBatchActive, Microcredits: *big.NewInt(500),
			}},
			Total:    1,
			Page:     1,
			PageSize: 30,
		},
		codePage: api.RedeemCodePage{
			Codes: []api.RedeemCode{{
				ID: "c1", BatchID: "b1", CodeSuffix: "abc", AmountMicrocredits: *big.NewInt(500),
				Status: api.RedeemCodeUnredeemed,
			}},
			Total:    1,
			Page:     1,
			PageSize: 30,
		},
	}
	wallet := &fakeWallet{batch: api.RedeemBatch{ID: "b-new", Count: 2, Status: api.RedeemBatchActive}}
	handler := newHandler(t, wallet, &fakeOrders{})
	handler.admin = admin
	return handler, admin, wallet
}

// TestBillingHTTP_AdminLedgerRoute pins GET /billing/admin/ledger: admin-only,
// forwards every filter and page parameter, rejects bad pagination and maps a
// classified capability error.
func TestBillingHTTP_AdminLedgerRoute(t *testing.T) {
	handler, admin, _ := newAdminReadHandler(t)

	rec := serve(handler, adminRequest(http.MethodGet,
		"/billing/admin/ledger?user_id=u1&entry_type=income&from=2026-12-01&to=2026-12-15&page=2&page_size=10", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("admin ledger status = %d body=%s", rec.Code, rec.Body.String())
	}
	if admin.calls != 1 {
		t.Fatalf("admin port calls = %d, want 1", admin.calls)
	}
	want := api.LedgerQuery{UserID: "u1", EntryType: "income", From: "2026-12-01", To: "2026-12-15", Page: 2, PageSize: 10}
	if admin.ledgerQuery != want {
		t.Fatalf("ledger query = %+v, want %+v", admin.ledgerQuery, want)
	}
	if !strings.Contains(rec.Body.String(), `"Total":1`) || !strings.Contains(rec.Body.String(), `"ID":"e1"`) {
		t.Fatalf("ledger body = %s", rec.Body.String())
	}
	if rec := serve(handler, adminRequest(http.MethodGet, "/billing/admin/ledger", "")); rec.Code != http.StatusOK {
		t.Fatalf("admin ledger defaults status = %d body=%s", rec.Code, rec.Body.String())
	}
	if admin.ledgerQuery.Page != 0 || admin.ledgerQuery.PageSize != 0 {
		t.Fatalf("unset pagination forwarded as %d/%d, want zero so records applies defaults", admin.ledgerQuery.Page, admin.ledgerQuery.PageSize)
	}

	// Anonymous and non-admin callers are refused before the port is touched.
	calls := admin.calls
	if rec := serve(handler, httptest.NewRequest(http.MethodGet, "/billing/admin/ledger", nil)); rec.Code != http.StatusForbidden {
		t.Fatalf("anonymous ledger status = %d, want 403", rec.Code)
	}
	if rec := serve(handler, asUser(httptest.NewRequest(http.MethodGet, "/billing/admin/ledger", nil), userOneID)); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin ledger status = %d, want 403", rec.Code)
	}
	if rec := serve(handler, adminRequest(http.MethodPost, "/billing/admin/ledger", "")); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST ledger status = %d, want 405", rec.Code)
	}
	if admin.calls != calls {
		t.Fatalf("refused ledger requests reached the port: calls %d -> %d", calls, admin.calls)
	}

	// Non-integer pagination is rejected at the surface with 400.
	for _, target := range []string{
		"/billing/admin/ledger?page=abc",
		"/billing/admin/ledger?page_size=abc",
	} {
		if rec := serve(handler, adminRequest(http.MethodGet, target, "")); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s status = %d, want 400 (body=%s)", target, rec.Code, rec.Body.String())
		}
	}

	// A classified error from the capability maps onto its HTTP status.
	admin.err = api.ErrInvalidRequest
	if rec := serve(handler, adminRequest(http.MethodGet, "/billing/admin/ledger?from=bad", "")); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid ledger query status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
	}
}

// TestBillingHTTP_AdminRedeemBatchesGetAndPost pins the method dispatch on the
// shared path: GET lists batches, POST still creates one.
func TestBillingHTTP_AdminRedeemBatchesGetAndPost(t *testing.T) {
	handler, admin, wallet := newAdminReadHandler(t)

	rec := serve(handler, adminRequest(http.MethodGet,
		"/billing/admin/redeem-batches?status=active&page=3&page_size=5", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("list batches status = %d body=%s", rec.Code, rec.Body.String())
	}
	if admin.batchQuery != (api.RedeemBatchQuery{Status: "active", Page: 3, PageSize: 5}) {
		t.Fatalf("batch query = %+v", admin.batchQuery)
	}
	if !strings.Contains(rec.Body.String(), `"ID":"b1"`) || !strings.Contains(rec.Body.String(), `"RedeemedCount":1`) {
		t.Fatalf("batch body = %s", rec.Body.String())
	}

	rec = serve(handler, adminRequest(http.MethodPost, "/billing/admin/redeem-batches",
		`{"microcredits":500,"count":2,"note":"campaign"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("create batch status = %d body=%s", rec.Code, rec.Body.String())
	}
	if len(wallet.calls) != 1 || wallet.calls[0].kind != "batch" || wallet.calls[0].actor != adminUserID {
		t.Fatalf("create batch wallet calls = %+v", wallet.calls)
	}

	calls := admin.calls
	if rec := serve(handler, httptest.NewRequest(http.MethodGet, "/billing/admin/redeem-batches", nil)); rec.Code != http.StatusForbidden {
		t.Fatalf("anonymous list batches status = %d, want 403", rec.Code)
	}
	if rec := serve(handler, asUser(httptest.NewRequest(http.MethodGet, "/billing/admin/redeem-batches", nil), userOneID)); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin list batches status = %d, want 403", rec.Code)
	}
	rec = serve(handler, adminRequest(http.MethodPut, "/billing/admin/redeem-batches", ""))
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET, POST" {
		t.Fatalf("PUT batches status = %d allow = %q", rec.Code, rec.Header().Get("Allow"))
	}
	if admin.calls != calls {
		t.Fatalf("refused batch list requests reached the port: calls %d -> %d", calls, admin.calls)
	}
	if rec := serve(handler, adminRequest(http.MethodGet, "/billing/admin/redeem-batches?page=zero", "")); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad page status = %d, want 400", rec.Code)
	}
	if rec := serve(handler, adminRequest(http.MethodGet, "/billing/admin/redeem-batches?page_size=zero", "")); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad page_size status = %d, want 400", rec.Code)
	}
}

// TestBillingHTTP_AdminRedeemCodesRoute pins the single-batch codes route and
// its path extraction.
func TestBillingHTTP_AdminRedeemCodesRoute(t *testing.T) {
	handler, admin, _ := newAdminReadHandler(t)

	rec := serve(handler, adminRequest(http.MethodGet,
		"/billing/admin/redeem-batches/b1/codes?status=unredeemed&page=2&page_size=20", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("codes status = %d body=%s", rec.Code, rec.Body.String())
	}
	if admin.codeBatchID != "b1" {
		t.Fatalf("codes batch id = %q, want b1", admin.codeBatchID)
	}
	if admin.codeQuery != (api.RedeemCodeQuery{Status: "unredeemed", Page: 2, PageSize: 20}) {
		t.Fatalf("codes query = %+v", admin.codeQuery)
	}
	if !strings.Contains(rec.Body.String(), `"CodeSuffix":"abc"`) || strings.Contains(rec.Body.String(), `"Code":"`) {
		t.Fatalf("codes body = %s", rec.Body.String())
	}

	calls := admin.calls
	if rec := serve(handler, httptest.NewRequest(http.MethodGet, "/billing/admin/redeem-batches/b1/codes", nil)); rec.Code != http.StatusForbidden {
		t.Fatalf("anonymous codes status = %d, want 403", rec.Code)
	}
	if rec := serve(handler, asUser(httptest.NewRequest(http.MethodGet, "/billing/admin/redeem-batches/b1/codes", nil), userOneID)); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin codes status = %d, want 403", rec.Code)
	}
	if rec := serve(handler, adminRequest(http.MethodPost, "/billing/admin/redeem-batches/b1/codes", "")); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST codes status = %d, want 405", rec.Code)
	}
	if admin.calls != calls {
		t.Fatalf("refused codes requests reached the port: calls %d -> %d", calls, admin.calls)
	}
	if rec := serve(handler, adminRequest(http.MethodGet, "/billing/admin/redeem-batches/b1/codes?page=abc", "")); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad codes page status = %d, want 400", rec.Code)
	}
	for _, path := range []string{
		"/billing/admin/redeem-batches//codes",
		"/billing/admin/redeem-batches/b1/nested/codes",
		"/billing/admin/redeem-batches/b1/other",
	} {
		if rec := serve(handler, adminRequest(http.MethodGet, path, "")); rec.Code != http.StatusNotFound {
			t.Fatalf("%s status = %d, want 404", path, rec.Code)
		}
	}
}

// TestBillingHTTP_AdminRedeemBatchExpiresAt pins the optional expires_at wire
// field: an RFC3339 UTC instant reaches the wallet unchanged, omission and an
// empty string mean no expiry, a malformed or non-UTC value is a classified
// 400 and never reaches the wallet.
func TestBillingHTTP_AdminRedeemBatchExpiresAt(t *testing.T) {
	handler, _, wallet := newAdminReadHandler(t)
	want := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	rec := serve(handler, adminRequest(http.MethodPost, "/billing/admin/redeem-batches",
		`{"microcredits":500,"count":2,"note":"campaign","expires_at":"2027-01-02T03:04:05Z"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("expiring batch status = %d body=%s", rec.Code, rec.Body.String())
	}
	if len(wallet.calls) != 1 || !wallet.calls[0].expiry.Equal(want) {
		t.Fatalf("expiry forwarded = %+v, want %v", wallet.calls, want)
	}

	rec = serve(handler, adminRequest(http.MethodPost, "/billing/admin/redeem-batches",
		`{"microcredits":500,"count":2,"note":"campaign","expires_at":""}`))
	if rec.Code != http.StatusOK || len(wallet.calls) != 2 || !wallet.calls[1].expiry.IsZero() {
		t.Fatalf("empty expires_at = status %d calls %+v", rec.Code, wallet.calls)
	}
	rec = serve(handler, adminRequest(http.MethodPost, "/billing/admin/redeem-batches",
		`{"microcredits":500,"count":2,"note":"campaign"}`))
	if rec.Code != http.StatusOK || len(wallet.calls) != 3 || !wallet.calls[2].expiry.IsZero() {
		t.Fatalf("omitted expires_at = status %d calls %+v", rec.Code, wallet.calls)
	}

	calls := len(wallet.calls)
	for name, raw := range map[string]string{
		"malformed": "not-a-time",
		"no zone":   "2027-01-02T03:04:05",
		"non-utc":   "2027-01-02T11:04:05+08:00",
	} {
		body := `{"microcredits":500,"count":2,"note":"campaign","expires_at":"` + raw + `"}`
		rec := serve(handler, adminRequest(http.MethodPost, "/billing/admin/redeem-batches", body))
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"billing.invalid_request"`) {
			t.Fatalf("%s expires_at: status = %d body=%s, want classified 400", name, rec.Code, rec.Body.String())
		}
	}
	if len(wallet.calls) != calls {
		t.Fatalf("invalid expires_at reached the wallet: calls %d -> %d", calls, len(wallet.calls))
	}
}
