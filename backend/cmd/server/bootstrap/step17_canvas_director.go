package bootstrap

import (
	"encoding/json"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/repository"
)

type step17CanvasDirectorReader struct{ repo *repository.Repository }

var _ runops.PendingDirectorReader = step17CanvasDirectorReader{}

func (h step17CanvasDirectorReader) PendingDirectorRuns(userID string, limit int) ([]runops.PendingDirectorRun, error) {
	if h.repo == nil {
		return nil, runops.ErrUnavailable
	}
	rows, err := h.repo.PendingDirectorPreviewRuns(userID, limit)
	if err != nil {
		return nil, err
	}
	out := make([]runops.PendingDirectorRun, 0, len(rows))
	for _, row := range rows {
		out = append(out, runops.PendingDirectorRun{ID: row.ID, ConversationID: row.ConversationID, CanvasID: row.CanvasID, Title: row.Title, ScopeType: row.ScopeType, AgentDefinitionID: row.AgentDefinitionID, Status: row.Status, WaitKind: row.WaitKind, WaitID: row.WaitID, Checkpoint: json.RawMessage(row.StateJSON)})
	}
	return out, nil
}
