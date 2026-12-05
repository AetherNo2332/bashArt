package database

import (
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func TestMigrationV114PreservesHistoricalMutationRecovery(t *testing.T) {
	db, err := Open(Config{Driver: "sqlite", DSN: "file:replay-mutation-v114?mode=memory&cache=shared"})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	testReplayMutationUpgrade(t, db)
}

func TestPostgresMigrationV114PreservesHistoricalMutationRecovery(t *testing.T) {
	dsn := os.Getenv("CANVAS_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("CANVAS_TEST_POSTGRES_DSN is not configured")
	}
	base, err := Open(Config{Driver: "postgres", DSN: dsn})
	if err != nil {
		t.Fatal(err)
	}
	baseSQL, _ := base.DB()
	t.Cleanup(func() { _ = baseSQL.Close() })
	schema := fmt.Sprintf("replay_v114_%d", time.Now().UnixNano())
	if err := base.Exec(`CREATE SCHEMA "` + schema + `"`).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := base.Exec(`DROP SCHEMA "` + schema + `" CASCADE`).Error; err != nil {
			t.Error(err)
		}
	})
	scoped, err := postgresDSNWithSearchPath(dsn, schema)
	if err != nil {
		t.Fatal(err)
	}
	db, err := Open(Config{Driver: "postgres", DSN: scoped})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	testReplayMutationUpgrade(t, db)
}

func testReplayMutationUpgrade(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	// Recreate the persisted v113 shape: the historical columns exist and only
	// the two new anchors and their migration record are absent.
	for _, field := range []string{"BeforeRevision", "AfterRevision"} {
		if err := db.Migrator().DropColumn(&model.CloudAgentCanvasMutation{}, field); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Where("version = ?", 114).Delete(&schemaMigration{}).Error; err != nil {
		t.Fatal(err)
	}
	before := model.CloudAgentCanvasMutation{ID: "historical-mutation", RunID: "historical-run", UserID: "owner", CanvasID: "canvas", StepID: "step", Operation: "canvas_apply_ops", BeforeJSON: `{"nodes":[]}`, AfterJSON: `{"nodes":[{"id":"node","type":"text"}]}`, BeforeSnapshotHash: "before", AfterSnapshotHash: "after", Status: "undone", CreatedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}
	if err := db.Omit("BeforeRevision", "AfterRevision").Create(&before).Error; err != nil {
		t.Fatal(err)
	}
	// Compare the persisted pre-upgrade representation. PostgreSQL normalizes
	// timestamp locations, which is unrelated to migration preservation.
	if err := db.First(&before, "id = ?", before.ID).Error; err != nil {
		t.Fatal(err)
	}
	var ledgerBefore []schemaMigration
	if err := db.Where("version <= ?", 113).Order("version").Find(&ledgerBefore).Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := MigrateSchema(db); err != nil {
			t.Fatal(err)
		}
		var after model.CloudAgentCanvasMutation
		if err := db.First(&after, "id = ?", before.ID).Error; err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(before, after) {
			t.Fatalf("historical recovery data changed: before=%+v after=%+v", before, after)
		}
	}
	var ledgerAfter []schemaMigration
	if err := db.Where("version <= ?", 113).Order("version").Find(&ledgerAfter).Error; err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(ledgerBefore, ledgerAfter) {
		t.Fatal("historical migration ledger was rewritten")
	}
	var latest schemaMigration
	if err := db.First(&latest, "version = ?", 114).Error; err != nil {
		t.Fatal(err)
	}
	if latest.Name != "agent_canvas_mutation_revision_anchors" {
		t.Fatalf("wrong migration: %+v", latest)
	}
	// Historical readers and writers address the original columns. Additive
	// anchors must leave that storage contract intact, without inventing values.
	legacy := map[string]any{"id": "legacy-writer", "run_id": before.RunID, "user_id": before.UserID, "canvas_id": before.CanvasID, "step_id": "old-step", "operation": before.Operation, "before_json": before.BeforeJSON, "after_json": before.AfterJSON, "before_snapshot_hash": before.BeforeSnapshotHash, "after_snapshot_hash": before.AfterSnapshotHash, "status": "applied", "created_at": before.CreatedAt}
	if err := db.Table("cloud_agent_canvas_mutations").Create(legacy).Error; err != nil {
		t.Fatal(err)
	}
	var readBack model.CloudAgentCanvasMutation
	if err := db.First(&readBack, "id = ?", "legacy-writer").Error; err != nil {
		t.Fatal(err)
	}
	if readBack.BeforeJSON != before.BeforeJSON || readBack.AfterJSON != before.AfterJSON || readBack.BeforeRevision != 0 || readBack.AfterRevision != 0 {
		t.Fatalf("legacy mutation storage contract changed: %+v", readBack)
	}
}
