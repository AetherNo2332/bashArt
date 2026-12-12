package stream

import (
	"yingce/backend/internal/agent/runlife"
	agentruntime "yingce/backend/internal/agent/runtime"
)

// CorrectOutput applies a correction to the checkpoint owned by the caller.
// The empty-output path may still save the checkpoint after an apply error.
func CorrectOutput(runID string, ports runlife.RecoveryPorts, request agentruntime.RecoveryRequest) error {
	err := runlife.ApplyOutputRecovery(runID, ports, request)
	if request.Kind == agentruntime.RecoveryEmptyOutput {
		return nil
	}
	return err
}
