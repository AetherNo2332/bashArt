package pi

import (
	"time"

	"yingce/backend/internal/agent/runlife"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// ControlPort is the control-plane CAS seam shared by claim and fatal fail.
type ControlPort interface {
	MutateControl(userID, runID string, revision int64, mutate func(*model.CloudAgentExecution) error) error
}

// ClaimPort is the narrow persistence surface for a worker claim. The
// composition root binds the repository, scheduler policy and retirement store;
// the owner keeps the claim rules and never touches a Host.
type ClaimPort interface {
	ControlPort
	AgentSchedulerConfig() (model.AgentSchedulerSetting, error)
	ClaimPiAgentFair(owner string, until time.Time, policy model.AgentSchedulerSetting, userScope string) (*model.CloudAgentExecution, error)
	RetiredExecutionError(*model.CloudAgentExecution) error
	RetirementStore() runlife.RetirementStore
	WorkerRecoveryProtectedWait(model.CloudAgentExecution) (bool, error)
	RecoveryFailure(*model.CloudAgentExecution, string, string) error
}

// ClaimRun claims one fair Pi run. A retired run is stopped and only the stop
// result is returned; exhausted recovery takeover fails the run control-only.
// The caller builds the snapshot from the returned run.
func ClaimRun(port ClaimPort, owner, userScope string) (*model.CloudAgentExecution, error) {
	if owner == "" {
		return nil, kernel.BadAuthRequest("Pi worker ID is required")
	}
	if missingPort(port) {
		return nil, ErrRuntimeUnavailable
	}
	policy, err := port.AgentSchedulerConfig()
	if err != nil {
		return nil, err
	}
	run, err := port.ClaimPiAgentFair(owner, time.Now().UTC().Add(LeaseDuration), policy, userScope)
	if err != nil || run == nil {
		return nil, err
	}
	if port.RetiredExecutionError(run) != nil {
		return nil, runlife.StopRetiredRun(port.RetirementStore(), run)
	}
	protected, err := port.WorkerRecoveryProtectedWait(*run)
	if err != nil {
		return nil, err
	}
	if RecoveryTakeoverExhausted(*run, protected, time.Now()) {
		err = port.MutateControl(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution) error {
			return port.RecoveryFailure(current, "pi_worker_recovery_exhausted", "Pi worker 连续接管仍无进展，本轮已停止，请重试")
		})
		return nil, err
	}
	return run, nil
}
