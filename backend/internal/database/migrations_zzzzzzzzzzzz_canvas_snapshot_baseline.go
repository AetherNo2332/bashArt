package database

import (
	"fmt"

	"gorm.io/gorm"

	"yingce/backend/internal/model"
)

const canvasSnapshotBaselineMigrationVersion int64 = 121

const canvasSnapshotBaselineChecksum = "sha256:canvas-snapshot-baseline-v121-20261209"

func init() {
	schemaMigrations = append(schemaMigrations, migration{
		version:  canvasSnapshotBaselineMigrationVersion,
		name:     "canvas_snapshot_baseline",
		checksum: canvasSnapshotBaselineChecksum,
		apply:    migrateCanvasSnapshotBaseline,
	})
}

// migrateCanvasSnapshotBaseline adds the explicit field-row projection column
// used by history reads. Existing rows keep an empty baseline and continue to
// read through the compatibility payload copy; no backfill is attempted.
func migrateCanvasSnapshotBaseline(tx *gorm.DB) error {
	snapshot := &model.CanvasSnapshot{}
	if !tx.Migrator().HasTable(snapshot) {
		return fmt.Errorf("canvas_snapshots table is missing before v121")
	}
	if !tx.Migrator().HasColumn(snapshot, "BaselineJSON") {
		if err := tx.Migrator().AddColumn(snapshot, "BaselineJSON"); err != nil {
			return fmt.Errorf("add canvas_snapshots.baseline_json: %w", err)
		}
	}
	return nil
}
