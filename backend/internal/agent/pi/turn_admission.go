package pi

import (
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/kernel"
)

type NoToolTurnFacts struct {
	Status         string
	RecordedTaskID string
	RecordedNudge  string
	ActiveTaskID   string
	PendingCalls   bool
	LastTaskID     string
}

func AdmitNoToolTurn(facts NoToolTurnFacts, taskID string) (*TurnDecision, error) {
	if agentruntime.TerminalStatus(facts.Status) {
		return &TurnDecision{Status: facts.Status}, nil
	}
	if facts.RecordedTaskID == taskID {
		status := facts.Status
		if status == "running" {
			status = "continue"
		}
		return &TurnDecision{Status: status, Nudge: facts.RecordedNudge}, nil
	}
	if facts.ActiveTaskID != "" || facts.PendingCalls || facts.LastTaskID != taskID {
		return nil, kernel.Forbidden("Pi 收尾步骤无效")
	}
	return nil, nil
}

func ValidateNoToolResult(callCount int, disposition string) error {
	if callCount != 0 && disposition == agentruntime.CloudAgentStepDispositionAccept {
		return kernel.Forbidden("Pi 收尾步骤包含工具调用")
	}
	return nil
}

type FailureCommitPort interface {
	RestoreRetry() (FailureRetry, error)
	Facts() FailureFacts
	Recover(FailureRetry, TurnDecision, bool) error
	Fail() error
	Save() error
}

// CommitModelFailure is called inside the host's existing fenced CAS. The host
// applies only the retry ladder's owned fields to its live checkpoint.
func CommitModelFailure(port FailureCommitPort) (TurnDecision, error) {
	if missingPort(port) {
		return TurnDecision{}, ErrRuntimeUnavailable
	}
	retry, err := port.RestoreRetry()
	if err != nil {
		return TurnDecision{}, err
	}
	retry, decision := RecoverModelFailure(retry, port.Facts())
	if err := port.Recover(retry, decision, decision.Reason != "context_overflow"); err != nil {
		return TurnDecision{}, err
	}
	if decision.Status != "continue" {
		if err := port.Fail(); err != nil {
			return TurnDecision{}, err
		}
	}
	return decision, port.Save()
}
