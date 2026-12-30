//go:build pg_live

package http_test

// Real PostgreSQL live verification of the stage-2 canvas chain: subscribe
// replay/watermark over the SSE surface, the read-only submission view, and
// program-surface writeback with currentOutputId CAS. Run with -p 1 against a
// disposable database (the test resets the public schema):
//
//	BASHART_TEST_PG_DSN=postgres://postgres:postgres@127.0.0.1:55432/bashart_canvas_test?sslmode=disable \
//	  go test -tags pg_live -p 1 ./modules/canvas/surface/http -run '^TestPG_Live_Stage2' -count=1 -v

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"bashart/backend/foundation/identity"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
	"bashart/backend/modules/canvas"
	"bashart/backend/modules/canvas/api"
	"bashart/backend/modules/canvas/api/contracttest"
	canvasstore "bashart/backend/modules/canvas/store"
	canvashttp "bashart/backend/modules/canvas/surface/http"
)

func TestPG_Live_Stage2SubscribeSubmitWriteback(t *testing.T) {
	ctx := context.Background()
	dsn := os.Getenv("BASHART_TEST_PG_DSN")
	if dsn == "" {
		t.Fatal("BASHART_TEST_PG_DSN is required for the pg_live tag")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open pgx: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.ExecContext(ctx, `DROP SCHEMA IF EXISTS public CASCADE; CREATE SCHEMA public;`); err != nil {
		t.Fatalf("reset schema: %v", err)
	}
	if err := migrations.ApplyDialect(ctx, db, "postgres"); err != nil {
		t.Fatalf("apply migrations (postgres): %v", err)
	}
	d, err := sqldb.Open(db, "postgres")
	if err != nil {
		t.Fatal(err)
	}
	store, err := canvasstore.New(canvasstore.Deps{DB: d})
	if err != nil {
		t.Fatal(err)
	}
	sink := &contracttest.RecordingSink{}
	module, err := canvas.New(api.Deps{
		Store:        store,
		Directory:    store,
		References:   store,
		Authorizer:   contracttest.AllowAll{},
		ChangeSink:   sink,
		ChangeSource: contracttest.NeverWake{},
		Now:          func() time.Time { return time.Date(2026, time.January, 1, 12, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatal(err)
	}
	alice := identity.Principal{UserID: "alice", OwnerKind: "user", Actor: "user", Status: "active",
		Capabilities: []identity.Capability{identity.CapRead, identity.CapWrite}}
	handler, err := canvashttp.New(canvashttp.Deps{
		Reader: module, Writer: module, Lifecycle: module, Subscribe: module,
		Principal: func(*http.Request) (api.Principal, error) { return alice, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	do := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	decode := func(rec *httptest.ResponseRecorder) map[string]any {
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("响应不是 JSON: %v body=%s", err, rec.Body.String())
		}
		return out
	}

	// 1) Canvas + image node over the real PG store.
	rec := do(http.MethodPost, "/api/canvases", `{"title":"PG 阶段2"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create HTTP %d body=%s", rec.Code, rec.Body.String())
	}
	canvasID := decode(rec)["canvasId"].(string)
	base := "/api/canvases/" + canvasID
	rec = do(http.MethodPost, base+"/commands",
		`{"surface":"user","opId":"op-pg-img-1","baseRevision":0,"creates":[{"type":"image",`+
			`"fields":{"prompt":"pg cat","model":"pg-model","x":1,"y":2}}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("apply image HTTP %d body=%s", rec.Code, rec.Body.String())
	}
	changes := decode(rec)["changes"].([]any)
	nodeID := changes[0].(map[string]any)["nodeId"].(string)

	// 2) Submission view reads the real PG snapshot and freezes a snapshot.
	view, err := module.View(ctx, alice, canvasID, nodeID)
	if err != nil {
		t.Fatalf("submission view: %v", err)
	}
	wantRef := api.EncodeBusinessRef(canvasID, nodeID, 0)
	if view.CanvasID != canvasID || view.NodeID != nodeID || view.NodeType != "image" || view.Capability != "image" ||
		view.Model != "pg-model" || view.Prompt != "pg cat" || view.BusinessRef != wantRef {
		t.Fatalf("submission view = %+v", view)
	}
	if view.Snapshot.Kind != "image.generate" || view.Snapshot.Fingerprint == "" || view.Snapshot.OwnerScope != "alice" {
		t.Fatalf("snapshot = %+v", view.Snapshot)
	}
	if view.Options["ratio"] != "1:1" {
		t.Fatalf("options = %v", view.Options)
	}

	// 3) SSE over PG: after=rev:0 replays revision 1, then a watermark frame.
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	streamCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(streamCtx, http.MethodGet,
		srv.URL+base+"/changes?after="+url.QueryEscape("rev:0"), nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := srv.Client().Do(request)
	if err != nil {
		t.Fatalf("打开 PG SSE 失败: %v", err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK || !strings.HasPrefix(response.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("PG SSE status=%d headers=%v", response.StatusCode, response.Header)
	}
	reader := bufio.NewReader(response.Body)
	replay := readSSEFrame(t, reader)
	if replay["id"] != "rev:1" {
		t.Fatalf("PG SSE replay id = %q", replay["id"])
	}
	replayBody := decodeChangeFrame(t, replay)
	if replayBody["revision"].(float64) != 1 || len(replayBody["ops"].([]any)) != 1 {
		t.Fatalf("PG SSE replay = %v", replayBody)
	}
	watermark := readSSEFrame(t, reader)
	watermarkBody := decodeChangeFrame(t, watermark)
	if watermarkBody["revision"].(float64) != 1 || len(watermarkBody["ops"].([]any)) != 0 {
		t.Fatalf("PG SSE watermark = %v", watermarkBody)
	}

	// 4) Program-surface writeback with pointer CAS on real PG.
	result := api.TaskResult{
		TaskID: "pg-task-1", BusinessRef: wantRef, Status: api.TaskStatusSucceeded,
		At:        "2026-12-18T00:00:00Z",
		Resources: []api.TaskResource{{ID: "asset-pg-1", Kind: "image", Role: "output", Name: "pg out"}},
	}
	receipt, err := module.ApplyResult(ctx, alice, result)
	if err != nil {
		t.Fatalf("writeback ApplyResult: %v", err)
	}
	if receipt.Revision != 2 {
		t.Fatalf("writeback revision = %d, want 2 (append + pointer + status)", receipt.Revision)
	}
	wantOutputID := "out_pg-task-1_1"
	rec = do(http.MethodGet, base, "")
	pgView := decode(rec)
	runtime := pgView["nodes"].([]any)[0].(map[string]any)["runtime"].(map[string]any)
	if runtime["currentOutputId"] != wantOutputID || runtime["status"] != "succeeded" || runtime["lastTaskId"] != "pg-task-1" {
		t.Fatalf("PG runtime after writeback = %v", runtime)
	}
	if outputs := runtime["outputs"].([]any); len(outputs) != 1 || outputs[0].(map[string]any)["assetId"] != "asset-pg-1" {
		t.Fatalf("PG outputs = %v", runtime["outputs"])
	}

	// Idempotent redelivery: no new revision, no duplicated output.
	again, err := module.ApplyResult(ctx, alice, result)
	if err != nil {
		t.Fatalf("writeback replay: %v", err)
	}
	if again.Revision != receipt.Revision {
		t.Fatalf("replay revision = %d, want %d", again.Revision, receipt.Revision)
	}

	// A second task whose BusinessRef froze pointerVersion=0 (already stale)
	// appends its output but must NOT move the pointer; the CAS conflict is
	// reported instead.
	stale := api.TaskResult{
		TaskID: "pg-task-2", BusinessRef: wantRef, Status: api.TaskStatusSucceeded,
		At:        "2026-12-18T00:00:01Z",
		Resources: []api.TaskResource{{ID: "asset-pg-2", Kind: "image", Role: "output", Name: "pg out 2"}},
	}
	receipt2, err := module.ApplyResult(ctx, alice, stale)
	if err != nil {
		t.Fatalf("stale pointer writeback: %v", err)
	}
	sawCAS := false
	for _, conflict := range receipt2.Conflicts {
		if conflict.Type == api.ConflictPointerCAS && conflict.Path == "currentOutputId" {
			sawCAS = true
		}
	}
	if !sawCAS {
		t.Fatalf("stale pointer receipt conflicts = %+v, want pointer_cas", receipt2.Conflicts)
	}
	rec = do(http.MethodGet, base, "")
	pgView = decode(rec)
	runtime = pgView["nodes"].([]any)[0].(map[string]any)["runtime"].(map[string]any)
	if runtime["currentOutputId"] != wantOutputID {
		t.Fatalf("stale pointer moved pointer to %v, want %s", runtime["currentOutputId"], wantOutputID)
	}
	if outputs := runtime["outputs"].([]any); len(outputs) != 2 {
		t.Fatalf("stale pointer outputs = %v, want 2 appended entries", runtime["outputs"])
	}
}
