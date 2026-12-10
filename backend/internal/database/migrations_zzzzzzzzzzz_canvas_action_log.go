package database

import (
	"fmt"

	"gorm.io/gorm"

	"yingce/backend/internal/model"
)

const canvasActionLogMigrationVersion int64 = 120

const canvasActionLogChecksum = "sha256:canvas-action-log-v120-20261209"

// CurrentSchemaVersion chains to the newest migration declared in this package.
const CurrentSchemaVersion int64 = canvasSnapshotBaselineMigrationVersion

func init() {
	schemaMigrations = append(schemaMigrations, migration{
		version:  canvasActionLogMigrationVersion,
		name:     "canvas_action_log",
		checksum: canvasActionLogChecksum,
		apply:    migrateCanvasActionLog,
	})
}

// migrateCanvasActionLog uses HasColumn before AddColumn so a replay after v78
// AutoMigrate already created the column is a no-op. Historical rows keep an
// empty action_json; there is no trustworthy intent to backfill before launch.
func migrateCanvasActionLog(tx *gorm.DB) error {
	event := &model.CanvasCommandEvent{}
	if !tx.Migrator().HasTable(event) {
		return fmt.Errorf("canvas_command_events table is missing before v120")
	}
	if !tx.Migrator().HasColumn(event, "ActionJSON") {
		if err := tx.Migrator().AddColumn(event, "ActionJSON"); err != nil {
			return fmt.Errorf("add canvas_command_events.action_json: %w", err)
		}
	}
	return nil
}
