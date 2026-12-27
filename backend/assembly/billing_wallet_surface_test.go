package assembly_test

// Billing wallet and usage-order HTTP tests over the real Slice 1 graph and a
// real migrated SQLite file. These cover billing's own ledger/order/redeem
// surface and do not touch the payment capability.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	billingapi "bashart/backend/capability/billing/api"
)

// TestBilling_OrdersOwnerOrAdmin is the real HTTP GET /billing/orders/{id}
// check: the owner and a live administrator read it, anonymous is 401 and an
// unknown id is 404.
func TestBilling_OrdersOwnerOrAdmin(t *testing.T) {
	g := newAdminSurfaceGraph(t)
	ctx := context.Background()
	if _, err := g.graph.Billing.AdminGrant(ctx, g.admin.UserID, g.user.UserID, 1_000_000, "seed"); err != nil {
		t.Fatalf("seed credits: %v", err)
	}
	order, err := g.graph.Billing.Reserve(ctx, billingapi.ReserveRequest{
		UserID: g.user.UserID, Capability: "text", IdempotencyKey: "k-order-read", Microcredits: 100000,
		InputTokenPriceMicrocredits: 10, OutputTokenPriceMicrocredits: 20,
	})
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	rec := serveSlice1(g.graph, cookieRequest(http.MethodGet, "/billing/orders/"+order.ID, "", &g.user))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), order.ID) {
		t.Fatalf("owner GET order: status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = serveSlice1(g.graph, cookieRequest(http.MethodGet, "/billing/orders/"+order.ID, "", &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("admin GET order: status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = serveSlice1(g.graph, httptest.NewRequest(http.MethodGet, "/billing/orders/"+order.ID, nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous GET order: status = %d, want 401", rec.Code)
	}
	rec = serveSlice1(g.graph, cookieRequest(http.MethodGet, "/billing/orders/does-not-exist", "", &g.user))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown GET order: status = %d, want 404", rec.Code)
	}
}

// TestBilling_UsageSettleWireDoesNotZeroTheCharge drives the full HTTP wire
// on real SQLite: Reserve carries the price snapshot, usage_settle forwards the
// measured usage and the order settles at the usage-priced amount instead of
// the old zero-price-all-refunded behaviour. Restore uses the same usage wire
// after erasing a whole refund and is admin-only.
func TestBilling_UsageSettleWireDoesNotZeroTheCharge(t *testing.T) {
	g := newAdminSurfaceGraph(t)
	ctx := context.Background()
	if _, err := g.graph.Billing.AdminGrant(ctx, g.admin.UserID, g.user.UserID, 1_200_000, "seed"); err != nil {
		t.Fatalf("seed credits: %v", err)
	}

	reserveBody := fmt.Sprintf(`{"action":"reserve","user_id":%q,"capability":"text","idempotency_key":"k-wire-usage","microcredits":100000,`+
		`"input_token_price_microcredits":10,"output_token_price_microcredits":20}`, g.user.UserID)
	// HTTP reserve is admin-only: a self-service user cannot create its own
	// hold with a caller-supplied price snapshot (it would set its own price).
	rec := serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/orders", reserveBody, &g.user))
	requireForbidden(t, rec, "billing.forbidden")
	var userOrders int
	if err := g.db.QueryRow(`SELECT COUNT(*) FROM billing_orders WHERE user_id = ?`, g.user.UserID).Scan(&userOrders); err != nil {
		t.Fatalf("count user orders: %v", err)
	}
	if userOrders != 0 {
		t.Fatalf("user snapshot reserve created %d orders", userOrders)
	}
	rec = serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/orders", reserveBody, &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("reserve: status = %d body=%s", rec.Code, rec.Body.String())
	}
	var reserved billingapi.Order
	if err := json.Unmarshal(rec.Body.Bytes(), &reserved); err != nil {
		t.Fatalf("decode reserved order: %v", err)
	}
	if reserved.Status != "reserved" || reserved.OutputTokenPriceMicrocredits != 20 {
		t.Fatalf("reserved order = %+v, price snapshot missing", reserved)
	}

	// Non-admin usage_settle is refused before any state change.
	settleBody := fmt.Sprintf(`{"action":"usage_settle","order_id":%q,"input_tokens":1000,"output_tokens":100}`, reserved.ID)
	rec = serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/orders", settleBody, &g.user))
	requireForbidden(t, rec, "billing.forbidden")
	if got := billingOrderStatus(t, g.db, reserved.ID); got != "reserved" {
		t.Fatalf("refused user usage_settle changed status to %q", got)
	}

	rec = serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/orders", settleBody, &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("usage_settle: status = %d body=%s", rec.Code, rec.Body.String())
	}
	var settled billingapi.Order
	if err := json.Unmarshal(rec.Body.Bytes(), &settled); err != nil {
		t.Fatalf("decode settled order: %v", err)
	}
	// 1000 input * 10 + 100 output * 20 = 12000 microcredits; the hold difference
	// 88000 is refunded and the usage snapshot is trusted.
	if settled.Status != "settled" || settled.ActualMicrocredits != 12000 || settled.RefundedMicrocredits != 88000 {
		t.Fatalf("settled order = actual %d refunded %d status %s, want 12000/88000/settled",
			settled.ActualMicrocredits, settled.RefundedMicrocredits, settled.Status)
	}
	var actual, refunded, usageAvailable, inputTokens, outputTokens int64
	if err := g.db.QueryRow(`SELECT actual_microcredits, refunded_microcredits, usage_available, input_tokens, output_tokens FROM billing_orders WHERE id = ?`, reserved.ID).
		Scan(&actual, &refunded, &usageAvailable, &inputTokens, &outputTokens); err != nil {
		t.Fatalf("read settled row: %v", err)
	}
	if actual != 12000 || refunded != 88000 || usageAvailable != 1 || inputTokens != 1000 || outputTokens != 100 {
		t.Fatalf("stored settled row = actual %d refunded %d usage_available %d tokens %d/%d", actual, refunded, usageAvailable, inputTokens, outputTokens)
	}
	account, err := g.graph.Billing.Account(ctx, g.user.UserID)
	if err != nil {
		t.Fatalf("account: %v", err)
	}
	if account.AvailableMicrocredits != 1_188_000 || account.ReservedMicrocredits != 0 {
		t.Fatalf("account after usage settle = %d/%d, want 1188000/0",
			account.AvailableMicrocredits, account.ReservedMicrocredits)
	}

	// Restore: reserve another order, refund it whole, then admin restore it via
	// the HTTP usage wire. A non-admin restore is refused; the admin restore
	// recomputes 500 input * 10 + 50 output * 20 = 6000 from the measured usage.
	second, err := g.graph.Billing.Reserve(ctx, billingapi.ReserveRequest{
		UserID: g.user.UserID, Capability: "text", IdempotencyKey: "k-wire-restore", Microcredits: 50000,
		InputTokenPriceMicrocredits: 10, OutputTokenPriceMicrocredits: 20,
	})
	if err != nil {
		t.Fatalf("second reserve: %v", err)
	}
	if _, err := g.graph.Billing.Refund(ctx, second.ID, 50000, g.admin.UserID, "manual refund", "k-restore-refund"); err != nil {
		t.Fatalf("whole refund: %v", err)
	}
	restoreBody := fmt.Sprintf(`{"action":"restore","order_id":%q,"input_tokens":500,"output_tokens":50}`, second.ID)
	rec = serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/orders", restoreBody, &g.user))
	requireForbidden(t, rec, "billing.forbidden")
	if got := billingOrderStatus(t, g.db, second.ID); got != "refunded" {
		t.Fatalf("refused user restore changed status to %q", got)
	}
	rec = serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/orders", restoreBody, &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("admin restore: status = %d body=%s", rec.Code, rec.Body.String())
	}
	restored, err := g.graph.Billing.Order(ctx, second.ID)
	if err != nil {
		t.Fatalf("read restored order: %v", err)
	}
	if restored.Status != "settled" || restored.ActualMicrocredits != 6000 {
		t.Fatalf("restored order = status %s actual %d, want settled/6000", restored.Status, restored.ActualMicrocredits)
	}
}

// TestBilling_WalletHTTPRoutes covers the wallet/admin HTTP routes on the real
// graph: account self-read, admin grant, redeem batches and redeem.
func TestBilling_WalletHTTPRoutes(t *testing.T) {
	g := newAdminSurfaceGraph(t)
	ctx := context.Background()

	// GET /billing/account: anonymous 401, cross-account 403, self 200.
	if rec := serveSlice1(g.graph, httptest.NewRequest(http.MethodGet, "/billing/account", nil)); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous account status = %d, want 401", rec.Code)
	}
	if rec := serveSlice1(g.graph, cookieRequest(http.MethodGet, "/billing/account?user_id="+g.admin.UserID, "", &g.user)); rec.Code != http.StatusForbidden {
		t.Fatalf("cross-account account status = %d, want 403", rec.Code)
	}
	if rec := serveSlice1(g.graph, cookieRequest(http.MethodGet, "/billing/account", "", &g.user)); rec.Code != http.StatusOK {
		t.Fatalf("own account status = %d body=%s", rec.Code, rec.Body.String())
	}

	// POST /billing/admin/grant: anon/non-admin 403, admin 200 with the session actor.
	grantBody := fmt.Sprintf(`{"user_id":%q,"microcredits":1000000,"memo":"seed"}`, g.user.UserID)
	if rec := serveSlice1(g.graph, httptest.NewRequest(http.MethodPost, "/billing/admin/grant", strings.NewReader(grantBody))); rec.Code != http.StatusForbidden {
		t.Fatalf("anonymous grant status = %d, want 403", rec.Code)
	}
	if rec := serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/admin/grant", grantBody, &g.user)); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin grant status = %d, want 403", rec.Code)
	}
	if account, err := g.graph.Billing.Account(ctx, g.user.UserID); err != nil || account.AvailableMicrocredits != 0 {
		t.Fatalf("refused grant moved the account: %+v err %v", account, err)
	}
	if rec := serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/admin/grant", grantBody, &g.admin)); rec.Code != http.StatusOK {
		t.Fatalf("admin grant status = %d body=%s", rec.Code, rec.Body.String())
	}
	entries, total, err := g.graph.Billing.Ledger(ctx, g.user.UserID, "admin_grant", 10, 0)
	if err != nil || total != 1 || len(entries) != 1 || entries[0].ActorUserID != g.admin.UserID {
		t.Fatalf("grant ledger = %d/%d err %v", len(entries), total, err)
	}

	// POST /billing/admin/redeem-batches (admin only) then POST /billing/redeem (self).
	batchBody := `{"microcredits":5000,"count":2,"note":"campaign"}`
	if rec := serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/admin/redeem-batches", batchBody, &g.user)); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin batch status = %d, want 403", rec.Code)
	}
	rec := serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/admin/redeem-batches", batchBody, &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("admin batch status = %d body=%s", rec.Code, rec.Body.String())
	}
	var batchOut struct {
		Batch billingapi.RedeemBatch `json:"batch"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &batchOut); err != nil {
		t.Fatalf("decode batch: %v", err)
	}
	if len(batchOut.Batch.Codes) != 2 || batchOut.Batch.CreatedBy != g.admin.UserID {
		t.Fatalf("batch = %+v", batchOut.Batch)
	}
	redeemBody := fmt.Sprintf(`{"code":%q}`, batchOut.Batch.Codes[0])
	if rec := serveSlice1(g.graph, httptest.NewRequest(http.MethodPost, "/billing/redeem", strings.NewReader(redeemBody))); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous redeem status = %d, want 401", rec.Code)
	}
	if rec := serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/redeem", redeemBody, &g.user)); rec.Code != http.StatusOK {
		t.Fatalf("redeem status = %d body=%s", rec.Code, rec.Body.String())
	}
	account, err := g.graph.Billing.Account(ctx, g.user.UserID)
	if err != nil || account.AvailableMicrocredits != 1_005_000 {
		t.Fatalf("account after redeem = %+v, err %v", account, err)
	}
	if rec := serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/redeem", redeemBody, &g.user)); rec.Code != http.StatusBadRequest {
		t.Fatalf("second redeem of the same code status = %d, want 400", rec.Code)
	}
}

// TestBilling_AdminReadHTTPRoutes covers the administrator billing reads on
// the real graph: cross-user ledger, redeem batch list (same path as the POST
// create, dispatched by method) and the single-batch code list. Anonymous and
// non-admin callers are refused; bad pagination/dates/status are 400.
func TestBilling_AdminReadHTTPRoutes(t *testing.T) {
	g := newAdminSurfaceGraph(t)
	ctx := context.Background()
	if _, err := g.graph.Billing.AdminGrant(ctx, g.admin.UserID, g.admin.UserID, 2_000_000, "seed admin"); err != nil {
		t.Fatalf("seed admin: %v", err)
	}
	if _, err := g.graph.Billing.AdminGrant(ctx, g.admin.UserID, g.user.UserID, 1_000_000, "seed user"); err != nil {
		t.Fatalf("seed user: %v", err)
	}

	// GET /billing/admin/ledger: cross-user page, then filters + paging.
	rec := serveSlice1(g.graph, cookieRequest(http.MethodGet, "/billing/admin/ledger", "", &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("admin ledger status = %d body=%s", rec.Code, rec.Body.String())
	}
	var ledger struct {
		Entries  []billingapi.LedgerEntry `json:"entries"`
		Total    int64                    `json:"total"`
		Page     int                      `json:"page"`
		PageSize int                      `json:"page_size"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &ledger); err != nil {
		t.Fatalf("decode admin ledger: %v (body=%s)", err, rec.Body.String())
	}
	if ledger.Total != 2 || len(ledger.Entries) != 2 || ledger.Page != 1 || ledger.PageSize != billingapi.DefaultPageSize {
		t.Fatalf("admin ledger = total %d len %d page %d/%d", ledger.Total, len(ledger.Entries), ledger.Page, ledger.PageSize)
	}
	seen := map[string]bool{}
	for _, entry := range ledger.Entries {
		seen[entry.UserID] = true
	}
	if !seen[g.admin.UserID] || !seen[g.user.UserID] {
		t.Fatalf("cross-user ledger users = %v, want both seed accounts", seen)
	}

	rec = serveSlice1(g.graph, cookieRequest(http.MethodGet,
		"/billing/admin/ledger?user_id="+g.user.UserID+"&entry_type=income&from=2026-12-15&to=2026-12-15&page=1&page_size=1", "", &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("filtered admin ledger status = %d body=%s", rec.Code, rec.Body.String())
	}
	ledger = struct {
		Entries  []billingapi.LedgerEntry `json:"entries"`
		Total    int64                    `json:"total"`
		Page     int                      `json:"page"`
		PageSize int                      `json:"page_size"`
	}{}
	if err := json.Unmarshal(rec.Body.Bytes(), &ledger); err != nil {
		t.Fatalf("decode filtered admin ledger: %v", err)
	}
	if ledger.Total != 1 || len(ledger.Entries) != 1 || ledger.Entries[0].UserID != g.user.UserID ||
		ledger.Page != 1 || ledger.PageSize != 1 {
		t.Fatalf("filtered admin ledger = total %d entries %+v page %d/%d", ledger.Total, ledger.Entries, ledger.Page, ledger.PageSize)
	}
	for _, target := range []string{
		"/billing/admin/ledger?from=not-a-day",
		"/billing/admin/ledger?from=2026-12-16&to=2026-12-15",
		"/billing/admin/ledger?page_size=101",
		"/billing/admin/ledger?page=abc",
	} {
		if rec := serveSlice1(g.graph, cookieRequest(http.MethodGet, target, "", &g.admin)); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s status = %d, want 400 (body=%s)", target, rec.Code, rec.Body.String())
		}
	}

	// Create one batch and redeem one code so the derived status/counts are real.
	batch, err := g.graph.Billing.CreateRedeemBatch(ctx, g.admin.UserID, 5000, 2, "campaign", time.Time{})
	if err != nil {
		t.Fatalf("create batch: %v", err)
	}
	if _, err := g.graph.Billing.Redeem(ctx, g.user.UserID, batch.Codes[0], "127.0.0.1"); err != nil {
		t.Fatalf("redeem: %v", err)
	}

	// GET /billing/admin/redeem-batches: same path as POST, dispatched by method.
	rec = serveSlice1(g.graph, cookieRequest(http.MethodGet, "/billing/admin/redeem-batches?status=active&page=1&page_size=1", "", &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("admin batches status = %d body=%s", rec.Code, rec.Body.String())
	}
	var batches struct {
		Batches  []billingapi.RedeemBatch `json:"batches"`
		Total    int64                    `json:"total"`
		Page     int                      `json:"page"`
		PageSize int                      `json:"page_size"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &batches); err != nil {
		t.Fatalf("decode admin batches: %v (body=%s)", err, rec.Body.String())
	}
	if batches.Total != 1 || len(batches.Batches) != 1 || batches.Page != 1 || batches.PageSize != 1 {
		t.Fatalf("admin batches = total %d len %d page %d/%d", batches.Total, len(batches.Batches), batches.Page, batches.PageSize)
	}
	listed := batches.Batches[0]
	if listed.ID != batch.ID || listed.Status != billingapi.RedeemBatchActive || listed.RedeemedCount != 1 ||
		listed.Count != 2 || listed.Microcredits != 5000 || listed.CreatedBy != g.admin.UserID {
		t.Fatalf("listed batch = %+v", listed)
	}
	rec = serveSlice1(g.graph, cookieRequest(http.MethodGet, "/billing/admin/redeem-batches?status=redeemed", "", &g.admin))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"total":0`) {
		t.Fatalf("redeemed batches status = %d body=%s", rec.Code, rec.Body.String())
	}
	for _, target := range []string{
		"/billing/admin/redeem-batches?status=unknown",
		"/billing/admin/redeem-batches?page=abc",
		"/billing/admin/redeem-batches?page_size=abc",
	} {
		if rec := serveSlice1(g.graph, cookieRequest(http.MethodGet, target, "", &g.admin)); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s status = %d, want 400 (body=%s)", target, rec.Code, rec.Body.String())
		}
	}

	// GET /billing/admin/redeem-batches/{id}/codes.
	codesURL := "/billing/admin/redeem-batches/" + batch.ID + "/codes"
	rec = serveSlice1(g.graph, cookieRequest(http.MethodGet, codesURL+"?page=1&page_size=1", "", &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("admin codes status = %d body=%s", rec.Code, rec.Body.String())
	}
	var codes struct {
		Codes    []billingapi.RedeemCode `json:"codes"`
		Total    int64                   `json:"total"`
		Page     int                     `json:"page"`
		PageSize int                     `json:"page_size"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &codes); err != nil {
		t.Fatalf("decode admin codes: %v (body=%s)", err, rec.Body.String())
	}
	if codes.Total != 2 || len(codes.Codes) != 1 || codes.Page != 1 || codes.PageSize != 1 {
		t.Fatalf("admin codes = total %d len %d page %d/%d", codes.Total, len(codes.Codes), codes.Page, codes.PageSize)
	}
	rec = serveSlice1(g.graph, cookieRequest(http.MethodGet, codesURL+"?status=redeemed", "", &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("redeemed codes status = %d body=%s", rec.Code, rec.Body.String())
	}
	codes.Codes, codes.Total = nil, 0
	if err := json.Unmarshal(rec.Body.Bytes(), &codes); err != nil {
		t.Fatalf("decode redeemed codes: %v", err)
	}
	if codes.Total != 1 || len(codes.Codes) != 1 || codes.Codes[0].Status != billingapi.RedeemCodeRedeemed ||
		codes.Codes[0].RedeemedBy != g.user.UserID || codes.Codes[0].AmountMicrocredits != 5000 ||
		codes.Codes[0].BatchID != batch.ID {
		t.Fatalf("redeemed codes = total %d codes %+v", codes.Total, codes.Codes)
	}
	// The admin projection returns only the display suffix: neither the
	// plaintext list nor a single full code may appear in the wire body.
	if codes.Codes[0].CodeSuffix != batch.Codes[0][len(batch.Codes[0])-6:] {
		t.Fatalf("admin code suffix = %q, want the tail of the claimed code", codes.Codes[0].CodeSuffix)
	}
	for _, plain := range batch.Codes {
		if strings.Contains(rec.Body.String(), plain) {
			t.Fatalf("admin code list leaked a full plaintext code")
		}
	}
	rec = serveSlice1(g.graph, cookieRequest(http.MethodGet, "/billing/admin/redeem-batches/unknown-batch/codes", "", &g.admin))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"total":0`) || !strings.Contains(rec.Body.String(), `"codes":[]`) {
		t.Fatalf("unknown batch codes status = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec := serveSlice1(g.graph, cookieRequest(http.MethodGet, codesURL+"?status=active", "", &g.admin)); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad codes status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
	}

	// Non-admin and anonymous callers are refused before any read.
	for _, target := range []string{"/billing/admin/ledger", "/billing/admin/redeem-batches", codesURL} {
		if rec := serveSlice1(g.graph, cookieRequest(http.MethodGet, target, "", &g.user)); rec.Code != http.StatusForbidden {
			t.Fatalf("non-admin %s status = %d, want 403", target, rec.Code)
		}
		if rec := serveSlice1(g.graph, httptest.NewRequest(http.MethodGet, target, nil)); rec.Code != http.StatusForbidden {
			t.Fatalf("anonymous %s status = %d, want 403", target, rec.Code)
		}
	}
}
