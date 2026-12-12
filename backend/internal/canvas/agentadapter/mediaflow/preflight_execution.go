package mediaflow

import (
	"encoding/json"

	"yingce/backend/internal/model"
)

// RunFromExecution snapshots the owning run plus the in-memory checkpoint.
// Preflight never reads the persisted run body, so the checkpoint must be the
// caller's current staged state.
func RunFromExecution(run *model.CloudAgentExecution, canvasID string, checkpoint json.RawMessage) (Run, error) {
	if run == nil {
		return Run{}, ErrUnavailable
	}
	return Run{
		Identity: Identity{UserID: run.UserID, RunID: run.ID, Revision: run.Revision},
		CanvasID: canvasID, ConversationID: run.ConversationID, Status: run.Status, Checkpoint: checkpoint,
	}, nil
}

// PreflightExecution performs read-only preflight against the current in-memory
// runtime state. It never creates a task, reserves credits or saves the run.
func PreflightExecution(run *model.CloudAgentExecution, runtime *Runtime, canvasID string, checkpoint json.RawMessage, call Call) (json.RawMessage, error) {
	snapshot, err := RunFromExecution(run, canvasID, checkpoint)
	if err != nil {
		return nil, err
	}
	return runtime.Preflight(snapshot, call)
}
