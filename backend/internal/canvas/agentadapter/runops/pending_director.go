package runops

import (
	"encoding/json"

	"yingce/backend/internal/repository"
)

// PendingDirectorRuns projects queued director previews without exposing the
// storage row type to the runtime.
func PendingDirectorRuns(repo *repository.Repository, userID string, limit int) ([]PendingDirectorRun, error) {
	if repo == nil {
		return nil, ErrUnavailable
	}
	rows, err := repo.PendingDirectorPreviewRuns(userID, limit)
	if err != nil {
		return nil, err
	}
	out := make([]PendingDirectorRun, 0, len(rows))
	for _, row := range rows {
		out = append(out, PendingDirectorRun{ID: row.ID, ConversationID: row.ConversationID, CanvasID: row.CanvasID, Title: row.Title, ScopeType: row.ScopeType, AgentDefinitionID: row.AgentDefinitionID, Status: row.Status, WaitKind: row.WaitKind, WaitID: row.WaitID, Checkpoint: json.RawMessage(row.StateJSON)})
	}
	return out, nil
}
