package http

import (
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
		Wallet: module,
		Orders: module,
		Pay:    module,
		UserID: func(*http.Request) (string, bool) { return "user-1", true },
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
