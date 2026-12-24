package http_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	auditmodel "bashart/backend/foundation/audit"
)

// sendJSONFrom sends one JSON request through the real handler with an explicit
// peer address, User-Agent and extra headers. The flow harness's default post
// helper keeps httptest's default peer address; the event tests need to control
// it to prove which source the audit fingerprint records.
func sendJSONFrom(h *flowHarness, method, path string, payload any, remoteAddr, userAgent string, headers map[string]string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	h.t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		h.t.Fatalf("marshal %s: %v", path, err)
	}
	req := httptest.NewRequest(method, path, strings.NewReader(string(raw)))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = remoteAddr
	if userAgent != "" {
		req.Header.Set("User-Agent", userAgent)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, req)
	return rec
}

// requireAuditEntry returns the single recorded event matching action + ip
// (+ result when given). The harness records the entries the module hands to the
// audit port; the real audit ledger filter is exercised in the assembly test.
func requireAuditEntry(t *testing.T, h *flowHarness, action, ip, result string) auditmodel.Entry {
	t.Helper()
	var matches []auditmodel.Entry
	for _, entry := range h.audit.entries {
		if entry.Action != action || entry.Metadata["ip"] != ip {
			continue
		}
		if result != "" && entry.Metadata["result"] != result {
			continue
		}
		matches = append(matches, entry)
	}
	if len(matches) != 1 {
		t.Fatalf("audit events action=%q ip=%q result=%q: %d matches; all events = %+v", action, ip, result, len(matches), h.audit.entries)
	}
	return matches[0]
}

func countAuditEntriesWithIP(h *flowHarness, ip string) int {
	count := 0
	for _, entry := range h.audit.entries {
		if entry.Metadata["ip"] == ip {
			count++
		}
	}
	return count
}

// TestIdentityEvents_CarryFingerprint drives registration, password login
// (success and both failure kinds), logout and the OAuth callback through the
// real module and SQLite store. It proves the events carry ip / user_agent /
// session_ref and that a caller-supplied X-Forwarded-For / X-Real-IP never
// becomes the recorded IP.
func TestIdentityEvents_CarryFingerprint(t *testing.T) {
	h := newFlowHarnessWith(t, oidcFlowProvider())
	h.gateEnabled = true
	spoofed := map[string]string{
		"X-Forwarded-For": "198.51.100.99",
		"X-Real-IP":       "198.51.100.98",
	}

	// Registration: the issued session is the session ref; the peer address and
	// User-Agent are recorded, never the forwarding headers.
	rec := sendJSONFrom(h, http.MethodPost, "/identity/register", map[string]any{
		"username": "root", "email": "root@example.com", "password": "root-password-1",
		"display_name": "Root", "accepted_terms": true,
	}, "203.0.113.10:41001", "BashartTest/register", spoofed)
	expectStatus(t, rec, http.StatusCreated)
	registered := decodeBody(t, rec)
	rootID, _ := registered["user_id"].(string)
	registerSessionID, _ := registered["session_id"].(string)
	if rootID == "" || registerSessionID == "" {
		t.Fatalf("register response = %v", registered)
	}
	entry := requireAuditEntry(t, h, "identity.register", "203.0.113.10", "success")
	if entry.ActorUserID != rootID {
		t.Fatalf("register actor = %q, want %q", entry.ActorUserID, rootID)
	}
	if entry.Metadata["ip"] != "203.0.113.10" || entry.Metadata["user_agent"] != "BashartTest/register" ||
		entry.Metadata["session_ref"] != registerSessionID {
		t.Fatalf("register metadata = %v", entry.Metadata)
	}
	if entry.Metadata["method"] != "password" {
		t.Fatalf("register method = %q", entry.Metadata["method"])
	}
	if entry.SnapshotUsername != "root" || entry.SnapshotDisplayName != "Root" ||
		entry.SnapshotAccount != "root@example.com" {
		t.Fatalf("register snapshot = username %q display %q account %q",
			entry.SnapshotUsername, entry.SnapshotDisplayName, entry.SnapshotAccount)
	}
	if countAuditEntriesWithIP(h, "198.51.100.99") != 0 || countAuditEntriesWithIP(h, "198.51.100.98") != 0 {
		t.Fatalf("a spoofed forwarding IP was recorded: %+v", h.audit.entries)
	}

	// Password login success.
	rec = sendJSONFrom(h, http.MethodPost, "/identity/login", map[string]any{
		"login": "root", "password": "root-password-1",
	}, "203.0.113.20:41002", "BashartTest/login-ok", spoofed)
	expectStatus(t, rec, http.StatusOK)
	loggedIn := decodeBody(t, rec)
	loginSessionID, _ := loggedIn["session_id"].(string)
	loginCookie := sessionCookie(t, rec)
	entry = requireAuditEntry(t, h, "identity.login_success", "203.0.113.20", "success")
	if entry.ActorUserID != rootID || entry.Metadata["session_ref"] != loginSessionID ||
		entry.Metadata["user_agent"] != "BashartTest/login-ok" || entry.Metadata["method"] != "password" {
		t.Fatalf("login success event = actor %q metadata %v, session %q", entry.ActorUserID, entry.Metadata, loginSessionID)
	}

	// Password login failure for an existing account.
	rec = sendJSONFrom(h, http.MethodPost, "/identity/login", map[string]any{
		"login": "root", "password": "wrong-password",
	}, "203.0.113.30:41003", "BashartTest/login-bad", nil)
	expectErrorCode(t, rec, http.StatusUnauthorized, "identity.unauthenticated")
	entry = requireAuditEntry(t, h, "identity.login_failure", "203.0.113.30", "failure")
	if entry.ActorUserID != rootID || entry.Reason != "bad_credentials" ||
		entry.Metadata["user_agent"] != "BashartTest/login-bad" || entry.Metadata["method"] != "password" {
		t.Fatalf("bad-credentials event = actor %q reason %q metadata %v", entry.ActorUserID, entry.Reason, entry.Metadata)
	}
	if _, leaked := entry.Metadata["reason"]; leaked {
		t.Fatalf("reason must not be repeated in metadata: %v", entry.Metadata)
	}

	// Password login failure for an account that does not exist: the event must
	// still be recorded (audit requires a non-empty actor).
	rec = sendJSONFrom(h, http.MethodPost, "/identity/login", map[string]any{
		"login": "ghost@example.com", "password": "whatever-password",
	}, "203.0.113.31:41004", "BashartTest/login-ghost", nil)
	expectErrorCode(t, rec, http.StatusUnauthorized, "identity.unauthenticated")
	entry = requireAuditEntry(t, h, "identity.login_failure", "203.0.113.31", "failure")
	if entry.ActorUserID != "anonymous" || entry.Reason != "unknown_account" ||
		entry.Metadata["user_agent"] != "BashartTest/login-ghost" || entry.Metadata["ip"] != "203.0.113.31" {
		t.Fatalf("unknown-account event = actor %q reason %q metadata %v", entry.ActorUserID, entry.Reason, entry.Metadata)
	}
	if _, leaked := entry.Metadata["reason"]; leaked {
		t.Fatalf("reason must not be repeated in metadata: %v", entry.Metadata)
	}

	// Logout: the session that requested it is the session ref.
	rec = sendJSONFrom(h, http.MethodPost, "/identity/logout", map[string]any{},
		"203.0.113.40:41005", "BashartTest/logout", nil, loginCookie)
	expectStatus(t, rec, http.StatusNoContent)
	entry = requireAuditEntry(t, h, "identity.logout", "203.0.113.40", "success")
	if entry.ActorUserID != rootID || entry.Metadata["session_ref"] != loginSessionID ||
		entry.Metadata["user_agent"] != "BashartTest/logout" || entry.Metadata["method"] != "session" {
		t.Fatalf("logout event = actor %q metadata %v, session %q", entry.ActorUserID, entry.Metadata, loginSessionID)
	}

	// OAuth callback: the newly issued session is the session ref.
	key := newTestOIDCKey(t, "k1")
	var servedToken string
	installOIDCFetch(t, h, key, &servedToken)
	begin, oauthCookie, _ := beginOIDC(t, h, nil)
	nonce := nonceFromAuthURL(t, begin.URL)
	servedToken = key.sign(t, oidcTokenClaims(h.now, nonce, "oauth@example.com", true))
	rec = sendJSONFrom(h, http.MethodPost, "/identity/oauth/complete", map[string]any{
		"provider": "oidc", "code": "auth-code-1", "state": begin.State,
	}, "203.0.113.50:41006", "BashartTest/oauth", spoofed, oauthCookie)
	expectStatus(t, rec, http.StatusOK)
	oauthSession := decodeBody(t, rec)
	oauthUserID, _ := oauthSession["user_id"].(string)
	oauthSessionID, _ := oauthSession["session_id"].(string)
	entry = requireAuditEntry(t, h, "identity.oauth_login", "203.0.113.50", "success")
	if entry.ActorUserID != oauthUserID || entry.Metadata["method"] != "oidc" ||
		entry.Metadata["session_ref"] != oauthSessionID || entry.Metadata["user_agent"] != "BashartTest/oauth" {
		t.Fatalf("oauth event = actor %q metadata %v, session %q", entry.ActorUserID, entry.Metadata, oauthSessionID)
	}
}

// TestAdminUserPatch_RealFlowKeepsPromoterAndClearsExplicitEmptyFields is the
// HTTP + real module + SQLite regression for the admin PATCH semantics: editing
// only display_name must not clear is_promoter (or any other field), while an
// explicit empty string clears display_name / user_group and an explicit empty
// role or status is rejected as invalid.
func TestAdminUserPatch_RealFlowKeepsPromoterAndClearsExplicitEmptyFields(t *testing.T) {
	h := newFlowHarness(t)
	ctx := context.Background()
	if _, err := h.module.Register(ctx, "root", "root@example.com", "root-password-1", "Root"); err != nil {
		t.Fatalf("seed admin: %v", err)
	}
	alice, err := h.module.Register(ctx, "alice", "alice@example.com", "alice-password-1", "Alice")
	if err != nil {
		t.Fatalf("seed alice: %v", err)
	}
	user, err := h.store.UserByID(ctx, alice.UserID)
	if err != nil {
		t.Fatalf("read alice: %v", err)
	}
	snapshot := user
	user.IsPromoter = true
	user.UserGroup = "vip"
	user.DisplayName = "Alice"
	if _, err := h.store.Update(ctx, user, snapshot, false); err != nil {
		t.Fatalf("promote alice: %v", err)
	}

	patch := func(body map[string]any) *httptest.ResponseRecorder {
		return sendJSONFrom(h, http.MethodPatch, "/admin/users/"+alice.UserID, body, "192.0.2.1:1234", "", nil)
	}
	detail := func() map[string]any {
		t.Helper()
		rec := h.get("/admin/users/"+alice.UserID, nil)
		expectStatus(t, rec, http.StatusOK)
		return decodeBody(t, rec)
	}

	// Editing display_name alone keeps the real promoter value and all other
	// directory fields.
	rec := patch(map[string]any{"display_name": "Alice Renamed"})
	expectStatus(t, rec, http.StatusNoContent)
	got := detail()
	if got["display_name"] != "Alice Renamed" || got["is_promoter"] != true || got["user_group"] != "vip" ||
		got["role"] != "user" || got["status"] != "active" {
		t.Fatalf("after display_name-only PATCH = %v", got)
	}

	// Explicit empty strings clear display_name / user_group; explicit false
	// flips the promoter flag.
	rec = patch(map[string]any{"display_name": "", "user_group": "", "is_promoter": false})
	expectStatus(t, rec, http.StatusNoContent)
	got = detail()
	if got["display_name"] != "" || got["user_group"] != "" || got["is_promoter"] != false ||
		got["role"] != "user" || got["status"] != "active" {
		t.Fatalf("after explicit-clear PATCH = %v", got)
	}

	// Explicit empty role / status are invalid and write nothing.
	for _, body := range []map[string]any{{"role": ""}, {"status": ""}} {
		rec = patch(body)
		expectErrorCode(t, rec, http.StatusBadRequest, "identity.invalid")
	}
	got = detail()
	if got["role"] != "user" || got["status"] != "active" || got["display_name"] != "" || got["user_group"] != "" {
		t.Fatalf("rejected PATCH changed the account = %v", got)
	}

	// The real initial values of a registered user (role "user") are accepted.
	rec = patch(map[string]any{
		"display_name": "Alice", "role": "user", "status": "active", "user_group": "vip", "is_promoter": true,
	})
	expectStatus(t, rec, http.StatusNoContent)
	got = detail()
	if got["display_name"] != "Alice" || got["is_promoter"] != true || got["user_group"] != "vip" || got["role"] != "user" {
		t.Fatalf("after full PATCH with real initial values = %v", got)
	}

	// The directory's "member" role remains valid as well.
	rec = patch(map[string]any{"role": "member"})
	expectStatus(t, rec, http.StatusNoContent)
	if got = detail(); got["role"] != "member" || got["display_name"] != "Alice" || got["is_promoter"] != true {
		t.Fatalf("after role-only PATCH = %v", got)
	}
}
