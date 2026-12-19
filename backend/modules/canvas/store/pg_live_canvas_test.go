//go:build pg_live

package store

// Real PostgreSQL live verification of the canvas schema, store and directory
// lifecycle. Run against a disposable database whose public schema it resets:
//
//	BASHART_TEST_PG_DSN=postgres://postgres:postgres@127.0.0.1:5432/bashart_canvas_test?sslmode=disable \
//	  go test -tags pg_live ./modules/canvas/store -run '^TestPG_Live_CanvasStore$' -count=1 -v

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"

	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
	"bashart/backend/modules/canvas/api"
)

func TestPG_Live_CanvasStore(t *testing.T) {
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
	var version string
	if err := db.QueryRowContext(ctx, `SELECT version()`).Scan(&version); err != nil {
		t.Fatalf("select version: %v", err)
	}
	if _, err := db.ExecContext(ctx, `DROP SCHEMA IF EXISTS public CASCADE; CREATE SCHEMA public;`); err != nil {
		t.Fatalf("reset schema: %v", err)
	}
	if err := migrations.ApplyDialect(ctx, db, "postgres"); err != nil {
		t.Fatalf("apply migrations (postgres): %v", err)
	}
	if err := migrations.ApplyDialect(ctx, db, "postgres"); err != nil {
		t.Fatalf("apply migrations second time (idempotent): %v", err)
	}
	var migrated int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&migrated); err != nil {
		t.Fatalf("count schema_migrations: %v", err)
	}
	all, err := migrations.All()
	if err != nil {
		t.Fatalf("list migrations: %v", err)
	}
	if migrated != len(all) {
		t.Fatalf("migration ledger has %d rows, expected %d", migrated, len(all))
	}
	t.Logf("PG_LIVE_CANVAS_OK postgres=%q migrations=%d", version, migrated)

	d, err := sqldb.Open(db, "postgres")
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(Deps{DB: d})
	if err != nil {
		t.Fatal(err)
	}

	// Directory: empty list, create c1/c2, order by updated_at desc.
	if items, err := s.List(ctx, "alice"); err != nil || items == nil || len(items) != 0 {
		t.Fatalf("empty list = %#v, %v", items, err)
	}
	if _, err := s.Create(ctx, "alice", "c1", "画布一", "2026-12-17T00:00:00Z"); err != nil {
		t.Fatalf("create c1: %v", err)
	}
	if _, err := s.Create(ctx, "alice", "c2", "画布二", "2026-12-17T00:00:01Z"); err != nil {
		t.Fatalf("create c2: %v", err)
	}

	// Commit a real write (adds node n1), plus a soft-deleted node row that
	// nodeCount must ignore.
	tx1 := testWrite("c1", "op-1", 0, "hello")
	if err := s.Commit(ctx, "alice", tx1); err != nil {
		t.Fatalf("commit c1: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO canvas_nodes
		(owner_scope, canvas_id, node_id, node_type, version, deleted)
		VALUES ($1, $2, $3, $4, $5, 1)`, "alice", "c1", "n-dead", "text", 2); err != nil {
		t.Fatalf("insert deleted node: %v", err)
	}

	snap, err := s.Snapshot(ctx, "alice", "c1")
	if err != nil {
		t.Fatalf("snapshot c1: %v", err)
	}
	if snap.Canvas.Revision != 1 {
		t.Fatalf("snapshot revision = %d, want 1", snap.Canvas.Revision)
	}
	// Snapshot keeps soft-deleted node rows; the live node must be present and unflagged.
	liveNode, deletedNode := false, false
	for _, node := range snap.Nodes {
		if node.ID == "n1" && !node.Deleted {
			liveNode = true
		}
		if node.ID == "n-dead" && node.Deleted {
			deletedNode = true
		}
	}
	if !liveNode || !deletedNode {
		t.Fatalf("snapshot nodes = %+v", snap.Nodes)
	}
	hasContent := false
	for _, field := range snap.Fields {
		if field.NodeID == "n1" && field.Path == "content" {
			hasContent = true
		}
	}
	if !hasContent {
		t.Fatalf("snapshot field content missing: %+v", snap.Fields)
	}

	items, err := s.List(ctx, "alice")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(items) != 2 || items[0].ID != "c2" || items[1].ID != "c1" || items[1].NodeCount != 1 {
		t.Fatalf("list = %+v", items)
	}

	renamed, err := s.Rename(ctx, "alice", "c1", "改名", "2026-12-17T00:00:02Z")
	if err != nil {
		t.Fatalf("rename: %v", err)
	}
	if renamed.Title != "改名" || renamed.NodeCount != 1 || renamed.UpdatedAt != "2026-12-17T00:00:02Z" {
		t.Fatalf("renamed = %+v", renamed)
	}
	if _, err := s.Rename(ctx, "alice", "missing", "x", "t"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("rename missing error = %v", err)
	}

	// Same canvas_id under another owner stays independent.
	if _, err := s.Create(ctx, "bob", "c1", "bob 的", "2026-12-17T00:00:03Z"); err != nil {
		t.Fatalf("create bob c1: %v", err)
	}
	if err := s.Delete(ctx, "alice", "c1", "2026-12-17T00:00:04Z"); err != nil {
		t.Fatalf("delete c1: %v", err)
	}
	if _, err := s.Snapshot(ctx, "alice", "c1"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("deleted snapshot error = %v", err)
	}
	if err := s.Commit(ctx, "alice", testWrite("c1", "op-2", 1, "late")); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("deleted commit error = %v", err)
	}
	if items, err := s.List(ctx, "alice"); err != nil || len(items) != 1 || items[0].ID != "c2" {
		t.Fatalf("alice list after delete = %+v, %v", items, err)
	}
	if items, err := s.List(ctx, "bob"); err != nil || len(items) != 1 || items[0].Title != "bob 的" {
		t.Fatalf("bob list unaffected = %+v, %v", items, err)
	}
	if err := s.Delete(ctx, "alice", "c1", "t"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("re-delete error = %v", err)
	}
	if _, err := s.List(ctx, ""); !errors.Is(err, ErrEmptyOwnerScope) {
		t.Fatalf("empty scope list error = %v", err)
	}
}
