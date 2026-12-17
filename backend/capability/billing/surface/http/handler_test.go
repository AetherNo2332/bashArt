package http

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bashart/backend/capability/billing/api"
)

// Test callers travel in the request context so each case can choose what the
// injected UserID and AdminActor ports resolve. The handler itself never reads
// a header or a body field for the principal; production wiring reads the
// identity session instead.
type callerKey struct{}
type adminKey struct{}

const (
	userOneID   = "u1"
	userTwoID   = "u2"
	adminUserID = "admin-1"
)

// asUser marks the request with the caller the UserID port resolved.
func asUser(r *http.Request, userID string) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), callerKey{}, userID))
}

// asAdmin marks the request with the administrator the AdminActor port
// resolved. An administrator session is also a logged-in account.
func asAdmin(r *http.Request, adminID string) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), adminKey{}, adminID))
}

// adminRequest builds a request for the administrator account.
func adminRequest(method, target, body string) *http.Request {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	return asAdmin(asUser(req, adminUserID), adminUserID)
}

type fakeWallet struct {
	entries     []api.LedgerEntry
	total       int64
	err         error
	last        api.LedgerEntry
	ledgerCalls int
	lastUserID  string
	account     api.Account
	batch       api.RedeemBatch
	referrer    string
	calls       []walletCall
}

type walletCall struct {
	kind   string
	userID string
	actor  string
	code   string
	ip     string
	memo   string
	count  int
	amount big.Int
}

func (f *fakeWallet) Account(_ context.Context, userID string) (api.Account, error) {
	f.calls = append(f.calls, walletCall{kind: "account", userID: userID})
	return f.account, f.err
}

func (f *fakeWallet) Ledger(_ context.Context, userID, entryType string, limit, offset int) ([]api.LedgerEntry, int64, error) {
	f.ledgerCalls++
	f.lastUserID = userID
	if f.err != nil {
		return nil, 0, f.err
	}
	f.last.EntryType = entryType
	return f.entries, f.total, nil
}

func (f *fakeWallet) Redeem(_ context.Context, userID, code, clientIP string) (api.Account, error) {
	f.calls = append(f.calls, walletCall{kind: "redeem", userID: userID, code: code, ip: clientIP})
	return f.account, f.err
}

func (f *fakeWallet) CreateRedeemBatch(_ context.Context, actorUserID string, amount big.Int, count int, note string) (api.RedeemBatch, error) {
	f.calls = append(f.calls, walletCall{kind: "batch", actor: actorUserID, amount: amount, count: count, memo: note})
	return f.batch, f.err
}

func (f *fakeWallet) AdminGrant(_ context.Context, actorUserID, userID string, amount big.Int, memo string) (api.Account, error) {
	f.calls = append(f.calls, walletCall{kind: "grant", actor: actorUserID, userID: userID, amount: amount, memo: memo})
	return f.account, f.err
}

func (f *fakeWallet) BindReferral(_ context.Context, code, referredUserID string) (string, error) {
	f.calls = append(f.calls, walletCall{kind: "bind", code: code, userID: referredUserID})
	return f.referrer, f.err
}

// orderCall records one request that reached the OrderManager port. A refused
// request must leave this slice empty.
type orderCall struct {
	action         string
	orderID        string
	providerReq    string
	amount         big.Int
	actor          string
	reason         string
	idempotencyKey string
	adminAction    string
	note           string
	reserve        api.ReserveRequest
	settle         api.SettleRequest
}

type fakeOrders struct {
	order api.Order
	err   error
	calls []orderCall
}

func (f *fakeOrders) Reserve(_ context.Context, req api.ReserveRequest) (api.Order, error) {
	f.calls = append(f.calls, orderCall{action: "reserve", reserve: req})
	return f.order, f.err
}

func (f *fakeOrders) AdminReserve(_ context.Context, actorUserID string, req api.ReserveRequest) (api.Order, error) {
	f.calls = append(f.calls, orderCall{action: "admin_reserve", actor: actorUserID, reserve: req})
	return f.order, f.err
}

func (f *fakeOrders) MarkRunning(_ context.Context, orderID, providerReqID string) (api.Order, error) {
	f.calls = append(f.calls, orderCall{action: "running", orderID: orderID, providerReq: providerReqID})
	return f.order, f.err
}

func (f *fakeOrders) AdminMarkRunning(_ context.Context, actorUserID, orderID, providerReqID string) (api.Order, error) {
	f.calls = append(f.calls, orderCall{action: "admin_running", actor: actorUserID, orderID: orderID, providerReq: providerReqID})
	return f.order, f.err
}

func (f *fakeOrders) Order(_ context.Context, orderID string) (api.Order, error) {
	f.calls = append(f.calls, orderCall{action: "order", orderID: orderID})
	return f.order, f.err
}

func (f *fakeOrders) Settle(_ context.Context, req api.SettleRequest) (api.Order, error) {
	f.calls = append(f.calls, orderCall{action: "settle", orderID: req.OrderID, settle: req})
	return f.order, f.err
}

func (f *fakeOrders) AdminSettle(_ context.Context, actorUserID string, req api.SettleRequest) (api.Order, error) {
	f.calls = append(f.calls, orderCall{action: "admin_settle", actor: actorUserID, orderID: req.OrderID, settle: req})
	return f.order, f.err
}

func (f *fakeOrders) Refund(_ context.Context, orderID string, amount big.Int, actorUserID, reason, idempotencyKey string) (api.Order, error) {
	f.calls = append(f.calls, orderCall{action: "refund", orderID: orderID, amount: amount, actor: actorUserID, reason: reason, idempotencyKey: idempotencyKey})
	return f.order, f.err
}

func (f *fakeOrders) MarkUncertain(_ context.Context, orderID, reason string) (api.Order, error) {
	f.calls = append(f.calls, orderCall{action: "uncertain", orderID: orderID, reason: reason})
	return f.order, f.err
}

func (f *fakeOrders) AdminMarkUncertain(_ context.Context, actorUserID, orderID, reason string) (api.Order, error) {
	f.calls = append(f.calls, orderCall{action: "admin_uncertain", actor: actorUserID, orderID: orderID, reason: reason})
	return f.order, f.err
}

func (f *fakeOrders) Restore(_ context.Context, actorUserID string, req api.SettleRequest) (api.Order, error) {
	f.calls = append(f.calls, orderCall{action: "restore", actor: actorUserID, orderID: req.OrderID, settle: req})
	return f.order, f.err
}

func (f *fakeOrders) AdminResolve(_ context.Context, actorUserID, orderID, action string, amount big.Int, note string) (api.Order, error) {
	f.calls = append(f.calls, orderCall{action: "resolve", actor: actorUserID, orderID: orderID, adminAction: action, amount: amount, note: note})
	return f.order, f.err
}

type fakePay struct {
	order        api.PaymentOrder
	report       api.ReconcileReport
	csv          []byte
	err          error
	notification api.Notification
	notifyCalls  int
	exportCalls  int
}

func (f *fakePay) CreateOrder(context.Context, string, string, string) (api.PaymentOrder, error) {
	return f.order, f.err
}

func (f *fakePay) HandleNotify(_ context.Context, notification api.Notification) (api.PaymentOrder, error) {
	f.notifyCalls++
	f.notification = notification
	return f.order, f.err
}

func (f *fakePay) Reconcile(context.Context, string) (api.ReconcileReport, error) {
	return f.report, f.err
}

func (f *fakePay) ExportCSV(context.Context, string) ([]byte, error) {
	f.exportCalls++
	return f.csv, f.err
}

func newHandler(t *testing.T, wallet api.Wallet, orders api.OrderManager, pay api.Pay) *Handler {
	t.Helper()
	handler, err := New(Deps{
		Wallet: wallet,
		Orders: orders,
		Pay:    pay,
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
		t.Fatalf("new: %v", err)
	}
	return handler
}

// newHandlerWithPorts builds a handler with explicit resolvers, for the cases
// that exercise a misbehaving or empty principal.
func newHandlerWithPorts(t *testing.T, wallet api.Wallet, orders api.OrderManager, pay api.Pay,
	userID func(*http.Request) (string, bool), adminActor func(*http.Request) (string, error)) *Handler {
	t.Helper()
	handler, err := New(Deps{Wallet: wallet, Orders: orders, Pay: pay, UserID: userID, AdminActor: adminActor})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return handler
}

func serve(handler *Handler, request *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, request)
	return rec
}

// TestNew_RequiresPorts fails closed.
func TestNew_RequiresPorts(t *testing.T) {
	if _, err := New(Deps{}); err == nil {
		t.Fatal("empty Deps accepted")
	}
}

// TestBillingHTTP_NewRequiresAuthPorts pins the auth ports as mandatory: a
// handler constructed without them must never be mountable.
func TestBillingHTTP_NewRequiresAuthPorts(t *testing.T) {
	allowUser := func(*http.Request) (string, bool) { return userOneID, true }
	allowAdmin := func(*http.Request) (string, error) { return adminUserID, nil }
	valid := func() Deps {
		return Deps{Wallet: &fakeWallet{}, Orders: &fakeOrders{}, Pay: &fakePay{}, UserID: allowUser, AdminActor: allowAdmin}
	}
	cases := []struct {
		name    string
		mutate  func(*Deps)
		wantErr string
	}{
		{"wallet", func(d *Deps) { d.Wallet = nil }, "Deps.Wallet"},
		{"orders", func(d *Deps) { d.Orders = nil }, "Deps.Orders"},
		{"pay", func(d *Deps) { d.Pay = nil }, "Deps.Pay"},
		{"user id resolver", func(d *Deps) { d.UserID = nil }, "Deps.UserID is required"},
		{"admin actor resolver", func(d *Deps) { d.AdminActor = nil }, "Deps.AdminActor is required"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			deps := valid()
			tc.mutate(&deps)
			_, err := New(deps)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("New error = %v, want it to contain %q", err, tc.wantErr)
			}
		})
	}
	if _, err := New(valid()); err != nil {
		t.Fatalf("complete Deps refused: %v", err)
	}
}

// TestServeHTTP_LedgerPagesOneUser is the ledger read route.
func TestServeHTTP_LedgerPagesOneUser(t *testing.T) {
	wallet := &fakeWallet{entries: []api.LedgerEntry{{ID: "e1", EntryType: "payment_topup"}}, total: 1}
	handler := newHandler(t, wallet, &fakeOrders{}, &fakePay{})
	request := asUser(httptest.NewRequest(http.MethodGet, "/billing/ledger?user_id=u1&entry_type=income&limit=10", nil), userOneID)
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
	if wallet.lastUserID != userOneID {
		t.Fatalf("ledger user = %q, want the caller %q", wallet.lastUserID, userOneID)
	}
}

// TestBillingHTTP_LedgerDefaultsToCaller pins the new ledger behavior: no
// user_id means the signed-in caller's own ledger, not a 400.
func TestBillingHTTP_LedgerDefaultsToCaller(t *testing.T) {
	for _, target := range []string{"/billing/ledger", "/billing/ledger?user_id=", "/billing/ledger?limit=10"} {
		wallet := &fakeWallet{entries: []api.LedgerEntry{{ID: "own-entry"}}, total: 1}
		handler := newHandler(t, wallet, &fakeOrders{}, &fakePay{})
		response := serve(handler, asUser(httptest.NewRequest(http.MethodGet, target, nil), userOneID))
		if response.Code != http.StatusOK {
			t.Fatalf("%s: status = %d body=%s", target, response.Code, response.Body.String())
		}
		if wallet.lastUserID != userOneID {
			t.Fatalf("%s: ledger user = %q, want caller %q", target, wallet.lastUserID, userOneID)
		}
		if !strings.Contains(response.Body.String(), "own-entry") {
			t.Fatalf("%s: body = %s", target, response.Body.String())
		}
	}
}

// TestBillingHTTP_LedgerRequiresLogin refuses every anonymous form, including
// wrong methods (authentication is checked before routing details).
func TestBillingHTTP_LedgerRequiresLogin(t *testing.T) {
	wallet := &fakeWallet{entries: []api.LedgerEntry{{ID: "secret-entry"}}, total: 1}
	handler := newHandler(t, wallet, &fakeOrders{}, &fakePay{})
	cases := []struct {
		name   string
		method string
		target string
		forge  func(*http.Request)
	}{
		{"bare ledger", http.MethodGet, "/billing/ledger", nil},
		{"own user_id", http.MethodGet, "/billing/ledger?user_id=u1", nil},
		{"other user_id", http.MethodGet, "/billing/ledger?user_id=u2", nil},
		{"delete", http.MethodDelete, "/billing/ledger?user_id=u1", nil},
		{"forged X-User-Id header", http.MethodGet, "/billing/ledger", func(r *http.Request) { r.Header.Set("X-User-Id", userOneID) }},
		{"forged X-Actor-Id header", http.MethodGet, "/billing/ledger", func(r *http.Request) { r.Header.Set("X-Actor-Id", adminUserID) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(tc.method, tc.target, nil)
			if tc.forge != nil {
				tc.forge(request)
			}
			response := serve(handler, request)
			if response.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401 (body=%s)", response.Code, response.Body.String())
			}
			if !strings.Contains(response.Body.String(), `"code":"billing.unauthenticated"`) {
				t.Fatalf("body = %s", response.Body.String())
			}
			if strings.Contains(response.Body.String(), "secret-entry") {
				t.Fatalf("anonymous response leaked ledger data: %s", response.Body.String())
			}
		})
	}
	if wallet.ledgerCalls != 0 {
		t.Fatalf("anonymous requests reached the wallet %d times", wallet.ledgerCalls)
	}
}

// TestBillingHTTP_LedgerRefusesAnotherAccount keeps the ledger self-only; even
// an administrator reads the ledger through its own account.
func TestBillingHTTP_LedgerRefusesAnotherAccount(t *testing.T) {
	cases := []struct {
		name    string
		request func() *http.Request
	}{
		{"user asks for another user", func() *http.Request {
			return asUser(httptest.NewRequest(http.MethodGet, "/billing/ledger?user_id="+userTwoID, nil), userOneID)
		}},
		{"user asks for the administrator", func() *http.Request {
			return asUser(httptest.NewRequest(http.MethodGet, "/billing/ledger?user_id="+adminUserID, nil), userOneID)
		}},
		{"administrator asks for another user", func() *http.Request {
			return asAdmin(asUser(httptest.NewRequest(http.MethodGet, "/billing/ledger?user_id="+userTwoID, nil), adminUserID), adminUserID)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wallet := &fakeWallet{entries: []api.LedgerEntry{{ID: "other-entry"}}, total: 1}
			handler := newHandler(t, wallet, &fakeOrders{}, &fakePay{})
			response := serve(handler, tc.request())
			if response.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403 (body=%s)", response.Code, response.Body.String())
			}
			if !strings.Contains(response.Body.String(), `"code":"billing.forbidden"`) {
				t.Fatalf("body = %s", response.Body.String())
			}
			if strings.Contains(response.Body.String(), "other-entry") {
				t.Fatalf("forbidden response leaked ledger data: %s", response.Body.String())
			}
			if wallet.ledgerCalls != 0 {
				t.Fatalf("cross-account request reached the wallet %d times", wallet.ledgerCalls)
			}
		})
	}

	// The administrator may still read its own ledger.
	wallet := &fakeWallet{entries: []api.LedgerEntry{{ID: "admin-entry"}}, total: 1}
	handler := newHandler(t, wallet, &fakeOrders{}, &fakePay{})
	response := serve(handler, adminRequest(http.MethodGet, "/billing/ledger", ""))
	if response.Code != http.StatusOK {
		t.Fatalf("admin own ledger: status = %d body=%s", response.Code, response.Body.String())
	}
	if wallet.lastUserID != adminUserID {
		t.Fatalf("admin own ledger user = %q, want %q", wallet.lastUserID, adminUserID)
	}
}

// TestServeHTTP_LedgerRejectsBadPagination keeps the query bounded. An omitted
// user_id now defaults to the caller; only the malformed paging is refused.
func TestServeHTTP_LedgerRejectsBadPagination(t *testing.T) {
	handler := newHandler(t, &fakeWallet{}, &fakeOrders{}, &fakePay{})
	cases := []string{
		"/billing/ledger?user_id=u1&limit=x",
		"/billing/ledger?user_id=u1&offset=x",
		"/billing/ledger?limit=x",
	}
	for _, target := range cases {
		response := serve(handler, asUser(httptest.NewRequest(http.MethodGet, target, nil), userOneID))
		if response.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d", target, response.Code)
		}
	}
	over := serve(newHandler(t, &fakeWallet{err: api.ErrLimitExceeded}, &fakeOrders{}, &fakePay{}),
		asUser(httptest.NewRequest(http.MethodGet, "/billing/ledger?user_id=u1&limit=101", nil), userOneID))
	if over.Code != http.StatusTooManyRequests {
		t.Fatalf("limit exceeded status = %d", over.Code)
	}
}

// TestServeHTTP_OrderCommands dispatches the reserve action. HTTP reserve is
// the administrator/operations surface: an ordinary self-service user cannot
// create a hold with a caller-supplied price snapshot, while an administrator
// reaches the order manager with the named target account.
func TestServeHTTP_OrderCommands(t *testing.T) {
	orders := &fakeOrders{order: api.Order{ID: "o1", Status: "reserved"}}
	handler := newHandler(t, &fakeWallet{}, orders, &fakePay{})
	body := `{"action":"reserve","user_id":"u1","capability":"text","idempotency_key":"k1","microcredits":300}`
	// Ordinary signed-in user: 403, never reaching the order manager.
	forbidden := serve(handler, asUser(httptest.NewRequest(http.MethodPost, "/billing/orders", strings.NewReader(body)), userOneID))
	if forbidden.Code != http.StatusForbidden {
		t.Fatalf("user reserve status = %d, want 403 (body=%s)", forbidden.Code, forbidden.Body.String())
	}
	if len(orders.calls) != 0 {
		t.Fatalf("non-admin reserve reached the order manager: %+v", orders.calls)
	}
	// Anonymous: authentication first.
	anonymous := serve(handler, httptest.NewRequest(http.MethodPost, "/billing/orders", strings.NewReader(body)))
	if anonymous.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous reserve status = %d, want 401 (body=%s)", anonymous.Code, anonymous.Body.String())
	}
	response := serve(handler, adminRequest(http.MethodPost, "/billing/orders", body))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"o1"`) {
		t.Fatalf("body = %s", response.Body.String())
	}
	if len(orders.calls) != 1 || orders.calls[0].action != "admin_reserve" || orders.calls[0].actor != adminUserID {
		t.Fatalf("order calls = %+v, want one audited admin_reserve by %q", orders.calls, adminUserID)
	}
	reserve := orders.calls[0].reserve
	if reserve.UserID != userOneID || reserve.Capability != "text" || reserve.IdempotencyKey != "k1" {
		t.Fatalf("reserve request = %+v", reserve)
	}
	if reserve.Microcredits.Cmp(big.NewInt(300)) != 0 {
		t.Fatalf("reserve microcredits = %s, want 300", reserve.Microcredits.String())
	}

	bad := serve(handler, asUser(httptest.NewRequest(http.MethodPost, "/billing/orders", strings.NewReader(`{"action":"explode"}`)), userOneID))
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("unknown action status = %d", bad.Code)
	}
	if len(orders.calls) != 1 {
		t.Fatalf("unknown action reached the order manager: %+v", orders.calls)
	}
}

// TestBillingHTTP_ReserveForAnotherAccountNeedsAdmin covers the reserve policy:
// HTTP reserve is admin/operations-only, so a self-service user (whether it
// names itself or another account, with or without a forged actor) is refused
// before the order manager; an administrator may reserve for the named account
// or, with user_id omitted, for itself.
func TestBillingHTTP_ReserveForAnotherAccountNeedsAdmin(t *testing.T) {
	bodyFor := func(userID string) string {
		return `{"action":"reserve","user_id":"` + userID + `","capability":"text","idempotency_key":"k1","microcredits":300}`
	}

	t.Run("anonymous is unauthenticated", func(t *testing.T) {
		orders := &fakeOrders{order: api.Order{ID: "o1", Status: "reserved"}}
		handler := newHandler(t, &fakeWallet{}, orders, &fakePay{})
		response := serve(handler, httptest.NewRequest(http.MethodPost, "/billing/orders", strings.NewReader(bodyFor(userOneID))))
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401 (body=%s)", response.Code, response.Body.String())
		}
		if len(orders.calls) != 0 {
			t.Fatalf("anonymous reserve reached the order manager: %+v", orders.calls)
		}
	})

	t.Run("user reserving for another account is forbidden", func(t *testing.T) {
		orders := &fakeOrders{order: api.Order{ID: "o1", Status: "reserved"}}
		handler := newHandler(t, &fakeWallet{}, orders, &fakePay{})
		// The forged actor_user_id claims the administrator; it must not turn
		// the target account into the caller.
		forged := `{"action":"reserve","user_id":"` + userTwoID + `","actor_user_id":"` + adminUserID +
			`","capability":"text","idempotency_key":"k1","microcredits":300}`
		response := serve(handler, asUser(httptest.NewRequest(http.MethodPost, "/billing/orders", strings.NewReader(forged)), userOneID))
		if response.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403 (body=%s)", response.Code, response.Body.String())
		}
		if !strings.Contains(response.Body.String(), `"code":"billing.forbidden"`) {
			t.Fatalf("body = %s", response.Body.String())
		}
		if len(orders.calls) != 0 {
			t.Fatalf("forbidden reserve reached the order manager: %+v", orders.calls)
		}
	})

	t.Run("user reserving for itself with a price snapshot is forbidden", func(t *testing.T) {
		orders := &fakeOrders{order: api.Order{ID: "o1", Status: "reserved"}}
		handler := newHandler(t, &fakeWallet{}, orders, &fakePay{})
		// The self-service caller tries to create its own hold with a forged
		// zero-price snapshot; HTTP reserve is admin-only, so it must be refused
		// before the order manager and no order may be created.
		self := `{"action":"reserve","user_id":"` + userOneID + `","capability":"text","idempotency_key":"k-self",` +
			`"microcredits":1000,"billing_mode":"token","input_token_price_microcredits":0,"output_token_price_microcredits":0}`
		response := serve(handler, asUser(httptest.NewRequest(http.MethodPost, "/billing/orders", strings.NewReader(self)), userOneID))
		if response.Code != http.StatusForbidden {
			t.Fatalf("self reserve status = %d, want 403 (body=%s)", response.Code, response.Body.String())
		}
		if len(orders.calls) != 0 {
			t.Fatalf("self reserve with a caller price snapshot reached the order manager: %+v", orders.calls)
		}
	})

	t.Run("admin may reserve for another account", func(t *testing.T) {
		orders := &fakeOrders{order: api.Order{ID: "o2", Status: "reserved"}}
		handler := newHandler(t, &fakeWallet{}, orders, &fakePay{})
		response := serve(handler, adminRequest(http.MethodPost, "/billing/orders", bodyFor(userTwoID)))
		if response.Code != http.StatusOK {
			t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
		}
		if len(orders.calls) != 1 || orders.calls[0].action != "admin_reserve" || orders.calls[0].actor != adminUserID {
			t.Fatalf("order calls = %+v, want one audited admin_reserve by %q", orders.calls, adminUserID)
		}
		if got := orders.calls[0].reserve.UserID; got != userTwoID {
			t.Fatalf("reserve target = %q, want %q", got, userTwoID)
		}
	})

	t.Run("omitted user_id defaults to the caller", func(t *testing.T) {
		body := `{"action":"reserve","capability":"text","idempotency_key":"k2","microcredits":300}`
		for _, tc := range []struct {
			name    string
			request *http.Request
			want    string
			status  int
		}{
			{"user", asUser(httptest.NewRequest(http.MethodPost, "/billing/orders", strings.NewReader(body)), userOneID), "", http.StatusForbidden},
			{"administrator", adminRequest(http.MethodPost, "/billing/orders", body), adminUserID, http.StatusOK},
		} {
			orders := &fakeOrders{order: api.Order{ID: "o3", Status: "reserved"}}
			handler := newHandler(t, &fakeWallet{}, orders, &fakePay{})
			response := serve(handler, tc.request)
			if response.Code != tc.status {
				t.Fatalf("%s: status = %d, want %d body=%s", tc.name, response.Code, tc.status, response.Body.String())
			}
			if tc.status != http.StatusOK {
				if len(orders.calls) != 0 {
					t.Fatalf("%s: refused reserve reached the order manager: %+v", tc.name, orders.calls)
				}
				continue
			}
			if len(orders.calls) != 1 || orders.calls[0].action != "admin_reserve" ||
				orders.calls[0].actor != adminUserID || orders.calls[0].reserve.UserID != tc.want {
				t.Fatalf("%s: order calls = %+v, want audited admin_reserve by %q for target %q",
					tc.name, orders.calls, adminUserID, tc.want)
			}
		}
	})
}

// TestBillingHTTP_OrderAdminOnlyActions proves running, settle, uncertain,
// resolve and refund are unreachable for anonymous and non-admin callers, and
// that the matching administrator command is dispatched. `action=settle` keeps
// the operator-declared amount by dispatching AdminResolve("settle"); measured
// usage uses action="usage_settle".
func TestBillingHTTP_OrderAdminOnlyActions(t *testing.T) {
	cases := []struct {
		name            string
		body            string
		wantAction      string
		wantAdminAction string
	}{
		{"running", `{"action":"running","order_id":"o1","provider_req_id":"p1"}`, "admin_running", ""},
		{"settle", `{"action":"settle","order_id":"o1","microcredits":100}`, "resolve", "settle"},
		{"uncertain", `{"action":"uncertain","order_id":"o1","reason":"timeout"}`, "admin_uncertain", ""},
		{"resolve", `{"action":"resolve","order_id":"o1","admin_action":"refund","microcredits":100,"note":"op"}`, "resolve", "refund"},
		{"refund", `{"action":"refund","order_id":"o1","microcredits":100,"reason":"op"}`, "refund", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			orders := &fakeOrders{order: api.Order{ID: "o1", Status: "running"}}
			handler := newHandler(t, &fakeWallet{}, orders, &fakePay{})

			// Anonymous: authentication is required before any dispatch.
			response := serve(handler, httptest.NewRequest(http.MethodPost, "/billing/orders", strings.NewReader(tc.body)))
			if response.Code != http.StatusUnauthorized {
				t.Fatalf("anonymous status = %d, want 401 (body=%s)", response.Code, response.Body.String())
			}
			if len(orders.calls) != 0 {
				t.Fatalf("anonymous %s reached the order manager: %+v", tc.name, orders.calls)
			}

			// Signed-in non-admin: forbidden even with a forged actor_user_id
			// claiming to be the administrator.
			forged := strings.Replace(tc.body, "{", `{"actor_user_id":"`+adminUserID+`",`, 1)
			response = serve(handler, asUser(httptest.NewRequest(http.MethodPost, "/billing/orders", strings.NewReader(forged)), userOneID))
			if response.Code != http.StatusForbidden {
				t.Fatalf("user status = %d, want 403 (body=%s)", response.Code, response.Body.String())
			}
			if !strings.Contains(response.Body.String(), `"code":"billing.forbidden"`) {
				t.Fatalf("body = %s", response.Body.String())
			}
			if len(orders.calls) != 0 {
				t.Fatalf("non-admin %s reached the order manager: %+v", tc.name, orders.calls)
			}

			// Administrator: the same body is dispatched.
			response = serve(handler, adminRequest(http.MethodPost, "/billing/orders", tc.body))
			if response.Code != http.StatusOK {
				t.Fatalf("admin status = %d body=%s", response.Code, response.Body.String())
			}
			if len(orders.calls) != 1 || orders.calls[0].action != tc.wantAction {
				t.Fatalf("admin order calls = %+v, want one %s", orders.calls, tc.wantAction)
			}
			if orders.calls[0].actor != adminUserID {
				t.Fatalf("admin %s actor = %q, want the live administrator %q", tc.name, orders.calls[0].actor, adminUserID)
			}
			if tc.wantAdminAction != "" && orders.calls[0].adminAction != tc.wantAdminAction {
				t.Fatalf("admin order call = %+v, want admin_action %q", orders.calls[0], tc.wantAdminAction)
			}
			if tc.name == "settle" {
				call := orders.calls[0]
				if call.orderID != "o1" || call.actor != adminUserID || call.amount.Cmp(big.NewInt(100)) != 0 {
					t.Fatalf("admin settle call = %+v, want declared amount 100 for o1 by admin %q", call, adminUserID)
				}
			}
		})
	}
}

// TestBillingHTTP_OrderActionsForwardAdminActor distinguishes the live
// administrator actor from the signed-in caller: the request resolves a
// normal user as the caller and the administrator as AdminActor, while the
// wire body also carries a forged actor_user_id. Every administrator-gated
// order action must dispatch its audited Admin* method (or the actor-carrying
// restore/refund entry) with the live administrator, never the caller or the
// body value.
func TestBillingHTTP_OrderActionsForwardAdminActor(t *testing.T) {
	cases := []struct {
		name       string
		body       string
		wantAction string
		check      func(t *testing.T, call orderCall)
	}{
		{
			name:       "reserve",
			body:       `{"action":"reserve","user_id":"u1","capability":"text","idempotency_key":"k-actor","microcredits":300,"actor_user_id":"forged-evil"}`,
			wantAction: "admin_reserve",
			check: func(t *testing.T, call orderCall) {
				if call.reserve.UserID != userOneID || call.reserve.IdempotencyKey != "k-actor" || call.reserve.Microcredits.Int64() != 300 {
					t.Fatalf("reserve request = %+v", call.reserve)
				}
			},
		},
		{
			name:       "running",
			body:       `{"action":"running","order_id":"o1","provider_req_id":"p1","actor_user_id":"forged-evil"}`,
			wantAction: "admin_running",
			check: func(t *testing.T, call orderCall) {
				if call.orderID != "o1" || call.providerReq != "p1" {
					t.Fatalf("running call = %+v", call)
				}
			},
		},
		{
			name:       "usage_settle",
			body:       `{"action":"usage_settle","order_id":"o1","input_tokens":100,"output_tokens":20,"cached_tokens":5,"cache_write_tokens":3,"actual_duration_ms":12000,"actor_user_id":"forged-evil"}`,
			wantAction: "admin_settle",
			check: func(t *testing.T, call orderCall) {
				if call.settle.OrderID != "o1" || call.settle.InputTokens != 100 || call.settle.OutputTokens != 20 ||
					call.settle.CachedTokens != 5 || call.settle.CacheWriteTokens != 3 || call.settle.ActualDurationMillis != 12000 {
					t.Fatalf("usage_settle request = %+v", call.settle)
				}
			},
		},
		{
			name:       "uncertain",
			body:       `{"action":"uncertain","order_id":"o1","reason":"timeout","actor_user_id":"forged-evil"}`,
			wantAction: "admin_uncertain",
			check: func(t *testing.T, call orderCall) {
				if call.orderID != "o1" || call.reason != "timeout" {
					t.Fatalf("uncertain call = %+v", call)
				}
			},
		},
		{
			name:       "restore",
			body:       `{"action":"restore","order_id":"o1","output_tokens":20,"actor_user_id":"forged-evil"}`,
			wantAction: "restore",
			check: func(t *testing.T, call orderCall) {
				if call.orderID != "o1" || call.settle.OutputTokens != 20 {
					t.Fatalf("restore call = %+v", call)
				}
			},
		},
		{
			name:       "refund",
			body:       `{"action":"refund","order_id":"o1","microcredits":100,"reason":"manual","actor_user_id":"forged-evil"}`,
			wantAction: "refund",
			check: func(t *testing.T, call orderCall) {
				if call.orderID != "o1" || call.reason != "manual" || call.amount.Cmp(big.NewInt(100)) != 0 {
					t.Fatalf("refund call = %+v", call)
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			orders := &fakeOrders{order: api.Order{ID: "o1", Status: "reserved"}}
			handler := newHandler(t, &fakeWallet{}, orders, &fakePay{})
			// A regular user is the caller; the administrator session is a
			// different account resolved by the AdminActor port.
			request := asAdmin(asUser(httptest.NewRequest(http.MethodPost, "/billing/orders", strings.NewReader(tc.body)), userOneID), adminUserID)
			rec := serve(handler, request)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
			}
			if len(orders.calls) != 1 || orders.calls[0].action != tc.wantAction {
				t.Fatalf("order calls = %+v, want one %s", orders.calls, tc.wantAction)
			}
			call := orders.calls[0]
			if call.actor != adminUserID {
				t.Fatalf("%s actor = %q, want the live administrator %q", tc.name, call.actor, adminUserID)
			}
			if call.actor == userOneID || call.actor == "forged-evil" {
				t.Fatalf("%s actor = %q came from the caller or the wire body", tc.name, call.actor)
			}
			tc.check(t, call)
		})
	}
}

// TestBillingHTTP_AdminResolveSettleKeepsDeclaredAmount is the explicit
// admin_action:"settle" positive: the declared amount, note and session actor
// reach AdminResolve unchanged, and a non-admin is refused by the shared gate.
func TestBillingHTTP_AdminResolveSettleKeepsDeclaredAmount(t *testing.T) {
	orders := &fakeOrders{order: api.Order{ID: "o1", Status: "settled"}}
	handler := newHandler(t, &fakeWallet{}, orders, &fakePay{})
	body := `{"action":"resolve","order_id":"o1","admin_action":"settle","microcredits":1234,"note":"operator settle","actor_user_id":"forged-evil"}`

	rec := serve(handler, asUser(httptest.NewRequest(http.MethodPost, "/billing/orders", strings.NewReader(body)), userOneID))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin resolve settle status = %d, want 403 (body=%s)", rec.Code, rec.Body.String())
	}
	if len(orders.calls) != 0 {
		t.Fatalf("non-admin resolve settle reached the order manager: %+v", orders.calls)
	}

	rec = serve(handler, adminRequest(http.MethodPost, "/billing/orders", body))
	if rec.Code != http.StatusOK {
		t.Fatalf("admin resolve settle status = %d body=%s", rec.Code, rec.Body.String())
	}
	if len(orders.calls) != 1 {
		t.Fatalf("resolve settle calls = %+v, want one", orders.calls)
	}
	call := orders.calls[0]
	if call.action != "resolve" || call.adminAction != "settle" {
		t.Fatalf("resolve settle call = %+v, want resolve/settle", call)
	}
	if call.actor != adminUserID || call.actor == "forged-evil" {
		t.Fatalf("resolve settle actor = %q, want admin %q", call.actor, adminUserID)
	}
	if call.orderID != "o1" || call.amount.Cmp(big.NewInt(1234)) != 0 || call.note != "operator settle" {
		t.Fatalf("resolve settle call = %+v, want declared amount 1234 and the note", call)
	}
}

// TestBillingHTTP_OrderActorsComeFromAdminSession pins that refund and resolve
// attribute the movement to the resolved administrator; a body actor_user_id
// is accepted on the wire but never used.
func TestBillingHTTP_OrderActorsComeFromAdminSession(t *testing.T) {
	orders := &fakeOrders{order: api.Order{ID: "o1", Status: "refunded"}}
	handler := newHandler(t, &fakeWallet{}, orders, &fakePay{})

	refundBody := `{"action":"refund","order_id":"o1","microcredits":100,"reason":"manual refund","actor_user_id":"forged-evil"}`
	response := serve(handler, adminRequest(http.MethodPost, "/billing/orders", refundBody))
	if response.Code != http.StatusOK {
		t.Fatalf("refund status = %d body=%s", response.Code, response.Body.String())
	}
	if len(orders.calls) != 1 {
		t.Fatalf("refund calls = %+v, want one", orders.calls)
	}
	refund := orders.calls[0]
	if refund.action != "refund" || refund.actor != adminUserID {
		t.Fatalf("refund call = %+v, want actor %q", refund, adminUserID)
	}
	if refund.actor == "forged-evil" {
		t.Fatal("refund actor came from the request body")
	}
	if refund.orderID != "o1" || refund.reason != "manual refund" || refund.amount.Cmp(big.NewInt(100)) != 0 {
		t.Fatalf("refund call = %+v", refund)
	}
	// The legacy request body has no idempotency_key: a stable key is synthesized from the
	// operator request (actor, order, amount, reason) instead of leaving the
	// whole refund unkeyed.
	wantKey := syntheticRefundKey(adminUserID, "o1", *big.NewInt(100), "manual refund")
	if refund.idempotencyKey != wantKey {
		t.Fatalf("refund idempotency key = %q, want the synthesized %q", refund.idempotencyKey, wantKey)
	}

	resolveBody := `{"action":"resolve","order_id":"o1","admin_action":"refund","microcredits":100,"note":"operator note","actor_user_id":"forged-evil"}`
	response = serve(handler, adminRequest(http.MethodPost, "/billing/orders", resolveBody))
	if response.Code != http.StatusOK {
		t.Fatalf("resolve status = %d body=%s", response.Code, response.Body.String())
	}
	if len(orders.calls) != 2 {
		t.Fatalf("resolve calls = %+v, want two", orders.calls)
	}
	resolve := orders.calls[1]
	if resolve.action != "resolve" || resolve.actor != adminUserID {
		t.Fatalf("resolve call = %+v, want actor %q", resolve, adminUserID)
	}
	if resolve.adminAction != "refund" || resolve.note != "operator note" || resolve.orderID != "o1" {
		t.Fatalf("resolve call = %+v", resolve)
	}
}

// TestBillingHTTP_RefundPassesCallerIdempotencyKey pins the caller-provided
// key: it reaches OrderManager.Refund unchanged. Without one, retrying the same
// body synthesizes the same key, while a different reason produces a different
// key. The admin actor still comes only from the session.
func TestBillingHTTP_RefundPassesCallerIdempotencyKey(t *testing.T) {
	orders := &fakeOrders{order: api.Order{ID: "o1", Status: "running"}}
	handler := newHandler(t, &fakeWallet{}, orders, &fakePay{})

	explicit := `{"action":"refund","order_id":"o1","microcredits":300,"reason":"manual","idempotency_key":"refund-key-1","actor_user_id":"forged-evil"}`
	rec := serve(handler, adminRequest(http.MethodPost, "/billing/orders", explicit))
	if rec.Code != http.StatusOK {
		t.Fatalf("explicit-key refund status = %d body=%s", rec.Code, rec.Body.String())
	}
	if len(orders.calls) != 1 {
		t.Fatalf("explicit-key refund calls = %+v, want one", orders.calls)
	}
	first := orders.calls[0]
	if first.action != "refund" || first.idempotencyKey != "refund-key-1" || first.actor != adminUserID {
		t.Fatalf("explicit-key refund call = %+v", first)
	}

	// The same keyless body twice synthesizes the same stable key; a different
	// reason synthesizes a different one.
	keyless := `{"action":"refund","order_id":"o1","microcredits":300,"reason":"manual"}`
	for i := 0; i < 2; i++ {
		if rec := serve(handler, adminRequest(http.MethodPost, "/billing/orders", keyless)); rec.Code != http.StatusOK {
			t.Fatalf("keyless refund %d status = %d body=%s", i, rec.Code, rec.Body.String())
		}
	}
	if len(orders.calls) != 3 || orders.calls[1].idempotencyKey == "" || orders.calls[1].idempotencyKey != orders.calls[2].idempotencyKey {
		t.Fatalf("keyless refund keys = %+v, want one stable non-empty key", orders.calls)
	}
	if rec := serve(handler, adminRequest(http.MethodPost, "/billing/orders",
		`{"action":"refund","order_id":"o1","microcredits":300,"reason":"other"}`)); rec.Code != http.StatusOK {
		t.Fatalf("different-reason refund status = %d body=%s", rec.Code, rec.Body.String())
	}
	if orders.calls[3].idempotencyKey == orders.calls[1].idempotencyKey {
		t.Fatalf("a different reason reused key %q", orders.calls[1].idempotencyKey)
	}
}

// TestServeHTTP_NotifyReadsTheRawBody keeps the signature material untouched
// and keeps the callback public: no caller is attached to this request.
func TestServeHTTP_NotifyReadsTheRawBody(t *testing.T) {
	pay := &fakePay{order: api.PaymentOrder{ID: "p1", Status: "paid"}}
	handler := newHandler(t, &fakeWallet{}, &fakeOrders{}, pay)
	request := httptest.NewRequest(http.MethodPost, "/billing/pay/notify?provider_order_id=provider-1", strings.NewReader(`{"paid":true}`))
	request.Header.Set("X-Pay-Signature", "sig")
	request.Header.Set("X-Pay-Provider", "testpay")
	response := serve(handler, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	if string(pay.notification.Raw) != `{"paid":true}` || pay.notification.Signature != "sig" {
		t.Fatalf("notification = %+v", pay.notification)
	}
	if pay.notification.ProviderOrderID != "provider-1" {
		t.Fatalf("provider order id = %q", pay.notification.ProviderOrderID)
	}
	if pay.notifyCalls != 1 {
		t.Fatalf("notify calls = %d, want 1", pay.notifyCalls)
	}
}

// TestServeHTTP_NotifyRejectsAnOversizeBody is the 1MB surface gate, still
// reachable without a session.
func TestServeHTTP_NotifyRejectsAnOversizeBody(t *testing.T) {
	pay := &fakePay{}
	handler := newHandler(t, &fakeWallet{}, &fakeOrders{}, pay)
	payload := strings.Repeat("a", (1<<20)+10)
	response := serve(handler, httptest.NewRequest(http.MethodPost, "/billing/pay/notify", strings.NewReader(payload)))
	if response.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d", response.Code)
	}
	if pay.notifyCalls != 0 {
		t.Fatalf("oversize notification reached the pay port %d times", pay.notifyCalls)
	}
}

// TestServeHTTP_ExportStreamsCSV pins the media type and attachment header for
// the administrator export.
func TestServeHTTP_ExportStreamsCSV(t *testing.T) {
	pay := &fakePay{csv: []byte("day,kind\n2026-12-13,matched\n")}
	handler := newHandler(t, &fakeWallet{}, &fakeOrders{}, pay)
	response := serve(handler, adminRequest(http.MethodGet, "/billing/recon/export?day=2026-12-13", ""))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	if contentType := response.Header().Get("Content-Type"); !strings.HasPrefix(contentType, "text/csv") {
		t.Fatalf("content-type = %q", contentType)
	}
	if disposition := response.Header().Get("Content-Disposition"); !strings.Contains(disposition, "2026-12-13.csv") {
		t.Fatalf("disposition = %q", disposition)
	}
	if pay.exportCalls != 1 {
		t.Fatalf("export calls = %d, want 1", pay.exportCalls)
	}
}

// TestBillingHTTP_ExportRequiresAdmin covers the export gate: anonymous and
// non-admin callers are refused before the pay port, while an administrator
// reaches the exporter (200, or its classified error).
func TestBillingHTTP_ExportRequiresAdmin(t *testing.T) {
	const target = "/billing/recon/export?day=2026-12-13"

	t.Run("anonymous is forbidden", func(t *testing.T) {
		pay := &fakePay{csv: []byte("secret")}
		handler := newHandler(t, &fakeWallet{}, &fakeOrders{}, pay)
		cases := []struct {
			name  string
			forge func(*http.Request)
		}{
			{"plain", nil},
			{"forged X-Actor-Id header", func(r *http.Request) { r.Header.Set("X-Actor-Id", adminUserID) }},
			{"forged X-User-Id header", func(r *http.Request) { r.Header.Set("X-User-Id", adminUserID) }},
		}
		for _, tc := range cases {
			request := httptest.NewRequest(http.MethodGet, target, nil)
			if tc.forge != nil {
				tc.forge(request)
			}
			response := serve(handler, request)
			if response.Code != http.StatusForbidden {
				t.Fatalf("%s: status = %d, want 403 (body=%s)", tc.name, response.Code, response.Body.String())
			}
			if !strings.Contains(response.Body.String(), `"code":"billing.forbidden"`) {
				t.Fatalf("%s: body = %s", tc.name, response.Body.String())
			}
			if strings.Contains(response.Body.String(), "secret") {
				t.Fatalf("%s: forbidden response leaked export data", tc.name)
			}
		}
		if pay.exportCalls != 0 {
			t.Fatalf("anonymous export reached the pay port %d times", pay.exportCalls)
		}
	})

	t.Run("signed-in non-admin is forbidden", func(t *testing.T) {
		pay := &fakePay{csv: []byte("secret")}
		handler := newHandler(t, &fakeWallet{}, &fakeOrders{}, pay)
		request := asUser(httptest.NewRequest(http.MethodGet, target, nil), userOneID)
		request.Header.Set("X-Actor-Id", adminUserID)
		response := serve(handler, request)
		if response.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403 (body=%s)", response.Code, response.Body.String())
		}
		if pay.exportCalls != 0 {
			t.Fatalf("non-admin export reached the pay port %d times", pay.exportCalls)
		}
	})

	t.Run("administrator reaches the exporter", func(t *testing.T) {
		pay := &fakePay{csv: []byte("day,kind\n2026-12-13,matched\n")}
		handler := newHandler(t, &fakeWallet{}, &fakeOrders{}, pay)
		response := serve(handler, adminRequest(http.MethodGet, target, ""))
		if response.Code != http.StatusOK {
			t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
		}
		if pay.exportCalls != 1 {
			t.Fatalf("export calls = %d, want 1", pay.exportCalls)
		}
	})

	t.Run("administrator classified error is mapped", func(t *testing.T) {
		pay := &fakePay{err: api.ErrNotFound}
		handler := newHandler(t, &fakeWallet{}, &fakeOrders{}, pay)
		response := serve(handler, adminRequest(http.MethodGet, target, ""))
		if response.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body=%s)", response.Code, response.Body.String())
		}
		if pay.exportCalls != 1 {
			t.Fatalf("export calls = %d, want 1", pay.exportCalls)
		}
	})

	t.Run("administrator without day is a bad request", func(t *testing.T) {
		pay := &fakePay{csv: []byte("x")}
		handler := newHandler(t, &fakeWallet{}, &fakeOrders{}, pay)
		response := serve(handler, adminRequest(http.MethodGet, "/billing/recon/export", ""))
		if response.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", response.Code, response.Body.String())
		}
		if pay.exportCalls != 0 {
			t.Fatalf("day-less export reached the pay port %d times", pay.exportCalls)
		}
	})
}

// TestServeHTTP_MapsClassifiedErrors pins the status table and the wire codes.
// The codes come from the errclass-constructed sentinels, so a bare errors.New
// would leave errclass.Code empty and fail these assertions.
func TestServeHTTP_MapsClassifiedErrors(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"invalid", api.ErrInvalidRequest, http.StatusBadRequest, "billing.invalid_request"},
		{"signature", api.ErrSignatureInvalid, http.StatusBadRequest, "billing.signature_invalid"},
		{"credits", api.ErrInsufficientCredits, http.StatusPaymentRequired, "billing.insufficient_credits"},
		{"refund", api.ErrRefundExceeds, http.StatusConflict, "billing.refund_exceeds"},
		{"transition", api.ErrIllegalTransition, http.StatusConflict, "billing.illegal_transition"},
		{"missing", api.ErrNotFound, http.StatusNotFound, "billing.not_found"},
		{"limit", api.ErrLimitExceeded, http.StatusTooManyRequests, "billing.limit_exceeded"},
		{"store", api.ErrStoreUnavailable, http.StatusServiceUnavailable, "billing.unavailable"},
		{
			"wrapped invalid keeps the sentinel classification",
			fmt.Errorf("%w: internal field detail", api.ErrInvalidRequest),
			http.StatusBadRequest,
			"billing.invalid_request",
		},
		{"unknown", errors.New("mystery"), http.StatusInternalServerError, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			handler := newHandler(t, &fakeWallet{err: tc.err}, &fakeOrders{}, &fakePay{})
			response := serve(handler, asUser(httptest.NewRequest(http.MethodGet, "/billing/ledger?user_id=u1", nil), userOneID))
			if response.Code != tc.status {
				t.Fatalf("status = %d, want %d (body %s)", response.Code, tc.status, response.Body.String())
			}
			if tc.code != "" && !strings.Contains(response.Body.String(), `"code":"`+tc.code+`"`) {
				t.Fatalf("body = %s, want code %q", response.Body.String(), tc.code)
			}
			if strings.Contains(response.Body.String(), "mystery") {
				t.Fatalf("internal detail leaked: %s", response.Body.String())
			}
			if strings.Contains(response.Body.String(), "internal field detail") {
				t.Fatalf("wrapped sentinel detail leaked: %s", response.Body.String())
			}
		})
	}
}

// TestServeHTTP_RoutesAndMethods keeps unknown routes and verbs honest, and
// pins the authentication-first order: anonymous guarded verbs are refused
// with 401/403, while notify stays public.
func TestServeHTTP_RoutesAndMethods(t *testing.T) {
	handler := newHandler(t, &fakeWallet{}, &fakeOrders{}, &fakePay{})
	asCaller := func(userID, adminID string) func(*http.Request) *http.Request {
		return func(r *http.Request) *http.Request {
			if userID != "" {
				r = asUser(r, userID)
			}
			if adminID != "" {
				r = asAdmin(r, adminID)
			}
			return r
		}
	}
	cases := []struct {
		name   string
		method string
		target string
		auth   func(*http.Request) *http.Request
		status int
	}{
		{"unknown route", http.MethodGet, "/billing/unknown", nil, http.StatusNotFound},
		{"ledger delete as user", http.MethodDelete, "/billing/ledger?user_id=u1", asCaller(userOneID, ""), http.StatusMethodNotAllowed},
		{"ledger delete anonymous", http.MethodDelete, "/billing/ledger?user_id=u1", nil, http.StatusUnauthorized},
		{"orders read as user", http.MethodGet, "/billing/orders", asCaller(userOneID, ""), http.StatusMethodNotAllowed},
		{"orders read anonymous", http.MethodGet, "/billing/orders", nil, http.StatusUnauthorized},
		{"notify read is public", http.MethodGet, "/billing/pay/notify", nil, http.StatusMethodNotAllowed},
		{"export post as admin", http.MethodPost, "/billing/recon/export?day=2026-12-13", asCaller(adminUserID, adminUserID), http.StatusMethodNotAllowed},
		{"export post anonymous", http.MethodPost, "/billing/recon/export?day=2026-12-13", nil, http.StatusForbidden},
		{"export missing day as admin", http.MethodGet, "/billing/recon/export", asCaller(adminUserID, adminUserID), http.StatusBadRequest},
		{"export anonymous", http.MethodGet, "/billing/recon/export", nil, http.StatusForbidden},
		{"export as user", http.MethodGet, "/billing/recon/export?day=2026-12-13", asCaller(userOneID, ""), http.StatusForbidden},
	}
	for _, tc := range cases {
		request := httptest.NewRequest(tc.method, tc.target, nil)
		if tc.auth != nil {
			request = tc.auth(request)
		}
		response := serve(handler, request)
		if response.Code != tc.status {
			t.Errorf("%s: %s %s: status = %d, want %d (body=%s)", tc.name, tc.method, tc.target, response.Code, tc.status, response.Body.String())
		}
	}
}

// TestServeHTTP_RejectsUnknownJSONFields keeps the wire shape closed for a
// signed-in caller; anonymous callers are refused before decoding.
func TestServeHTTP_RejectsUnknownJSONFields(t *testing.T) {
	handler := newHandler(t, &fakeWallet{}, &fakeOrders{}, &fakePay{})
	response := serve(handler, asUser(httptest.NewRequest(http.MethodPost, "/billing/orders", strings.NewReader(`{"surprise":true}`)), userOneID))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d", response.Code)
	}
	anonymous := serve(handler, httptest.NewRequest(http.MethodPost, "/billing/orders", strings.NewReader(`{"surprise":true}`)))
	if anonymous.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous invalid body status = %d, want 401", anonymous.Code)
	}
}

// TestBillingHTTP_EmptyPrincipalIsRefused proves a resolver that reports
// success with a blank id is still refused, and that an AdminActor error or
// blank actor never authorizes an administrator command.
func TestBillingHTTP_EmptyPrincipalIsRefused(t *testing.T) {
	t.Run("blank user id", func(t *testing.T) {
		orders := &fakeOrders{order: api.Order{ID: "o1"}}
		handler := newHandlerWithPorts(t, &fakeWallet{}, orders, &fakePay{},
			func(*http.Request) (string, bool) { return "   ", true },
			func(*http.Request) (string, error) { return adminUserID, nil })
		response := serve(handler, httptest.NewRequest(http.MethodGet, "/billing/ledger", nil))
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401 (body=%s)", response.Code, response.Body.String())
		}
		response = serve(handler, httptest.NewRequest(http.MethodPost, "/billing/orders",
			strings.NewReader(`{"action":"reserve","capability":"text","idempotency_key":"k1","microcredits":1}`)))
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("order status = %d, want 401 (body=%s)", response.Code, response.Body.String())
		}
		if len(orders.calls) != 0 {
			t.Fatalf("blank caller reached the order manager: %+v", orders.calls)
		}
	})

	for _, tc := range []struct {
		name  string
		admin func(*http.Request) (string, error)
	}{
		{"blank admin actor", func(*http.Request) (string, error) { return "   ", nil }},
		{"admin actor error", func(*http.Request) (string, error) { return "", errors.New("not an administrator") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			orders := &fakeOrders{order: api.Order{ID: "o1"}}
			pay := &fakePay{csv: []byte("secret")}
			handler := newHandlerWithPorts(t, &fakeWallet{}, orders, pay,
				func(*http.Request) (string, bool) { return userOneID, true }, tc.admin)

			export := serve(handler, httptest.NewRequest(http.MethodGet, "/billing/recon/export?day=2026-12-13", nil))
			if export.Code != http.StatusForbidden {
				t.Fatalf("export status = %d, want 403 (body=%s)", export.Code, export.Body.String())
			}
			if pay.exportCalls != 0 {
				t.Fatalf("refused admin reached the exporter %d times", pay.exportCalls)
			}

			reserveOther := serve(handler, httptest.NewRequest(http.MethodPost, "/billing/orders",
				strings.NewReader(`{"action":"reserve","user_id":"`+userTwoID+`","capability":"text","idempotency_key":"k1","microcredits":1}`)))
			if reserveOther.Code != http.StatusForbidden {
				t.Fatalf("reserve-other status = %d, want 403 (body=%s)", reserveOther.Code, reserveOther.Body.String())
			}
			refund := serve(handler, httptest.NewRequest(http.MethodPost, "/billing/orders",
				strings.NewReader(`{"action":"refund","order_id":"o1","microcredits":1,"reason":"op"}`)))
			if refund.Code != http.StatusForbidden {
				t.Fatalf("refund status = %d, want 403 (body=%s)", refund.Code, refund.Body.String())
			}
			if len(orders.calls) != 0 {
				t.Fatalf("refused administrator reached the order manager: %+v", orders.calls)
			}
		})
	}
}

// TestBillingHTTP_AccountReturnsOwnAccount covers the self account route:
// auth first, self only, no cross-account read even for an administrator.
func TestBillingHTTP_AccountReturnsOwnAccount(t *testing.T) {
	wallet := &fakeWallet{account: api.Account{UserID: userOneID}}
	handler := newHandler(t, wallet, &fakeOrders{}, &fakePay{})

	rec := serve(handler, asUser(httptest.NewRequest(http.MethodGet, "/billing/account", nil), userOneID))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"account"`) || !strings.Contains(rec.Body.String(), userOneID) {
		t.Fatalf("body = %s", rec.Body.String())
	}
	if len(wallet.calls) != 1 || wallet.calls[0].kind != "account" || wallet.calls[0].userID != userOneID {
		t.Fatalf("wallet calls = %+v, want one self account read", wallet.calls)
	}

	anonymous := serve(handler, httptest.NewRequest(http.MethodGet, "/billing/account", nil))
	if anonymous.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous status = %d, want 401", anonymous.Code)
	}
	if len(wallet.calls) != 1 {
		t.Fatalf("anonymous account read reached the wallet: %+v", wallet.calls)
	}
	cross := serve(handler, asUser(httptest.NewRequest(http.MethodGet, "/billing/account?user_id="+userTwoID, nil), userOneID))
	if cross.Code != http.StatusForbidden {
		t.Fatalf("cross-account status = %d, want 403", cross.Code)
	}
	if len(wallet.calls) != 1 {
		t.Fatalf("cross-account read reached the wallet: %+v", wallet.calls)
	}
	deleteMethod := serve(handler, asUser(httptest.NewRequest(http.MethodDelete, "/billing/account", nil), userOneID))
	if deleteMethod.Code != http.StatusMethodNotAllowed {
		t.Fatalf("DELETE account status = %d, want 405", deleteMethod.Code)
	}
}

// TestBillingHTTP_RedeemUsesCallerAccount keeps the redeem claim self-only: the
// caller is the account, the code reaches the wallet once and anonymous
// requests are refused before any decode.
func TestBillingHTTP_RedeemUsesCallerAccount(t *testing.T) {
	wallet := &fakeWallet{account: api.Account{UserID: userOneID}}
	handler := newHandler(t, wallet, &fakeOrders{}, &fakePay{})

	rec := serve(handler, asUser(httptest.NewRequest(http.MethodPost, "/billing/redeem", strings.NewReader(`{"code":"abc"}`)), userOneID))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if len(wallet.calls) != 1 {
		t.Fatalf("wallet calls = %+v, want one redeem", wallet.calls)
	}
	call := wallet.calls[0]
	if call.kind != "redeem" || call.userID != userOneID || call.code != "abc" || call.ip == "" {
		t.Fatalf("redeem call = %+v", call)
	}

	anonymous := serve(handler, httptest.NewRequest(http.MethodPost, "/billing/redeem", strings.NewReader(`{"code":"abc"}`)))
	if anonymous.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous redeem status = %d, want 401", anonymous.Code)
	}
	if len(wallet.calls) != 1 {
		t.Fatalf("anonymous redeem reached the wallet: %+v", wallet.calls)
	}
	unknownField := serve(handler, asUser(httptest.NewRequest(http.MethodPost, "/billing/redeem", strings.NewReader(`{"code":"abc","user_id":"u2"}`)), userOneID))
	if unknownField.Code != http.StatusBadRequest {
		t.Fatalf("redeem with a user_id field status = %d, want 400", unknownField.Code)
	}
}

// TestBillingHTTP_AdminGrantRequiresAdminAndUsesSessionActor checks the admin
// grant gate: anon/non-admin are refused before the wallet, the actor is the
// resolved session and never a body field.
func TestBillingHTTP_AdminGrantRequiresAdminAndUsesSessionActor(t *testing.T) {
	body := `{"user_id":"u2","microcredits":500,"memo":"goodwill"}`
	wallet := &fakeWallet{account: api.Account{UserID: userTwoID}}
	handler := newHandler(t, wallet, &fakeOrders{}, &fakePay{})

	if rec := serve(handler, httptest.NewRequest(http.MethodPost, "/billing/admin/grant", strings.NewReader(body))); rec.Code != http.StatusForbidden {
		t.Fatalf("anonymous grant status = %d, want 403", rec.Code)
	}
	if rec := serve(handler, asUser(httptest.NewRequest(http.MethodPost, "/billing/admin/grant", strings.NewReader(body)), userOneID)); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin grant status = %d, want 403", rec.Code)
	}
	if len(wallet.calls) != 0 {
		t.Fatalf("refused grant reached the wallet: %+v", wallet.calls)
	}
	rec := serve(handler, adminRequest(http.MethodPost, "/billing/admin/grant", body))
	if rec.Code != http.StatusOK {
		t.Fatalf("admin grant status = %d body=%s", rec.Code, rec.Body.String())
	}
	if len(wallet.calls) != 1 {
		t.Fatalf("wallet calls = %+v, want one grant", wallet.calls)
	}
	call := wallet.calls[0]
	if call.kind != "grant" || call.actor != adminUserID || call.userID != userTwoID || call.amount.Cmp(big.NewInt(500)) != 0 || call.memo != "goodwill" {
		t.Fatalf("grant call = %+v", call)
	}
}

// TestBillingHTTP_AdminRedeemBatchesRequiresAdmin checks the batch generation
// gate and the actor/count/amount forwarding.
func TestBillingHTTP_AdminRedeemBatchesRequiresAdmin(t *testing.T) {
	body := `{"microcredits":250,"count":3,"note":"campaign"}`
	wallet := &fakeWallet{batch: api.RedeemBatch{ID: "b1", Count: 3}}
	handler := newHandler(t, wallet, &fakeOrders{}, &fakePay{})

	if rec := serve(handler, httptest.NewRequest(http.MethodPost, "/billing/admin/redeem-batches", strings.NewReader(body))); rec.Code != http.StatusForbidden {
		t.Fatalf("anonymous batch status = %d, want 403", rec.Code)
	}
	if rec := serve(handler, asUser(httptest.NewRequest(http.MethodPost, "/billing/admin/redeem-batches", strings.NewReader(body)), userOneID)); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin batch status = %d, want 403", rec.Code)
	}
	if len(wallet.calls) != 0 {
		t.Fatalf("refused batch reached the wallet: %+v", wallet.calls)
	}
	rec := serve(handler, adminRequest(http.MethodPost, "/billing/admin/redeem-batches", body))
	if rec.Code != http.StatusOK {
		t.Fatalf("admin batch status = %d body=%s", rec.Code, rec.Body.String())
	}
	if len(wallet.calls) != 1 || wallet.calls[0].kind != "batch" || wallet.calls[0].actor != adminUserID ||
		wallet.calls[0].count != 3 || wallet.calls[0].amount.Cmp(big.NewInt(250)) != 0 || wallet.calls[0].memo != "campaign" {
		t.Fatalf("batch call = %+v", wallet.calls)
	}
}

// TestBillingHTTP_ReferralBindUsesCaller checks the self-service referral bind.
func TestBillingHTTP_ReferralBindUsesCaller(t *testing.T) {
	wallet := &fakeWallet{referrer: "referrer-1"}
	handler := newHandler(t, wallet, &fakeOrders{}, &fakePay{})

	if rec := serve(handler, httptest.NewRequest(http.MethodPost, "/billing/referral/bind", strings.NewReader(`{"code":"promo"}`))); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous bind status = %d, want 401", rec.Code)
	}
	rec := serve(handler, asUser(httptest.NewRequest(http.MethodPost, "/billing/referral/bind", strings.NewReader(`{"code":" promo "}`)), userOneID))
	if rec.Code != http.StatusOK {
		t.Fatalf("bind status = %d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"referrer_user_id":"referrer-1"`) {
		t.Fatalf("body = %s", rec.Body.String())
	}
	if len(wallet.calls) != 1 || wallet.calls[0].kind != "bind" || wallet.calls[0].userID != userOneID || wallet.calls[0].code != " promo " {
		t.Fatalf("bind call = %+v", wallet.calls)
	}
}

// TestBillingHTTP_OrderByIDOwnerOrAdmin distinguishes owner, other user and
// administrator on GET /billing/orders/{id}.
func TestBillingHTTP_OrderByIDOwnerOrAdmin(t *testing.T) {
	newOrders := func() *fakeOrders {
		return &fakeOrders{order: api.Order{ID: "o1", UserID: userOneID, Status: "running"}}
	}

	owner := newHandler(t, &fakeWallet{}, newOrders(), &fakePay{})
	rec := serve(owner, asUser(httptest.NewRequest(http.MethodGet, "/billing/orders/o1", nil), userOneID))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"o1"`) {
		t.Fatalf("owner read status = %d body=%s", rec.Code, rec.Body.String())
	}

	otherOrders := newOrders()
	other := newHandler(t, &fakeWallet{}, otherOrders, &fakePay{})
	if rec := serve(other, asUser(httptest.NewRequest(http.MethodGet, "/billing/orders/o1", nil), userTwoID)); rec.Code != http.StatusForbidden {
		t.Fatalf("other user read status = %d, want 403", rec.Code)
	}
	if len(otherOrders.calls) != 1 || otherOrders.calls[0].orderID != "o1" {
		t.Fatalf("order calls = %+v", otherOrders.calls)
	}

	admin := newHandler(t, &fakeWallet{}, newOrders(), &fakePay{})
	rec = serve(admin, adminRequest(http.MethodGet, "/billing/orders/o1", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("admin read status = %d body=%s", rec.Code, rec.Body.String())
	}

	anonymous := newHandler(t, &fakeWallet{}, newOrders(), &fakePay{})
	if rec := serve(anonymous, httptest.NewRequest(http.MethodGet, "/billing/orders/o1", nil)); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous read status = %d, want 401", rec.Code)
	}
}

// TestBillingHTTP_UsageSettleAndRestoreForwardUsageAndRequireAdmin covers the
// usage-based settle action and the admin restore action: both require the
// live administrator and forward every measured usage field unchanged, while
// the legacy settle action keeps its operator-declared semantics.
func TestBillingHTTP_UsageSettleAndRestoreForwardUsageAndRequireAdmin(t *testing.T) {
	usage := `"input_tokens":100,"output_tokens":20,"cached_tokens":5,"cache_write_tokens":3,"actual_duration_ms":12000`
	for _, tc := range []struct {
		name   string
		action string
		want   string
	}{
		{"usage settle", "usage_settle", "admin_settle"},
		{"restore", "restore", "restore"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := `{"action":"` + tc.action + `","order_id":"o1",` + usage + `,"microcredits":999,"reason":"declared-ignored"}`
			orders := &fakeOrders{order: api.Order{ID: "o1", Status: "settled"}}
			handler := newHandler(t, &fakeWallet{}, orders, &fakePay{})

			if rec := serve(handler, httptest.NewRequest(http.MethodPost, "/billing/orders", strings.NewReader(body))); rec.Code != http.StatusUnauthorized {
				t.Fatalf("anonymous status = %d, want 401", rec.Code)
			}
			if rec := serve(handler, asUser(httptest.NewRequest(http.MethodPost, "/billing/orders", strings.NewReader(body)), userOneID)); rec.Code != http.StatusForbidden {
				t.Fatalf("non-admin status = %d, want 403", rec.Code)
			}
			if len(orders.calls) != 0 {
				t.Fatalf("refused %s reached the order manager: %+v", tc.name, orders.calls)
			}
			rec := serve(handler, adminRequest(http.MethodPost, "/billing/orders", body))
			if rec.Code != http.StatusOK {
				t.Fatalf("admin status = %d body=%s", rec.Code, rec.Body.String())
			}
			if len(orders.calls) != 1 || orders.calls[0].action != tc.want {
				t.Fatalf("order calls = %+v, want one %s", orders.calls, tc.want)
			}
			call := orders.calls[0]
			if call.settle.OrderID != "o1" || call.settle.InputTokens != 100 || call.settle.OutputTokens != 20 ||
				call.settle.CachedTokens != 5 || call.settle.CacheWriteTokens != 3 || call.settle.ActualDurationMillis != 12000 {
				t.Fatalf("usage was not forwarded: %+v", call.settle)
			}
			if call.actor != adminUserID {
				t.Fatalf("%s actor = %q, want admin %q", tc.name, call.actor, adminUserID)
			}
		})
	}
}

// TestBillingHTTP_ReserveForwardsPriceSnapshot proves the admin reserve wire
// carries the frozen price snapshot: the handler must not drop the fields the
// settlement later computes from, and an ordinary user supplying the same
// snapshot is refused before the order manager.
func TestBillingHTTP_ReserveForwardsPriceSnapshot(t *testing.T) {
	orders := &fakeOrders{order: api.Order{ID: "o1", Status: "reserved"}}
	handler := newHandler(t, &fakeWallet{}, orders, &fakePay{})
	body := `{"action":"reserve","user_id":"u1","capability":"text","idempotency_key":"k1","microcredits":1000,` +
		`"billing_mode":"token","charge_limit_set":true,"charge_limit_microcredits":900,"multiplier_bps":12000,` +
		`"price_tier_id":"tier-1","price_tier_version":7,"user_group":"pro","price_currency":"CNY","currency_rate_microcredits":1000000,` +
		`"video_formula_tokens":11,"reference_video_duration_ms":15000,"reference_video_pixels":1048576,` +
		`"input_token_price_microcredits":2,"output_token_price_microcredits":8,"cached_token_price_microcredits":1,` +
		`"cache_write_token_price_microcredits":3,"unit_price_microcredits":5}`
	// A self-service user cannot create a hold with its own price snapshot.
	forbidden := serve(handler, asUser(httptest.NewRequest(http.MethodPost, "/billing/orders", strings.NewReader(body)), userOneID))
	if forbidden.Code != http.StatusForbidden {
		t.Fatalf("user snapshot reserve status = %d, want 403 body=%s", forbidden.Code, forbidden.Body.String())
	}
	if len(orders.calls) != 0 {
		t.Fatalf("user snapshot reserve reached the order manager: %+v", orders.calls)
	}
	rec := serve(handler, adminRequest(http.MethodPost, "/billing/orders", body))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if len(orders.calls) != 1 {
		t.Fatalf("order calls = %+v", orders.calls)
	}
	if orders.calls[0].action != "admin_reserve" || orders.calls[0].actor != adminUserID {
		t.Fatalf("reserve call = %+v, want audited admin_reserve by %q", orders.calls[0], adminUserID)
	}
	reserve := orders.calls[0].reserve
	if reserve.UserID != userOneID {
		t.Fatalf("reserve target = %q, want %q", reserve.UserID, userOneID)
	}
	if reserve.BillingMode != "token" || !reserve.ChargeLimitSet || reserve.ChargeLimitMicrocredits.Int64() != 900 ||
		reserve.MultiplierBPS != 12000 || reserve.PriceTierID != "tier-1" || reserve.PriceTierVersion != 7 ||
		reserve.UserGroup != "pro" || reserve.PriceCurrency != "CNY" || reserve.CurrencyRateMicrocredits.Int64() != 1000000 ||
		reserve.VideoFormulaTokens != 11 || reserve.ReferenceVideoDurationMillis != 15000 || reserve.ReferenceVideoPixels != 1048576 ||
		reserve.InputTokenPriceMicrocredits.Int64() != 2 || reserve.OutputTokenPriceMicrocredits.Int64() != 8 ||
		reserve.CachedTokenPriceMicrocredits.Int64() != 1 || reserve.CacheWriteTokenPriceMicrocredits.Int64() != 3 ||
		reserve.UnitPriceMicrocredits.Int64() != 5 {
		t.Fatalf("reserve snapshot was not forwarded: %+v", reserve)
	}
}
