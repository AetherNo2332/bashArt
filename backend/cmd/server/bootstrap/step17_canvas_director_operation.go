package bootstrap

import (
	"encoding/json"

	"yingce/backend/internal/agent/checkpointpatch"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type step17CanvasDirectorHooks struct {
	Snapshot       func(*model.CloudAgentExecution) (json.RawMessage, error)
	Apply          func(*model.CloudAgentExecution, runops.DirectorCommit) error
	canvasForStore func(*repository.Repository) (runops.DirectorCanvas, error)
	BusinessError  func(error) bool
	Wake           func()
}

func newStep17CanvasDirectorOperation(repo *repository.Repository, hooks step17CanvasDirectorHooks) runops.DirectorOperation {
	return runops.NewDirectorOperation(repo, runops.DirectorOperationHooks{
		Snapshot: hooks.Snapshot, Apply: hooks.Apply, CanvasForStore: hooks.canvasForStore,
		BusinessError: hooks.BusinessError, Wake: hooks.Wake,
	})
}

// snapshotDirectorExecution is the director queue's read codec: it must encode
// the same checkpoint cloudAgentSave persists.
func snapshotDirectorExecution(row *model.CloudAgentExecution) (json.RawMessage, error) {
	state, err := cloudAgentDecode(row)
	if err != nil {
		return nil, err
	}
	return json.Marshal(state)
}

func applyDirectorCommit(row *model.CloudAgentExecution, commit runops.DirectorCommit) error {
	state, err := cloudAgentDecode(row)
	if err != nil {
		return err
	}
	return runops.ApplyDirectorCommit(cloudAgentDirectorCommitCodec{row: row, state: &state}, commit)
}

// cloudAgentDirectorCommitCodec binds a director transition to the original
// run transaction; checkpoint encoding remains in the bootstrap codec.
type cloudAgentDirectorCommitCodec struct {
	row   *model.CloudAgentExecution
	state *cloudAgentRuntime
}

func (c cloudAgentDirectorCommitCodec) ApplyDirectorChanges(changes []checkpointpatch.Change) error {
	return cloudAgentApplyCheckpointChanges(c.state, changes)
}
func (c cloudAgentDirectorCommitCodec) SetDirectorWait(phase, kind, id, reason string) {
	c.row.RuntimePhase, c.row.WaitKind, c.row.WaitID, c.row.WaitReason = phase, kind, id, reason
}
func (c cloudAgentDirectorCommitCodec) DirectorEvent(event runops.DirectorEvent) error {
	var payload map[string]any
	if err := json.Unmarshal(event.Payload, &payload); err != nil {
		return err
	}
	c.state.event(c.row.ID, event.Kind, payload)
	return nil
}
func (c cloudAgentDirectorCommitCodec) DirectorToolResult(call canvasruntime.Call, raw json.RawMessage, toolErr error) error {
	var result any
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &result); err != nil {
			return err
		}
	}
	cloudAgentRecordToolResult(c.row, c.state, call, result, toolErr)
	return nil
}
func (c cloudAgentDirectorCommitCodec) SaveDirector() error {
	return cloudAgentSave(c.row, c.state)
}

var _ runops.DirectorCommitPort = cloudAgentDirectorCommitCodec{}
