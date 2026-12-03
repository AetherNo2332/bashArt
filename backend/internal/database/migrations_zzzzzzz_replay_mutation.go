package database

import (
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

// CurrentSchemaVersion preserves historical recovery data while adding the
// server-owned mutation revision anchors in v114.
const CurrentSchemaVersion int64 = 114

func init() {
	schemaMigrations = append(schemaMigrations, migration{
		version: 114, name: "agent_canvas_mutation_revision_anchors",
		checksum: "sha256:agent-canvas-mutation-revision-anchors-v114-20261203",
		apply:    migrateReplayMutationAnchors,
	})
}

// Existing snapshot columns and records remain intact for old runs and
// rollback. Unknown historical revisions remain zero; they are never guessed.
func migrateReplayMutationAnchors(tx *gorm.DB) error {
	for _, field := range []string{"BeforeRevision", "AfterRevision"} {
		if tx.Migrator().HasColumn(&model.CloudAgentCanvasMutation{}, field) {
			continue
		}
		if err := tx.Migrator().AddColumn(&model.CloudAgentCanvasMutation{}, field); err != nil {
			return err
		}
	}
	return nil
}
