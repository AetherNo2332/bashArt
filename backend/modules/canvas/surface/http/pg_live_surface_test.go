//go:build pg_live

package http_test

// Real PostgreSQL live verification of the canvas HTTP surface. Run with -p 1
// against a disposable database (the test resets the public schema):
//
//	BASHART_TEST_PG_DSN=postgres://postgres:postgres@127.0.0.1:5432/bashart_canvas_test?sslmode=disable \
//	  go test -tags pg_live -p 1 ./modules/canvas/store ./modules/canvas/surface/http -run '^TestPG_Live_' -count=1 -v

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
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

func TestPG_Live_CanvasSurface(t *testing.T) {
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
	session := "alice"
	users := map[string]identity.Principal{
		"alice": {UserID: "alice", OwnerKind: "user", Actor: "user", Status: "active",
			Capabilities: []identity.Capability{identity.CapRead, identity.CapWrite}},
		"bob": {UserID: "bob", OwnerKind: "user", Actor: "user", Status: "active",
			Capabilities: []identity.Capability{identity.CapRead, identity.CapWrite}},
	}
	handler, err := canvashttp.New(canvashttp.Deps{
		Reader: module, Writer: module, Lifecycle: module, Subscribe: module,
		Principal: func(*http.Request) (api.Principal, error) {
			p, ok := users[session]
			if !ok {
				return api.Principal{}, errors.New("no session")
			}
			return p, nil
		},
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

	rec := do(http.MethodPost, "/api/canvases", `{"title":"PG 画布"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create HTTP %d body=%s", rec.Code, rec.Body.String())
	}
	canvasID := decode(rec)["canvasId"].(string)
	base := "/api/canvases/" + canvasID

	rec = do(http.MethodGet, "/api/canvases", "")
	items := decode(rec)["items"].([]any)
	if rec.Code != http.StatusOK || len(items) != 1 || items[0].(map[string]any)["title"] != "PG 画布" {
		t.Fatalf("list HTTP %d body=%s", rec.Code, rec.Body.String())
	}

	rec = do(http.MethodPost, base+"/commands",
		`{"surface":"user","opId":"op-pg-1","baseRevision":0,"creates":[{"type":"text","fields":{"content":"pg","x":1,"y":2}}]}`)
	if rec.Code != http.StatusOK || decode(rec)["revision"].(float64) != 1 {
		t.Fatalf("apply HTTP %d body=%s", rec.Code, rec.Body.String())
	}
	if _, ok := decode(rec)["conflicts"].([]any); !ok {
		t.Fatalf("conflicts must be [] on PG: %s", rec.Body.String())
	}

	rec = do(http.MethodGet, base, "")
	if rec.Code != http.StatusOK || len(decode(rec)["nodes"].([]any)) != 1 {
		t.Fatalf("read HTTP %d body=%s", rec.Code, rec.Body.String())
	}
	rec = do(http.MethodGet, base+"/head", "")
	if rec.Code != http.StatusOK || decode(rec)["revision"].(float64) != 1 {
		t.Fatalf("head HTTP %d body=%s", rec.Code, rec.Body.String())
	}
	rec = do(http.MethodGet, base+"/history", "")
	if rec.Code != http.StatusOK || len(decode(rec)["items"].([]any)) != 1 {
		t.Fatalf("history HTTP %d body=%s", rec.Code, rec.Body.String())
	}

	// Bob cannot read or write Alice's canvas.
	session = "bob"
	rec = do(http.MethodGet, base, "")
	if rec.Code != http.StatusNotFound || decode(rec)["reason"] != "entity_deleted" {
		t.Fatalf("bob read HTTP %d body=%s", rec.Code, rec.Body.String())
	}
	rec = do(http.MethodPost, base+"/commands",
		`{"surface":"user","opId":"op-pg-bob","baseRevision":0,"creates":[{"type":"text","fields":{"content":"x","x":0,"y":0}}]}`)
	if rec.Code != http.StatusForbidden || decode(rec)["reason"] != "unauthorized" {
		t.Fatalf("bob write HTTP %d body=%s", rec.Code, rec.Body.String())
	}
	session = "alice"

	rec = do(http.MethodPatch, base, `{"title":"PG 改名"}`)
	if rec.Code != http.StatusOK || decode(rec)["title"] != "PG 改名" || decode(rec)["nodeCount"].(float64) != 1 {
		t.Fatalf("rename HTTP %d body=%s", rec.Code, rec.Body.String())
	}
	rec = do(http.MethodDelete, base, "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete HTTP %d body=%s", rec.Code, rec.Body.String())
	}
	rec = do(http.MethodGet, base, "")
	if rec.Code != http.StatusNotFound || decode(rec)["reason"] != "entity_deleted" {
		t.Fatalf("after delete HTTP %d body=%s", rec.Code, rec.Body.String())
	}
}
