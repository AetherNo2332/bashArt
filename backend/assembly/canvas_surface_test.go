package assembly_test

// Real-database integration test for the canvas HTTP surface through the real
// ServeMux built by BuildSlice1: real SQLite file migrated by
// migrations.ApplyDialect, real identity accounts/sessions, real canvas store,
// module and HTTP surface. No test header shortcuts.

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

	_ "modernc.org/sqlite"

	"bashart/backend/assembly"
	identityapi "bashart/backend/capability/identity/api"
	"bashart/backend/migrations"
)

type canvasSurfaceGraph struct {
	t     *testing.T
	graph *assembly.Slice1
	alice identityapi.Session
	bob   identityapi.Session
}

func newCanvasSurfaceGraph(t *testing.T) *canvasSurfaceGraph {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "canvas-surface.db"))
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
	if _, err := graph.Identity.Register(ctx, "root", "root@example.com", "root-password-1", "Root"); err != nil {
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
	return &canvasSurfaceGraph{t: t, graph: graph, alice: alice, bob: bob}
}

func (g *canvasSurfaceGraph) do(method, target string, session *identityapi.Session, body string) *httptest.ResponseRecorder {
	g.t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if session != nil && session.Cookie.Name != "" {
		req.AddCookie(&http.Cookie{Name: session.Cookie.Name, Value: session.Token})
	}
	rec := httptest.NewRecorder()
	g.graph.Routes.ServeHTTP(rec, req)
	return rec
}

func (g *canvasSurfaceGraph) body(rec *httptest.ResponseRecorder) map[string]any {
	g.t.Helper()
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		g.t.Fatalf("响应不是 JSON: %v body=%s", err, rec.Body.String())
	}
	return out
}

func TestCanvasSurface_RealMuxAndIdentity(t *testing.T) {
	g := newCanvasSurfaceGraph(t)

	// 未认证 → 401
	rec := g.do(http.MethodGet, "/api/canvases", nil, "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("匿名列表 HTTP %d body=%s", rec.Code, rec.Body.String())
	}

	// 创建画布
	rec = g.do(http.MethodPost, "/api/canvases", &g.alice, `{"title":"我的画布"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("创建画布 HTTP %d body=%s", rec.Code, rec.Body.String())
	}
	canvasID := g.body(rec)["canvasId"].(string)
	if canvasID == "" {
		t.Fatalf("创建返回缺 canvasId: %s", rec.Body.String())
	}
	base := "/api/canvases/" + canvasID

	// 列表（只看到自己的）
	rec = g.do(http.MethodGet, "/api/canvases", &g.alice, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("列表 HTTP %d body=%s", rec.Code, rec.Body.String())
	}
	items := g.body(rec)["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["id"] != canvasID {
		t.Fatalf("alice 列表 = %v", items)
	}

	// 写命令（真实身份授权 + 真实 SQLite 写核）
	rec = g.do(http.MethodPost, base+"/commands", &g.alice,
		`{"surface":"user","opId":"op-1","baseRevision":0,"creates":[{"type":"text","fields":{"content":"你好","x":10,"y":20}}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("写命令 HTTP %d body=%s", rec.Code, rec.Body.String())
	}
	receipt := g.body(rec)
	if receipt["revision"].(float64) != 1 {
		t.Fatalf("回执 = %v", receipt)
	}

	// 读视图 / head / history
	rec = g.do(http.MethodGet, base, &g.alice, "")
	if rec.Code != http.StatusOK || len(g.body(rec)["nodes"].([]any)) != 1 {
		t.Fatalf("读视图 HTTP %d body=%s", rec.Code, rec.Body.String())
	}
	rec = g.do(http.MethodGet, base+"/head", &g.alice, "")
	if rec.Code != http.StatusOK || g.body(rec)["revision"].(float64) != 1 {
		t.Fatalf("head HTTP %d body=%s", rec.Code, rec.Body.String())
	}
	rec = g.do(http.MethodGet, base+"/history", &g.alice, "")
	if rec.Code != http.StatusOK || len(g.body(rec)["items"].([]any)) != 1 {
		t.Fatalf("history HTTP %d body=%s", rec.Code, rec.Body.String())
	}
	// SSE 订阅：坏游标在写 SSE 头之前就以 JSON 400 + subcode=cursor_invalid 拒绝
	// （正常流式帧见 surface/http 窄测，这里验证真实路由与身份下的拒绝路径）
	rec = g.do(http.MethodGet, base+"/changes?after=bogus", &g.alice, "")
	if rec.Code != http.StatusBadRequest || g.body(rec)["reason"] != "invalid_command" || g.body(rec)["subcode"] != "cursor_invalid" {
		t.Fatalf("changes 坏游标 HTTP %d body=%s", rec.Code, rec.Body.String())
	}

	// bob 越权：列表为空、读 404 entity_deleted、写 403 unauthorized
	rec = g.do(http.MethodGet, "/api/canvases", &g.bob, "")
	if len(g.body(rec)["items"].([]any)) != 0 {
		t.Fatalf("bob 不应看到 alice 画布: %s", rec.Body.String())
	}
	rec = g.do(http.MethodGet, base, &g.bob, "")
	if rec.Code != http.StatusNotFound || g.body(rec)["reason"] != "entity_deleted" {
		t.Fatalf("bob 读 HTTP %d body=%s", rec.Code, rec.Body.String())
	}
	rec = g.do(http.MethodPost, base+"/commands", &g.bob,
		`{"surface":"user","opId":"op-bob","baseRevision":0,"creates":[{"type":"text","fields":{"content":"越权","x":0,"y":0}}]}`)
	if rec.Code != http.StatusForbidden || g.body(rec)["reason"] != "unauthorized" {
		t.Fatalf("bob 写 HTTP %d body=%s", rec.Code, rec.Body.String())
	}

	// 重命名 / 删除
	rec = g.do(http.MethodPatch, base, &g.alice, `{"title":"改名后"}`)
	if rec.Code != http.StatusOK || g.body(rec)["title"] != "改名后" {
		t.Fatalf("重命名 HTTP %d body=%s", rec.Code, rec.Body.String())
	}
	rec = g.do(http.MethodDelete, base, &g.alice, "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("删除 HTTP %d body=%s", rec.Code, rec.Body.String())
	}
	rec = g.do(http.MethodGet, base, &g.alice, "")
	if rec.Code != http.StatusNotFound || g.body(rec)["reason"] != "entity_deleted" {
		t.Fatalf("删除后读 HTTP %d body=%s", rec.Code, rec.Body.String())
	}
}
