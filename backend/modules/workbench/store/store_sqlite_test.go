package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
	"bashart/backend/modules/workbench/api"

	_ "modernc.org/sqlite"
)

func newWorkbenchStore(t *testing.T) (*S, time.Time) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "workbench.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Apply(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	seq := 0
	d, err := sqldb.Open(db, "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(Deps{DB: d, Now: func() time.Time { return now },
		NewID: func() (string, error) { seq++; return "id-" + string(rune('a'+seq)), nil }})
	if err != nil {
		t.Fatal(err)
	}
	return s, now
}

func TestSQLite_CatalogCRUDAndVersionedRows(t *testing.T) {
	ctx := context.Background()
	s, now := newWorkbenchStore(t)
	tool, err := s.SaveTool(ctx, api.Tool{ID: "tool-1", Kind: "image", Name: "Image", Enabled: true,
		Version: 1, CapabilityJSON: `{}`, CreatedAt: now, UpdatedAt: now}, now)
	if err != nil || tool.ID != "tool-1" {
		t.Fatalf("save tool = %+v err=%v", tool, err)
	}
	loaded, err := s.Tool(ctx, "tool-1")
	if err != nil || loaded.Name != "Image" || !loaded.Enabled {
		t.Fatalf("tool = %+v err=%v", loaded, err)
	}
	enabledTools, err := s.ListTools(ctx, false)
	if err != nil || len(enabledTools) != 1 || enabledTools[0].ID != "tool-1" {
		t.Fatalf("enabled tools = %+v err=%v", enabledTools, err)
	}
	tool.Version = 2
	tool.Name = "Image 2"
	if _, err := s.SaveTool(ctx, tool, now); err != nil {
		t.Fatal(err)
	}
	loaded, _ = s.Tool(ctx, "tool-1")
	if loaded.Name != "Image 2" || loaded.Version != 2 {
		t.Fatalf("updated tool = %+v", loaded)
	}
	if _, err := s.SavePreset(ctx, api.Preset{ID: "preset-1", ToolID: "tool-1", Name: "P", Enabled: true,
		Version: 1, DefaultParamsJSON: `{}`, CreatedAt: now, UpdatedAt: now}, now); err != nil {
		t.Fatal(err)
	}
	presets, err := s.ListPresets(ctx, "tool-1", false)
	if err != nil || len(presets) != 1 || presets[0].ID != "preset-1" {
		t.Fatalf("presets = %+v err=%v", presets, err)
	}
	if err := s.DeleteTool(ctx, "tool-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Tool(ctx, "tool-1"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("deleted tool error = %v", err)
	}
	if presets, _ := s.ListPresets(ctx, "tool-1", true); len(presets) != 0 {
		t.Fatalf("preset survived tool delete: %+v", presets)
	}
	if err := s.DeleteTool(ctx, "missing"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("delete missing tool error = %v", err)
	}
}

func TestSQLite_DeleteToolRollsBackPresetDeleteWhenToolMissing(t *testing.T) {
	ctx := context.Background()
	s, now := newWorkbenchStore(t)
	if _, err := s.SavePreset(ctx, api.Preset{ID: "orphan-preset", ToolID: "ghost-tool", Name: "Orphan",
		Enabled: true, Version: 1, DefaultParamsJSON: `{}`, CreatedAt: now, UpdatedAt: now}, now); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteTool(ctx, "ghost-tool"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("delete missing tool error = %v", err)
	}
	presets, err := s.ListPresets(ctx, "ghost-tool", true)
	if err != nil || len(presets) != 1 || presets[0].ID != "orphan-preset" {
		t.Fatalf("preset delete was not rolled back: presets=%+v err=%v", presets, err)
	}
}

func TestSQLite_BatchSlotUniqueReplayAndConflict(t *testing.T) {
	ctx := context.Background()
	s, now := newWorkbenchStore(t)
	first := api.Submission{ID: "sub-1", UserID: "user-1", BatchID: "batch-001", BatchIndex: 0,
		BatchCount: 2, TaskID: "task-1", RequestHash: "hash-a", CreatedAt: now}
	saved, created, err := s.SaveSubmission(ctx, first)
	if err != nil || !created || saved.ID != "sub-1" {
		t.Fatalf("first save = %+v created=%v err=%v", saved, created, err)
	}
	second := api.Submission{ID: "sub-2", UserID: "user-1", BatchID: "batch-001", BatchIndex: 0,
		BatchCount: 2, TaskID: "task-2", RequestHash: "hash-b", CreatedAt: now}
	existing, created, err := s.SaveSubmission(ctx, second)
	if err != nil || created || existing.ID != "sub-1" || existing.TaskID != "task-1" {
		t.Fatalf("conflict save = %+v created=%v err=%v", existing, created, err)
	}
	byBatch, ok, err := s.SubmissionByBatch(ctx, "user-1", "batch-001", 0)
	if err != nil || !ok || byBatch.RequestHash != "hash-a" {
		t.Fatalf("by batch = %+v ok=%v err=%v", byBatch, ok, err)
	}
	otherUser, created, err := s.SaveSubmission(ctx, api.Submission{ID: "sub-3", UserID: "user-2",
		BatchID: "batch-001", BatchIndex: 0, BatchCount: 2, TaskID: "task-3", RequestHash: "hash-c", CreatedAt: now})
	if err != nil || !created || otherUser.ID != "sub-3" {
		t.Fatalf("other user slot = %+v created=%v err=%v", otherUser, created, err)
	}
	// Non-batch submissions share the empty batch id without colliding.
	if _, created, err := s.SaveSubmission(ctx, api.Submission{ID: "sub-4", UserID: "user-1",
		TaskID: "task-4", RequestHash: "hash-d", CreatedAt: now}); err != nil || !created {
		t.Fatalf("non-batch save err=%v created=%v", err, created)
	}
	duplicate, created, err := s.SaveSubmission(ctx, api.Submission{ID: "sub-5", UserID: "user-1",
		BatchID: "batch-002", BatchIndex: 0, BatchCount: 1, TaskID: "task-1", RequestHash: "hash-e", CreatedAt: now})
	if err != nil || created || duplicate.TaskID != "task-1" {
		t.Fatalf("duplicate task id save = %+v created=%v err=%v", duplicate, created, err)
	}
	rows, total, err := s.ListSubmissions(ctx, "user-1", 10, 0)
	if err != nil || total != 2 || len(rows) != 2 {
		t.Fatalf("list rows=%d total=%d err=%v", len(rows), total, err)
	}
}
