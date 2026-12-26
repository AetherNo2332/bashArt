package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bashart/backend/capability/billing"
	"bashart/backend/capability/billing/api/contracttest"
)

// TestAdminGrant_NonAdminForbiddenWritesNoAudit wires the real billing Module
// behind the real HTTP handler with a non-administrator session: the 403 is
// produced before the Module is called, so no audit row can exist.
func TestAdminGrant_NonAdminForbiddenWritesNoAudit(t *testing.T) {
	deps, audit := contracttest.NewDeps()
	module, err := billing.New(deps)
	if err != nil {
		t.Fatalf("new billing module: %v", err)
	}
	handler, err := New(Deps{
		Wallet:         module,
		Orders:         module,
		Admin:          module,
		AdminAccounts:  module,
		MetricsReader:  module,
		OverviewReader: module,
		UserID:         func(*http.Request) (string, bool) { return "user-1", true },
		AdminActor: func(*http.Request) (string, error) {
			return "", errors.New("not an administrator")
		},
	})
	if err != nil {
		t.Fatalf("new handler: %v", err)
	}
	request := httptest.NewRequest(http.MethodPost, "/billing/admin/grant",
		strings.NewReader(`{"user_id":"user-1","microcredits":500,"memo":"x"}`))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 (body=%s)", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), "billing.forbidden") {
		t.Fatalf("body = %s", response.Body.String())
	}
	if entries := audit.Entries(); len(entries) != 0 {
		t.Fatalf("forbidden admin write reached the audit recorder: %+v", entries)
	}

	// The other two audited admin endpoints are guarded the same way.
	for _, tc := range []struct {
		path string
		body string
	}{
		{"/billing/admin/redeem-batches", `{"microcredits":100,"count":2,"note":"x"}`},
		{"/billing/orders", `{"action":"resolve","order_id":"o-1","admin_action":"settle","microcredits":100,"note":"x"}`},
		{"/billing/orders", `{"action":"reserve","user_id":"user-1","capability":"text","idempotency_key":"k-forbidden","microcredits":100}`},
		{"/billing/orders", `{"action":"running","order_id":"o-1","provider_req_id":"p1"}`},
		{"/billing/orders", `{"action":"usage_settle","order_id":"o-1","output_tokens":10}`},
		{"/billing/orders", `{"action":"uncertain","order_id":"o-1","reason":"timeout"}`},
		{"/billing/orders", `{"action":"restore","order_id":"o-1","output_tokens":10}`},
		{"/billing/orders", `{"action":"refund","order_id":"o-1","microcredits":100,"reason":"manual"}`},
	} {
		req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
		resp := httptest.NewRecorder()
		handler.ServeHTTP(resp, req)
		if resp.Code != http.StatusForbidden {
			t.Fatalf("%s: status = %d, want 403 (body=%s)", tc.path, resp.Code, resp.Body.String())
		}
	}
	if entries := audit.Entries(); len(entries) != 0 {
		t.Fatalf("forbidden admin writes reached the audit recorder: %+v", entries)
	}
}

// TestAdminOrderActions_WriteAuditThroughHTTP wires the real billing Module
// behind the real handler with a caller (user-1) distinct from the live
// administrator (admin-1). Every administrator-gated order action must reach
// its audited Module entry with the session actor, never the caller or the
// forged actor_user_id carried by the wire body, and the audit rows must name
// the same order the HTTP call created or changed.
func TestAdminOrderActions_WriteAuditThroughHTTP(t *testing.T) {
	deps, audit := contracttest.NewDeps()
	module, err := billing.New(deps)
	if err != nil {
		t.Fatalf("new billing module: %v", err)
	}
	handler, err := New(Deps{
		Wallet:         module,
		Orders:         module,
		Admin:          module,
		AdminAccounts:  module,
		MetricsReader:  module,
		OverviewReader: module,
		UserID:         func(*http.Request) (string, bool) { return "user-1", true },
		AdminActor: func(*http.Request) (string, error) {
			return "admin-1", nil
		},
	})
	if err != nil {
		t.Fatalf("new handler: %v", err)
	}
	ctx := context.Background()
	if _, err := module.AdminGrant(ctx, "admin-1", "user-1", amountOf(1000), "seed"); err != nil {
		t.Fatalf("seed admin grant: %v", err)
	}

	post := func(body string) string {
		t.Helper()
		request := httptest.NewRequest(http.MethodPost, "/billing/orders", strings.NewReader(body))
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("POST /billing/orders %s: status = %d body=%s", body, response.Code, response.Body.String())
		}
		var order struct{ ID string }
		if err := json.Unmarshal(response.Body.Bytes(), &order); err != nil {
			t.Fatalf("decode order response %s: %v", response.Body.String(), err)
		}
		if order.ID == "" {
			t.Fatalf("response carried no order id: %s", response.Body.String())
		}
		return order.ID
	}

	// One order walks reserve -> running -> usage_settle through HTTP.
	settledID := post(`{"action":"reserve","user_id":"user-1","capability":"text","idempotency_key":"http-audit-settle","microcredits":500,"output_token_price_microcredits":1,"actor_user_id":"forged-evil"}`)
	post(`{"action":"running","order_id":"` + settledID + `","provider_req_id":"provider-1","actor_user_id":"forged-evil"}`)
	post(`{"action":"usage_settle","order_id":"` + settledID + `","output_tokens":200,"actor_user_id":"forged-evil"}`)

	// A second order is refunded and then restored.
	restoredID := post(`{"action":"reserve","user_id":"user-1","capability":"text","idempotency_key":"http-audit-restore","microcredits":300,"output_token_price_microcredits":1,"actor_user_id":"forged-evil"}`)
	post(`{"action":"refund","order_id":"` + restoredID + `","microcredits":300,"reason":"manual refund","idempotency_key":"http-audit-refund-key","actor_user_id":"forged-evil"}`)
	post(`{"action":"restore","order_id":"` + restoredID + `","output_tokens":100,"actor_user_id":"forged-evil"}`)

	// A third order is parked as uncertain.
	uncertainID := post(`{"action":"reserve","user_id":"user-1","capability":"text","idempotency_key":"http-audit-uncertain","microcredits":200,"output_token_price_microcredits":1,"actor_user_id":"forged-evil"}`)
	post(`{"action":"uncertain","order_id":"` + uncertainID + `","reason":"timeout","actor_user_id":"forged-evil"}`)

	entries := audit.Entries()
	if len(entries) != 9 {
		t.Fatalf("audit entries = %d (%+v), want 9 (grant + three reserves + running + usage_settle + refund + restore + uncertain)", len(entries), entries)
	}
	for _, entry := range entries {
		if entry.ActorUserID != "admin-1" {
			t.Fatalf("audit entry %s acted as %q, want the live administrator admin-1 (never the caller or the body actor)", entry.Action, entry.ActorUserID)
		}
	}
	find := func(action, targetID string) (reason, summary string) {
		t.Helper()
		for _, entry := range entries {
			if entry.Action == action && entry.TargetID == targetID {
				if entry.TargetType != "billing_order" {
					t.Fatalf("%s target type = %q, want billing_order", action, entry.TargetType)
				}
				if entry.RequestID == "" || entry.RequestID != entry.TraceID {
					t.Fatalf("%s correlation ids = %q/%q, want one non-empty equal pair", action, entry.RequestID, entry.TraceID)
				}
				return entry.Reason, entry.Summary
			}
		}
		t.Fatalf("no %s audit entry for order %q (entries=%+v)", action, targetID, entries)
		return "", ""
	}
	find("billing.admin_reserve", settledID)
	find("billing.admin_running", settledID)
	find("billing.admin_usage_settle", settledID)
	find("billing.admin_reserve", restoredID)
	if got, _ := find("billing.admin_refund", restoredID); got != "manual refund" {
		t.Fatalf("refund audit reason = %q, want the operator reason", got)
	}
	find("billing.admin_restore", restoredID)
	find("billing.admin_reserve", uncertainID)
	if got, _ := find("billing.admin_uncertain", uncertainID); got != "timeout" {
		t.Fatalf("uncertain audit reason = %q, want the operator reason", got)
	}

	settled, err := module.Order(ctx, settledID)
	if err != nil || settled.Status != "settled" || settled.ActualMicrocredits.Int64() != 200 {
		t.Fatalf("settled order = %+v err=%v, want settled at 200", settled, err)
	}
	restored, err := module.Order(ctx, restoredID)
	if err != nil || restored.Status != "settled" || restored.ActualMicrocredits.Int64() != 100 {
		t.Fatalf("restored order = %+v err=%v, want settled at 100", restored, err)
	}
	uncertain, err := module.Order(ctx, uncertainID)
	if err != nil || uncertain.Status != "uncertain" || uncertain.UncertainReason != "timeout" {
		t.Fatalf("uncertain order = %+v err=%v, want uncertain with the operator reason", uncertain, err)
	}
}
