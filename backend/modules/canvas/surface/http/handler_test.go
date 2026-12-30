package http_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"bashart/backend/foundation/identity"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
	"bashart/backend/modules/canvas"
	"bashart/backend/modules/canvas/api"
	"bashart/backend/modules/canvas/api/contracttest"
	canvasstore "bashart/backend/modules/canvas/store"
	canvashttp "bashart/backend/modules/canvas/surface/http"

	_ "modernc.org/sqlite"
)

type testServer struct {
	t       *testing.T
	handler http.Handler
	session string
	users   map[string]identity.Principal
}

func newTestServer(t *testing.T) *testServer {
	t.Helper()
	conn, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = conn.Close() })
	if err := migrations.Apply(context.Background(), conn); err != nil {
		t.Fatal(err)
	}
	d, err := sqldb.Open(conn, "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	store, err := canvasstore.New(canvasstore.Deps{DB: d})
	if err != nil {
		t.Fatal(err)
	}
	module, err := canvas.New(api.Deps{
		Store:        store,
		Directory:    store,
		References:   store,
		Authorizer:   contracttest.AllowAll{},
		ChangeSink:   &contracttest.RecordingSink{},
		ChangeSource: contracttest.NeverWake{},
		Now:          func() time.Time { return time.Date(2026, time.January, 1, 12, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatal(err)
	}
	s := &testServer{
		t:       t,
		session: "alice",
		users: map[string]identity.Principal{
			"alice": {
				UserID: "alice", OwnerKind: "user", Actor: "user", Status: "active",
				Capabilities: []identity.Capability{identity.CapRead, identity.CapWrite},
			},
			"bob": {
				UserID: "bob", OwnerKind: "user", Actor: "user", Status: "active",
				Capabilities: []identity.Capability{identity.CapRead, identity.CapWrite},
			},
		},
	}
	handler, err := canvashttp.New(canvashttp.Deps{
		Reader:    module,
		Writer:    module,
		Lifecycle: module,
		Subscribe: module,
		Principal: func(*http.Request) (api.Principal, error) {
			if s.session == "" {
				return api.Principal{}, errors.New("no session")
			}
			return s.users[s.session], nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	s.handler = handler
	return s
}

func (s *testServer) do(method, path, body string) *httptest.ResponseRecorder {
	s.t.Helper()
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	s.handler.ServeHTTP(rec, req)
	return rec
}

func decodeMap(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("响应不是 JSON 对象: %v body=%s", err, rec.Body.String())
	}
	return out
}

func expectStatus(t *testing.T, rec *httptest.ResponseRecorder, want int) {
	t.Helper()
	if rec.Code != want {
		t.Fatalf("HTTP %d，期望 %d，body=%s", rec.Code, want, rec.Body.String())
	}
}

func commandBody(opID string, baseRevision int64, extra string) string {
	return `{"surface":"user","opId":"` + opID + `","baseRevision":` +
		jsonNumber(baseRevision) + `,"creates":[{"type":"text","fields":{"content":"你好","x":10,"y":20}}]` + extra + `}`
}

func jsonNumber(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestCanvasHTTP_CreateListReadWriteRenameDelete(t *testing.T) {
	s := newTestServer(t)

	// 1) 创建画布
	rec := s.do(http.MethodPost, "/api/canvases", `{"title":"  我的画布  "}`)
	expectStatus(t, rec, http.StatusCreated)
	created := decodeMap(t, rec)
	canvasID, _ := created["canvasId"].(string)
	if canvasID == "" || created["revision"].(float64) != 0 {
		t.Fatalf("创建返回 = %v", created)
	}

	// 2) 列表
	rec = s.do(http.MethodGet, "/api/canvases", "")
	expectStatus(t, rec, http.StatusOK)
	list := decodeMap(t, rec)
	items, ok := list["items"].([]any)
	if !ok || len(items) != 1 {
		t.Fatalf("列表 = %v", list)
	}
	first := items[0].(map[string]any)
	if first["id"] != canvasID || first["title"] != "我的画布" || first["nodeCount"].(float64) != 0 {
		t.Fatalf("列表条目 = %v", first)
	}

	// 3) 写命令（creates）
	base := "/api/canvases/" + canvasID
	rec = s.do(http.MethodPost, base+"/commands", commandBody("op-1", 0, ""))
	expectStatus(t, rec, http.StatusOK)
	receipt := decodeMap(t, rec)
	if receipt["revision"].(float64) != 1 {
		t.Fatalf("回执 = %v", receipt)
	}
	if _, ok := receipt["conflicts"].([]any); !ok {
		t.Fatalf("conflicts 必须是 JSON 数组而不是 null：%v", receipt["conflicts"])
	}
	changes := receipt["changes"].([]any)
	if len(changes) != 1 {
		t.Fatalf("changes = %v", receipt["changes"])
	}
	change := changes[0].(map[string]any)
	if change["type"] != "node.upsert" || change["nodeType"] != "text" {
		t.Fatalf("change = %v", change)
	}
	nodeID := change["nodeId"].(string)

	// 4) 读视图：字段分组、runtime/settings 非 null、无顶层 scopeId / edges
	rec = s.do(http.MethodGet, base, "")
	expectStatus(t, rec, http.StatusOK)
	view := decodeMap(t, rec)
	if view["canvasId"] != canvasID || view["revision"].(float64) != 1 {
		t.Fatalf("视图头 = %v", view)
	}
	if _, hasEdges := view["edges"]; hasEdges {
		t.Fatalf("视图不应带 edges：%v", view)
	}
	nodes := view["nodes"].([]any)
	if len(nodes) != 1 {
		t.Fatalf("nodes = %v", view["nodes"])
	}
	node := nodes[0].(map[string]any)
	if node["id"] != nodeID || node["type"] != "text" {
		t.Fatalf("node = %v", node)
	}
	if _, hasScope := node["scopeId"]; hasScope {
		t.Fatalf("NodeView 不应带顶层 scopeId：%v", node)
	}
	if _, ok := node["settings"].(map[string]any); !ok {
		t.Fatalf("settings 必须是对象：%v", node["settings"])
	}
	if _, ok := node["runtime"].(map[string]any); !ok {
		t.Fatalf("runtime 必须是对象：%v", node["runtime"])
	}

	// 5) head 与 history
	rec = s.do(http.MethodGet, base+"/head", "")
	expectStatus(t, rec, http.StatusOK)
	if decodeMap(t, rec)["revision"].(float64) != 1 {
		t.Fatalf("head = %s", rec.Body.String())
	}
	rec = s.do(http.MethodGet, base+"/history?cursor=", "")
	expectStatus(t, rec, http.StatusOK)
	history := decodeMap(t, rec)
	if history["head"].(float64) != 1 || len(history["items"].([]any)) != 1 {
		t.Fatalf("history = %v", history)
	}

	// 6) SSE：不可解析游标在写 SSE 头之前就以 JSON 400 + subcode=cursor_invalid 拒绝
	// （流式正常路径见 changes_test.go，用 httptest.Server 读真实帧）
	rec = s.do(http.MethodGet, base+"/changes?after=bogus", "")
	expectStatus(t, rec, http.StatusBadRequest)
	if body := decodeMap(t, rec); body["reason"] != "invalid_command" || body["subcode"] != "cursor_invalid" {
		t.Fatalf("changes 坏游标 = %s", rec.Body.String())
	}

	// 7) 幂等重放与同 opId 异体
	rec = s.do(http.MethodPost, base+"/commands", commandBody("op-1", 0, ""))
	expectStatus(t, rec, http.StatusOK)
	if decodeMap(t, rec)["revision"].(float64) != 1 {
		t.Fatalf("重放回执 revision 应保持 1：%s", rec.Body.String())
	}
	rec = s.do(http.MethodPost, base+"/commands",
		`{"surface":"user","opId":"op-1","baseRevision":0,"creates":[{"type":"text","fields":{"content":"不同","x":10,"y":20}}]}`)
	expectStatus(t, rec, http.StatusConflict)
	if decodeMap(t, rec)["reason"] != "operation_id_reused" {
		t.Fatalf("opId 复用 = %s", rec.Body.String())
	}

	// 8) 写面 edges / scopeId / program 面一律 invalid_command
	rec = s.do(http.MethodPost, base+"/commands", `{"surface":"user","opId":"op-e","baseRevision":1,"creates":[],"deletes":[],"fieldWrites":[],"edges":[]}`)
	expectStatus(t, rec, http.StatusBadRequest)
	if decodeMap(t, rec)["reason"] != "invalid_command" {
		t.Fatalf("edges 拒绝 = %s", rec.Body.String())
	}
	rec = s.do(http.MethodPost, base+"/commands", `{"surface":"user","opId":"op-s","baseRevision":1,"creates":[{"type":"text","scopeId":null,"fields":{}}]}`)
	expectStatus(t, rec, http.StatusBadRequest)
	if decodeMap(t, rec)["reason"] != "invalid_command" {
		t.Fatalf("scopeId 拒绝 = %s", rec.Body.String())
	}
	rec = s.do(http.MethodPost, base+"/commands", `{"surface":"program","opId":"op-p","baseRevision":1,"fieldWrites":[]}`)
	expectStatus(t, rec, http.StatusBadRequest)
	if decodeMap(t, rec)["reason"] != "invalid_command" {
		t.Fatalf("program 面拒绝 = %s", rec.Body.String())
	}

	// 9) 重命名 + 列表 nodeCount 反映真实节点数
	rec = s.do(http.MethodPatch, base, `{"title":"改名后"}`)
	expectStatus(t, rec, http.StatusOK)
	if decodeMap(t, rec)["title"] != "改名后" {
		t.Fatalf("重命名返回 = %s", rec.Body.String())
	}
	rec = s.do(http.MethodGet, "/api/canvases", "")
	items = decodeMap(t, rec)["items"].([]any)
	if items[0].(map[string]any)["title"] != "改名后" || items[0].(map[string]any)["nodeCount"].(float64) != 1 {
		t.Fatalf("重命名后列表 = %v", items[0])
	}

	// 10) 跨账号：读 404 entity_deleted、写 403 unauthorized、目录为空
	s.session = "bob"
	rec = s.do(http.MethodGet, base, "")
	expectStatus(t, rec, http.StatusNotFound)
	if decodeMap(t, rec)["reason"] != "entity_deleted" {
		t.Fatalf("跨账号读 = %s", rec.Body.String())
	}
	rec = s.do(http.MethodPost, base+"/commands", commandBody("op-bob", 0, ""))
	expectStatus(t, rec, http.StatusForbidden)
	if decodeMap(t, rec)["reason"] != "unauthorized" {
		t.Fatalf("跨账号写 = %s", rec.Body.String())
	}
	rec = s.do(http.MethodPatch, base, `{"title":"hijack"}`)
	expectStatus(t, rec, http.StatusNotFound)
	if decodeMap(t, rec)["reason"] != "entity_deleted" {
		t.Fatalf("跨账号改名 = %s", rec.Body.String())
	}
	rec = s.do(http.MethodGet, "/api/canvases", "")
	if items := decodeMap(t, rec)["items"].([]any); len(items) != 0 {
		t.Fatalf("bob 列表应为空：%v", items)
	}

	// 11) 未认证 401
	s.session = ""
	rec = s.do(http.MethodGet, "/api/canvases", "")
	expectStatus(t, rec, http.StatusUnauthorized)
	if decodeMap(t, rec)["reason"] != "unauthorized" {
		t.Fatalf("未认证 = %s", rec.Body.String())
	}

	// 12) 删除：204，随后读 404、目录为空
	s.session = "alice"
	rec = s.do(http.MethodDelete, base, "")
	expectStatus(t, rec, http.StatusNoContent)
	rec = s.do(http.MethodGet, base, "")
	expectStatus(t, rec, http.StatusNotFound)
	if decodeMap(t, rec)["reason"] != "entity_deleted" {
		t.Fatalf("删除后读 = %s", rec.Body.String())
	}
	rec = s.do(http.MethodGet, "/api/canvases", "")
	if items := decodeMap(t, rec)["items"].([]any); len(items) != 0 {
		t.Fatalf("删除后列表应为空：%v", items)
	}
}

func TestCanvasHTTP_Validation(t *testing.T) {
	s := newTestServer(t)

	rec := s.do(http.MethodPost, "/api/canvases", `{"title":"   "}`)
	expectStatus(t, rec, http.StatusBadRequest)
	if decodeMap(t, rec)["reason"] != "invalid_command" {
		t.Fatalf("空标题 = %s", rec.Body.String())
	}

	rec = s.do(http.MethodPost, "/api/canvases", `{"title":"ok","extra":1}`)
	expectStatus(t, rec, http.StatusBadRequest)

	rec = s.do(http.MethodGet, "/api/canvases/does-not-exist", "")
	expectStatus(t, rec, http.StatusNotFound)
	if decodeMap(t, rec)["reason"] != "entity_deleted" {
		t.Fatalf("不存在画布读 = %s", rec.Body.String())
	}

	rec = s.do(http.MethodPost, "/api/canvases/c_x/commands", `{"surface":"user","opId":"op-1","baseRevision":0,"edges":[]}`)
	expectStatus(t, rec, http.StatusBadRequest)
	rec = s.do(http.MethodGet, "/api/canvases/c_x/unknown", "")
	expectStatus(t, rec, http.StatusNotFound)
}
