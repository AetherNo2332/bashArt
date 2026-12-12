package database

import (
	"fmt"

	"gorm.io/gorm"

	"yingce/backend/internal/model"
)

const removeAgentUndoMigrationVersion int64 = 122

const removeAgentUndoChecksum = "sha256:remove-agent-mutation-snapshots-v122-20261210"

func init() {
	schemaMigrations = append(schemaMigrations, migration{
		version:  removeAgentUndoMigrationVersion,
		name:     "remove_agent_mutation_snapshots",
		checksum: removeAgentUndoChecksum,
		apply:    migrateRemoveAgentCanvasUndo,
	})
}

// Agent canvas writes are final: the undo snapshots and redo bookkeeping are
// retired while the mutation table itself stays for audit and freshness reads.
func migrateRemoveAgentCanvasUndo(tx *gorm.DB) error {
	mutation := &model.CloudAgentCanvasMutation{}
	if !tx.Migrator().HasTable(mutation) {
		return fmt.Errorf("cloud_agent_canvas_mutations table is missing before v122")
	}
	for _, column := range []string{"BeforeJSON", "AfterJSON", "BeforeSnapshotHash", "AfterSnapshotHash", "HasSubmittedTask", "undone_at"} {
		if tx.Migrator().HasColumn(mutation, column) {
			if err := tx.Migrator().DropColumn(mutation, column); err != nil {
				return fmt.Errorf("drop cloud_agent_canvas_mutations.%s: %w", column, err)
			}
		}
	}
	return nil
}
