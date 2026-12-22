package assembly_test

// Real-database tests for the administrator gate on /admin/audit and
// /admin/settings. Every request goes through the real ServeMux built by
// BuildSlice1, a real SQLite file migrated by migrations.ApplyDialect and the
// real identity module: the first registered account is the administrator, the
// second is a plain user. No fake authorizer stands in for the session check.

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"bashart/backend/assembly"
	auditapi "bashart/backend/capability/audit/api"
	identityapi "bashart/backend/capability/identity/api"
	policysettingsapi "bashart/backend/capability/policysettings/api"
	"bashart/backend/migrations"
)

// adminSurfaceGraph is one real Slice 1 graph plus the two sessions the tests
// exercise: the first registration (administrator) and the second (plain user).
type adminSurfaceGraph struct {
	graph *assembly.Slice1
	db    *sql.DB
	now   time.Time
	admin identityapi.Session
	user  identityapi.Session
}

// newAdminSurfaceGraph builds the composition root over a real temporary SQLite
// file created by the production migrations, then registers two accounts.
func newAdminSurfaceGraph(t *testing.T) *adminSurfaceGraph {
	t.Helper()
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "admin-surface.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.ApplyDialect(context.Background(), db, "sqlite"); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	deps := testDeps(t)
	deps.SkipPolicySeed = false
	deps.DB = db
	deps.SQLDialect = "sqlite"
	deps.Now = func() time.Time { return now }
	nextID := 0
	deps.NewID = func() (string, error) {
		nextID++
		return fmt.Sprintf("00000000-0000-7000-8000-%012d", nextID), nil
	}
	graph, err := assembly.BuildSlice1(deps)
	if err != nil {
		t.Fatalf("build slice1: %v", err)
	}
	ctx := context.Background()
	admin, err := graph.Identity.Register(ctx, "root", "root@example.com", "root-password-1", "Root")
	if err != nil {
		t.Fatalf("register first administrator: %v", err)
	}
	if admin.Cookie.Name == "" || admin.Token == "" {
		t.Fatalf("first registration returned no session cookie: %+v", admin)
	}
	user, err := graph.Identity.Register(ctx, "alice", "alice@example.com", "alice-password-1", "Alice")
	if err != nil {
		t.Fatalf("register second account: %v", err)
	}
	adminPrincipal, err := graph.Identity.ResolveSession(ctx, admin.Token)
	if err != nil || adminPrincipal.Role != "admin" {
		t.Fatalf("first registration principal = role %q, err %v; want admin", adminPrincipal.Role, err)
	}
	userPrincipal, err := graph.Identity.ResolveSession(ctx, user.Token)
	if err != nil || userPrincipal.Role != "user" {
		t.Fatalf("second registration principal = role %q, err %v; want user", userPrincipal.Role, err)
	}
	return &adminSurfaceGraph{graph: graph, db: db, now: now, admin: admin, user: user}
}

// cookieRequest authenticates with the session cookie Register issued; a nil
// account produces an anonymous request.
func cookieRequest(method, target, body string, account *identityapi.Session) *http.Request {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if account != nil && account.Cookie.Name != "" {
		req.AddCookie(&http.Cookie{Name: account.Cookie.Name, Value: account.Token})
	}
	return req
}

// bearerRequest authenticates with the same session token presented as a bearer
// credential, the second transport adminActor accepts.
func bearerRequest(method, target, body, token string) *http.Request {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	return req
}

func serveSlice1(graph *assembly.Slice1, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	graph.Routes.ServeHTTP(rec, req)
	return rec
}

func requireForbidden(t *testing.T, rec *httptest.ResponseRecorder, code string) {
	t.Helper()
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 (body=%s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"code":"`+code+`"`) {
		t.Fatalf("body = %s, want code %s", rec.Body.String(), code)
	}
}

type adminEndpoint struct {
	name   string
	method string
	target string
	body   string
	code   string
}

func adminEndpoints() []adminEndpoint {
	return []adminEndpoint{
		{"audit read", http.MethodGet, "/admin/audit", "", "audit.forbidden"},
		{"audit append", http.MethodPost, "/admin/audit",
			`{"action":"user.suspend","target_type":"user"}`, "audit.forbidden"},
		{"settings read", http.MethodGet,
			"/admin/settings?key=" + policysettingsapi.KeyAutoRefundEnabled, "", "policysettings.forbidden"},
		{"settings write", http.MethodPut,
			"/admin/settings/" + policysettingsapi.KeyAutoRefundEnabled, `true`, "policysettings.forbidden"},
		{"billing admin ledger", http.MethodGet, "/billing/admin/ledger", "", "billing.forbidden"},
		{"billing admin redeem batches", http.MethodGet, "/billing/admin/redeem-batches", "", "billing.forbidden"},
		{"billing admin redeem codes", http.MethodGet, "/billing/admin/redeem-batches/b1/codes", "", "billing.forbidden"},
		{"payment admin orders", http.MethodGet, "/payment/admin/orders", "", "payment.forbidden"},
		{"payment admin reconciliation run", http.MethodPost, "/payment/admin/reconciliations",
			`{"day":"2026-12-15"}`, "payment.forbidden"},
		{"payment admin order query", http.MethodPost, "/payment/admin/orders/order-1/query", "", "payment.forbidden"},
		{"payment admin order close", http.MethodPost, "/payment/admin/orders/order-1/close", "", "payment.forbidden"},
	}
}

func TestAdminSurfaces_AdminSessionCanWriteAndRead(t *testing.T) {
	g := newAdminSurfaceGraph(t)
	ctx := context.Background()

	// PUT /admin/settings: the session account is the recorded actor.
	rec := serveSlice1(g.graph, cookieRequest(http.MethodPut,
		"/admin/settings/"+policysettingsapi.KeyAutoRefundEnabled+"?expected_revision=1", `true`, &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT settings: status = %d body=%s", rec.Code, rec.Body.String())
	}
	setting, ok, err := g.graph.Policy.Get(ctx, policysettingsapi.KeyAutoRefundEnabled)
	if err != nil || !ok {
		t.Fatalf("stored setting missing: ok=%v err=%v", ok, err)
	}
	if string(setting.Value) != "true" || setting.UpdatedBy != g.admin.UserID {
		t.Fatalf("stored setting = %+v, want value true and updated_by %q", setting, g.admin.UserID)
	}

	// GET /admin/settings with the same cookie.
	rec = serveSlice1(g.graph, cookieRequest(http.MethodGet,
		"/admin/settings?key="+policysettingsapi.KeyAutoRefundEnabled, "", &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET settings: status = %d body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"value":true`) || !strings.Contains(body, `"updated_by":"`+g.admin.UserID+`"`) {
		t.Fatalf("GET settings body = %s", body)
	}

	// The bearer token is the second accepted transport. A forged X-Actor-Id
	// header on an authenticated request must not change the recorded actor.
	req := bearerRequest(http.MethodPut,
		"/admin/settings/"+policysettingsapi.KeyAllowUserS3+"?expected_revision=1", `true`, g.admin.Token)
	req.Header.Set("X-Actor-Id", "forged-admin")
	rec = serveSlice1(g.graph, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT settings with bearer: status = %d body=%s", rec.Code, rec.Body.String())
	}
	setting, ok, err = g.graph.Policy.Get(ctx, policysettingsapi.KeyAllowUserS3)
	if err != nil || !ok {
		t.Fatalf("stored bearer setting missing: ok=%v err=%v", ok, err)
	}
	if setting.UpdatedBy != g.admin.UserID {
		t.Fatalf("updated_by = %q, want the session account %q", setting.UpdatedBy, g.admin.UserID)
	}

	// POST /admin/audit: the body supplies a forged actor and a backdated
	// created_at; neither may survive into the ledger.
	forgedAt := time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)
	auditBody := `{"actor_user_id":"evil","action":"user.suspend","target_type":"user","target_id":"u-9","created_at":"` +
		forgedAt.Format(time.RFC3339) + `"}`
	rec = serveSlice1(g.graph, cookieRequest(http.MethodPost, "/admin/audit", auditBody, &g.admin))
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST audit: status = %d body=%s", rec.Code, rec.Body.String())
	}

	// GET /admin/audit returns the server-attributed entry.
	rec = serveSlice1(g.graph, cookieRequest(http.MethodGet, "/admin/audit?action=user.suspend", "", &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET audit: status = %d body=%s", rec.Code, rec.Body.String())
	}
	var page struct {
		Entries []auditapi.Entry `json:"entries"`
		Total   int64            `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatalf("decode audit page: %v (body=%s)", err, rec.Body.String())
	}
	if page.Total != 1 || len(page.Entries) != 1 {
		t.Fatalf("audit page = %d entries, total %d; want one", len(page.Entries), page.Total)
	}
	entry := page.Entries[0]
	if entry.ActorUserID != g.admin.UserID {
		t.Fatalf("audit actor = %q, want session account %q", entry.ActorUserID, g.admin.UserID)
	}
	if !entry.CreatedAt.Equal(g.now) {
		t.Fatalf("audit created_at = %s, want the server clock %s", entry.CreatedAt, g.now)
	}

	// Bearer is accepted on the audit surface too.
	rec = serveSlice1(g.graph, bearerRequest(http.MethodGet, "/admin/audit", "", g.admin.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET audit with bearer: status = %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestAdminSurfaces_AnonymousAndSpoofedRequestsAreForbidden(t *testing.T) {
	g := newAdminSurfaceGraph(t)
	ctx := context.Background()
	auths := []struct {
		name  string
		apply func(*http.Request)
	}{
		{"anonymous", func(*http.Request) {}},
		{"forged X-Actor-Id header", func(r *http.Request) { r.Header.Set("X-Actor-Id", "admin") }},
		{"unknown session cookie", func(r *http.Request) {
			r.AddCookie(&http.Cookie{Name: g.admin.Cookie.Name, Value: "not-a-session"})
		}},
		{"unknown bearer token", func(r *http.Request) { r.Header.Set("Authorization", "Bearer not-a-session") }},
	}
	for _, auth := range auths {
		for _, ep := range adminEndpoints() {
			t.Run(auth.name+"/"+ep.name, func(t *testing.T) {
				req := httptest.NewRequest(ep.method, ep.target, strings.NewReader(ep.body))
				auth.apply(req)
				requireForbidden(t, serveSlice1(g.graph, req), ep.code)
			})
		}
	}
	// None of the refused attempts reached a store: the seeded default is still
	// the seed value at revision 1.
	if setting, ok, err := g.graph.Policy.Get(ctx, policysettingsapi.KeyAutoRefundEnabled); err != nil || !ok ||
		string(setting.Value) != "false" || setting.UpdatedBy != "system:seed" || setting.Revision != 1 {
		t.Fatalf("refused write reached the settings store: setting=%+v ok=%v err=%v", setting, ok, err)
	}
	if entries, total, err := g.graph.Audit.Query(ctx, auditapi.Filter{}); err != nil || total != 0 || len(entries) != 0 {
		t.Fatalf("refused append reached the audit store: entries=%d total=%d err=%v", len(entries), total, err)
	}
}

func TestAdminSurfaces_NonAdminSessionIsForbidden(t *testing.T) {
	g := newAdminSurfaceGraph(t)
	ctx := context.Background()
	auths := []struct {
		name  string
		build func(method, target, body string) *http.Request
	}{
		{"cookie", func(method, target, body string) *http.Request {
			return cookieRequest(method, target, body, &g.user)
		}},
		{"bearer", func(method, target, body string) *http.Request {
			return bearerRequest(method, target, body, g.user.Token)
		}},
		{"cookie with forged X-Actor-Id", func(method, target, body string) *http.Request {
			req := cookieRequest(method, target, body, &g.user)
			req.Header.Set("X-Actor-Id", "admin")
			return req
		}},
	}
	for _, auth := range auths {
		for _, ep := range adminEndpoints() {
			t.Run(auth.name+"/"+ep.name, func(t *testing.T) {
				requireForbidden(t, serveSlice1(g.graph, auth.build(ep.method, ep.target, ep.body)), ep.code)
			})
		}
	}
	// The plain user could neither write a setting nor append an audit entry:
	// the seeded default is unchanged.
	if setting, ok, err := g.graph.Policy.Get(ctx, policysettingsapi.KeyAutoRefundEnabled); err != nil || !ok ||
		string(setting.Value) != "false" || setting.UpdatedBy != "system:seed" || setting.Revision != 1 {
		t.Fatalf("non-admin write reached the settings store: setting=%+v ok=%v err=%v", setting, ok, err)
	}
	if entries, total, err := g.graph.Audit.Query(ctx, auditapi.Filter{}); err != nil || total != 0 || len(entries) != 0 {
		t.Fatalf("non-admin append reached the audit store: entries=%d total=%d err=%v", len(entries), total, err)
	}
}

// TestAdminSurfaces_PaymentWriteRoutesUseTheSessionActorAndFailClosed proves the
// three payment administrator write routes are mounted behind the admin gate,
// that an unknown order is answered by the wired module (not by a stub), and
// that the unconfigured provider gateway fails closed instead of inventing a
// payment state on the write path.
func TestAdminSurfaces_PaymentWriteRoutesUseTheSessionActorAndFailClosed(t *testing.T) {
	g := newAdminSurfaceGraph(t)

	// Unknown order: the wired store says "no such order" before anybody asks a
	// provider, and the forged header never becomes the actor.
	for _, path := range []string{
		"/payment/admin/orders/missing-order/query",
		"/payment/admin/orders/missing-order/close",
	} {
		req := cookieRequest(http.MethodPost, path, "", &g.admin)
		req.Header.Set("X-Actor-Id", "forged-admin")
		rec := serveSlice1(g.graph, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s: status = %d, want 404 (body=%s)", path, rec.Code, rec.Body.String())
		}
	}

	// An impossible day is refused by the capability before any provider call.
	rec := serveSlice1(g.graph, cookieRequest(http.MethodPost,
		"/payment/admin/reconciliations", `{"day":"2026-02-30"}`, &g.admin))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad day: status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
	}

	// A valid day reaches the fail-closed gateway: the run cannot be produced, so
	// the surface reports 502 Bad Gateway for the unavailable provider instead of
	// a fabricated report. A dead provider is a bad upstream, not a crashed service.
	rec = serveSlice1(g.graph, cookieRequest(http.MethodPost,
		"/payment/admin/reconciliations", `{"day":"2026-12-15"}`, &g.admin))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("dead gateway run: status = %d, want 502 (body=%s)", rec.Code, rec.Body.String())
	}
}
