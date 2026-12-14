package http

import (
	"context"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bashart/backend/capability/billing/api"
)

type fakeWallet struct {
	entries     []api.LedgerEntry
	total       int64
	err         error
	last        api.LedgerEntry
	ledgerCalls int
}

func (f *fakeWallet) Account(context.Context, string) (api.Account, error) {
	return api.Account{}, f.err
}

func (f *fakeWallet) Ledger(_ context.Context, _, entryType string, limit, offset int) ([]api.LedgerEntry, int64, error) {
	f.ledgerCalls++
	if f.err != nil {
		return nil, 0, f.err
	}
	f.last.EntryType = entryType
	return f.entries, f.total, nil
}

func (f *fakeWallet) Redeem(context.Context, string, string, string) (api.Account, error) {
	return api.Account{}, f.err
}

func (f *fakeWallet) CreateRedeemBatch(context.Context, string, big.Int, int, string) (api.RedeemBatch, error) {
	return api.RedeemBatch{}, f.err
}

func (f *fakeWallet) AdminGrant(context.Context, string, string, big.Int, string) (api.Account, error) {
	return api.Account{}, f.err
}

type fakeOrders struct {
	order       api.Order
	err         error
	refundActor string
	adminActor  string
}

func (f *fakeOrders) Reserve(context.Context, api.ReserveRequest) (api.Order, error) {
	return f.order, f.err
}

func (f *fakeOrders) MarkRunning(context.Context, string, string) (api.Order, error) {
	return f.order, f.err
}

func (f *fakeOrders) Settle(context.Context, string, big.Int) (api.Order, error) {
	return f.order, f.err
}

func (f *fakeOrders) Refund(_ context.Context, _ string, _ big.Int, actor, _ string) (api.Order, error) {
	f.refundActor = actor
	return f.order, f.err
}

func (f *fakeOrders) MarkUncertain(context.Context, string, string) (api.Order, error) {
	return f.order, f.err
}

func (f *fakeOrders) AdminResolve(_ context.Context, actor, _, _ string, _ big.Int, _ string) (api.Order, error) {
	f.adminActor = actor
	return f.order, f.err
}

type fakePay struct {
	order        api.PaymentOrder
	report       api.ReconcileReport
	csv          []byte
	err          error
	notification api.Notification
}

func (f *fakePay) CreateOrder(context.Context, string, string, string) (api.PaymentOrder, error) {
	return f.order, f.err
}

func (f *fakePay) HandleNotify(_ context.Context, notification api.Notification) (api.PaymentOrder, error) {
	f.notification = notification
	return f.order, f.err
}

func (f *fakePay) Reconcile(context.Context, string) (api.ReconcileReport, error) {
	return f.report, f.err
}

func (f *fakePay) ExportCSV(context.Context, string) ([]byte, error) {
	return f.csv, f.err
}

func newHandler(t *testing.T, wallet api.Wallet, orders api.OrderManager, pay api.Pay) *Handler {
	t.Helper()
	return newHandlerWithAuth(t, wallet, orders, pay,
		func(*http.Request) (string, bool) { return "u1", true },
		func(*http.Request) (string, error) { return "admin-1", nil })
}

func newHandlerWithAuth(t *testing.T, wallet api.Wallet, orders api.OrderManager, pay api.Pay,
	userID func(*http.Request) (string, bool), adminActor func(*http.Request) (string, error)) *Handler {
	t.Helper()
	handler, err := New(Deps{Wallet: wallet, Orders: orders, Pay: pay, UserID: userID, AdminActor: adminActor})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return handler
}

// TestNew_RequiresPorts fails closed.
func TestNew_RequiresPorts(t *testing.T) {
	if _, err := New(Deps{}); err == nil {
		t.Fatal("empty Deps accepted")
	}
}

// TestServeHTTP_LedgerPagesOneUser is the ledger read route.
func TestServeHTTP_LedgerPagesOneUser(t *testing.T) {
	wallet := &fakeWallet{entries: []api.LedgerEntry{{ID: "e1", EntryType: "payment_topup"}}, total: 1}
	handler := newHandler(t, wallet, &fakeOrders{}, &fakePay{})
	request := httptest.NewRequest(http.MethodGet, "/billing/ledger?user_id=u1&entry_type=income&limit=10", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"total":1`) || !strings.Contains(response.Body.String(), `"e1"`) {
		t.Fatalf("body = %s", response.Body.String())
	}
	if wallet.last.EntryType != "income" {
		t.Fatalf("entry_type = %q", wallet.last.EntryType)
	}
}

// TestServeHTTP_LedgerRejectsBadPagination keeps the query bounded.
func TestServeHTTP_LedgerRejectsBadPagination(t *testing.T) {
	handler := newHandler(t, &fakeWallet{}, &fakeOrders{}, &fakePay{})
	cases := []string{
		"/billing/ledger",
		"/billing/ledger?user_id=u1&limit=x",
		"/billing/ledger?user_id=u1&offset=x",
	}
	for _, target := range cases {
		request := httptest.NewRequest(http.MethodGet, target, nil)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d", target, response.Code)
		}
	}
	over := httptest.NewRecorder()
	handlerOver := newHandler(t, &fakeWallet{err: api.ErrLimitExceeded}, &fakeOrders{}, &fakePay{})
	handlerOver.ServeHTTP(over, httptest.NewRequest(http.MethodGet, "/billing/ledger?user_id=u1&limit=101", nil))
	if over.Code != http.StatusTooManyRequests {
		t.Fatalf("limit exceeded status = %d", over.Code)
	}
}

// TestServeHTTP_OrderCommands dispatches the reserve action.
func TestServeHTTP_OrderCommands(t *testing.T) {
	orders := &fakeOrders{order: api.Order{ID: "o1", Status: "reserved"}}
	handler := newHandler(t, &fakeWallet{}, orders, &fakePay{})
	body := `{"action":"reserve","user_id":"u1","capability":"text","idempotency_key":"k1","microcredits":300}`
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/billing/orders", strings.NewReader(body)))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"o1"`) {
		t.Fatalf("body = %s", response.Body.String())
	}

	bad := httptest.NewRecorder()
	handler.ServeHTTP(bad, httptest.NewRequest(http.MethodPost, "/billing/orders", strings.NewReader(`{"action":"explode"}`)))
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("unknown action status = %d", bad.Code)
	}
}

func TestServeHTTP_RejectsAnonymousLedgerAndCrossUserRead(t *testing.T) {
	wallet := &fakeWallet{entries: []api.LedgerEntry{{ID: "e1"}}, total: 1}
	handler := newHandlerWithAuth(t, wallet, &fakeOrders{}, &fakePay{},
		func(*http.Request) (string, bool) { return "", false },
		func(*http.Request) (string, error) { return "", errors.New("denied") })
	resp := httptest.NewRecorder()
	handler.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/billing/ledger?user_id=u1", nil))
	if resp.Code != http.StatusUnauthorized || wallet.ledgerCalls != 0 {
		t.Fatalf("anonymous ledger status = %d calls=%d", resp.Code, wallet.ledgerCalls)
	}

	other := httptest.NewRecorder()
	newHandler(t, wallet, &fakeOrders{}, &fakePay{}).ServeHTTP(other,
		httptest.NewRequest(http.MethodGet, "/billing/ledger?user_id=u2", nil))
	if other.Code != http.StatusForbidden {
		t.Fatalf("cross-user ledger status = %d body=%s", other.Code, other.Body.String())
	}
}

func TestServeHTTP_RequiresAuthForOrderCommands(t *testing.T) {
	orders := &fakeOrders{order: api.Order{ID: "o1"}}
	handler := newHandlerWithAuth(t, &fakeWallet{}, orders, &fakePay{},
		func(*http.Request) (string, bool) { return "u1", true },
		func(*http.Request) (string, error) { return "", errors.New("denied") })

	cases := []struct {
		name   string
		body   string
		status int
	}{
		{"reserve for another user", `{"action":"reserve","user_id":"u2","capability":"text","idempotency_key":"k1","microcredits":300}`, http.StatusForbidden},
		{"running", `{"action":"running","order_id":"o1","provider_req_id":"p1"}`, http.StatusForbidden},
		{"settle", `{"action":"settle","order_id":"o1","microcredits":300}`, http.StatusForbidden},
		{"refund", `{"action":"refund","order_id":"o1","microcredits":300,"actor_user_id":"spoofed"}`, http.StatusForbidden},
		{"uncertain", `{"action":"uncertain","order_id":"o1","reason":"x"}`, http.StatusForbidden},
		{"resolve", `{"action":"resolve","order_id":"o1","actor_user_id":"spoofed","admin_action":"refund","microcredits":300}`, http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := httptest.NewRecorder()
			handler.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/billing/orders", strings.NewReader(tc.body)))
			if resp.Code != tc.status {
				t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
			}
		})
	}
	if orders.refundActor != "" || orders.adminActor != "" {
		t.Fatalf("unauthorized calls reached orders: %+v", orders)
	}
}

func TestServeHTTP_UsesAuthenticatedAdminActorAndExport(t *testing.T) {
	orders := &fakeOrders{order: api.Order{ID: "o1"}}
	pay := &fakePay{csv: []byte("day,kind\n2026-12-13,matched\n")}
	handler := newHandler(t, &fakeWallet{}, orders, pay)

	body := `{"action":"refund","order_id":"o1","microcredits":300,"actor_user_id":"spoofed","reason":"test"}`
	resp := httptest.NewRecorder()
	handler.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/billing/orders", strings.NewReader(body)))
	if resp.Code != http.StatusOK || orders.refundActor != "admin-1" {
		t.Fatalf("refund status = %d actor=%q body=%s", resp.Code, orders.refundActor, resp.Body.String())
	}

	denied := newHandlerWithAuth(t, &fakeWallet{}, &fakeOrders{}, pay,
		func(*http.Request) (string, bool) { return "u1", true },
		func(*http.Request) (string, error) { return "", errors.New("denied") })
	export := httptest.NewRecorder()
	denied.ServeHTTP(export, httptest.NewRequest(http.MethodGet, "/billing/recon/export?day=2026-12-13", nil))
	if export.Code != http.StatusForbidden {
		t.Fatalf("non-admin export status = %d body=%s", export.Code, export.Body.String())
	}
}

// TestServeHTTP_NotifyReadsTheRawBody keeps the signature material untouched.
func TestServeHTTP_NotifyReadsTheRawBody(t *testing.T) {
	pay := &fakePay{order: api.PaymentOrder{ID: "p1", Status: "paid"}}
	handler := newHandler(t, &fakeWallet{}, &fakeOrders{}, pay)
	request := httptest.NewRequest(http.MethodPost, "/billing/pay/notify?provider_order_id=provider-1", strings.NewReader(`{"paid":true}`))
	request.Header.Set("X-Pay-Signature", "sig")
	request.Header.Set("X-Pay-Provider", "testpay")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	if string(pay.notification.Raw) != `{"paid":true}` || pay.notification.Signature != "sig" {
		t.Fatalf("notification = %+v", pay.notification)
	}
	if pay.notification.ProviderOrderID != "provider-1" {
		t.Fatalf("provider order id = %q", pay.notification.ProviderOrderID)
	}
}

// TestServeHTTP_NotifyRejectsAnOversizeBody is the 1MB surface gate.
func TestServeHTTP_NotifyRejectsAnOversizeBody(t *testing.T) {
	handler := newHandler(t, &fakeWallet{}, &fakeOrders{}, &fakePay{})
	payload := strings.Repeat("a", (1<<20)+10)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/billing/pay/notify", strings.NewReader(payload)))
	if response.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d", response.Code)
	}
}

// TestServeHTTP_ExportStreamsCSV pins the media type and attachment header.
func TestServeHTTP_ExportStreamsCSV(t *testing.T) {
	pay := &fakePay{csv: []byte("day,kind\n2026-12-13,matched\n")}
	handler := newHandler(t, &fakeWallet{}, &fakeOrders{}, pay)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/billing/recon/export?day=2026-12-13", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d", response.Code)
	}
	if contentType := response.Header().Get("Content-Type"); !strings.HasPrefix(contentType, "text/csv") {
		t.Fatalf("content-type = %q", contentType)
	}
	if disposition := response.Header().Get("Content-Disposition"); !strings.Contains(disposition, "2026-12-13.csv") {
		t.Fatalf("disposition = %q", disposition)
	}
}

// TestServeHTTP_MapsClassifiedErrors pins the status table.
func TestServeHTTP_MapsClassifiedErrors(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		status int
	}{
		{"invalid", api.ErrInvalidRequest, http.StatusBadRequest},
		{"signature", api.ErrSignatureInvalid, http.StatusBadRequest},
		{"credits", api.ErrInsufficientCredits, http.StatusPaymentRequired},
		{"refund", api.ErrRefundExceeds, http.StatusConflict},
		{"transition", api.ErrIllegalTransition, http.StatusConflict},
		{"missing", api.ErrNotFound, http.StatusNotFound},
		{"limit", api.ErrLimitExceeded, http.StatusTooManyRequests},
		{"store", api.ErrStoreUnavailable, http.StatusServiceUnavailable},
		{"unknown", errors.New("mystery"), http.StatusInternalServerError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			handler := newHandler(t, &fakeWallet{err: tc.err}, &fakeOrders{}, &fakePay{})
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/billing/ledger?user_id=u1", nil))
			if response.Code != tc.status {
				t.Fatalf("status = %d, want %d (body %s)", response.Code, tc.status, response.Body.String())
			}
			if strings.Contains(response.Body.String(), "mystery") {
				t.Fatalf("internal detail leaked: %s", response.Body.String())
			}
		})
	}
}

// TestServeHTTP_RoutesAndMethods keeps unknown routes and verbs honest.
func TestServeHTTP_RoutesAndMethods(t *testing.T) {
	handler := newHandler(t, &fakeWallet{}, &fakeOrders{}, &fakePay{})
	cases := []struct {
		method string
		target string
		status int
	}{
		{http.MethodGet, "/billing/unknown", http.StatusNotFound},
		{http.MethodDelete, "/billing/ledger?user_id=u1", http.StatusMethodNotAllowed},
		{http.MethodGet, "/billing/orders", http.StatusMethodNotAllowed},
		{http.MethodGet, "/billing/pay/notify", http.StatusMethodNotAllowed},
		{http.MethodPost, "/billing/recon/export?day=2026-12-13", http.StatusMethodNotAllowed},
		{http.MethodGet, "/billing/recon/export", http.StatusBadRequest},
	}
	for _, tc := range cases {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(tc.method, tc.target, nil))
		if response.Code != tc.status {
			t.Errorf("%s %s: status = %d, want %d", tc.method, tc.target, response.Code, tc.status)
		}
	}
}

// TestServeHTTP_RejectsUnknownJSONFields keeps the wire shape closed.
func TestServeHTTP_RejectsUnknownJSONFields(t *testing.T) {
	handler := newHandler(t, &fakeWallet{}, &fakeOrders{}, &fakePay{})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/billing/orders", strings.NewReader(`{"surprise":true}`)))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d", response.Code)
	}
}
