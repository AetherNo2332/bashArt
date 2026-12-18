package assembly_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bashart/backend/assembly"
	identityapi "bashart/backend/capability/identity/api"
	"bashart/backend/foundation/outbound"
	"bashart/backend/migrations"
	dramaapi "bashart/backend/modules/drama/api"

	_ "modernc.org/sqlite"
)

type platformTestGraph struct {
	ctx     context.Context
	graph   *assembly.Platform
	agent   *assembly.AgentRuntime
	clock   *e2eClock
	db      *sql.DB
	objects *memObjects
	admin   identityapi.Session
	user    identityapi.Session
	other   identityapi.Session
}

func newPlatformTestGraph(t *testing.T) *platformTestGraph {
	t.Helper()
	ctx := context.Background()
	t0 := time.Now().UTC().Truncate(time.Second)
	clock := &e2eClock{now: t0}
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "platform-m1.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Apply(ctx, db); err != nil {
		t.Fatalf("migrations.Apply: %v", err)
	}
	objects := newMemObjects()
	outboundClient, err := outbound.New(outbound.Deps{Policy: outbound.Policy{
		AllowPrivate: true, AllowInsecure: true, MaxBodyBytes: 64 << 20, Timeout: time.Minute,
	}})
	if err != nil {
		t.Fatal(err)
	}
	platformDeps := assembly.PlatformDeps{Workbench: assembly.WorkbenchDeps{
		Slice1: assembly.Slice1Deps{
			DB: db, SQLDialect: "sqlite", KV: newMemKV(), Now: clock.Now, NewID: slice2ASeqIDs(),
			Assets: assembly.AssetsDeps{Objects: objects, Local: objects, SealKey: bytes.Repeat([]byte("s"), 32)},
			Identity: assembly.IdentityDeps{
				Providers: []identityapi.Provider{{
					Name: "test-oidc", AuthorizeURL: "https://id.example.com/authorize",
					TokenURL: "https://id.example.com/token", UserInfoURL: "https://id.example.com/userinfo",
					RedirectURL: "https://app.example.com/callback", ClientID: "cid", ClientSecret: "csecret", Scopes: "openid",
				}},
				Scopes:    []string{"user", "asset", "audit", "settings", "workbench", "project", "critique", "drama", "agent", "canvas"},
				GrantKeys: [][]byte{bytes.Repeat([]byte("k"), 32)},
				Outbound:  outboundClient,
			},
			Billing: assembly.BillingDeps{Provider: "test-provider"},
		},
		AllowInsecureChannelBaseURL: true,
		WorkerID:                    "platform-m1-worker",
		WorkerLease:                 10 * time.Minute,
		PollInterval:                time.Millisecond,
		PollTimeout:                 30 * time.Second,
	}}
	platformDeps.DramaFFmpeg = os.Getenv("BASHART_DRAMA_FFMPEG")
	graph, err := assembly.BuildPlatform(platformDeps)
	if err != nil {
		t.Fatalf("BuildPlatform: %v", err)
	}
	agent, err := assembly.AttachAgent(graph, platformDeps, func(_ context.Context, token string) (string, error) {
		if token == "platform-worker-token" {
			return "platform-worker-1", nil
		}
		return "", errors.New("denied")
	})
	if err != nil {
		t.Fatalf("AttachAgent: %v", err)
	}
	admin, err := graph.Slice1.Identity.Register(ctx, "platform_admin", "platform_admin@example.com", "correct-horse", "Platform Admin")
	if err != nil {
		t.Fatalf("register admin: %v", err)
	}
	user, err := graph.Slice1.Identity.Register(ctx, "platform_user", "platform_user@example.com", "correct-horse", "Platform User")
	if err != nil {
		t.Fatalf("register user: %v", err)
	}
	other, err := graph.Slice1.Identity.Register(ctx, "platform_other", "platform_other@example.com", "correct-horse", "Platform Other")
	if err != nil {
		t.Fatalf("register other user: %v", err)
	}
	return &platformTestGraph{ctx: ctx, graph: graph, agent: agent, clock: clock, db: db, objects: objects, admin: admin, user: user, other: other}
}

func (g *platformTestGraph) request(method, path, token, body string) *httptest.ResponseRecorder {
	var reader *strings.Reader
	if body != "" {
		reader = strings.NewReader(body)
	} else {
		reader = strings.NewReader("")
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	g.graph.Routes.ServeHTTP(rec, req)
	return rec
}

func TestPlatform_M1NonCanvasHTTPEntry(t *testing.T) {
	g := newPlatformTestGraph(t)
	if g.graph.Project == nil || g.graph.Critique == nil || g.graph.Drama == nil {
		t.Fatal("BuildPlatform did not construct Project, Critique and Drama")
	}
	if rec := g.request(http.MethodGet, "/api/projects", "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous projects = %d %s, want 401", rec.Code, rec.Body.String())
	}
	createBody := `{"name":"M1 Platform Project","idempotency_key":"m1-platform-create-1"}`
	rec := g.request(http.MethodPost, "/api/projects", g.user.Token, createBody)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create project = %d %s, want 201", rec.Code, rec.Body.String())
	}
	var created struct {
		Project struct {
			ID          string `json:"id"`
			OwnerUserID string `json:"owner_user_id"`
			Status      string `json:"status"`
		} `json:"project"`
		Replayed bool `json:"replayed"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.Project.ID == "" || created.Project.Status != "active" || created.Replayed {
		t.Fatalf("create project body = %s (err=%v)", rec.Body.String(), err)
	}
	if created.Project.OwnerUserID != g.user.UserID {
		t.Fatalf("project owner = %q, want authenticated %q", created.Project.OwnerUserID, g.user.UserID)
	}
	replay := g.request(http.MethodPost, "/api/projects", g.user.Token, createBody)
	if replay.Code != http.StatusOK {
		t.Fatalf("idempotent project replay = %d %s, want 200", replay.Code, replay.Body.String())
	}
	var replayed struct {
		Project struct {
			ID string `json:"id"`
		} `json:"project"`
		Replayed bool `json:"replayed"`
	}
	if err := json.Unmarshal(replay.Body.Bytes(), &replayed); err != nil || !replayed.Replayed || replayed.Project.ID != created.Project.ID {
		t.Fatalf("replayed project = %s (err=%v)", replay.Body.String(), err)
	}
	if rec := g.request(http.MethodGet, "/api/projects", g.user.Token, ""); rec.Code != http.StatusOK {
		t.Fatalf("list projects = %d %s, want 200", rec.Code, rec.Body.String())
	}
	if rec := g.request(http.MethodGet, "/api/projects/"+created.Project.ID, g.other.Token, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("cross-account project read = %d %s, want owner-scoped 404", rec.Code, rec.Body.String())
	}
	if rec := g.request(http.MethodGet, "/api/admin/projects/summary", g.user.Token, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin project summary = %d %s, want 403", rec.Code, rec.Body.String())
	}
	if rec := g.request(http.MethodGet, "/api/admin/projects/summary", g.admin.Token, ""); rec.Code != http.StatusOK {
		t.Fatalf("admin project summary = %d %s, want 200", rec.Code, rec.Body.String())
	}

	// Drama is seeded closed and becomes available only through the policy row.
	if rec := g.request(http.MethodGet, "/api/drama/works", g.user.Token, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("drama while disabled = %d %s, want 403", rec.Code, rec.Body.String())
	}
	setting, ok, err := g.graph.Slice1.Policy.Get(g.ctx, dramaapi.FeatureDramaEnabled)
	if err != nil || !ok {
		t.Fatalf("drama.enabled policy row: ok=%v err=%v", ok, err)
	}
	if _, err := g.graph.Slice1.Policy.Set(g.ctx, g.admin.UserID, dramaapi.FeatureDramaEnabled, json.RawMessage(`true`), setting.Revision); err != nil {
		t.Fatalf("enable drama: %v", err)
	}
	if rec := g.request(http.MethodGet, "/api/drama/works", g.user.Token, ""); rec.Code != http.StatusOK {
		t.Fatalf("drama after enable = %d %s, want 200", rec.Code, rec.Body.String())
	}

	// The critique surface is mounted behind the same live identity session and
	// its empty history is a real store read, not a placeholder.
	critiquePath := "/api/critique/reports?scope_type=asset&scope_id=asset-none&object_id=asset-none"
	if rec := g.request(http.MethodGet, critiquePath, g.user.Token, ""); rec.Code != http.StatusOK {
		t.Fatalf("critique reports = %d %s, want 200", rec.Code, rec.Body.String())
	}
	rec = g.request(http.MethodPost, "/internal-agent/claim", "", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"unauthenticated"`) {
		t.Fatalf("anonymous internal-agent = %d %s, want unauthenticated error frame", rec.Code, rec.Body.String())
	}
	if providers := g.graph.AgentToolProviders(); len(providers) != 2 {
		t.Fatalf("agent tool providers = %d, want Critique and Drama", len(providers))
	}
	catalog := g.graph.AgentToolCatalog()
	if catalog == nil || len(catalog.Catalog()) != 12 {
		t.Fatalf("agent tool catalog = %+v, want the eight Critique and four Drama tools", catalog)
	}
	names := map[string]bool{}
	for _, spec := range catalog.Catalog() {
		names[string(spec.Name)] = true
	}
	for _, want := range []string{"critique.report.read", "critique.review.start", "drama.work.list", "drama.shot.list"} {
		if !names[want] {
			t.Fatalf("agent tool catalog lacks %q", want)
		}
	}
	if providers := g.graph.AgentContextProviders(); len(providers) != 2 {
		t.Fatalf("agent context providers = %d, want Critique and Drama", len(providers))
	}
}
