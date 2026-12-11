package store

import (
	"errors"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

var errTimeoutReceiptExists = errors.New("tool receipt already exists")

// TimeoutReceipt writes the missing receipt for one timed-out tool call. The
// eligibility checks and the caller's checkpoint transaction are unchanged; a
// duplicate receipt still aborts the CAS without surfacing an error.
type TimeoutReceipt[T any] struct {
	Repo         *repository.Repository
	UserID       string
	RunID        string
	Decode       func(*model.CloudAgentExecution) (T, error)
	RunEligible  func(string) bool
	CallEligible func(*T) bool
	Record       func(*model.CloudAgentExecution, *T)
	Save         func(*model.CloudAgentExecution, *T) error
}

func (r TimeoutReceipt[T]) Write(op *model.AgentToolOperation) bool {
	if r.Repo == nil || r.Decode == nil || r.RunEligible == nil || r.CallEligible == nil || r.Record == nil || r.Save == nil || op == nil {
		return false
	}
	run, err := r.Repo.CloudAgent(r.UserID, r.RunID)
	if err != nil || !r.RunEligible(run.Status) {
		return false
	}
	written := false
	_ = r.Repo.MutateCloudAgent(r.UserID, r.RunID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		state, err := r.Decode(current)
		if err != nil {
			return err
		}
		if !r.CallEligible(&state) {
			return errTimeoutReceiptExists
		}
		r.Record(current, &state)
		if err := r.Save(current, &state); err != nil {
			return err
		}
		written = true
		return nil
	})
	return written
}
