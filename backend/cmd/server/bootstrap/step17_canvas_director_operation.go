package bootstrap

import (
	"encoding/json"
	"errors"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type step17CanvasDirectorHooks struct {
	Snapshot      func(*model.CloudAgentExecution) (json.RawMessage, error)
	Apply         func(*model.CloudAgentExecution, runops.DirectorCommit) error
	Preview       func(*repository.Repository, string, string, canvasruntime.Call) (*canvasruntime.DirectorPreview, error)
	BusinessError func(error) bool
	Wake          func()
}
type step17CanvasDirectorOperation struct {
	repo  *repository.Repository
	hooks step17CanvasDirectorHooks
}
type step17CanvasDirectorTx struct {
	owner *step17CanvasDirectorOperation
	repo  *repository.Repository
	row   *model.CloudAgentExecution
}

func newStep17CanvasDirectorOperation(repo *repository.Repository, hooks step17CanvasDirectorHooks) runops.DirectorOperation {
	return &step17CanvasDirectorOperation{repo, hooks}
}
func (h *step17CanvasDirectorOperation) snapshot(row *model.CloudAgentExecution) (runops.DirectorRun, error) {
	if h == nil || row == nil || h.hooks.Snapshot == nil {
		return runops.DirectorRun{}, runops.ErrUnavailable
	}
	raw, err := h.hooks.Snapshot(row)
	return runops.DirectorRun{UserID: row.UserID, RunID: row.ID, CanvasID: row.CanvasID, Status: row.Status, Revision: row.Revision, Checkpoint: raw}, err
}
func (h *step17CanvasDirectorOperation) ReadDirectorRun(userID, runID string) (runops.DirectorRun, error) {
	if h == nil || h.repo == nil {
		return runops.DirectorRun{}, runops.ErrUnavailable
	}
	row, err := h.repo.CloudAgent(userID, runID)
	if err != nil {
		return runops.DirectorRun{}, err
	}
	return h.snapshot(row)
}
func (h *step17CanvasDirectorOperation) DirectorResource(userID, resourceID string) runops.PreviewResource {
	if h == nil || h.repo == nil {
		return runops.PreviewResource{}
	}
	row, err := h.repo.ResourceForUser(userID, resourceID)
	if err != nil || row == nil {
		return runops.PreviewResource{}
	}
	return runops.PreviewResource{ID: row.ID, Status: string(row.Status), Size: row.Size, MimeType: row.MimeType}
}
func (h *step17CanvasDirectorOperation) WithDirectorTransaction(run runops.DirectorRun, fn func(runops.DirectorTransaction) error) error {
	if h == nil || h.repo == nil || h.hooks.Apply == nil || h.hooks.Preview == nil || h.hooks.Snapshot == nil || fn == nil {
		return runops.ErrUnavailable
	}
	return h.repo.MutateCloudAgent(run.UserID, run.RunID, run.Revision, func(row *model.CloudAgentExecution, tx *repository.Repository) error {
		return fn(&step17CanvasDirectorTx{h, tx, row})
	})
}
func (h *step17CanvasDirectorOperation) DirectorConflict(err error) bool {
	return errors.Is(err, repository.ErrCreationConflict)
}
func (h *step17CanvasDirectorOperation) DirectorBusinessError(err error) bool {
	return h != nil && h.hooks.BusinessError != nil && h.hooks.BusinessError(err)
}
func (h *step17CanvasDirectorOperation) WakeDirector() {
	if h != nil && h.hooks.Wake != nil {
		h.hooks.Wake()
	}
}
func (tx *step17CanvasDirectorTx) CurrentDirectorRun() (runops.DirectorRun, error) {
	return tx.owner.snapshot(tx.row)
}
func (tx *step17CanvasDirectorTx) DirectorPreview(call canvasruntime.Call) (*canvasruntime.DirectorPreview, error) {
	return tx.owner.hooks.Preview(tx.repo, tx.row.UserID, tx.row.CanvasID, call)
}
func (tx *step17CanvasDirectorTx) CommitDirector(commit runops.DirectorCommit) error {
	return tx.owner.hooks.Apply(tx.row, commit)
}

var _ runops.DirectorOperation = (*step17CanvasDirectorOperation)(nil)
var _ runops.DirectorTransaction = (*step17CanvasDirectorTx)(nil)
