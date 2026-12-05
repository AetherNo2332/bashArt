package repository

import (
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"yingce/backend/internal/canvas/fieldsource"
	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
)

func openFieldSourceTestRepo(t *testing.T, driver, dsn string) *Repository {
	t.Helper()
	db, err := database.Open(database.Config{Driver: driver, DSN: dsn})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	return New(db)
}

func TestCanvasFieldSourceCRUDAndCAS(t *testing.T) {
	repo := openFieldSourceTestRepo(t, "sqlite", "file:repo-canvas-field-source?mode=memory&cache=shared")
	runCanvasFieldSourceSuite(t, repo)
}

func TestPostgresCanvasFieldSourceCRUDAndCAS(t *testing.T) {
	dsn := os.Getenv("CANVAS_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("CANVAS_TEST_POSTGRES_DSN is not configured")
	}
	base, err := database.Open(database.Config{Driver: "postgres", DSN: dsn})
	if err != nil {
		t.Fatal(err)
	}
	baseSQL, _ := base.DB()
	t.Cleanup(func() { _ = baseSQL.Close() })
	schema := fmt.Sprintf("repo_field_source_%d", time.Now().UnixNano())
	if err := base.Exec(`CREATE SCHEMA "` + schema + `"`).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := base.Exec(`DROP SCHEMA "` + schema + `" CASCADE`).Error; err != nil {
			t.Error(err)
		}
	})
	scoped := fmt.Sprintf("%s&search_path=%s", dsn, schema)
	if !containsQuery(dsn) {
		scoped = fmt.Sprintf("%s?search_path=%s", dsn, schema)
	}
	repo := openFieldSourceTestRepo(t, "postgres", scoped)
	runCanvasFieldSourceSuite(t, repo)
}

func containsQuery(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] == '?' {
			return true
		}
	}
	return false
}

func runCanvasFieldSourceSuite(t *testing.T, repo *Repository) {
	t.Helper()
	const canvasID, epoch = "canvas-s1", "epoch-1"

	// 1. Seed initial entities and fields at revision 5.
	seedEntities := []CanvasEntityMutation{
		{EntityKey: "project:id", Version: 5, CommitRevision: 5},
		{EntityKey: "project:title", Version: 5, CommitRevision: 5},
		{EntityKey: "project:nodeOrder", Version: 5, CommitRevision: 5},
		{EntityKey: "node:n1", Version: 5, CommitRevision: 5},
	}
	created, err := repo.UpsertCanvasEntitiesCAS(canvasID, epoch, seedEntities)
	if err != nil {
		t.Fatal(err)
	}
	if created[3].Generation != 5 {
		t.Fatalf("expected initial generation 5, got %+v", created[3])
	}
	err = repo.UpsertCanvasFields([]model.CanvasField{
		{CanvasID: canvasID, Epoch: epoch, EntityKey: "project:id", Path: "", ValueJSON: `"canvas-s1"`, CommitRevision: 5, OperationID: "op-1"},
		{CanvasID: canvasID, Epoch: epoch, EntityKey: "project:title", Path: "", ValueJSON: `"初始标题"`, CommitRevision: 5, OperationID: "op-1"},
		{CanvasID: canvasID, Epoch: epoch, EntityKey: "project:nodeOrder", Path: "", ValueJSON: `["n1"]`, CommitRevision: 5, OperationID: "op-1"},
		{CanvasID: canvasID, Epoch: epoch, EntityKey: "node:n1", Path: "id", ValueJSON: `"n1"`, CommitRevision: 5, OperationID: "op-1"},
		{CanvasID: canvasID, Epoch: epoch, EntityKey: "node:n1", Path: "metadata.content", ValueJSON: `"第一版"`, CommitRevision: 5, OperationID: "op-1"},
		{CanvasID: canvasID, Epoch: epoch, EntityKey: "node:n1", Path: "metadata.note", ValueJSON: `"保留字段"`, CommitRevision: 5, OperationID: "op-1"},
	})
	if err != nil {
		t.Fatal(err)
	}

	// 2. Partial update at revision 6 succeeds with matching CAS and keeps untouched sibling fields at revision 5.
	expectedV5 := int64(5)
	updated, err := repo.UpsertCanvasEntitiesCAS(canvasID, epoch, []CanvasEntityMutation{
		{EntityKey: "node:n1", Version: 6, ExpectedVersion: &expectedV5, CommitRevision: 6},
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated[0].Generation != 5 || updated[0].Version != 6 {
		t.Fatalf("expected generation=5 preserved and version=6, got %+v", updated[0])
	}
	if err := repo.UpsertCanvasFields([]model.CanvasField{
		{CanvasID: canvasID, Epoch: epoch, EntityKey: "node:n1", Path: "metadata.content", ValueJSON: `"第二版"`, CommitRevision: 6, OperationID: "op-2"},
	}); err != nil {
		t.Fatal(err)
	}

	// Verify stale CAS fails closed.
	if _, err := repo.UpsertCanvasEntitiesCAS(canvasID, epoch, []CanvasEntityMutation{
		{EntityKey: "node:n1", Version: 7, ExpectedVersion: &expectedV5, CommitRevision: 7},
	}); !errors.Is(err, ErrCanvasEntityVersionConflict) {
		t.Fatalf("expected ErrCanvasEntityVersionConflict, got %v", err)
	}

	// Verify stale lower-revision field write cannot overwrite revision 6.
	if err := repo.UpsertCanvasFields([]model.CanvasField{
		{CanvasID: canvasID, Epoch: epoch, EntityKey: "node:n1", Path: "metadata.content", ValueJSON: `"旧回放"`, CommitRevision: 4, OperationID: "op-old"},
	}); err != nil {
		t.Fatal(err)
	}

	// 3. Assemble must keep both revision 6 updated field and revision 5 sibling field.
	doc, err := repo.AssembleCanvasDocument(canvasID, epoch)
	if err != nil {
		t.Fatal(err)
	}
	wantDoc := map[string]any{
		"id":    "canvas-s1",
		"title": "初始标题",
		"nodes": []any{
			map[string]any{
				"id": "n1",
				"metadata": map[string]any{
					"content": "第二版",
					"note":    "保留字段",
				},
			},
		},
	}
	if eq, err := fieldsource.JSONEqualDocuments(wantDoc, doc); err != nil || !eq {
		t.Fatalf("assembled doc mismatch: eq=%v err=%v doc=%+v", eq, err, doc)
	}

	// 4. Same-revision soft-delete + re-insert must update deleted=false (proving <= guard and deleted update).
	if err := repo.SoftDeleteCanvasEntityFields(canvasID, epoch, []string{"node:n1"}, 7, "op-3"); err != nil {
		t.Fatal(err)
	}
	if err := repo.UpsertCanvasFields([]model.CanvasField{
		{CanvasID: canvasID, Epoch: epoch, EntityKey: "node:n1", Path: "id", ValueJSON: `"n1"`, Deleted: false, CommitRevision: 7, OperationID: "op-3"},
		{CanvasID: canvasID, Epoch: epoch, EntityKey: "node:n1", Path: "metadata.content", ValueJSON: `"重生版"`, Deleted: false, CommitRevision: 7, OperationID: "op-3"},
	}); err != nil {
		t.Fatal(err)
	}
	entityVal, exists, err := repo.AssembleCanvasEntity(canvasID, epoch, "node:n1")
	if err != nil || !exists {
		t.Fatalf("expected recreated node:n1 to exist, exists=%v err=%v", exists, err)
	}
	nodeObj := entityVal.(map[string]any)
	meta := nodeObj["metadata"].(map[string]any)
	if _, hasOldNote := meta["note"]; hasOldNote || meta["content"] != "重生版" {
		t.Fatalf("expected stale note omitted after same-rev replace, got %+v", meta)
	}

	// 5. Soft-deleting entity marks it inaccessible and reviving advances Generation.
	expectedV6 := int64(6)
	if _, err := repo.UpsertCanvasEntitiesCAS(canvasID, epoch, []CanvasEntityMutation{
		{EntityKey: "node:n1", Version: 8, ExpectedVersion: &expectedV6, Deleted: true, CommitRevision: 8},
	}); err != nil {
		t.Fatal(err)
	}
	if _, exists, err := repo.AssembleCanvasEntity(canvasID, epoch, "node:n1"); err != nil || exists {
		t.Fatalf("expected soft-deleted entity absent, exists=%v err=%v", exists, err)
	}
	revived, err := repo.UpsertCanvasEntitiesCAS(canvasID, epoch, []CanvasEntityMutation{
		{EntityKey: "node:n1", Version: 9, Deleted: false, CommitRevision: 9},
	})
	if err != nil {
		t.Fatal(err)
	}
	if revived[0].Generation != 9 {
		t.Fatalf("expected revived entity generation=9, got %+v", revived[0])
	}
}
