package pi

import (
	"yingce/backend/internal/agent/runlife"
	agentruntime "yingce/backend/internal/agent/runtime"
)

// StepRecoveryPorts binds one output-recovery transition to the host's CAS
// transaction. The recovery planner stays in runlife/runtime; this owner only
// fixes the apply-then-save order.
type StepRecoveryPorts struct {
	Mutate   func(func() error) error
	Recovery runlife.RecoveryPorts
	Save     func() error
	// IgnoreApplyError preserves the empty-output path, which saves the
	// unchanged checkpoint even when the recovery planner rejects the request.
	IgnoreApplyError bool
}

// CorrectStepOutput applies one recovery request inside the caller's run
// mutation and saves the host checkpoint before the mutation returns.
func CorrectStepOutput(runID string, request agentruntime.RecoveryRequest, p StepRecoveryPorts) error {
	if p.Mutate == nil || p.Save == nil {
		return ErrRuntimeUnavailable
	}
	return p.Mutate(func() error {
		if err := runlife.ApplyOutputRecovery(runID, p.Recovery, request); err != nil && !p.IgnoreApplyError {
			return err
		}
		return p.Save()
	})
}
