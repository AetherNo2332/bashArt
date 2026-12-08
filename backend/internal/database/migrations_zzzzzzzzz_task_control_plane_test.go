package database

import (
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"yingce/backend/internal/model"
)

func TestTaskControlPlaneMigrationIsAdditiveAndBackfillsOwnerKind(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:task-control-plane-v118?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Task{}, &model.CanvasTaskBinding{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Task{ID: "legacy", UserID: "user-a", Status: model.TaskStatusQueued}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.CanvasTaskBinding{TaskID: "legacy", OwnerID: "user-a", CanvasID: "canvas-a", Epoch: "e", ActorID: "user-a", ClientID: "c", OperationID: "o"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := migrateTaskControlPlane(db); err != nil {
		t.Fatal(err)
	}
	if !db.Migrator().HasTable(&model.TaskControlBinding{}) || !db.Migrator().HasTable(&model.TaskIdempotency{}) {
		t.Fatal("control-plane tables were not created")
	}
	var task model.Task
	if err := db.First(&task, "id = ?", "legacy").Error; err != nil {
		t.Fatal(err)
	}
	if task.OwnerKind != "user" || task.TargetKind != "canvas" || task.TargetID != "canvas-a" {
		t.Fatalf("backfill = %+v", task)
	}
	if task.ProjectID != "" {
		t.Fatalf("migration must not rewrite project_id: %q", task.ProjectID)
	}
	if err := migrateTaskControlPlane(db); err != nil {
		t.Fatalf("repeat migration must be idempotent: %v", err)
	}
	if CurrentSchemaVersion < taskControlPlaneMigrationVersion {
		t.Fatalf("schema version = %d", CurrentSchemaVersion)
	}
}

func TestTaskControlPlaneMigrationDoesNotTreatProjectIDAsTarget(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:task-control-plane-no-project?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Task{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Task{ID: "legacy", UserID: "user-a", ProjectID: "canvas-a", Status: model.TaskStatusQueued}).Error; err != nil {
		t.Fatal(err)
	}
	if err := migrateTaskControlPlane(db); err != nil {
		t.Fatal(err)
	}
	var task model.Task
	if err := db.First(&task, "id = ?", "legacy").Error; err != nil {
		t.Fatal(err)
	}
	if task.TargetKind != "" || task.TargetID != "" {
		t.Fatalf("project_id leaked into target: %+v", task)
	}
}
