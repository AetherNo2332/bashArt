package assembly_test

// Billing wallet and usage-order HTTP tests over the real Slice 1 graph and a
// real migrated SQLite file. These cover billing's own ledger/order/redeem
// surface and do not touch the payment capability.

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	billingapi "bashart/backend/capability/billing/api"
)

// TestBilling_OrdersOwnerOrAdmin is the real HTTP GET /billing/orders/{id}
// check: the owner and a live administrator read it, anonymous is 401 and an
// unknown id is 404.
func TestBilling_OrdersOwnerOrAdmin(t *testing.T) {
	g := newAdminSurfaceGraph(t)
	ctx := context.Background()
	if _, err := g.graph.Billing.AdminGrant(ctx, g.admin.UserID, g.user.UserID, *big.NewInt(1_000_000), "seed"); err != nil {
		t.Fatalf("seed credits: %v", err)
	}
	order, err := g.graph.Billing.Reserve(ctx, billingapi.ReserveRequest{
		UserID: g.user.UserID, Capability: "text", IdempotencyKey: "k-order-read", Microcredits: *big.NewInt(100000),
		InputTokenPriceMicrocredits: *big.NewInt(10), OutputTokenPriceMicrocredits: *big.NewInt(20),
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
	if _, err := g.graph.Billing.AdminGrant(ctx, g.admin.UserID, g.user.UserID, *big.NewInt(1_200_000), "seed"); err != nil {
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
	if reserved.Status != "reserved" || reserved.OutputTokenPriceMicrocredits.Int64() != 20 {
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
	if settled.Status != "settled" || settled.ActualMicrocredits.Int64() != 12000 || settled.RefundedMicrocredits.Int64() != 88000 {
		t.Fatalf("settled order = actual %s refunded %s status %s, want 12000/88000/settled",
			settled.ActualMicrocredits.String(), settled.RefundedMicrocredits.String(), settled.Status)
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
	if account.AvailableMicrocredits.Int64() != 1_188_000 || account.ReservedMicrocredits.Sign() != 0 {
		t.Fatalf("account after usage settle = %s/%s, want 1188000/0",
			account.AvailableMicrocredits.String(), account.ReservedMicrocredits.String())
	}

	// Restore: reserve another order, refund it whole, then admin restore it via
	// the HTTP usage wire. A non-admin restore is refused; the admin restore
	// recomputes 500 input * 10 + 50 output * 20 = 6000 from the measured usage.
	second, err := g.graph.Billing.Reserve(ctx, billingapi.ReserveRequest{
		UserID: g.user.UserID, Capability: "text", IdempotencyKey: "k-wire-restore", Microcredits: *big.NewInt(50000),
		InputTokenPriceMicrocredits: *big.NewInt(10), OutputTokenPriceMicrocredits: *big.NewInt(20),
	})
	if err != nil {
		t.Fatalf("second reserve: %v", err)
	}
	if _, err := g.graph.Billing.Refund(ctx, second.ID, *big.NewInt(50000), g.admin.UserID, "manual refund", "k-restore-refund"); err != nil {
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
	if restored.Status != "settled" || restored.ActualMicrocredits.Int64() != 6000 {
		t.Fatalf("restored order = status %s actual %s, want settled/6000", restored.Status, restored.ActualMicrocredits.String())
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
	if account, err := g.graph.Billing.Account(ctx, g.user.UserID); err != nil || account.AvailableMicrocredits.Sign() != 0 {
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
	if err != nil || account.AvailableMicrocredits.Int64() != 1_005_000 {
		t.Fatalf("account after redeem = %+v, err %v", account, err)
	}
	if rec := serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/redeem", redeemBody, &g.user)); rec.Code != http.StatusBadRequest {
		t.Fatalf("second redeem of the same code status = %d, want 400", rec.Code)
	}
}
