package assembly_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func httptestJSON(method, target, body string) *http.Request {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	return req
}

// TestSlice1_LinuxDOOAuthBeginResolvesSavedPolicy is the composition-level proof
// of B6: with no policy row the Linux.do flow is denied (only the static OIDC
// provider exists); after an administrator saves linuxdo_oauth through the real
// admin surface, /identity/oauth/begin resolves the Linux.do provider from the
// current policy on the same running graph, and a second edit is picked up on
// the next request without a restart. The admin read still never echoes the
// stored secret.
func TestSlice1_LinuxDOOAuthBeginResolvesSavedPolicy(t *testing.T) {
	g := newAdminSurfaceGraph(t)

	// No policy row yet: there is no linuxdo provider to start.
	before := serveSlice1(g.graph, httptestJSON(http.MethodPost, "/identity/oauth/begin",
		`{"provider":"linuxdo","next_path":"/canvas","accepted_terms":true}`))
	if before.Code == http.StatusOK {
		t.Fatalf("linuxdo begin succeeded without a policy row: %s", before.Body.String())
	}

	row := func(clientID, secret, method string) string {
		return `{"client_auth_method":"` + method + `","client_id":"` + clientID + `",` +
			`"client_secret":"` + secret + `","authorization_url":"https://connect.linux.do/oauth2/authorize",` +
			`"token_url":"https://connect.linux.do/oauth2/token","user_info_url":"https://connect.linux.do/session/current.json",` +
			`"redirect_url":"https://app.example.com/identity/oauth/linuxdo/callback","scopes":"read"}`
	}

	saved := serveSlice1(g.graph, cookieRequest(http.MethodPut, "/admin/settings/linuxdo_oauth?expected_revision=0",
		row("policy-cid-1", "policy-secret-1", "client_secret_basic"), &g.admin))
	if saved.Code != http.StatusOK {
		t.Fatalf("save linuxdo policy = %d body=%s", saved.Code, saved.Body.String())
	}

	// Admin read redaction still holds through the real surface.
	read := serveSlice1(g.graph, cookieRequest(http.MethodGet, "/admin/settings?key=linuxdo_oauth", "", &g.admin))
	if read.Code != http.StatusOK {
		t.Fatalf("read linuxdo policy = %d body=%s", read.Code, read.Body.String())
	}
	if body := read.Body.String(); strings.Contains(body, "policy-secret-1") || strings.Contains(body, `"client_secret"`) ||
		!strings.Contains(body, `"has_client_secret":true`) {
		t.Fatalf("admin read body = %s", body)
	}

	beginLinuxDO := func() (int, string, url.Values) {
		t.Helper()
		rec := serveSlice1(g.graph, httptestJSON(http.MethodPost, "/identity/oauth/begin",
			`{"provider":"linuxdo","next_path":"/canvas","accepted_terms":true}`))
		if rec.Code != http.StatusOK {
			return rec.Code, rec.Body.String(), nil
		}
		var auth struct {
			URL   string `json:"url"`
			State string `json:"state"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &auth); err != nil {
			t.Fatalf("decode begin response: %v (body=%s)", err, rec.Body.String())
		}
		if auth.State == "" {
			t.Fatalf("begin response carries no state: %s", rec.Body.String())
		}
		parsed, err := url.Parse(auth.URL)
		if err != nil {
			t.Fatalf("parse authorize url: %v", err)
		}
		return rec.Code, rec.Body.String(), parsed.Query()
	}

	code, body, query := beginLinuxDO()
	if code != http.StatusOK || query == nil {
		t.Fatalf("linuxdo begin after save = %d body=%s", code, body)
	}
	if query.Get("client_id") != "policy-cid-1" || query.Get("redirect_uri") != "https://app.example.com/identity/oauth/linuxdo/callback" ||
		query.Get("scope") != "read" || query.Get("code_challenge_method") != "S256" {
		t.Fatalf("authorize query = %v (body=%s)", query, body)
	}

	// A second admin edit is resolved on the next login without rebuilding the graph.
	updated := serveSlice1(g.graph, cookieRequest(http.MethodPut, "/admin/settings/linuxdo_oauth?expected_revision=1",
		row("policy-cid-2", "policy-secret-2", "client_secret_post"), &g.admin))
	if updated.Code != http.StatusOK {
		t.Fatalf("update linuxdo policy = %d body=%s", updated.Code, updated.Body.String())
	}
	code, body, query = beginLinuxDO()
	if code != http.StatusOK || query == nil {
		t.Fatalf("linuxdo begin after edit = %d body=%s", code, body)
	}
	if query.Get("client_id") != "policy-cid-2" {
		t.Fatalf("authorize client_id after edit = %q, want policy-cid-2 (body=%s)", query.Get("client_id"), body)
	}
}
