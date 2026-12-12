package runlife

import (
	"encoding/json"
	agentruntime "yingce/backend/internal/agent/runtime"
)

// RecoveryPorts adapts the caller's single checkpoint to the pure recovery
// planner. Runtime messages and event maps stay in the composition root.
type RecoveryPorts struct {
	State           agentruntime.RecoveryState
	Adopt           func(agentruntime.RecoveryState)
	ClearActiveTask func()
	ClearCalls      func()
	Context         func(agentruntime.RecoveryContext)
	Event           func(runID, kind string, payload json.RawMessage)
}

func ApplyOutputRecovery(runID string, p RecoveryPorts, request agentruntime.RecoveryRequest) error {
	if p.Adopt == nil || p.Event == nil {
		return ErrUnavailable
	}
	transition, err := agentruntime.PlanOutputRecovery(p.State, request)
	if err != nil {
		return err
	}
	p.Adopt(transition.Next)
	if transition.ClearActiveTask && p.ClearActiveTask != nil {
		p.ClearActiveTask()
	}
	if transition.ClearCalls && p.ClearCalls != nil {
		p.ClearCalls()
	}
	if transition.Context != nil && p.Context != nil {
		p.Context(*transition.Context)
	}
	if transition.Event != nil && runID != "" {
		p.Event(runID, transition.Event.Kind, transition.Event.Payload)
	}
	return nil
}

// RestoreRecoveredStep restores only switches saved by truncated-output recovery.
func RestoreRecoveredStep(p RecoveryPorts) {
	if p.Adopt == nil {
		return
	}
	p.Adopt(agentruntime.AcceptRecoveredStep(p.State))
}

func EscalateTruncatedStep(runID string, p RecoveryPorts) error {
	return ApplyOutputRecovery(runID, p, agentruntime.RecoveryRequest{Kind: agentruntime.RecoveryTruncatedStep})
}
