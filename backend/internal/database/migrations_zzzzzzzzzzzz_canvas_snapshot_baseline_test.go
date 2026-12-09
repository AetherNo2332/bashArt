package database

import (
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestCanvasSnapshotBaselineMigrationAddsColumnAndIsReplayable(t *testing.T) {
	if canvasSnapshotBaselineMigrationVersion != 121 {
		t.Fatalf("canvas snapshot baseline migration must be v121, got %d", canvasSnapshotBaselineMigrationVersion)
	}
	db, err := Open(Config{Driver: "sqlite", DSN: "file:migration-canvas-snapshot-baseline-v121?mode=memory&cache=shared"})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	if !db.Migrator().HasColumn(&model.CanvasSnapshot{}, "BaselineJSON") {
		t.Fatal("v121 did not add canvas_snapshots.baseline_json")
	}
	status, err := ReadSchemaStatus(db)
	if err != nil || !status.Ready || status.Current != CurrentSchemaVersion {
		t.Fatalf("unexpected schema status: %+v, %v", status, err)
	}

	created := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	if err := db.Exec(`INSERT INTO canvas_snapshots (id, canvas_id, user_id, revision, payload_json, content_updated_at, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		"snapshot-legacy", "canvas-legacy", "owner-1", 1, `{"nodes":[]}`, created, created).Error; err != nil {
		t.Fatal(err)
	}

	// Simulate a pre-v121 database: drop the column and its migration record
	// while keeping v120 applied, then replay the migration twice.
	if err := db.Migrator().DropColumn(&model.CanvasSnapshot{}, "BaselineJSON"); err != nil {
		t.Fatal(err)
	}
	if err := db.Where("version = ?", canvasSnapshotBaselineMigrationVersion).Delete(&schemaMigration{}).Error; err != nil {
		t.Fatal(err)
	}
	for replay := range 2 {
		if err := MigrateSchema(db); err != nil {
			t.Fatalf("v121 replay %d: %v", replay, err)
		}
		if !db.Migrator().HasColumn(&model.CanvasSnapshot{}, "BaselineJSON") {
			t.Fatalf("v121 replay %d left baseline_json missing", replay)
		}
	}

	var snapshot model.CanvasSnapshot
	if err := db.Where("id = ?", "snapshot-legacy").First(&snapshot).Error; err != nil {
		t.Fatal(err)
	}
	if snapshot.PayloadJSON != `{"nodes":[]}` || snapshot.BaselineJSON != "" {
		t.Fatalf("legacy snapshot changed during v121: %+v", snapshot)
	}
	status, err = ReadSchemaStatus(db)
	if err != nil || !status.Ready || status.Current != CurrentSchemaVersion {
		t.Fatalf("schema not ready after replay: %+v, %v", status, err)
	}
}
