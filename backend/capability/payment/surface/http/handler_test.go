package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"bashart/backend/capability/payment/api"
)

// fakePay is the narrow Pay seam the handler projects onto HTTP. It records
// the callback it received and returns the scripted order/report.
type fakePay struct {
	order     api.PaymentOrder
	report    api.ReconcileReport
	notify    api.Notification
	notifyErr error
}

func (f *fakePay) CreateOrder(_ context.Context, _, _, _ string) (api.PaymentOrder, error) {
	return f.order, nil
}

func (f *fakePay) HandleNotify(_ context.Context, notification api.Notification) (api.PaymentOrder, error) {
	f.notify = notification
	return f.order, f.notifyErr
}

func (f *fakePay) Reconcile(_ context.Context, _ string) (api.ReconcileReport, error) {
	return f.report, nil
}

// fakeAdmin is the narrow PaymentAdminRead seam the admin list routes project onto.
type fakeAdmin struct {
	orderPage   api.PaymentOrderPage
	reconPage   api.ReconciliationPage
	itemPage    api.ReconciliationItemPage
	productPage api.ProductPage

	orderQuery   api.PaymentOrderQuery
	reconQuery   api.ReconciliationQuery
	itemQuery    api.ReconciliationItemQuery
	productQuery api.ProductQuery

	orderCalls   int
	reconCalls   int
	itemCalls    int
	productCalls int
	err          error
}

func (f *fakeAdmin) ListOrders(_ context.Context, query api.PaymentOrderQuery) (api.PaymentOrderPage, error) {
	f.orderCalls++
	f.orderQuery = query
	return f.orderPage, f.err
}

func (f *fakeAdmin) ListReconciliations(_ context.Context, query api.ReconciliationQuery) (api.ReconciliationPage, error) {
	f.reconCalls++
	f.reconQuery = query
	return f.reconPage, f.err
}

func (f *fakeAdmin) ListReconciliationItems(_ context.Context, query api.ReconciliationItemQuery) (api.ReconciliationItemPage, error) {
	f.itemCalls++
	f.itemQuery = query
	return f.itemPage, f.err
}

func (f *fakeAdmin) ListProducts(_ context.Context, query api.ProductQuery) (api.ProductPage, error) {
	f.productCalls++
	f.productQuery = query
	return f.productPage, f.err
}

// fakeAdminWrite is the narrow AdminWrite seam the write routes project onto.
// It records the actor it was handed so a test can prove the actor comes from
// the session and never from the request.
type fakeAdminWrite struct {
	report        api.ReconcileReport
	order         api.PaymentOrder
	err           error
	reconDay      string
	reconProvider string
	actor         string
	orderID       string
	refundReq     api.RefundOrderRequest
	calls         int
}

func (f *fakeAdminWrite) RunReconciliation(_ context.Context, actorUserID, day, provider string) (api.ReconcileReport, error) {
	f.calls++
	f.actor = actorUserID
	f.reconDay = day
	f.reconProvider = provider
	return f.report, f.err
}

func (f *fakeAdminWrite) QueryOrder(_ context.Context, actorUserID, orderID string) (api.PaymentOrder, error) {
	f.calls++
	f.actor = actorUserID
	f.orderID = orderID
	return f.order, f.err
}

func (f *fakeAdminWrite) CloseOrder(_ context.Context, actorUserID, orderID string) (api.PaymentOrder, error) {
	f.calls++
	f.actor = actorUserID
	f.orderID = orderID
	return f.order, f.err
}

func (f *fakeAdminWrite) RefundOrder(_ context.Context, actorUserID, orderID string, req api.RefundOrderRequest) (api.PaymentOrder, error) {
	f.calls++
	f.actor = actorUserID
	f.orderID = orderID
	f.refundReq = req
	return f.order, f.err
}

// fakeAdminExport is the zero-IO export axis stub for the handler tests.
type fakeAdminExport struct {
	err   error
	body  []byte
	order api.PaymentOrderQuery
	recon api.ReconciliationQuery
	item  api.ReconciliationItemQuery
	calls int
}

func (f *fakeAdminExport) ExportOrdersCSV(_ context.Context, query api.PaymentOrderQuery) ([]byte, error) {
	f.calls++
	f.order = query
	return f.body, f.err
}

func (f *fakeAdminExport) ExportReconciliationsCSV(_ context.Context, query api.ReconciliationQuery) ([]byte, error) {
	f.calls++
	f.recon = query
	return f.body, f.err
}

func (f *fakeAdminExport) ExportReconciliationItemsCSV(_ context.Context, query api.ReconciliationItemQuery) ([]byte, error) {
	f.calls++
	f.item = query
	return f.body, f.err
}

func newHandler(t *testing.T, pay api.Pay, admin api.PaymentAdminRead, adminActor func(*http.Request) (string, error)) *Handler {
	t.Helper()
	return newHandlerWithWrite(t, pay, admin, &fakeAdminWrite{}, adminActor)
}

func newHandlerWithWrite(t *testing.T, pay api.Pay, admin api.PaymentAdminRead, write api.AdminWrite, adminActor func(*http.Request) (string, error)) *Handler {
	t.Helper()
	return newHandlerWithPorts(t, pay, admin, write, &fakeAdminExport{}, adminActor)
}

func newHandlerWithPorts(t *testing.T, pay api.Pay, admin api.PaymentAdminRead, write api.AdminWrite, export api.AdminExport, adminActor func(*http.Request) (string, error)) *Handler {
	t.Helper()
	handler, err := New(Deps{
		Pay:         pay,
		Admin:       admin,
		AdminWrite:  write,
		AdminExport: export,
		UserID:      func(*http.Request) (string, bool) { return "u1", true },
		AdminActor:  adminActor,
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return handler
}

func adminAllowed(*http.Request) (string, error) { return "admin-1", nil }

func serve(handler *Handler, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestNew_RequiresPaymentAdminRead(t *testing.T) {
	if _, err := New(Deps{Pay: &fakePay{}, AdminActor: adminAllowed}); err == nil {
		t.Fatal("New accepted a nil Admin port")
	}
}

func TestNew_RequiresAdminWrite(t *testing.T) {
	if _, err := New(Deps{Pay: &fakePay{}, Admin: &fakeAdmin{}, AdminActor: adminAllowed}); err == nil {
		t.Fatal("New accepted a nil AdminWrite port")
	}
}

func TestHTTP_NotifyAcceptsTheRawCallback(t *testing.T) {
	pay := &fakePay{order: api.PaymentOrder{ID: "order-1", Status: "paid"}}
	handler := newHandler(t, pay, &fakeAdmin{}, adminAllowed)

	req := httptest.NewRequest(http.MethodPost, "/payment/notify?provider_order_id=prov-1", strings.NewReader(`{"paid":true}`))
	req.Header.Set("X-Pay-Provider", "testpay")
	req.Header.Set("X-Pay-Event", "evt-1")
	req.Header.Set("X-Pay-Signature", "sig-1")
	rec := serve(handler, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if pay.notify.ProviderOrderID != "prov-1" || pay.notify.EventID != "evt-1" || pay.notify.Signature != "sig-1" {
		t.Fatalf("notify = %+v", pay.notify)
	}
	if !strings.Contains(rec.Body.String(), `"id":"order-1"`) {
		t.Fatalf("body = %s", rec.Body.String())
	}
}

func TestHTTP_NotifyRejectsWrongMethodAndOversizeBody(t *testing.T) {
	pay := &fakePay{}
	handler := newHandler(t, pay, &fakeAdmin{}, adminAllowed)

	if rec := serve(handler, httptest.NewRequest(http.MethodGet, "/payment/notify", nil)); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET status = %d, want 405", rec.Code)
	}

	oversize := make([]byte, api.MaxNotifyBodyBytes+1)
	req := httptest.NewRequest(http.MethodPost, "/payment/notify", strings.NewReader(string(oversize)))
	if rec := serve(handler, req); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize status = %d, want 413", rec.Code)
	}
}

func TestHTTP_NotifyMapsClassifiedErrors(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantStatus int
	}{
		{"invalid", api.ErrInvalidRequest, http.StatusBadRequest},
		{"signature", api.ErrSignatureInvalid, http.StatusBadRequest},
		{"not found", api.ErrNotFound, http.StatusNotFound},
		{"limit", api.ErrLimitExceeded, http.StatusTooManyRequests},
		{"unavailable", api.ErrStoreUnavailable, http.StatusServiceUnavailable},
		{"gateway", api.ErrGatewayUnavailable, http.StatusBadGateway},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pay := &fakePay{notifyErr: tc.err}
			handler := newHandler(t, pay, &fakeAdmin{}, adminAllowed)
			req := httptest.NewRequest(http.MethodPost, "/payment/notify?provider_order_id=prov-1", nil)
			rec := serve(handler, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body=%s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
		})
	}
}

func TestHTTP_AdminOrdersListPassesFiltersAndPaging(t *testing.T) {
	admin := &fakeAdmin{orderPage: api.PaymentOrderPage{
		Orders:   []api.PaymentOrder{{ID: "order-1", Status: "paid"}},
		Total:    1,
		Page:     2,
		PageSize: 10,
	}}
	anonymous := newHandler(t, &fakePay{}, admin, func(*http.Request) (string, error) { return "", errors.New("forbidden") })
	if rec := serve(anonymous, httptest.NewRequest(http.MethodGet, "/payment/admin/orders", nil)); rec.Code != http.StatusForbidden {
		t.Fatalf("anonymous status = %d, want 403", rec.Code)
	}

	handler := newHandler(t, &fakePay{}, admin, adminAllowed)
	if rec := serve(handler, httptest.NewRequest(http.MethodPost, "/payment/admin/orders", nil)); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST status = %d, want 405", rec.Code)
	}
	if rec := serve(handler, httptest.NewRequest(http.MethodGet, "/payment/admin/orders?page=abc", nil)); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad page status = %d, want 400", rec.Code)
	}

	req := httptest.NewRequest(http.MethodGet,
		"/payment/admin/orders?status=paid&keyword=k1&provider=testpay&time_field=credited&from=2026-12-01&to=2026-12-18&page=2&page_size=10", nil)
	rec := serve(handler, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	got := admin.orderQuery
	if got.Status != "paid" || got.Keyword != "k1" || got.Provider != "testpay" || got.TimeField != "credited" ||
		got.From != "2026-12-01" || got.To != "2026-12-18" || got.Page != 2 || got.PageSize != 10 {
		t.Fatalf("order query = %+v", got)
	}
	if !strings.Contains(rec.Body.String(), `"total":1`) || !strings.Contains(rec.Body.String(), `"id":"order-1"`) {
		t.Fatalf("body = %s", rec.Body.String())
	}

	admin.err = api.ErrInvalidRequest
	if rec := serve(handler, httptest.NewRequest(http.MethodGet, "/payment/admin/orders?time_field=bogus", nil)); rec.Code != http.StatusBadRequest {
		t.Fatalf("classified invalid status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
	}
	admin.err = api.ErrStoreUnavailable
	if rec := serve(handler, httptest.NewRequest(http.MethodGet, "/payment/admin/orders", nil)); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("store unavailable status = %d, want 503", rec.Code)
	}
}

func TestHTTP_AdminReconciliationsListAndItems(t *testing.T) {
	admin := &fakeAdmin{
		reconPage: api.ReconciliationPage{Runs: []api.ReconciliationRun{{ID: "run-1", Day: "2026-12-17", Status: "done"}}, Total: 1},
		itemPage:  api.ReconciliationItemPage{Items: []api.ReconciliationItem{{ID: "item-1", RunID: "run-1", Kind: "matched"}}, Total: 1},
	}
	handler := newHandler(t, &fakePay{}, admin, adminAllowed)

	rec := serve(handler, httptest.NewRequest(http.MethodGet,
		"/payment/admin/reconciliations?status=done&from=2026-12-01&to=2026-12-18&page=1&page_size=5", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("reconciliations status = %d, body=%s", rec.Code, rec.Body.String())
	}
	gotRecon := admin.reconQuery
	if gotRecon.Status != "done" || gotRecon.From != "2026-12-01" || gotRecon.To != "2026-12-18" ||
		gotRecon.Page != 1 || gotRecon.PageSize != 5 {
		t.Fatalf("reconciliation query = %+v", gotRecon)
	}
	if !strings.Contains(rec.Body.String(), `"id":"run-1"`) || !strings.Contains(rec.Body.String(), `"total":1`) {
		t.Fatalf("body = %s", rec.Body.String())
	}

	rec = serve(handler, httptest.NewRequest(http.MethodGet,
		"/payment/admin/reconciliations/run-1/items?result=matched&page=1&page_size=5", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("items status = %d, body=%s", rec.Code, rec.Body.String())
	}
	gotItem := admin.itemQuery
	if gotItem.RunID != "run-1" || gotItem.Result != "matched" || gotItem.Page != 1 || gotItem.PageSize != 5 {
		t.Fatalf("item query = %+v", gotItem)
	}
	if !strings.Contains(rec.Body.String(), `"id":"item-1"`) {
		t.Fatalf("body = %s", rec.Body.String())
	}

	// Admin gate applies to list routes too.
	anonymous := newHandler(t, &fakePay{}, admin, func(*http.Request) (string, error) { return "", errors.New("forbidden") })
	if rec := serve(anonymous, httptest.NewRequest(http.MethodGet, "/payment/admin/reconciliations", nil)); rec.Code != http.StatusForbidden {
		t.Fatalf("anonymous reconciliations status = %d, want 403", rec.Code)
	}
	if rec := serve(anonymous, httptest.NewRequest(http.MethodGet, "/payment/admin/reconciliations/run-1/items", nil)); rec.Code != http.StatusForbidden {
		t.Fatalf("anonymous items status = %d, want 403", rec.Code)
	}
}

func TestHTTP_UnknownAndLegacyRoutesAreNotFound(t *testing.T) {
	handler := newHandler(t, &fakePay{}, &fakeAdmin{}, adminAllowed)
	for _, path := range []string{
		"/billing/pay/notify",
		"/billing/recon/export",
		"/payment/admin/reconciliations/run-1/other",
		"/payment/admin/reconciliations//items",
		"/payment/admin/orders/order-1/other",
		"/payment/admin/orders//query",
		"/payment/admin/orders/order-1/query/extra",
		"/payment/admin/orders/export",
		"/payment/admin/items/export",
		"/payment/admin/runs/export",
		"/payment/admin/reconciliations/run%22x/items/export.csv",
		"/payment/admin/reconciliations/run-1/items/export.csv/extra",
		"/payment/unknown",
	} {
		if rec := serve(handler, httptest.NewRequest(http.MethodGet, path, nil)); rec.Code != http.StatusNotFound {
			t.Fatalf("%s status = %d, want 404", path, rec.Code)
		}
	}
}

// TestHTTP_AdminReconciliationWriteRequiresAdminAndValidatesBody proves the
// manual reconciliation route is admin-only, POST-only, and that the actor it
// passes on comes from the session rather than from the body.
func TestHTTP_AdminReconciliationWriteRequiresAdminAndValidatesBody(t *testing.T) {
	write := &fakeAdminWrite{report: api.ReconcileReport{Day: "2026-12-17", RunID: "run-1", Checked: 2}}
	anonymous := newHandlerWithWrite(t, &fakePay{}, &fakeAdmin{}, write,
		func(*http.Request) (string, error) { return "", errors.New("forbidden") })
	if rec := serve(anonymous, httptest.NewRequest(http.MethodPost, "/payment/admin/reconciliations", strings.NewReader(`{"day":"2026-12-17"}`))); rec.Code != http.StatusForbidden {
		t.Fatalf("anonymous status = %d, want 403", rec.Code)
	}
	if write.calls != 0 {
		t.Fatalf("anonymous request reached the write port (%d calls)", write.calls)
	}

	handler := newHandlerWithWrite(t, &fakePay{}, &fakeAdmin{}, write, adminAllowed)
	if rec := serve(handler, httptest.NewRequest(http.MethodDelete, "/payment/admin/reconciliations", nil)); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("DELETE status = %d, want 405", rec.Code)
	}
	for name, body := range map[string]string{
		"not json":      `day=2026-12-17`,
		"unknown field": `{"day":"2026-12-17","actor":"admin-2"}`,
		"missing day":   `{}`,
		"two values":    `{"day":"2026-12-17"}{"day":"2026-12-18"}`,
		"oversize body": `{"day":"` + strings.Repeat("9", maxAdminWriteBodyBytes) + `"}`,
	} {
		rec := serve(handler, httptest.NewRequest(http.MethodPost, "/payment/admin/reconciliations", strings.NewReader(body)))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s status = %d, want 400 (body=%s)", name, rec.Code, rec.Body.String())
		}
	}
	if write.calls != 0 {
		t.Fatalf("a refused body reached the write port (%d calls)", write.calls)
	}

	// The actor in the body is not a field: only the session actor is passed on.
	req := httptest.NewRequest(http.MethodPost, "/payment/admin/reconciliations",
		strings.NewReader(`{"day":" 2026-12-17 ","provider":" testpay "}`))
	req.Header.Set("X-Admin-Actor", "attacker")
	rec := serve(handler, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if write.actor != "admin-1" || write.reconDay != "2026-12-17" || write.reconProvider != "testpay" {
		t.Fatalf("write got actor=%q day=%q provider=%q, want admin-1 / 2026-12-17 / testpay",
			write.actor, write.reconDay, write.reconProvider)
	}
	if !strings.Contains(rec.Body.String(), `"run_id":"run-1"`) {
		t.Fatalf("body = %s", rec.Body.String())
	}

	// A GET keeps listing the stored runs.
	admin := &fakeAdmin{reconPage: api.ReconciliationPage{Runs: []api.ReconciliationRun{{ID: "run-9"}}, Total: 1}}
	listing := newHandlerWithWrite(t, &fakePay{}, admin, write, adminAllowed)
	rec = serve(listing, httptest.NewRequest(http.MethodGet, "/payment/admin/reconciliations", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"id":"run-9"`) {
		t.Fatalf("list status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if write.calls != 1 {
		t.Fatalf("write calls = %d, want 1 (GET must not run a reconciliation)", write.calls)
	}
}

// TestHTTP_AdminOrderActionsMapErrors proves the query/close routes are
// admin-only, POST-only and map the capability errors onto their status codes.
func TestHTTP_AdminOrderActionsMapErrors(t *testing.T) {
	write := &fakeAdminWrite{order: api.PaymentOrder{ID: "order-1", Status: "paid"}}
	anonymous := newHandlerWithWrite(t, &fakePay{}, &fakeAdmin{}, write,
		func(*http.Request) (string, error) { return "", errors.New("forbidden") })
	for _, path := range []string{"/payment/admin/orders/order-1/query", "/payment/admin/orders/order-1/close"} {
		if rec := serve(anonymous, httptest.NewRequest(http.MethodPost, path, nil)); rec.Code != http.StatusForbidden {
			t.Fatalf("%s anonymous status = %d, want 403", path, rec.Code)
		}
	}
	if write.calls != 0 {
		t.Fatalf("anonymous requests reached the write port (%d calls)", write.calls)
	}

	handler := newHandlerWithWrite(t, &fakePay{}, &fakeAdmin{}, write, adminAllowed)
	for _, path := range []string{"/payment/admin/orders/order-1/query", "/payment/admin/orders/order-1/close"} {
		if rec := serve(handler, httptest.NewRequest(http.MethodGet, path, nil)); rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s GET status = %d, want 405", path, rec.Code)
		}
		rec := serve(handler, httptest.NewRequest(http.MethodPost, path, nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"id":"order-1"`) {
			t.Fatalf("%s status = %d, body=%s", path, rec.Code, rec.Body.String())
		}
		if write.actor != "admin-1" || write.orderID != "order-1" {
			t.Fatalf("%s got actor=%q order=%q", path, write.actor, write.orderID)
		}
	}

	cases := []struct {
		name       string
		err        error
		wantStatus int
	}{
		{"unknown order", api.ErrNotFound, http.StatusNotFound},
		{"state conflict", api.ErrIllegalTransition, http.StatusConflict},
		{"bad request", api.ErrInvalidRequest, http.StatusBadRequest},
		{"provider down", api.ErrGatewayUnavailable, http.StatusBadGateway},
		{"store down", api.ErrStoreUnavailable, http.StatusServiceUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			write.err = tc.err
			rec := serve(handler, httptest.NewRequest(http.MethodPost, "/payment/admin/orders/order-1/query", nil))
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body=%s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
		})
	}
}

// TestHTTP_AdminOrderRefundRoute proves the refund action is admin-only,
// POST-only, decodes the optional reason body, and passes the session actor and
// path order id to the write port without trusting any body field.
func TestHTTP_AdminOrderRefundRoute(t *testing.T) {
	write := &fakeAdminWrite{order: api.PaymentOrder{ID: "order-1", Status: "refunded"}}
	anonymous := newHandlerWithWrite(t, &fakePay{}, &fakeAdmin{}, write,
		func(*http.Request) (string, error) { return "", errors.New("forbidden") })
	if rec := serve(anonymous, httptest.NewRequest(http.MethodPost, "/payment/admin/orders/order-1/refund", nil)); rec.Code != http.StatusForbidden {
		t.Fatalf("anonymous status = %d, want 403", rec.Code)
	}
	if write.calls != 0 {
		t.Fatalf("anonymous request reached the write port (%d calls)", write.calls)
	}

	handler := newHandlerWithWrite(t, &fakePay{}, &fakeAdmin{}, write, adminAllowed)
	if rec := serve(handler, httptest.NewRequest(http.MethodGet, "/payment/admin/orders/order-1/refund", nil)); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET status = %d, want 405", rec.Code)
	}

	// An empty body is acceptable: the reason is optional.
	rec := serve(handler, httptest.NewRequest(http.MethodPost, "/payment/admin/orders/order-1/refund", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"id":"order-1"`) {
		t.Fatalf("empty body status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if write.actor != "admin-1" || write.orderID != "order-1" || write.refundReq.Reason != "" {
		t.Fatalf("write got actor=%q order=%q req=%+v", write.actor, write.orderID, write.refundReq)
	}

	// A reason body is forwarded; an unknown field or trailing value is refused.
	rec = serve(handler, httptest.NewRequest(http.MethodPost, "/payment/admin/orders/order-1/refund",
		strings.NewReader(`{"reason":"operator reversal"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("reason body status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if write.refundReq.Reason != "operator reversal" {
		t.Fatalf("refund reason = %q, want %q", write.refundReq.Reason, "operator reversal")
	}
	for _, body := range []string{`{"reason":"x","actor":"admin-2"}`, `{"reason":"x"}{"reason":"y"}`} {
		rec := serve(handler, httptest.NewRequest(http.MethodPost, "/payment/admin/orders/order-1/refund", strings.NewReader(body)))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("body %q status = %d, want 400", body, rec.Code)
		}
	}
}

// TestHTTP_AdminExportsRequireAdminAndStreamCSVHeaders proves the three
// administrator export routes are admin-only, GET-only, ignore pagination, pass
// the documented filters to the export port, and stream an attachment CSV with
// the no-store / nosniff headers and the per-route file name.
func TestHTTP_AdminExportsRequireAdminAndStreamCSVHeaders(t *testing.T) {
	const csvBody = "\ufeffid,kind\r\n1,matched\r\n"
	export := &fakeAdminExport{body: []byte(csvBody)}
	anonymous := newHandlerWithPorts(t, &fakePay{}, &fakeAdmin{}, &fakeAdminWrite{}, export,
		func(*http.Request) (string, error) { return "", errors.New("forbidden") })
	paths := []string{
		"/payment/admin/orders/export.csv",
		"/payment/admin/reconciliations/export.csv",
		"/payment/admin/reconciliations/run-1/items/export.csv",
	}
	for _, path := range paths {
		if rec := serve(anonymous, httptest.NewRequest(http.MethodGet, path, nil)); rec.Code != http.StatusForbidden {
			t.Fatalf("anonymous %s status = %d, want 403", path, rec.Code)
		}
	}
	if export.calls != 0 {
		t.Fatalf("anonymous requests reached the export port (%d calls)", export.calls)
	}

	handler := newHandlerWithPorts(t, &fakePay{}, &fakeAdmin{}, &fakeAdminWrite{}, export, adminAllowed)
	for _, path := range paths {
		rec := serve(handler, httptest.NewRequest(http.MethodPost, path, nil))
		if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET" {
			t.Fatalf("POST %s status = %d Allow=%q, want 405 GET", path, rec.Code, rec.Header().Get("Allow"))
		}
	}
	if export.calls != 0 {
		t.Fatalf("non-GET requests reached the export port (%d calls)", export.calls)
	}

	// Orders export: the list filters are forwarded, while page / page_size are
	// not parsed at all (an invalid page is ignored, not a 400).
	rec := serve(handler, httptest.NewRequest(http.MethodGet,
		"/payment/admin/orders/export.csv?status=paid&keyword=k1&provider=testpay&time_field=credited&from=2026-12-01&to=2026-12-18&page=abc&page_size=999999", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("orders export status = %d, body=%s", rec.Code, rec.Body.String())
	}
	assertCSVResponse(t, rec, "payment-orders.csv", csvBody)
	gotOrder := export.order
	if gotOrder.Status != "paid" || gotOrder.Keyword != "k1" || gotOrder.Provider != "testpay" ||
		gotOrder.TimeField != "credited" || gotOrder.From != "2026-12-01" || gotOrder.To != "2026-12-18" ||
		gotOrder.Page != 0 || gotOrder.PageSize != 0 {
		t.Fatalf("order export query = %+v", gotOrder)
	}

	// Reconciliation runs export: status and day range only.
	rec = serve(handler, httptest.NewRequest(http.MethodGet,
		"/payment/admin/reconciliations/export.csv?status=done&from=2026-12-01&to=2026-12-18&page=7", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("runs export status = %d, body=%s", rec.Code, rec.Body.String())
	}
	assertCSVResponse(t, rec, "payment-reconciliations.csv", csvBody)
	gotRecon := export.recon
	if gotRecon.Status != "done" || gotRecon.From != "2026-12-01" || gotRecon.To != "2026-12-18" ||
		gotRecon.Page != 0 || gotRecon.PageSize != 0 {
		t.Fatalf("run export query = %+v", gotRecon)
	}

	// Reconciliation items export: the run id comes from the path, result is the
	// exact kind filter and pagination is ignored.
	rec = serve(handler, httptest.NewRequest(http.MethodGet,
		"/payment/admin/reconciliations/run-9/items/export.csv?result=missing_order&page=3&page_size=abc", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("items export status = %d, body=%s", rec.Code, rec.Body.String())
	}
	assertCSVResponse(t, rec, "payment-reconciliation-items-run-9.csv", csvBody)
	gotItem := export.item
	if gotItem.RunID != "run-9" || gotItem.Result != "missing_order" || gotItem.Page != 0 || gotItem.PageSize != 0 {
		t.Fatalf("item export query = %+v", gotItem)
	}

	// The removed legacy day-recompute export route is no longer mounted: it is
	// 404, not a stored-run export.
	if rec := serve(handler, httptest.NewRequest(http.MethodGet, "/payment/admin/reconciliations/export?day=2026-12-17", nil)); rec.Code != http.StatusNotFound {
		t.Fatalf("legacy day export status = %d, want 404", rec.Code)
	}
}

func assertCSVResponse(t *testing.T, rec *httptest.ResponseRecorder, filename, body string) {
	t.Helper()
	if got := rec.Header().Get("Content-Type"); got != "text/csv; charset=utf-8" {
		t.Fatalf("Content-Type = %q, want text/csv; charset=utf-8", got)
	}
	if got := rec.Header().Get("Content-Disposition"); got != `attachment; filename="`+filename+`"` {
		t.Fatalf("Content-Disposition = %q, want attachment filename %q", got, filename)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if rec.Body.String() != body {
		t.Fatalf("body = %q, want %q", rec.Body.String(), body)
	}
}

// TestHTTP_AdminExportErrorsStayClassifiedJSON proves an export failure is a
// classified JSON error, never a partial CSV with attachment headers.
func TestHTTP_AdminExportErrorsStayClassifiedJSON(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{"invalid filter", api.ErrInvalidRequest, http.StatusBadRequest, "payment.invalid_request"},
		{"unknown run", api.ErrNotFound, http.StatusNotFound, "payment.not_found"},
		{"run not done", api.ErrIllegalTransition, http.StatusConflict, "payment.illegal_transition"},
		{"over the row cap", api.ErrLimitExceeded, http.StatusTooManyRequests, "payment.limit_exceeded"},
		{"store down", api.ErrStoreUnavailable, http.StatusServiceUnavailable, "payment.unavailable"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			export := &fakeAdminExport{err: tc.err}
			handler := newHandlerWithPorts(t, &fakePay{}, &fakeAdmin{}, &fakeAdminWrite{}, export, adminAllowed)
			for _, path := range []string{
				"/payment/admin/orders/export.csv",
				"/payment/admin/reconciliations/export.csv",
				"/payment/admin/reconciliations/run-1/items/export.csv?result=matched",
			} {
				rec := serve(handler, httptest.NewRequest(http.MethodGet, path, nil))
				if rec.Code != tc.wantStatus {
					t.Fatalf("%s status = %d, want %d (body=%s)", path, rec.Code, tc.wantStatus, rec.Body.String())
				}
				if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
					t.Fatalf("%s error Content-Type = %q, want JSON", path, ct)
				}
				if cd := rec.Header().Get("Content-Disposition"); cd != "" {
					t.Fatalf("%s error carried Content-Disposition %q", path, cd)
				}
				if !strings.Contains(rec.Body.String(), `"code":"`+tc.wantCode+`"`) {
					t.Fatalf("%s error body = %s, want code %q", path, rec.Body.String(), tc.wantCode)
				}
			}
		})
	}
}

// fakeProductWrite is the narrow AdminProductWrite seam the product routes
// project onto. It records the actor and the product it was handed.
type fakeProductWrite struct {
	product api.Product
	err     error
	actor   string
	calls   int
}

func (f *fakeProductWrite) CreateProduct(_ context.Context, actorUserID string, p api.Product) (api.Product, error) {
	f.calls++
	f.actor = actorUserID
	if p.ID == "" {
		p.ID = "p-created"
	}
	f.product = p
	return p, f.err
}

func (f *fakeProductWrite) UpdateProduct(_ context.Context, actorUserID string, p api.Product) (api.Product, error) {
	f.calls++
	f.actor = actorUserID
	f.product = p
	return p, f.err
}

func (f *fakeProductWrite) ActivateProduct(_ context.Context, actorUserID, id string, active bool) (api.Product, error) {
	f.calls++
	f.actor = actorUserID
	f.product.ID = id
	f.product.Active = active
	return f.product, f.err
}

// newProductHandler builds a handler whose product read comes from admin and
// whose product write comes from write.
func newProductHandler(t *testing.T, admin api.PaymentAdminRead, write api.AdminProductWrite) *Handler {
	t.Helper()
	handler, err := New(Deps{
		Pay:               &fakePay{},
		Admin:             admin,
		AdminWrite:        &fakeAdminWrite{},
		AdminExport:       &fakeAdminExport{},
		AdminProductWrite: write,
		UserID:            func(*http.Request) (string, bool) { return "u1", true },
		AdminActor:        adminAllowed,
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return handler
}

// TestHTTP_AdminProductsListPassesFiltersAndPaging proves GET
// /payment/admin/products projects the paging and the two filters onto the read
// port and returns the paged envelope.
func TestHTTP_AdminProductsListPassesFiltersAndPaging(t *testing.T) {
	admin := &fakeAdmin{productPage: api.ProductPage{
		Products: []api.Product{{ID: "p-1", Name: "credits", Active: true}},
		Total:    1, Page: 2, PageSize: 5,
	}}
	handler := newProductHandler(t, admin, &fakeProductWrite{})

	rec := serve(handler, httptest.NewRequest(http.MethodGet,
		"/payment/admin/products?page=2&page_size=5&active=false&keyword=cre", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}
	if admin.productCalls != 1 {
		t.Fatalf("list calls = %d, want 1", admin.productCalls)
	}
	got := admin.productQuery
	if got.Page != 2 || got.PageSize != 5 || got.Keyword != "cre" {
		t.Fatalf("query = %+v", got)
	}
	if got.Active == nil || *got.Active {
		t.Fatalf("active filter = %+v, want false", got.Active)
	}
	var page api.ProductPage
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatalf("decode page: %v (body=%s)", err, rec.Body.String())
	}
	if page.Total != 1 || page.Page != 2 || page.PageSize != 5 || len(page.Products) != 1 || page.Products[0].ID != "p-1" {
		t.Fatalf("page = %+v", page)
	}
}

// TestHTTP_AdminProductsListEmptyIsAnArray proves an empty catalogue is still a
// paged envelope whose Products is an array, never a missing key.
func TestHTTP_AdminProductsListEmptyIsAnArray(t *testing.T) {
	admin := &fakeAdmin{productPage: api.ProductPage{
		Products: []api.Product{}, Total: 0, Page: 1, PageSize: api.DefaultPageSize,
	}}
	handler := newProductHandler(t, admin, &fakeProductWrite{})

	rec := serve(handler, httptest.NewRequest(http.MethodGet, "/payment/admin/products", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"products":[]`) || !strings.Contains(body, `"total":0`) {
		t.Fatalf("empty body = %s", body)
	}
	if admin.productQuery.Page != 0 || admin.productQuery.PageSize != 0 || admin.productQuery.Active != nil {
		t.Fatalf("unfiltered query = %+v", admin.productQuery)
	}
}

// TestHTTP_AdminProductsListMatchesTheWriteDTO proves the list returns the same
// Product DTO (same field set and values) the create route answers with.
func TestHTTP_AdminProductsListMatchesTheWriteDTO(t *testing.T) {
	admin := &fakeAdmin{}
	write := &fakeProductWrite{}
	handler := newProductHandler(t, admin, write)

	created := serve(handler, httptest.NewRequest(http.MethodPost, "/payment/admin/products",
		strings.NewReader(`{"name":"credits 100","kind":"credits","price_cents":100,"currency":"CNY","stock":5,"active":true}`)))
	if created.Code != http.StatusOK {
		t.Fatalf("create status = %d, want 200 (body=%s)", created.Code, created.Body.String())
	}
	if write.actor != "admin-1" {
		t.Fatalf("create actor = %q, want the session actor", write.actor)
	}

	admin.productPage = api.ProductPage{
		Products: []api.Product{write.product}, Total: 1, Page: 1, PageSize: api.DefaultPageSize,
	}
	listed := serve(handler, httptest.NewRequest(http.MethodGet, "/payment/admin/products", nil))
	if listed.Code != http.StatusOK {
		t.Fatalf("list status = %d, want 200 (body=%s)", listed.Code, listed.Body.String())
	}

	var createdRow map[string]any
	if err := json.Unmarshal(created.Body.Bytes(), &createdRow); err != nil {
		t.Fatalf("decode created: %v", err)
	}
	var listedPage struct {
		Products []map[string]any
	}
	if err := json.Unmarshal(listed.Body.Bytes(), &listedPage); err != nil {
		t.Fatalf("decode listed: %v", err)
	}
	if len(listedPage.Products) != 1 {
		t.Fatalf("listed products = %d, want 1", len(listedPage.Products))
	}
	listedRow := listedPage.Products[0]
	if len(listedRow) != len(createdRow) {
		t.Fatalf("listed keys = %v, created keys = %v", listedRow, createdRow)
	}
	for key, want := range createdRow {
		got, ok := listedRow[key]
		if !ok {
			t.Fatalf("listed product is missing %q: %v", key, listedRow)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("listed %q = %#v, created %q = %#v", key, got, key, want)
		}
	}
}

// TestHTTP_AdminProductsWriteRouteStaysPostOnly proves the product write route
// keeps its method contract now that the same path also serves GET.
func TestHTTP_AdminProductsWriteRouteStaysPostOnly(t *testing.T) {
	handler := newProductHandler(t, &fakeAdmin{}, &fakeProductWrite{})
	rec := serve(handler, httptest.NewRequest(http.MethodPut, "/payment/admin/products", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405 (body=%s)", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Allow"); got != "GET, POST" {
		t.Fatalf("Allow = %q, want GET, POST", got)
	}
}

// TestHTTP_AdminProductsListRejectsBadActiveAndAnonymous proves the active
// filter is validated before the read port is asked, and that the route needs a
// live administrator session.
func TestHTTP_AdminProductsListRejectsBadActiveAndAnonymous(t *testing.T) {
	admin := &fakeAdmin{}
	handler := newProductHandler(t, admin, &fakeProductWrite{})
	rec := serve(handler, httptest.NewRequest(http.MethodGet, "/payment/admin/products?active=maybe", nil))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"code":"payment.query"`) {
		t.Fatalf("bad active = %d %s", rec.Code, rec.Body.String())
	}
	if admin.productCalls != 0 {
		t.Fatalf("invalid filter reached the read port %d times", admin.productCalls)
	}

	anonymous, err := New(Deps{
		Pay:               &fakePay{},
		Admin:             admin,
		AdminWrite:        &fakeAdminWrite{},
		AdminExport:       &fakeAdminExport{},
		AdminProductWrite: &fakeProductWrite{},
		UserID:            func(*http.Request) (string, bool) { return "", false },
		AdminActor:        func(*http.Request) (string, error) { return "", errors.New("no session") },
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	rec = serve(anonymous, httptest.NewRequest(http.MethodGet, "/payment/admin/products", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("anonymous status = %d, want 403 (body=%s)", rec.Code, rec.Body.String())
	}
}

// TestHTTP_AdminProductsListMapsStoreErrors proves a read failure stays a
// classified JSON error.
func TestHTTP_AdminProductsListMapsStoreErrors(t *testing.T) {
	handler := newProductHandler(t, &fakeAdmin{err: api.ErrStoreUnavailable}, &fakeProductWrite{})
	rec := serve(handler, httptest.NewRequest(http.MethodGet, "/payment/admin/products", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503 (body=%s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"code":"payment.unavailable"`) {
		t.Fatalf("body = %s", rec.Body.String())
	}
}

// fakeChannelRead is the narrow AdminChannelRead seam the channel list routes
// project onto. Its catalogue and config slices are left nil unless a test
// fills them; the surface must still serialize them as arrays.
type fakeChannelRead struct {
	catalog []api.ChannelCatalogView
	configs []api.ChannelConfigView
	err     error
}

func (f *fakeChannelRead) ListChannelCatalog(_ context.Context) ([]api.ChannelCatalogView, error) {
	return f.catalog, f.err
}

func (f *fakeChannelRead) ListChannelConfigs(_ context.Context) ([]api.ChannelConfigView, error) {
	return f.configs, f.err
}

func (f *fakeChannelRead) GetChannelConfig(_ context.Context, _ string) (api.ChannelConfigView, error) {
	return api.ChannelConfigView{}, f.err
}

func (f *fakeChannelRead) GetPaymentSettings(_ context.Context) (api.PaymentSettings, error) {
	return api.PaymentSettings{}, f.err
}

func newChannelHandler(t *testing.T, read api.AdminChannelRead) *Handler {
	t.Helper()
	handler, err := New(Deps{
		Pay:               &fakePay{},
		Admin:             &fakeAdmin{},
		AdminWrite:        &fakeAdminWrite{},
		AdminExport:       &fakeAdminExport{},
		AdminChannelRead:  read,
		AdminProductWrite: &fakeProductWrite{},
		UserID:            func(*http.Request) (string, bool) { return "u1", true },
		AdminActor:        adminAllowed,
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return handler
}

// assertWireListIsArray pins the boundary invariant: the named list field
// decodes to an array (possibly empty) and the raw body never renders it as
// null.
func assertWireListIsArray(t *testing.T, body, field string) {
	t.Helper()
	var decoded map[string]any
	if err := json.Unmarshal([]byte(body), &decoded); err != nil {
		t.Fatalf("decode body %q: %v", body, err)
	}
	value, ok := decoded[field]
	if !ok {
		t.Fatalf("body missing %q: %s", field, body)
	}
	if _, ok := value.([]any); !ok {
		t.Fatalf("%s = %#v, want an array", field, value)
	}
	if strings.Contains(body, `"`+field+`":null`) {
		t.Fatalf("%s serialized as null: %s", field, body)
	}
}

// TestHTTP_ListResponsesMarshalEmptySlicesAsArrays pins the surface-boundary
// invariant: every wire list is modeled as T[], never T[] | null. A port
// returning a nil slice (zero-value page, empty catalogue, empty report items)
// reaches the HTTP body as []; this normalization lives at the surface only, the
// capability and contracttest Memory keep their own nil-slice convention.
func TestHTTP_ListResponsesMarshalEmptySlicesAsArrays(t *testing.T) {
	t.Run("orders", func(t *testing.T) {
		admin := &fakeAdmin{}
		handler := newHandler(t, &fakePay{}, admin, adminAllowed)
		rec := serve(handler, httptest.NewRequest(http.MethodGet, "/payment/admin/orders", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
		}
		assertWireListIsArray(t, rec.Body.String(), "orders")
	})

	t.Run("reconciliation runs", func(t *testing.T) {
		admin := &fakeAdmin{}
		handler := newHandler(t, &fakePay{}, admin, adminAllowed)
		rec := serve(handler, httptest.NewRequest(http.MethodGet, "/payment/admin/reconciliations", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
		}
		assertWireListIsArray(t, rec.Body.String(), "runs")
	})

	t.Run("reconciliation items", func(t *testing.T) {
		admin := &fakeAdmin{}
		handler := newHandler(t, &fakePay{}, admin, adminAllowed)
		rec := serve(handler, httptest.NewRequest(http.MethodGet, "/payment/admin/reconciliations/run-1/items", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
		}
		assertWireListIsArray(t, rec.Body.String(), "items")
	})

	t.Run("products", func(t *testing.T) {
		admin := &fakeAdmin{}
		handler := newProductHandler(t, admin, &fakeProductWrite{})
		rec := serve(handler, httptest.NewRequest(http.MethodGet, "/payment/admin/products", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
		}
		assertWireListIsArray(t, rec.Body.String(), "products")
	})

	t.Run("reconciliation report items", func(t *testing.T) {
		write := &fakeAdminWrite{}
		handler := newHandlerWithWrite(t, &fakePay{}, &fakeAdmin{}, write, adminAllowed)
		rec := serve(handler, httptest.NewRequest(http.MethodPost,
			"/payment/admin/reconciliations", strings.NewReader(`{"day":"2026-12-17"}`)))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
		}
		assertWireListIsArray(t, rec.Body.String(), "items")
	})

	t.Run("channel catalogue", func(t *testing.T) {
		handler := newChannelHandler(t, &fakeChannelRead{})
		rec := serve(handler, httptest.NewRequest(http.MethodGet, "/payment/admin/channels/catalog", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
		}
		if strings.TrimSpace(rec.Body.String()) != "[]" {
			t.Fatalf("catalogue = %s, want []", rec.Body.String())
		}
	})

	t.Run("channel configs", func(t *testing.T) {
		handler := newChannelHandler(t, &fakeChannelRead{})
		rec := serve(handler, httptest.NewRequest(http.MethodGet, "/payment/admin/channels", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
		}
		if strings.TrimSpace(rec.Body.String()) != "[]" {
			t.Fatalf("configs = %s, want []", rec.Body.String())
		}
	})
}
