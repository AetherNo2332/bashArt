package runops

import (
	"encoding/json"
	"errors"

	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// DirectorOperationHooks are the checkpoint codec and canvas preview authorities
// owned by the composition root. The host only binds them to the run row.
type DirectorOperationHooks struct {
	Snapshot       func(*model.CloudAgentExecution) (json.RawMessage, error)
	Apply          func(*model.CloudAgentExecution, DirectorCommit) error
	CanvasForStore func(*repository.Repository) (DirectorCanvas, error)
	BusinessError  func(error) bool
	Wake           func()
}

type directorOperationHost struct {
	repo  *repository.Repository
	hooks DirectorOperationHooks
}

type directorTransactionHost struct {
	owner *directorOperationHost
	repo  *repository.Repository
	row   *model.CloudAgentExecution
}

func NewDirectorOperation(repo *repository.Repository, hooks DirectorOperationHooks) DirectorOperation {
	return &directorOperationHost{repo: repo, hooks: hooks}
}

func (h *directorOperationHost) snapshot(row *model.CloudAgentExecution) (DirectorRun, error) {
	if h == nil || row == nil || h.hooks.Snapshot == nil {
		return DirectorRun{}, ErrUnavailable
	}
	raw, err := h.hooks.Snapshot(row)
	return DirectorRun{UserID: row.UserID, RunID: row.ID, CanvasID: row.CanvasID, Status: row.Status, Revision: row.Revision, Checkpoint: raw}, err
}

func (h *directorOperationHost) ReadDirectorRun(userID, runID string) (DirectorRun, error) {
	if h == nil || h.repo == nil {
		return DirectorRun{}, ErrUnavailable
	}
	row, err := h.repo.CloudAgent(userID, runID)
	if err != nil {
		return DirectorRun{}, err
	}
	return h.snapshot(row)
}

func (h *directorOperationHost) DirectorResource(userID, resourceID string) PreviewResource {
	if h == nil || h.repo == nil {
		return PreviewResource{}
	}
	row, err := h.repo.ResourceForUser(userID, resourceID)
	if err != nil || row == nil {
		return PreviewResource{}
	}
	return PreviewResource{ID: row.ID, Status: string(row.Status), Size: row.Size, MimeType: row.MimeType}
}

func (h *directorOperationHost) WithDirectorTransaction(run DirectorRun, fn func(DirectorTransaction) error) error {
	if h == nil || h.repo == nil || h.hooks.Apply == nil || h.hooks.CanvasForStore == nil || h.hooks.Snapshot == nil || fn == nil {
		return ErrUnavailable
	}
	return h.repo.MutateCloudAgent(run.UserID, run.RunID, run.Revision, func(row *model.CloudAgentExecution, tx *repository.Repository) error {
		return fn(&directorTransactionHost{h, tx, row})
	})
}

func (h *directorOperationHost) DirectorConflict(err error) bool {
	return errors.Is(err, repository.ErrCreationConflict)
}

func (h *directorOperationHost) DirectorBusinessError(err error) bool {
	return h != nil && h.hooks.BusinessError != nil && h.hooks.BusinessError(err)
}

func (h *directorOperationHost) WakeDirector() {
	if h != nil && h.hooks.Wake != nil {
		h.hooks.Wake()
	}
}

func (tx *directorTransactionHost) CurrentDirectorRun() (DirectorRun, error) {
	return tx.owner.snapshot(tx.row)
}

func (tx *directorTransactionHost) DirectorPreview(call canvasruntime.Call) (*canvasruntime.DirectorPreview, error) {
	owner, err := tx.owner.hooks.CanvasForStore(tx.repo)
	if err != nil {
		return nil, err
	}
	if owner == nil {
		return nil, ErrUnavailable
	}
	return owner.Preview(tx.row.UserID, tx.row.CanvasID, call)
}

func (tx *directorTransactionHost) CommitDirector(commit DirectorCommit) error {
	return tx.owner.hooks.Apply(tx.row, commit)
}

var _ DirectorOperation = (*directorOperationHost)(nil)
var _ DirectorTransaction = (*directorTransactionHost)(nil)
