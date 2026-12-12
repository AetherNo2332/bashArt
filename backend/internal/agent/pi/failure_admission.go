package pi

import (
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/kernel"
)

type FailureAdmission struct {
	Status          string
	ActiveTaskID    string
	FailureTaskID   string
	FailureNudge    string
	FailureMessage  string
	TaskID          string
	TaskStatus      string
	TaskError       string
	ContextOverflow bool
}

// AdmitFailure preserves replay before terminal checks. A prior recovered
// failure remains replayable even after its active task was cleared.
func AdmitFailure(facts FailureAdmission) (*TurnDecision, error) {
	if facts.TaskStatus == "succeeded" {
		return nil, kernel.Forbidden("模型任务与当前 Pi 步骤不匹配")
	}
	if facts.FailureTaskID == facts.TaskID {
		status := facts.Status
		if !agentruntime.TerminalStatus(status) {
			status = "continue"
		}
		decision := &TurnDecision{Status: status, Nudge: facts.FailureNudge}
		if status == "continue" && facts.ContextOverflow {
			decision.Reason = "context_overflow"
		}
		return decision, nil
	}
	return admitUnrecordedFailure(facts)
}

func admitUnrecordedFailure(facts FailureAdmission) (*TurnDecision, error) {
	if facts.Status == "failed" {
		if facts.ActiveTaskID == "" || (facts.ActiveTaskID == facts.TaskID && SameFailure(facts.FailureMessage, facts.TaskError)) {
			return &TurnDecision{Status: facts.Status}, nil
		}
		return nil, kernel.Forbidden("模型任务与当前 Pi 步骤不匹配")
	}
	if agentruntime.TerminalStatus(facts.Status) {
		return &TurnDecision{Status: facts.Status}, nil
	}
	if facts.ActiveTaskID != facts.TaskID {
		return nil, kernel.Forbidden("模型任务与当前 Pi 步骤不匹配")
	}
	if facts.TaskStatus == "queued" || facts.TaskStatus == "running" {
		return nil, kernel.BadAuthRequest("模型任务没有失败")
	}
	return nil, nil
}
