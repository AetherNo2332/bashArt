package store

import (
	"errors"
	"time"

	"gorm.io/gorm"

	"yingce/backend/internal/agent/pi"
	"yingce/backend/internal/agent/runlife"
	runliestore "yingce/backend/internal/agent/runlife/store"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// SchedulerPolicy is the narrow scheduler config surface used by claims.
type SchedulerPolicy interface {
	AgentSchedulerConfig() (model.AgentSchedulerSetting, error)
}

// LeaseStore binds Pi claim, lease and fatal-fail rules to repository
// persistence. It holds no Host: retired checks, failure events, detach and
// conflict classification stay injectable composition-root callbacks.
type LeaseStore struct {
	Repo         *repository.Repository
	Scheduler    SchedulerPolicy
	Retirement   runlife.RetirementStore
	Control      runliestore.ControlMutator
	Retired      func(*model.CloudAgentExecution) error
	FailRecovery func(*model.CloudAgentExecution, string, string) error
	FailFatal    func(*model.CloudAgentExecution, string) error
	Detach       func(userID, runID string) error
	Conflict     func(error) bool
}

var _ pi.LeasePort = LeaseStore{}
var _ pi.ClaimPort = LeaseStore{}
var _ pi.FailPort = LeaseStore{}

func (s LeaseStore) Read(userID, runID string, hydrate bool) (*model.CloudAgentExecution, error) {
	if s.Repo == nil {
		return nil, pi.ErrRuntimeUnavailable
	}
	if hydrate {
		return s.Repo.CloudAgent(userID, runID)
	}
	return s.Repo.CloudAgentControlRow(userID, runID)
}

func (s LeaseStore) Missing(err error) bool { return errors.Is(err, gorm.ErrRecordNotFound) }

// CheckRetired stops a retired run and returns the retired error after a
// successful stop; a stop failure wins because the run is still not terminal.
func (s LeaseStore) CheckRetired(run *model.CloudAgentExecution) error {
	if err := s.RetiredExecutionError(run); err != nil {
		if stopErr := runlife.StopRetiredRun(s.Retirement, run); stopErr != nil {
			return stopErr
		}
		return err
	}
	return nil
}

func (s LeaseStore) Lease(userID, id string) (*model.CloudAgentPiSession, error) {
	if s.Repo == nil {
		return nil, pi.ErrRuntimeUnavailable
	}
	return s.Repo.CloudAgentPiLease(userID, id)
}

func (s LeaseStore) Session(userID, id string) (*model.CloudAgentPiSession, error) {
	if s.Repo == nil {
		return nil, pi.ErrRuntimeUnavailable
	}
	session, _, err := s.Repo.CloudAgentPiSession(userID, id)
	return session, err
}

func (s LeaseStore) Renew(userID, runID, worker string, epoch int64, expiry time.Time) (bool, error) {
	if s.Repo == nil {
		return false, pi.ErrRuntimeUnavailable
	}
	return s.Repo.RenewPiAgentLease(userID, runID, worker, epoch, expiry)
}

func (s LeaseStore) AgentSchedulerConfig() (model.AgentSchedulerSetting, error) {
	if s.Scheduler == nil {
		return model.AgentSchedulerSetting{}, pi.ErrRuntimeUnavailable
	}
	return s.Scheduler.AgentSchedulerConfig()
}

func (s LeaseStore) ClaimPiAgentFair(owner string, until time.Time, policy model.AgentSchedulerSetting, userScope string) (*model.CloudAgentExecution, error) {
	if s.Repo == nil {
		return nil, pi.ErrRuntimeUnavailable
	}
	return s.Repo.ClaimPiAgentFair(owner, until, policy, userScope)
}

func (s LeaseStore) RetiredExecutionError(run *model.CloudAgentExecution) error {
	if s.Retired == nil {
		return nil
	}
	return s.Retired(run)
}

func (s LeaseStore) RetirementStore() runlife.RetirementStore { return s.Retirement }

func (s LeaseStore) WorkerRecoveryProtectedWait(run model.CloudAgentExecution) (bool, error) {
	if s.Repo == nil {
		return false, pi.ErrRuntimeUnavailable
	}
	return s.Repo.WorkerRecoveryProtectedWait(run)
}

func (s LeaseStore) MutateControl(userID, runID string, revision int64, mutate func(*model.CloudAgentExecution) error) error {
	return s.Control.MutateControl(userID, runID, revision, mutate)
}

func (s LeaseStore) RecoveryFailure(run *model.CloudAgentExecution, reason, message string) error {
	if s.FailRecovery == nil {
		return pi.ErrRuntimeUnavailable
	}
	return s.FailRecovery(run, reason, message)
}

func (s LeaseStore) FatalEvent(run *model.CloudAgentExecution, message string) error {
	if s.FailFatal == nil {
		return pi.ErrRuntimeUnavailable
	}
	return s.FailFatal(run, message)
}

func (s LeaseStore) DetachGenerationBatch(userID, runID string) error {
	if s.Detach == nil {
		return pi.ErrRuntimeUnavailable
	}
	return s.Detach(userID, runID)
}
