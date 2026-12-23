package assembly_test

// Real-database integration harness for the assets HTTP surface through the
// real ServeMux built by BuildSlice1: a real SQLite file migrated by
// migrations.ApplyDialect, the real identity module (the first registration
// bootstraps the administrator), the real assets store, module and guard. Every
// authenticated request carries an identity session cookie (or the bearer
// token), never a test header.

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
	assetsapi "bashart/backend/capability/assets/api"
	identityapi "bashart/backend/capability/identity/api"
	"bashart/backend/migrations"
)

type assetsSurfaceGraph struct {
	t       *testing.T
	graph   *assembly.Slice1
	db      *sql.DB
	now     *time.Time
	objects *memObjects
	admin   identityapi.Session
	alice   identityapi.Session
	bob     identityapi.Session
}

// newAssetsSurfaceGraph builds the production graph over a real SQLite file,
// then registers the bootstrap administrator, alice and bob through the real
// identity module (so every session cookie is a real live session).
func newAssetsSurfaceGraph(t *testing.T) *assetsSurfaceGraph {
	t.Helper()
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "assets-surface.db"))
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
	objects, ok := deps.Assets.Objects.(*memObjects)
	if !ok {
		t.Fatal("testDeps did not wire the in-memory object store")
	}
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
		t.Fatalf("register administrator: %v", err)
	}
	alice, err := graph.Identity.Register(ctx, "alice", "alice@example.com", "alice-password-1", "Alice")
	if err != nil {
		t.Fatalf("register alice: %v", err)
	}
	bob, err := graph.Identity.Register(ctx, "bob", "bob@example.com", "bob-password-1", "Bob")
	if err != nil {
		t.Fatalf("register bob: %v", err)
	}
	return &assetsSurfaceGraph{t: t, graph: graph, db: db, now: &now, objects: objects, admin: admin, alice: alice, bob: bob}
}

// do sends one request through the real mux with the session cookie; a nil
// session is an anonymous request.
func (g *assetsSurfaceGraph) do(method, target string, session *identityapi.Session, body string) *httptest.ResponseRecorder {
	g.t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if session != nil && session.Cookie.Name != "" {
		req.AddCookie(&http.Cookie{Name: session.Cookie.Name, Value: session.Token})
	}
	return g.serve(req)
}

// doBearer sends one request with the same live session token as a bearer
// credential, the second transport the identity boundary accepts.
func (g *assetsSurfaceGraph) doBearer(method, target, token, body string) *httptest.ResponseRecorder {
	g.t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	return g.serve(req)
}

func (g *assetsSurfaceGraph) serve(req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	g.graph.Routes.ServeHTTP(rec, req)
	return rec
}

// refreshSessions re-authenticates the three accounts after the test clock has
// moved past the session lifetime.
func (g *assetsSurfaceGraph) refreshSessions(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	admin, err := g.graph.Identity.Login(ctx, "root", "root-password-1", identityapi.RequestFingerprint{})
	if err != nil {
		t.Fatalf("re-login administrator: %v", err)
	}
	alice, err := g.graph.Identity.Login(ctx, "alice", "alice-password-1", identityapi.RequestFingerprint{})
	if err != nil {
		t.Fatalf("re-login alice: %v", err)
	}
	bob, err := g.graph.Identity.Login(ctx, "bob", "bob-password-1", identityapi.RequestFingerprint{})
	if err != nil {
		t.Fatalf("re-login bob: %v", err)
	}
	g.admin, g.alice, g.bob = admin, alice, bob
}

func (g *assetsSurfaceGraph) scalar(query string, args ...any) int64 {
	g.t.Helper()
	var value int64
	if err := g.db.QueryRow(query, args...).Scan(&value); err != nil {
		g.t.Fatalf("query %q: %v", query, err)
	}
	return value
}

func (g *assetsSurfaceGraph) usedBytes(userID string) int64 {
	g.t.Helper()
	return g.scalar(`SELECT COALESCE(SUM(used_bytes), 0) FROM user_storage_states WHERE user_id = ?`, userID)
}

func (g *assetsSurfaceGraph) objectCount() int {
	g.objects.mu.Lock()
	defer g.objects.mu.Unlock()
	return len(g.objects.blobs)
}

func (g *assetsSurfaceGraph) hasObject(key string) bool {
	g.objects.mu.Lock()
	defer g.objects.mu.Unlock()
	_, ok := g.objects.blobs[key]
	return ok
}

func (g *assetsSurfaceGraph) objectBytes(key string) ([]byte, bool) {
	g.objects.mu.Lock()
	defer g.objects.mu.Unlock()
	body, ok := g.objects.blobs[key]
	return append([]byte(nil), body...), ok
}

func assetsExpectStatus(t *testing.T, rec *httptest.ResponseRecorder, want int) {
	t.Helper()
	if rec.Code != want {
		t.Fatalf("status = %d, want %d (body=%s)", rec.Code, want, rec.Body.String())
	}
}

func assetsExpectError(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantCode string) {
	t.Helper()
	assetsExpectStatus(t, rec, wantStatus)
	var body struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("error body is not JSON: %v (body=%s)", err, rec.Body.String())
	}
	if body.Code != wantCode {
		t.Fatalf("error code = %q, want %q (body=%s)", body.Code, wantCode, rec.Body.String())
	}
}

type assetsResourceBody struct {
	Resource assetsapi.Resource `json:"resource"`
}

// quotaWire mirrors the storagequota status wire (storagequota surface http
// statusWire): the response is a bare status object with snake_case keys.
type quotaWire struct {
	UserID         string `json:"user_id"`
	UsedBytes      int64  `json:"used_bytes"`
	ReservedBytes  int64  `json:"reserved_bytes"`
	EffectiveBytes int64  `json:"effective_bytes"`
	BaseBytes      int64  `json:"base_bytes"`
	OverLimit      bool   `json:"over_limit"`
	GraceExpired   bool   `json:"grace_expired"`
	ReadOnly       bool   `json:"read_only"`
}

// grantWire mirrors one row of the storagequota grant ledger wire (grantWire).
type grantWire struct {
	ID     string `json:"id"`
	UserID string `json:"user_id"`
	Source string `json:"source"`
	Bytes  int64  `json:"bytes"`
}

// overviewWire mirrors the admin storage overview wire (overviewWire).
type overviewWire struct {
	UserID         string      `json:"user_id"`
	UsedBytes      int64       `json:"used_bytes"`
	ReservedBytes  int64       `json:"reserved_bytes"`
	EffectiveBytes int64       `json:"effective_bytes"`
	BaseBytes      int64       `json:"base_bytes"`
	Grants         []grantWire `json:"grants"`
}

type assetsDeleteBody struct {
	Result assetsapi.DeleteResult `json:"result"`
}

type assetsDescriptorBody struct {
	Descriptor assetsDescriptor `json:"descriptor"`
}

type assetsDescriptor struct {
	ResourceID string
	UserID     string
	ObjectKey  string
	Mode       string
	ExpiresAt  time.Time
}

// The legacy guard test asserted an anonymous write is 401. That 401 still
// holds for the old path shape and for the real routes, and no store call is
// made: the composition root builds with a dead database pool and still answers
// 401/404 from auth and routing alone.
func TestSlice1_AssetsWriteUnauthenticated(t *testing.T) {
	graph, err := assembly.BuildSlice1(testDeps(t))
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	cases := []struct {
		name   string
		method string
		path   string
		want   int
	}{
		{"legacy anonymous write", http.MethodPost, "/assets/upload", http.StatusUnauthorized},
		{"reserve anonymous", http.MethodPost, "/assets/uploads/reserve", http.StatusUnauthorized},
		{"register anonymous", http.MethodPost, "/assets/register", http.StatusUnauthorized},
		{"delete anonymous", http.MethodDelete, "/assets/resources/r1", http.StatusUnauthorized},
		{"quota anonymous", http.MethodGet, "/storage-quota/status", http.StatusUnauthorized},
		{"resolve anonymous", http.MethodGet, "/assets/resolve?resource_id=r1", http.StatusUnauthorized},
		{"unknown read stays not found", http.MethodGet, "/assets/upload", http.StatusNotFound},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		graph.Routes.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != tc.want {
			t.Errorf("%s: status = %d, want %d (body=%s)", tc.name, rec.Code, tc.want, rec.Body.String())
		}
	}
}
