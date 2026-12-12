package database

import (
	"fmt"

	"gorm.io/gorm"

	"yingce/backend/internal/model"
)

// taskControlPlaneMigrationVersion is the additive control-plane schema. It
// only adds owner/target/consumer/grant/epoch columns and the binding and
// idempotency tables; it never rewrites legacy task semantics.
const taskControlPlaneMigrationVersion int64 = 118

const taskControlPlaneChecksum = "sha256:task-control-plane-v118-20261206"

// CurrentSchemaVersion is the latest additive control-plane schema.
const CurrentSchemaVersion int64 = taskControlPlaneMigrationVersion

func init() {
	schemaMigrations = append(schemaMigrations, migration{
		version:  taskControlPlaneMigrationVersion,
		name:     "task_control_plane",
		checksum: taskControlPlaneChecksum,
		apply:    migrateTaskControlPlane,
	})
}

func migrateTaskControlPlane(tx *gorm.DB) error {
	if err := tx.AutoMigrate(&model.Task{}, &model.TaskControlBinding{}, &model.TaskIdempotency{}); err != nil {
		return fmt.Errorf("add task control-plane schema: %w", err)
	}
	// Owner kind is derivable from the existing user_id fast index.
	if err := tx.Exec(`UPDATE tasks SET owner_kind = ? WHERE COALESCE(owner_kind, '') = '' AND COALESCE(user_id, '') <> ''`, string(modelOwnerUserKind)).Error; err != nil {
		return fmt.Errorf("backfill tasks.owner_kind: %w", err)
	}
	// Target identity is derivable only from the real canvas binding table. A
	// legacy project_id that happens to equal a canvas id is not treated as truth.
	if tx.Migrator().HasTable("canvas_task_bindings") {
		backfill := `UPDATE tasks SET target_kind = 'canvas', target_id = (
			SELECT b.canvas_id FROM canvas_task_bindings b WHERE b.task_id = tasks.id
		) WHERE COALESCE(target_kind, '') = '' AND COALESCE(target_id, '') = '' AND EXISTS (
			SELECT 1 FROM canvas_task_bindings b WHERE b.task_id = tasks.id AND COALESCE(b.canvas_id, '') <> ''
		)`
		if err := tx.Exec(backfill).Error; err != nil {
			return fmt.Errorf("backfill tasks.target_kind/target_id from canvas bindings: %w", err)
		}
	}
	return nil
}

// modelOwnerUserKind mirrors identity.OwnerUser without importing identity from
// the database package.
const modelOwnerUserKind = "user"
