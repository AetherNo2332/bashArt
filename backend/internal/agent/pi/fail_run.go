package pi

import (
	"log"
	"strings"

	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// FailPort is the persistence seam for a fatal worker failure. The owner keeps
// the terminal fallback, control-only CAS and detach order.
type FailPort interface {
	LeasePort
	ControlPort
	FatalEvent(*model.CloudAgentExecution, string) error
	DetachGenerationBatch(userID, runID string) error
}

// FailRun fails a leased Pi run when the worker cannot continue. Terminal runs
// stay untouched. The control-only mutation records the reason and the fatal
// event; generation detach runs after the CAS and only logs failures.
func FailRun(port FailPort, userID, runID, owner, reason string) error {
	if missingPort(port) {
		return ErrRuntimeUnavailable
	}
	run, err := LeasedRun(port, userID, runID, owner, false)
	if err != nil {
		var terminal bool
		run, terminal = TerminalRunAfterLeaseFailure(port, userID, runID, owner)
		if !terminal {
			return err
		}
	}
	if agentruntime.TerminalStatus(run.Status) {
		return nil
	}
	message := kernel.TruncateRunes(strings.TrimSpace(reason), 300)
	if message == "" {
		message = "Pi worker 无法继续本轮（未提供原因）"
	}
	err = port.MutateControl(userID, runID, run.Revision, func(current *model.CloudAgentExecution) error {
		current.Status = "failed"
		current.FailureMessage = message
		current.CleanupPending = true
		return port.FatalEvent(current, message)
	})
	if err != nil {
		return err
	}
	if detachErr := port.DetachGenerationBatch(userID, runID); detachErr != nil {
		log.Printf("[cloud-agent] detach generation batch for failed run %s: %v", runID, detachErr)
	}
	return nil
}
