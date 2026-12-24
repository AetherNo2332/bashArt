package assembly_test

// Real composition-root proof for login-log fingerprinting: password login
// success/failure and logout go through the real identity module, SQLite store
// and audit ledger, and the audit HTTP read axis filters the events by IP.

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
)

type auditPageWire struct {
	Entries []struct {
		ID          string            `json:"id"`
		ActorUserID string            `json:"actor_user_id"`
		Action      string            `json:"action"`
		TargetID    string            `json:"target_id"`
		Reason      string            `json:"reason"`
		Metadata    map[string]string `json:"metadata"`
	} `json:"entries"`
	Total int64 `json:"total"`
}

func TestIdentityLoginEvents_AuditFiltersByIP(t *testing.T) {
	g := newAdminMountsGraph(t)

	queryAudit := func(params url.Values) auditPageWire {
		t.Helper()
		req := g.request(http.MethodGet, "/admin/audit?"+params.Encode(), "", &g.admin)
		rec := g.do(t, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /admin/audit?%s status=%d body=%s", params.Encode(), rec.Code, rec.Body)
		}
		var page auditPageWire
		if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
			t.Fatalf("decode audit page: %v (body=%s)", err, rec.Body)
		}
		return page
	}

	// Successful password login from a known peer. The forwarding headers are
	// caller-controlled and must not become the recorded IP.
	loginReq := g.request(http.MethodPost, "/identity/login",
		`{"login":"alice","password":"alice-password-1"}`, nil)
	loginReq.RemoteAddr = "203.0.113.77:4567"
	loginReq.Header.Set("User-Agent", "AssemblyProbe/1.0")
	loginReq.Header.Set("X-Forwarded-For", "198.51.100.55")
	loginReq.Header.Set("X-Real-IP", "198.51.100.56")
	rec := g.do(t, loginReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("login status=%d body=%s", rec.Code, rec.Body)
	}
	var session struct {
		UserID    string `json:"user_id"`
		SessionID string `json:"session_id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &session); err != nil || session.UserID == "" || session.SessionID == "" {
		t.Fatalf("login response = %s (err=%v)", rec.Body, err)
	}
	var loginCookie *http.Cookie
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == g.admin.Cookie.Name && cookie.Value != "" {
			loginCookie = cookie
		}
	}
	if loginCookie == nil {
		t.Fatalf("login response carried no session cookie: %v", rec.Result().Cookies())
	}

	page := queryAudit(url.Values{"action": {"identity.login_success"}, "ip": {"203.0.113.77"}})
	if page.Total != 1 || len(page.Entries) != 1 {
		t.Fatalf("audit ip filter total=%d entries=%d, want exactly the login event", page.Total, len(page.Entries))
	}
	entry := page.Entries[0]
	if entry.ActorUserID != session.UserID || entry.Metadata["ip"] != "203.0.113.77" ||
		entry.Metadata["user_agent"] != "AssemblyProbe/1.0" || entry.Metadata["session_ref"] != session.SessionID ||
		entry.Metadata["method"] != "password" || entry.Metadata["result"] != "success" {
		t.Fatalf("login success audit entry = %+v", entry)
	}

	// The spoofed forwarding IP is not what the ledger indexed.
	if spoofed := queryAudit(url.Values{"ip": {"198.51.100.55"}}); spoofed.Total != 0 {
		t.Fatalf("spoofed X-Forwarded-For matched %d audit rows", spoofed.Total)
	}

	// Failed login for an unknown account: the event is still written (non-empty
	// actor) and is reachable by the IP filter.
	ghostReq := g.request(http.MethodPost, "/identity/login",
		`{"login":"ghost@example.com","password":"whatever-password"}`, nil)
	ghostReq.RemoteAddr = "203.0.113.78:4568"
	ghostReq.Header.Set("User-Agent", "AssemblyProbe/ghost")
	rec = g.do(t, ghostReq)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unknown-account login status=%d body=%s", rec.Code, rec.Body)
	}
	page = queryAudit(url.Values{"action": {"identity.login_failure"}, "ip": {"203.0.113.78"}})
	if page.Total != 1 || len(page.Entries) != 1 {
		t.Fatalf("unknown-account audit filter total=%d entries=%d", page.Total, len(page.Entries))
	}
	entry = page.Entries[0]
	if entry.ActorUserID != "anonymous" || entry.Reason != "unknown_account" ||
		entry.Metadata["user_agent"] != "AssemblyProbe/ghost" || entry.Metadata["result"] != "failure" {
		t.Fatalf("unknown-account audit entry = %+v", entry)
	}

	// Logout records the session that requested it as session_ref.
	logoutReq := g.request(http.MethodPost, "/identity/logout", "", nil)
	logoutReq.AddCookie(loginCookie)
	logoutReq.RemoteAddr = "203.0.113.79:4569"
	logoutReq.Header.Set("User-Agent", "AssemblyProbe/logout")
	rec = g.do(t, logoutReq)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("logout status=%d body=%s", rec.Code, rec.Body)
	}
	page = queryAudit(url.Values{"action": {"identity.logout"}, "ip": {"203.0.113.79"}})
	if page.Total != 1 || len(page.Entries) != 1 {
		t.Fatalf("logout audit filter total=%d entries=%d", page.Total, len(page.Entries))
	}
	entry = page.Entries[0]
	if entry.ActorUserID != session.UserID || entry.Metadata["session_ref"] != session.SessionID ||
		entry.Metadata["user_agent"] != "AssemblyProbe/logout" || entry.Metadata["method"] != "session" {
		t.Fatalf("logout audit entry = %+v", entry)
	}
}
