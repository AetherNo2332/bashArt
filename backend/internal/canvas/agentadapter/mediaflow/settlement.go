package mediaflow

import "yingce/backend/internal/model"

// SettlementSource is the caller's single checkpoint codec plus the run-row
// reload authority. Snapshot is only called for a run with pending generations
// and a configured media runtime.
type SettlementSource interface {
	Pending(*model.CloudAgentExecution) (bool, error)
	Snapshot(*model.CloudAgentExecution) (Run, error)
	Reload(userID, runID string) (*model.CloudAgentExecution, error)
}

// Settlement owns the asynchronous generation completion pass. It never holds
// the checkpoint shape or the repository; the caller keeps row CAS and billing
// authority.
type Settlement struct {
	Runtime  *Runtime
	Source   SettlementSource
	Conflict func(error) bool
}

func (s Settlement) Settle(run *model.CloudAgentExecution) (bool, error) {
	if run == nil {
		return false, ErrUnavailable
	}
	if s.Source == nil {
		return false, ErrUnavailable
	}
	pending, err := s.Source.Pending(run)
	if err != nil || !pending {
		return false, err
	}
	if s.Runtime == nil {
		return false, ErrUnavailable
	}
	snapshot, err := s.Source.Snapshot(run)
	if err != nil {
		return false, err
	}
	return s.Runtime.SettlePending(snapshot)
}

// SettleAndReload returns the refreshed row only after a committed settlement.
// A concurrent CAS conflict is a silent no-op, matching the existing caller.
func (s Settlement) SettleAndReload(run *model.CloudAgentExecution) (*model.CloudAgentExecution, error) {
	changed, err := s.Settle(run)
	if err != nil && s.Conflict != nil && s.Conflict(err) {
		return nil, nil
	}
	if err != nil || !changed {
		return nil, err
	}
	if s.Source == nil {
		return nil, ErrUnavailable
	}
	return s.Source.Reload(run.UserID, run.ID)
}

// SettleAll applies the watchdog's bounded global settlement pass.
func (s Settlement) SettleAll(limit int) (int, error) {
	if s.Runtime == nil {
		return 0, ErrUnavailable
	}
	return s.Runtime.SettleAllPending(limit)
}
