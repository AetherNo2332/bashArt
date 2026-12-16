package assembly_test

// Real-database HTTP tests for the billing surface mounted by BuildSlice1.
// Every request goes through the real ServeMux, a real SQLite file migrated by
// migrations.ApplyDialect, the real identity module (the first registered
// account is the administrator, the second is a plain user) and the real
// billing module/store. The only stub is Slice 1's fail-closed payment gateway
// (noGateway), so an authorized admin export reaches the gateway and reports
// 503 instead of the 404 of an unmounted route.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	billingapi "bashart/backend/capability/billing/api"
)

type billingLedgerPage struct {
	Entries []billingapi.LedgerEntry `json:"entries"`
	Total   int64                    `json:"total"`
}

func decodeBillingLedger(t *testing.T, rec *httptest.ResponseRecorder) billingLedgerPage {
	t.Helper()
	var page billingLedgerPage
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatalf("decode ledger page: %v (body=%s)", err, rec.Body.String())
	}
	return page
}

// billingOrderResponse is the part of the api.Order wire shape the tests read.
type billingOrderResponse struct {
	ID     string
	UserID string
	Status string
}

func decodeBillingOrder(t *testing.T, rec *httptest.ResponseRecorder) billingOrderResponse {
	t.Helper()
	var order billingOrderResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &order); err != nil {
		t.Fatalf("decode order: %v (body=%s)", err, rec.Body.String())
	}
	return order
}

func billingOrderStatus(t *testing.T, db *sql.DB, orderID string) string {
	t.Helper()
	var status string
	if err := db.QueryRow("SELECT status FROM billing_orders WHERE id = ?", orderID).Scan(&status); err != nil {
		t.Fatalf("read status of order %q: %v", orderID, err)
	}
	return status
}

func billingReserveBody(userID, key string, microcredits int64) string {
	return fmt.Sprintf(`{"action":"reserve","user_id":%q,"capability":"text","idempotency_key":%q,"microcredits":%d}`, userID, key, microcredits)
}

// TestBillingSurfaces_AnonymousRequestsAreRefused walks every billing route and
// every anonymous shape: unauthenticated callers are refused before any store
// is touched, while the gateway callback stays public.
func TestBillingSurfaces_AnonymousRequestsAreRefused(t *testing.T) {
	g := newAdminSurfaceGraph(t)
	ctx := context.Background()

	authVariants := []struct {
		name  string
		apply func(*http.Request)
	}{
		{"anonymous", func(*http.Request) {}},
		{"forged X-Actor-Id header", func(r *http.Request) { r.Header.Set("X-Actor-Id", g.admin.UserID) }},
		{"forged X-User-Id header", func(r *http.Request) { r.Header.Set("X-User-Id", g.user.UserID) }},
		{"unknown session cookie", func(r *http.Request) {
			r.AddCookie(&http.Cookie{Name: g.admin.Cookie.Name, Value: "not-a-session"})
		}},
		{"unknown bearer token", func(r *http.Request) { r.Header.Set("Authorization", "Bearer not-a-session") }},
	}
	endpoints := []struct {
		name   string
		method string
		target string
		body   string
		status int
		code   string
	}{
		{"ledger", http.MethodGet, "/billing/ledger", "", http.StatusUnauthorized, "billing.unauthenticated"},
		{"ledger for another user", http.MethodGet, "/billing/ledger?user_id=" + g.admin.UserID, "", http.StatusUnauthorized, "billing.unauthenticated"},
		{"export", http.MethodGet, "/billing/recon/export?day=2026-12-15", "", http.StatusForbidden, "billing.forbidden"},
		{"reserve", http.MethodPost, "/billing/orders", billingReserveBody(g.user.UserID, "anon-reserve", 1000), http.StatusUnauthorized, "billing.unauthenticated"},
		{"running", http.MethodPost, "/billing/orders", `{"action":"running","order_id":"o1","provider_req_id":"p1"}`, http.StatusUnauthorized, "billing.unauthenticated"},
		{"settle", http.MethodPost, "/billing/orders", `{"action":"settle","order_id":"o1","microcredits":1}`, http.StatusUnauthorized, "billing.unauthenticated"},
		{"uncertain", http.MethodPost, "/billing/orders", `{"action":"uncertain","order_id":"o1","reason":"x"}`, http.StatusUnauthorized, "billing.unauthenticated"},
		{"resolve", http.MethodPost, "/billing/orders", `{"action":"resolve","order_id":"o1","admin_action":"refund","microcredits":1}`, http.StatusUnauthorized, "billing.unauthenticated"},
		{"refund", http.MethodPost, "/billing/orders", `{"action":"refund","order_id":"o1","microcredits":1,"reason":"x"}`, http.StatusUnauthorized, "billing.unauthenticated"},
	}
	for _, auth := range authVariants {
		for _, ep := range endpoints {
			t.Run(auth.name+"/"+ep.name, func(t *testing.T) {
				req := httptest.NewRequest(ep.method, ep.target, strings.NewReader(ep.body))
				auth.apply(req)
				rec := serveSlice1(g.graph, req)
				if rec.Code != ep.status {
					t.Fatalf("status = %d, want %d (body=%s)", rec.Code, ep.status, rec.Body.String())
				}
				if !strings.Contains(rec.Body.String(), `"code":"`+ep.code+`"`) {
					t.Fatalf("body = %s, want code %s", rec.Body.String(), ep.code)
				}
			})
		}
	}

	// None of the refused calls wrote a ledger row or an order.
	entries, total, err := g.graph.Billing.Ledger(ctx, g.user.UserID, "", 100, 0)
	if err != nil || total != 0 || len(entries) != 0 {
		t.Fatalf("refused requests reached the ledger: entries=%d total=%d err=%v", len(entries), total, err)
	}
	if entries, total, err := g.graph.Billing.Ledger(ctx, g.admin.UserID, "", 100, 0); err != nil || total != 0 || len(entries) != 0 {
		t.Fatalf("refused requests reached the admin ledger: entries=%d total=%d err=%v", len(entries), total, err)
	}
	var orders int
	if err := g.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM billing_orders").Scan(&orders); err != nil {
		t.Fatalf("count orders: %v", err)
	}
	if orders != 0 {
		t.Fatalf("refused requests created %d orders", orders)
	}
}

// TestBillingSurfaces_UserReadsOnlyOwnLedger proves the ledger query is bound
// to the real session account: omitted user_id defaults to the caller, and any
// other account is a 403 that leaks no entry.
func TestBillingSurfaces_UserReadsOnlyOwnLedger(t *testing.T) {
	g := newAdminSurfaceGraph(t)
	ctx := context.Background()
	if _, err := g.graph.Billing.AdminGrant(ctx, g.admin.UserID, g.admin.UserID, *big.NewInt(2_000_000), "seed admin"); err != nil {
		t.Fatalf("seed admin ledger: %v", err)
	}
	if _, err := g.graph.Billing.AdminGrant(ctx, g.admin.UserID, g.user.UserID, *big.NewInt(1_000_000), "seed user"); err != nil {
		t.Fatalf("seed user ledger: %v", err)
	}
	adminEntries, adminTotal, err := g.graph.Billing.Ledger(ctx, g.admin.UserID, "", 100, 0)
	if err != nil || adminTotal != 1 || len(adminEntries) != 1 {
		t.Fatalf("admin ledger = %d entries, total %d, err %v; want one", len(adminEntries), adminTotal, err)
	}
	userEntries, userTotal, err := g.graph.Billing.Ledger(ctx, g.user.UserID, "", 100, 0)
	if err != nil || userTotal != 1 || len(userEntries) != 1 {
		t.Fatalf("user ledger = %d entries, total %d, err %v; want one", len(userEntries), userTotal, err)
	}

	// Cookie without user_id: defaults to the caller's own ledger.
	rec := serveSlice1(g.graph, cookieRequest(http.MethodGet, "/billing/ledger", "", &g.user))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET own ledger: status = %d body=%s", rec.Code, rec.Body.String())
	}
	page := decodeBillingLedger(t, rec)
	if page.Total != 1 || len(page.Entries) != 1 {
		t.Fatalf("ledger page = %d entries, total %d; want one", len(page.Entries), page.Total)
	}
	entry := page.Entries[0]
	if entry.UserID != g.user.UserID || entry.ID != userEntries[0].ID {
		t.Fatalf("ledger entry = %+v, want the caller's entry %+v", entry, userEntries[0])
	}
	if entry.EntryType != "admin_grant" || entry.AmountMicrocredits.Cmp(big.NewInt(1_000_000)) != 0 {
		t.Fatalf("ledger entry = %+v", entry)
	}
	if strings.Contains(rec.Body.String(), adminEntries[0].ID) {
		t.Fatalf("own ledger response leaked the administrator's entry: %s", rec.Body.String())
	}

	// Explicit own user_id is accepted as well.
	rec = serveSlice1(g.graph, cookieRequest(http.MethodGet, "/billing/ledger?user_id="+g.user.UserID+"&limit=10", "", &g.user))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET own ledger by id: status = %d body=%s", rec.Code, rec.Body.String())
	}
	page = decodeBillingLedger(t, rec)
	if page.Total != 1 || len(page.Entries) != 1 || page.Entries[0].UserID != g.user.UserID {
		t.Fatalf("own ledger by id = %+v", page)
	}

	// Bearer is the second accepted transport.
	rec = serveSlice1(g.graph, bearerRequest(http.MethodGet, "/billing/ledger", "", g.user.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET own ledger with bearer: status = %d body=%s", rec.Code, rec.Body.String())
	}
	page = decodeBillingLedger(t, rec)
	if page.Total != 1 || len(page.Entries) != 1 || page.Entries[0].UserID != g.user.UserID {
		t.Fatalf("own ledger with bearer = %+v", page)
	}

	// Another account (cookie or bearer) is a 403 and leaks no entry.
	for _, tc := range []struct {
		name string
		req  *http.Request
	}{
		{"cookie", cookieRequest(http.MethodGet, "/billing/ledger?user_id="+g.admin.UserID, "", &g.user)},
		{"bearer", bearerRequest(http.MethodGet, "/billing/ledger?user_id="+g.admin.UserID, "", g.user.Token)},
	} {
		rec = serveSlice1(g.graph, tc.req)
		requireForbidden(t, rec, "billing.forbidden")
		if strings.Contains(rec.Body.String(), adminEntries[0].ID) {
			t.Fatalf("%s: forbidden ledger response leaked the admin entry", tc.name)
		}
	}

	// The ledger stays self-only for an administrator too.
	rec = serveSlice1(g.graph, cookieRequest(http.MethodGet, "/billing/ledger?user_id="+g.user.UserID, "", &g.admin))
	requireForbidden(t, rec, "billing.forbidden")
	if strings.Contains(rec.Body.String(), userEntries[0].ID) {
		t.Fatalf("admin cross-user ledger response leaked the user's entry: %s", rec.Body.String())
	}
	rec = serveSlice1(g.graph, cookieRequest(http.MethodGet, "/billing/ledger", "", &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET admin own ledger: status = %d body=%s", rec.Code, rec.Body.String())
	}
	page = decodeBillingLedger(t, rec)
	if page.Total != 1 || len(page.Entries) != 1 || page.Entries[0].UserID != g.admin.UserID || page.Entries[0].ID != adminEntries[0].ID {
		t.Fatalf("admin own ledger = %+v", page)
	}
}

// TestBillingSurfaces_OrderCommandsEnforceAdminPolicy runs the order state
// machine over real SQLite through the HTTP surface: a user reserves for
// itself only, admin-only actions are refused to non-admins without side
// effects, and refund/resolve actors come from the admin session rather than
// the request body.
func TestBillingSurfaces_OrderCommandsEnforceAdminPolicy(t *testing.T) {
	g := newAdminSurfaceGraph(t)
	ctx := context.Background()
	if _, err := g.graph.Billing.AdminGrant(ctx, g.admin.UserID, g.user.UserID, *big.NewInt(2_000_000), "seed user"); err != nil {
		t.Fatalf("seed user credits: %v", err)
	}
	orderCount := func(userID string) int {
		t.Helper()
		var count int
		if err := g.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM billing_orders WHERE user_id = ?", userID).Scan(&count); err != nil {
			t.Fatalf("count orders of %s: %v", userID, err)
		}
		return count
	}
	refundEntries := func() []billingapi.LedgerEntry {
		t.Helper()
		entries, total, err := g.graph.Billing.Ledger(ctx, g.user.UserID, "order_refund", 100, 0)
		if err != nil {
			t.Fatalf("read order_refund entries: %v", err)
		}
		if int64(len(entries)) != total {
			t.Fatalf("order_refund page = %d entries, total %d", len(entries), total)
		}
		return entries
	}

	// HTTP reserve is admin/operations-only: a plain user cannot reserve for
	// itself with a caller-supplied price snapshot, and cannot reserve for
	// another account either (even with a forged actor_user_id): 403, nothing
	// is written.
	selfReserve := fmt.Sprintf(`{"action":"reserve","user_id":%q,"capability":"text","idempotency_key":"u-self-reserve","microcredits":100000,"billing_mode":"token","input_token_price_microcredits":0,"output_token_price_microcredits":0}`, g.user.UserID)
	rec := serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/orders", selfReserve, &g.user))
	requireForbidden(t, rec, "billing.forbidden")
	if got := orderCount(g.user.UserID); got != 0 {
		t.Fatalf("forbidden self reserve created %d orders for the user", got)
	}
	forgedReserve := fmt.Sprintf(`{"action":"reserve","user_id":%q,"actor_user_id":%q,"capability":"text","idempotency_key":"u-for-admin","microcredits":100000}`, g.admin.UserID, g.user.UserID)
	rec = serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/orders", forgedReserve, &g.user))
	requireForbidden(t, rec, "billing.forbidden")
	if got := orderCount(g.admin.UserID); got != 0 {
		t.Fatalf("forbidden reserve created %d orders for the admin", got)
	}
	if _, total, err := g.graph.Billing.Ledger(ctx, g.admin.UserID, "", 100, 0); err != nil || total != 0 {
		t.Fatalf("forbidden reserve wrote admin ledger: total=%d err=%v", total, err)
	}

	// The administrator reserves for the user: 200.
	rec = serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/orders", billingReserveBody(g.user.UserID, "k-admin-1", 100000), &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("admin reserve for user: status = %d body=%s", rec.Code, rec.Body.String())
	}
	first := decodeBillingOrder(t, rec)
	if first.ID == "" || first.UserID != g.user.UserID || first.Status != "reserved" {
		t.Fatalf("admin reserve order = %+v", first)
	}

	// The administrator may reserve for another account.
	rec = serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/orders", billingReserveBody(g.user.UserID, "k-admin-2", 200000), &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("admin reserve for user: status = %d body=%s", rec.Code, rec.Body.String())
	}
	second := decodeBillingOrder(t, rec)
	if second.ID == "" || second.UserID != g.user.UserID || second.Status != "reserved" {
		t.Fatalf("admin reserve order = %+v", second)
	}

	// Non-admin running is refused before the order moves.
	runningBody := fmt.Sprintf(`{"action":"running","order_id":%q,"provider_req_id":"p1"}`, first.ID)
	rec = serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/orders", runningBody, &g.user))
	requireForbidden(t, rec, "billing.forbidden")
	if got := billingOrderStatus(t, g.db, first.ID); got != "reserved" {
		t.Fatalf("refused user running changed status to %q", got)
	}
	// Admin running works.
	rec = serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/orders", runningBody, &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("admin running: status = %d body=%s", rec.Code, rec.Body.String())
	}
	if got := billingOrderStatus(t, g.db, first.ID); got != "running" {
		t.Fatalf("admin running left status %q", got)
	}

	// Non-admin settle is refused; admin settle is accepted (bearer transport).
	settleBody := fmt.Sprintf(`{"action":"settle","order_id":%q,"microcredits":100000}`, first.ID)
	rec = serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/orders", settleBody, &g.user))
	requireForbidden(t, rec, "billing.forbidden")
	if got := billingOrderStatus(t, g.db, first.ID); got != "running" {
		t.Fatalf("refused user settle changed status to %q", got)
	}
	rec = serveSlice1(g.graph, bearerRequest(http.MethodPost, "/billing/orders", settleBody, g.admin.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("admin settle: status = %d body=%s", rec.Code, rec.Body.String())
	}
	if settled := decodeBillingOrder(t, rec); settled.Status != "settled" {
		t.Fatalf("admin settle order = %+v", settled)
	}
	// The HTTP settle action keeps the operator-declared amount semantics: it
	// goes through AdminResolve's declared-settle path, so 100000 is charged
	// (not 0 from zero-price usage), nothing is refunded, and the order settles.
	// The declared path marks UsageAvailable=false because no usage was recorded.
	var settledActual, settledRefunded, settledUsageAvailable int64
	if err := g.db.QueryRow("SELECT actual_microcredits, refunded_microcredits, usage_available FROM billing_orders WHERE id = ?", first.ID).
		Scan(&settledActual, &settledRefunded, &settledUsageAvailable); err != nil {
		t.Fatalf("read settled order: %v", err)
	}
	if settledActual != 100000 || settledRefunded != 0 {
		t.Fatalf("settled actual/refunded = %d/%d, want 100000/0", settledActual, settledRefunded)
	}
	if settledUsageAvailable != 0 {
		t.Fatalf("settled usage_available = %d, want 0 after a declared settle", settledUsageAvailable)
	}

	// Non-admin refund on the second order is refused and writes no refund row.
	// The forged actor claims to be the administrator; it must not help.
	refundBody := fmt.Sprintf(`{"action":"refund","order_id":%q,"microcredits":200000,"reason":"manual","actor_user_id":%q}`, second.ID, g.admin.UserID)
	rec = serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/orders", refundBody, &g.user))
	requireForbidden(t, rec, "billing.forbidden")
	if got := billingOrderStatus(t, g.db, second.ID); got != "reserved" {
		t.Fatalf("refused user refund changed status to %q", got)
	}
	if got := len(refundEntries()); got != 0 {
		t.Fatalf("refused user refund wrote %d refund entries", got)
	}

	// Admin refund uses the admin actor, never the forged body actor.
	forgedRefund := fmt.Sprintf(`{"action":"refund","order_id":%q,"microcredits":200000,"reason":"manual","actor_user_id":"forged-evil"}`, second.ID)
	rec = serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/orders", forgedRefund, &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("admin refund: status = %d body=%s", rec.Code, rec.Body.String())
	}
	if got := billingOrderStatus(t, g.db, second.ID); got != "refunded" {
		t.Fatalf("admin refund left status %q", got)
	}
	refunds := refundEntries()
	if len(refunds) != 1 {
		t.Fatalf("refund entries = %d, want one", len(refunds))
	}
	if refunds[0].ActorUserID != g.admin.UserID || refunds[0].ActorUserID == "forged-evil" {
		t.Fatalf("refund actor = %q, want admin %q", refunds[0].ActorUserID, g.admin.UserID)
	}
	if refunds[0].OrderID != second.ID || refunds[0].AmountMicrocredits.Cmp(big.NewInt(200000)) != 0 {
		t.Fatalf("refund entry = %+v", refunds[0])
	}

	// Third order: uncertain -> resolve. Plain user is refused for both steps;
	// the admin resolve actor comes from the session, not the body.
	rec = serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/orders", billingReserveBody(g.user.UserID, "k-admin-3", 100000), &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("third reserve: status = %d body=%s", rec.Code, rec.Body.String())
	}
	third := decodeBillingOrder(t, rec)
	uncertainBody := fmt.Sprintf(`{"action":"uncertain","order_id":%q,"reason":"provider ambiguous"}`, third.ID)
	rec = serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/orders", uncertainBody, &g.user))
	requireForbidden(t, rec, "billing.forbidden")
	if got := billingOrderStatus(t, g.db, third.ID); got != "reserved" {
		t.Fatalf("refused user uncertain changed status to %q", got)
	}
	rec = serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/orders", uncertainBody, &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("admin uncertain: status = %d body=%s", rec.Code, rec.Body.String())
	}
	if got := billingOrderStatus(t, g.db, third.ID); got != "uncertain" {
		t.Fatalf("admin uncertain left status %q", got)
	}

	resolveBody := fmt.Sprintf(`{"action":"resolve","order_id":%q,"admin_action":"refund","microcredits":100000,"note":"operator refund","actor_user_id":"forged-evil"}`, third.ID)
	rec = serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/orders", resolveBody, &g.user))
	requireForbidden(t, rec, "billing.forbidden")
	if got := billingOrderStatus(t, g.db, third.ID); got != "uncertain" {
		t.Fatalf("refused user resolve changed status to %q", got)
	}
	if got := len(refundEntries()); got != 1 {
		t.Fatalf("refused user resolve wrote a refund entry (now %d)", got)
	}
	rec = serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/orders", resolveBody, &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("admin resolve: status = %d body=%s", rec.Code, rec.Body.String())
	}
	if got := billingOrderStatus(t, g.db, third.ID); got != "refunded" {
		t.Fatalf("admin resolve left status %q", got)
	}
	refunds = refundEntries()
	if len(refunds) != 2 {
		t.Fatalf("refund entries = %d, want two", len(refunds))
	}
	var resolved *billingapi.LedgerEntry
	for i := range refunds {
		if refunds[i].OrderID == third.ID {
			resolved = &refunds[i]
		}
	}
	if resolved == nil {
		t.Fatalf("no order_refund entry for resolved order %s", third.ID)
	}
	if resolved.ActorUserID != g.admin.UserID || resolved.ActorUserID == "forged-evil" {
		t.Fatalf("resolve actor = %q, want admin %q", resolved.ActorUserID, g.admin.UserID)
	}

	// The refused attempts moved no money: the final balance reflects only the
	// accepted commands (three reserves, one declared settle at 100000, two
	// whole-order manual refunds of 200000 and 100000).
	account, err := g.graph.Billing.Account(ctx, g.user.UserID)
	if err != nil {
		t.Fatalf("account: %v", err)
	}
	if account.AvailableMicrocredits.Cmp(big.NewInt(1_900_000)) != 0 || account.ReservedMicrocredits.Sign() != 0 {
		t.Fatalf("final account = available %s reserved %s, want 1900000 / 0",
			account.AvailableMicrocredits.String(), account.ReservedMicrocredits.String())
	}
}

// TestBillingSurfaces_AdminExportPassesTheGate proves /billing/recon/export is
// mounted: anonymous and non-admin are 403, while an administrator passes the
// gate and reaches the unconfigured Slice 1 gateway (503, not 404).
func TestBillingSurfaces_AdminExportPassesTheGate(t *testing.T) {
	g := newAdminSurfaceGraph(t)
	const target = "/billing/recon/export?day=2026-12-15"

	rec := serveSlice1(g.graph, httptest.NewRequest(http.MethodGet, target, nil))
	requireForbidden(t, rec, "billing.forbidden")
	rec = serveSlice1(g.graph, cookieRequest(http.MethodGet, target, "", &g.user))
	requireForbidden(t, rec, "billing.forbidden")
	rec = serveSlice1(g.graph, bearerRequest(http.MethodGet, target, "", g.user.Token))
	requireForbidden(t, rec, "billing.forbidden")

	// Admin cookie: authorization passed, so the request reaches ExportCSV and
	// the fail-closed gateway answers 503 - never the 404 of an unmounted route.
	rec = serveSlice1(g.graph, cookieRequest(http.MethodGet, target, "", &g.admin))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("admin export status = %d, want 503 from the unconfigured gateway (body=%s)", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "unknown billing route") {
		t.Fatalf("admin export hit the unknown-route fallback: %s", rec.Body.String())
	}
	// Bearer is the second admin transport.
	rec = serveSlice1(g.graph, bearerRequest(http.MethodGet, target, "", g.admin.Token))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("admin bearer export status = %d, want 503 (body=%s)", rec.Code, rec.Body.String())
	}
	// Authorization passed; the missing day is now the surface's own 400.
	rec = serveSlice1(g.graph, cookieRequest(http.MethodGet, "/billing/recon/export", "", &g.admin))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("admin export without day: status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"code":"billing.day"`) {
		t.Fatalf("admin export without day body = %s", rec.Body.String())
	}
}

// TestBillingSurfaces_PayNotifyStaysPublic keeps the provider callback outside
// the session gate: with no credential at all the request reaches the gateway
// adapter instead of being refused with 401/403.
func TestBillingSurfaces_PayNotifyStaysPublic(t *testing.T) {
	g := newAdminSurfaceGraph(t)
	req := httptest.NewRequest(http.MethodPost, "/billing/pay/notify?provider_order_id=provider-1", strings.NewReader(`{"paid":true}`))
	req.Header.Set("X-Pay-Signature", "sig")
	req.Header.Set("X-Pay-Provider", "testpay")
	req.Header.Set("X-Pay-Event", "evt-1")
	rec := serveSlice1(g.graph, req)
	if rec.Code == http.StatusUnauthorized || rec.Code == http.StatusForbidden {
		t.Fatalf("public notify was refused by auth: status = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("notify status = %d, want 503 from the unconfigured gateway (body=%s)", rec.Code, rec.Body.String())
	}
}

// ---- AdminResolve operator-declared settle ----

// newDeclaredSettleGraph builds a fresh real graph (real SQLite file + real
// identity and billing modules) and seeds the plain user's available balance.
func newDeclaredSettleGraph(t *testing.T) *adminSurfaceGraph {
	t.Helper()
	g := newAdminSurfaceGraph(t)
	if _, err := g.graph.Billing.AdminGrant(context.Background(), g.admin.UserID, g.user.UserID, *big.NewInt(1_000_000), "seed user"); err != nil {
		t.Fatalf("seed user credits: %v", err)
	}
	return g
}

// reserveDeclaredOrder places one hold through the real billing module.
func reserveDeclaredOrder(t *testing.T, g *adminSurfaceGraph, key string, amount int64, mutate func(*billingapi.ReserveRequest)) billingapi.Order {
	t.Helper()
	req := billingapi.ReserveRequest{
		UserID: g.user.UserID, Capability: "text", IdempotencyKey: key, Microcredits: *big.NewInt(amount),
	}
	if mutate != nil {
		mutate(&req)
	}
	order, err := g.graph.Billing.Reserve(context.Background(), req)
	if err != nil {
		t.Fatalf("reserve %s: %v", key, err)
	}
	return order
}

// declaredOrderRow reads the declared-settle columns straight from SQLite.
func declaredOrderRow(t *testing.T, g *adminSurfaceGraph, orderID string) (status string, actual, refunded, usageAvailable int64) {
	t.Helper()
	if err := g.db.QueryRow(
		`SELECT status, actual_microcredits, refunded_microcredits, usage_available FROM billing_orders WHERE id = ?`, orderID,
	).Scan(&status, &actual, &refunded, &usageAvailable); err != nil {
		t.Fatalf("read declared order %s: %v", orderID, err)
	}
	return status, actual, refunded, usageAvailable
}

// orderLedgerEntries pages one user's exact entry type from the real store.
func orderLedgerEntries(t *testing.T, g *adminSurfaceGraph, entryType string) []billingapi.LedgerEntry {
	t.Helper()
	entries, total, err := g.graph.Billing.Ledger(context.Background(), g.user.UserID, entryType, 100, 0)
	if err != nil {
		t.Fatalf("ledger %s: %v", entryType, err)
	}
	if int64(len(entries)) != total {
		t.Fatalf("ledger %s page = %d entries, total %d", entryType, len(entries), total)
	}
	return entries
}

// TestAdminResolveDeclaredSettle_LessThanHoldRefundsDifference is the positive
// operator-declared override on the real module + real SQLite store: a fixed
// order (which a normal Settle would charge at the full 500 hold) is settled at
// the declared 200, the 300 difference is refunded with the settle-refund
// reference, the order stays settled and UsageAvailable becomes false.
func TestAdminResolveDeclaredSettle_LessThanHoldRefundsDifference(t *testing.T) {
	g := newDeclaredSettleGraph(t)
	ctx := context.Background()
	order := reserveDeclaredOrder(t, g, "declared-less", 500, func(req *billingapi.ReserveRequest) {
		req.BillingMode = "fixed"
	})
	if order.BillingMode != "fixed" || !order.UsageAvailable {
		t.Fatalf("reserved order = mode %q usage %v, want fixed/true", order.BillingMode, order.UsageAvailable)
	}
	settled, err := g.graph.Billing.AdminResolve(ctx, g.admin.UserID, order.ID, "settle", *big.NewInt(200), "operator override")
	if err != nil {
		t.Fatalf("admin resolve settle: %v", err)
	}
	if settled.Status != "settled" || settled.ActualMicrocredits.Int64() != 200 || settled.RefundedMicrocredits.Int64() != 300 {
		t.Fatalf("settled = %+v, want settled at 200 with 300 refunded", settled)
	}
	if settled.UsageAvailable {
		t.Fatal("a declared settle must mark UsageAvailable=false")
	}
	status, actual, refunded, usage := declaredOrderRow(t, g, order.ID)
	if status != "settled" || actual != 200 || refunded != 300 || usage != 0 {
		t.Fatalf("stored row = %s/%d/%d/%d, want settled/200/300/0", status, actual, refunded, usage)
	}
	account, err := g.graph.Billing.Account(ctx, g.user.UserID)
	if err != nil {
		t.Fatalf("account: %v", err)
	}
	if account.AvailableMicrocredits.Int64() != 1_000_000-200 || account.ReservedMicrocredits.Int64() != 0 {
		t.Fatalf("account = %s/%s, want %d/0", account.AvailableMicrocredits.String(), account.ReservedMicrocredits.String(), 1_000_000-200)
	}
	settles := orderLedgerEntries(t, g, "order_settle")
	if len(settles) != 1 || settles[0].AmountMicrocredits.Int64() != 200 ||
		settles[0].ReferenceKey != "order:"+order.ID+":settle" || settles[0].ActorUserID != g.admin.UserID || settles[0].OrderID != order.ID {
		t.Fatalf("order_settle entries = %+v, want the admin's 200 settle row", settles)
	}
	refunds := orderLedgerEntries(t, g, "order_refund")
	if len(refunds) != 1 || refunds[0].AmountMicrocredits.Int64() != 300 ||
		refunds[0].ReferenceKey != "order:"+order.ID+":settle-refund" || refunds[0].ActorUserID != g.admin.UserID || refunds[0].OrderID != order.ID {
		t.Fatalf("order_refund entries = %+v, want the admin's 300 settle-refund row", refunds)
	}
}

// TestAdminResolveDeclaredSettle_AboveHoldRefused: the declared override never
// supplements above the hold. 301 of a 300 hold is ErrInsufficientCredits and
// writes nothing (order still reserved, balance and ledger unchanged).
func TestAdminResolveDeclaredSettle_AboveHoldRefused(t *testing.T) {
	g := newDeclaredSettleGraph(t)
	ctx := context.Background()
	order := reserveDeclaredOrder(t, g, "declared-above-hold", 300, nil)
	if _, err := g.graph.Billing.AdminResolve(ctx, g.admin.UserID, order.ID, "settle", *big.NewInt(301), "above hold"); !errors.Is(err, billingapi.ErrInsufficientCredits) {
		t.Fatalf("declared above hold err = %v, want ErrInsufficientCredits", err)
	}
	status, actual, refunded, usage := declaredOrderRow(t, g, order.ID)
	if status != "reserved" || actual != 0 || refunded != 0 || usage != 1 {
		t.Fatalf("row after refused declared settle = %s/%d/%d/%d, want reserved/0/0/1", status, actual, refunded, usage)
	}
	account, err := g.graph.Billing.Account(ctx, g.user.UserID)
	if err != nil {
		t.Fatalf("account: %v", err)
	}
	if account.AvailableMicrocredits.Int64() != 1_000_000-300 || account.ReservedMicrocredits.Int64() != 300 {
		t.Fatalf("account after refused declared settle = %s/%s, want %d/300",
			account.AvailableMicrocredits.String(), account.ReservedMicrocredits.String(), 1_000_000-300)
	}
	if _, total, err := g.graph.Billing.Ledger(ctx, g.user.UserID, "", 100, 0); err != nil || total != 2 {
		t.Fatalf("ledger after refused declared settle = %d, err %v; want grant + reserve only", total, err)
	}
}

// TestAdminResolveDeclaredSettle_AboveLimitRefused: the declared amount must
// also fit the charge limit; 201 with a 200 limit is refused without writing,
// and exactly 200 is accepted.
func TestAdminResolveDeclaredSettle_AboveLimitRefused(t *testing.T) {
	g := newDeclaredSettleGraph(t)
	ctx := context.Background()
	order := reserveDeclaredOrder(t, g, "declared-above-limit", 500, func(req *billingapi.ReserveRequest) {
		req.ChargeLimitSet = true
		req.ChargeLimitMicrocredits = *big.NewInt(200)
	})
	if _, err := g.graph.Billing.AdminResolve(ctx, g.admin.UserID, order.ID, "settle", *big.NewInt(201), "above limit"); !errors.Is(err, billingapi.ErrInsufficientCredits) {
		t.Fatalf("declared above limit err = %v, want ErrInsufficientCredits", err)
	}
	status, actual, refunded, usage := declaredOrderRow(t, g, order.ID)
	if status != "reserved" || actual != 0 || refunded != 0 || usage != 1 {
		t.Fatalf("row after refused declared settle = %s/%d/%d/%d, want reserved/0/0/1", status, actual, refunded, usage)
	}
	account, err := g.graph.Billing.Account(ctx, g.user.UserID)
	if err != nil {
		t.Fatalf("account: %v", err)
	}
	if account.AvailableMicrocredits.Int64() != 1_000_000-500 || account.ReservedMicrocredits.Int64() != 500 {
		t.Fatalf("account after refused declared settle = %s/%s, want %d/500",
			account.AvailableMicrocredits.String(), account.ReservedMicrocredits.String(), 1_000_000-500)
	}
	if _, total, err := g.graph.Billing.Ledger(ctx, g.user.UserID, "", 100, 0); err != nil || total != 2 {
		t.Fatalf("ledger after refused declared settle = %d, err %v; want grant + reserve only", total, err)
	}
	settled, err := g.graph.Billing.AdminResolve(ctx, g.admin.UserID, order.ID, "settle", *big.NewInt(200), "at the limit")
	if err != nil {
		t.Fatalf("declared settle at the limit: %v", err)
	}
	if settled.Status != "settled" || settled.ActualMicrocredits.Int64() != 200 || settled.RefundedMicrocredits.Int64() != 300 || settled.UsageAvailable {
		t.Fatalf("settled at limit = %+v, want settled 200/refunded 300/usage unavailable", settled)
	}
}

// TestAdminResolveDeclaredSettle_LegacyTokenOverrideAllowed pins option (a):
// a legacy token order with usage_available=false refuses a normal usage
// Settle (ErrInvalidRequest) but the explicit AdminResolve override is allowed
// to settle at the declared amount and keeps usage_available=false.
func TestAdminResolveDeclaredSettle_LegacyTokenOverrideAllowed(t *testing.T) {
	g := newDeclaredSettleGraph(t)
	ctx := context.Background()
	order := reserveDeclaredOrder(t, g, "declared-legacy", 500, func(req *billingapi.ReserveRequest) {
		req.OutputTokenPriceMicrocredits = *big.NewInt(1)
	})
	// Make the row look like a pre-00006 token order: usage is unknown.
	if _, err := g.db.ExecContext(ctx, `UPDATE billing_orders SET usage_available = FALSE WHERE id = ?`, order.ID); err != nil {
		t.Fatalf("mark legacy usage: %v", err)
	}
	// Normal usage settlement must fail closed.
	if _, err := g.graph.Billing.Settle(ctx, billingapi.SettleRequest{OrderID: order.ID, OutputTokens: 100}); !errors.Is(err, billingapi.ErrInvalidRequest) {
		t.Fatalf("legacy usage settle err = %v, want ErrInvalidRequest", err)
	}
	if status, actual, _, usage := declaredOrderRow(t, g, order.ID); status != "reserved" || actual != 0 || usage != 0 {
		t.Fatalf("row after refused legacy settle = %s/%d/%d, want reserved/0/0", status, actual, usage)
	}
	if _, total, err := g.graph.Billing.Ledger(ctx, g.user.UserID, "", 100, 0); err != nil || total != 2 {
		t.Fatalf("ledger after refused legacy usage settle = %d, err %v; want grant + reserve only", total, err)
	}
	// The operator-declared override is explicitly allowed for the same row.
	settled, err := g.graph.Billing.AdminResolve(ctx, g.admin.UserID, order.ID, "settle", *big.NewInt(200), "legacy override")
	if err != nil {
		t.Fatalf("admin declared settle on legacy row: %v", err)
	}
	if settled.Status != "settled" || settled.ActualMicrocredits.Int64() != 200 || settled.RefundedMicrocredits.Int64() != 300 || settled.UsageAvailable {
		t.Fatalf("legacy override settled = %+v, want settled 200/refunded 300/usage unavailable", settled)
	}
	status, actual, refunded, usage := declaredOrderRow(t, g, order.ID)
	if status != "settled" || actual != 200 || refunded != 300 || usage != 0 {
		t.Fatalf("legacy override stored row = %s/%d/%d/%d, want settled/200/300/0", status, actual, refunded, usage)
	}
}

// TestAdminResolveDeclaredSettle_ReplayIsIdempotent: the same declared amount
// replayed on a settled order returns it without moving money or writing
// ledger rows; a different declared amount is refused.
func TestAdminResolveDeclaredSettle_ReplayIsIdempotent(t *testing.T) {
	g := newDeclaredSettleGraph(t)
	ctx := context.Background()
	order := reserveDeclaredOrder(t, g, "declared-replay", 500, nil)
	first, err := g.graph.Billing.AdminResolve(ctx, g.admin.UserID, order.ID, "settle", *big.NewInt(200), "first")
	if err != nil {
		t.Fatalf("first declared settle: %v", err)
	}
	_, ledgerAfterFirst, err := g.graph.Billing.Ledger(ctx, g.user.UserID, "", 100, 0)
	if err != nil {
		t.Fatalf("ledger after first: %v", err)
	}
	accountAfterFirst, err := g.graph.Billing.Account(ctx, g.user.UserID)
	if err != nil {
		t.Fatalf("account after first: %v", err)
	}
	second, err := g.graph.Billing.AdminResolve(ctx, g.admin.UserID, order.ID, "settle", *big.NewInt(200), "replay")
	if err != nil {
		t.Fatalf("declared replay: %v", err)
	}
	if second.Status != "settled" || second.ActualMicrocredits.Int64() != 200 || second.RefundedMicrocredits.Int64() != 300 || second.UsageAvailable {
		t.Fatalf("declared replay = %+v, want the stored settled row", second)
	}
	if !second.UpdatedAt.Equal(first.UpdatedAt) || !second.SettledAt.Equal(first.SettledAt) {
		t.Fatalf("replay rewrote the order timestamps: first %v/%v, second %v/%v",
			first.SettledAt, first.UpdatedAt, second.SettledAt, second.UpdatedAt)
	}
	if _, total, err := g.graph.Billing.Ledger(ctx, g.user.UserID, "", 100, 0); err != nil || total != ledgerAfterFirst {
		t.Fatalf("declared replay ledger total = %d, err %v; want %d", total, err, ledgerAfterFirst)
	}
	account, err := g.graph.Billing.Account(ctx, g.user.UserID)
	if err != nil {
		t.Fatalf("account after replay: %v", err)
	}
	if account.AvailableMicrocredits.Cmp(&accountAfterFirst.AvailableMicrocredits) != 0 ||
		account.ReservedMicrocredits.Cmp(&accountAfterFirst.ReservedMicrocredits) != 0 {
		t.Fatalf("declared replay moved the balance: %s/%s -> %s/%s",
			accountAfterFirst.AvailableMicrocredits.String(), accountAfterFirst.ReservedMicrocredits.String(),
			account.AvailableMicrocredits.String(), account.ReservedMicrocredits.String())
	}
	// A different declared amount after settled is illegal.
	if _, err := g.graph.Billing.AdminResolve(ctx, g.admin.UserID, order.ID, "settle", *big.NewInt(250), "different"); !errors.Is(err, billingapi.ErrIllegalTransition) {
		t.Fatalf("different declared replay err = %v, want ErrIllegalTransition", err)
	}
}

// TestBillingSurfaces_AdminResolveSettleKeepsDeclaredAmount is the real HTTP
// positive for admin_action:"settle": a non-admin is refused, the administrator
// settles a 100000 uncertain hold at the declared 40000, refunded 60000, and the
// session actor is recorded in both ledger rows.
func TestBillingSurfaces_AdminResolveSettleKeepsDeclaredAmount(t *testing.T) {
	g := newDeclaredSettleGraph(t)
	ctx := context.Background()
	rec := serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/orders", billingReserveBody(g.user.UserID, "http-declared-settle", 100000), &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("reserve: status = %d body=%s", rec.Code, rec.Body.String())
	}
	order := decodeBillingOrder(t, rec)
	rec = serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/orders", fmt.Sprintf(`{"action":"uncertain","order_id":%q,"reason":"ambiguous"}`, order.ID), &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("uncertain: status = %d body=%s", rec.Code, rec.Body.String())
	}
	body := fmt.Sprintf(`{"action":"resolve","order_id":%q,"admin_action":"settle","microcredits":40000,"note":"operator settle","actor_user_id":"forged-evil"}`, order.ID)
	rec = serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/orders", body, &g.user))
	requireForbidden(t, rec, "billing.forbidden")

	rec = serveSlice1(g.graph, bearerRequest(http.MethodPost, "/billing/orders", body, g.admin.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("admin resolve settle: status = %d body=%s", rec.Code, rec.Body.String())
	}
	if settled := decodeBillingOrder(t, rec); settled.Status != "settled" {
		t.Fatalf("admin resolve settle order = %+v", settled)
	}
	status, actual, refunded, usage := declaredOrderRow(t, g, order.ID)
	if status != "settled" || actual != 40000 || refunded != 60000 || usage != 0 {
		t.Fatalf("stored row = %s/%d/%d/%d, want settled/40000/60000/0", status, actual, refunded, usage)
	}
	account, err := g.graph.Billing.Account(ctx, g.user.UserID)
	if err != nil {
		t.Fatalf("account: %v", err)
	}
	// 1,000,000 seeded - 100,000 hold + 60,000 refund = 960,000 available, 0 reserved.
	if account.AvailableMicrocredits.Int64() != 960_000 || account.ReservedMicrocredits.Int64() != 0 {
		t.Fatalf("account = %s/%s, want 960000/0", account.AvailableMicrocredits.String(), account.ReservedMicrocredits.String())
	}
	settles := orderLedgerEntries(t, g, "order_settle")
	if len(settles) != 1 || settles[0].AmountMicrocredits.Int64() != 40000 || settles[0].ActorUserID != g.admin.UserID {
		t.Fatalf("order_settle entries = %+v, want one 40000 row by the admin", settles)
	}
	refunds := orderLedgerEntries(t, g, "order_refund")
	if len(refunds) != 1 || refunds[0].AmountMicrocredits.Int64() != 60000 ||
		refunds[0].ReferenceKey != "order:"+order.ID+":settle-refund" || refunds[0].ActorUserID != g.admin.UserID {
		t.Fatalf("order_refund entries = %+v, want one 60000 settle-refund row by the admin", refunds)
	}
}
