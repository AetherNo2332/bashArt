package database

import (
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestCanvasActionLogMigrationAddsColumnAndIsReplayable(t *testing.T) {
	if canvasActionLogMigrationVersion != 120 {
		t.Fatalf("canvas action log migration must be v120, got %d", canvasActionLogMigrationVersion)
	}
	db, err := Open(Config{Driver: "sqlite", DSN: "file:migration-canvas-action-log-v120?mode=memory&cache=shared"})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	if !db.Migrator().HasColumn(&model.CanvasCommandEvent{}, "ActionJSON") {
		t.Fatal("v120 did not add canvas_command_events.action_json")
	}
	status, err := ReadSchemaStatus(db)
	if err != nil || !status.Ready || status.Current != CurrentSchemaVersion {
		t.Fatalf("unexpected schema status: %+v, %v", status, err)
	}

	created := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	if err := db.Exec(`INSERT INTO canvas_command_events (canvas_id, sequence, owner_id, epoch, operation_id, event_json, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		"canvas-legacy", 1, "owner-1", "epoch-1", "op-1", `{"receipt":true}`, created).Error; err != nil {
		t.Fatal(err)
	}

	// Simulate a pre-v120 database: the column is gone and the migration record
	// is absent, while v78 AutoMigrate stays recorded and does not re-run.
	if err := db.Migrator().DropColumn(&model.CanvasCommandEvent{}, "ActionJSON"); err != nil {
		t.Fatal(err)
	}
	if err := db.Where("version = ?", canvasActionLogMigrationVersion).Delete(&schemaMigration{}).Error; err != nil {
		t.Fatal(err)
	}
	for replay := range 2 {
		if err := MigrateSchema(db); err != nil {
			t.Fatalf("v120 replay %d: %v", replay, err)
		}
		if !db.Migrator().HasColumn(&model.CanvasCommandEvent{}, "ActionJSON") {
			t.Fatalf("v120 replay %d left action_json missing", replay)
		}
	}

	var event model.CanvasCommandEvent
	if err := db.Where("canvas_id = ?", "canvas-legacy").First(&event).Error; err != nil {
		t.Fatal(err)
	}
	if event.EventJSON != `{"receipt":true}` || event.ActionJSON != "" {
		t.Fatalf("legacy row changed during v120: %+v", event)
	}
	status, err = ReadSchemaStatus(db)
	if err != nil || !status.Ready || status.Current != CurrentSchemaVersion {
		t.Fatalf("schema not ready after replay: %+v, %v", status, err)
	}
}
