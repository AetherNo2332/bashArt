package pi

import agentruntime "yingce/backend/internal/agent/runtime"

// CompletionPort is bound to the existing run CAS. Each effect updates the
// caller's live checkpoint; no state snapshot is replaced by this owner.
type CompletionPort interface {
	RecordStop() error
	Retry() (TurnDecision, error)
	FailStop() (TurnDecision, error)
	AppendAssistant() (agentruntime.CompletionBlock, error)
	Observe() error
	Complete() error
	BudgetExhausted() bool
	Attempt() int
	NoteBlocked(string) (int, bool)
	FailBlocked(agentruntime.CompletionBlock) error
	Nudge(agentruntime.CompletionBlock) (string, error)
	Save() error
}

func CompleteNoToolTurn(port CompletionPort, disposition string) (TurnDecision, error) {
	if missingPort(port) {
		return TurnDecision{}, ErrRuntimeUnavailable
	}
	if err := port.RecordStop(); err != nil {
		return TurnDecision{}, err
	}
	switch disposition {
	case agentruntime.CloudAgentStepDispositionRetry:
		return port.Retry()
	case agentruntime.CloudAgentStepDispositionFail:
		return port.FailStop()
	}
	completion, err := port.AppendAssistant()
	if err != nil {
		return TurnDecision{}, err
	}
	if err := port.Observe(); err != nil {
		return TurnDecision{}, err
	}
	if completion.Final {
		if err := port.Complete(); err != nil {
			return TurnDecision{}, err
		}
		return TurnDecision{Status: "completed"}, port.Save()
	}
	if port.BudgetExhausted() {
		completion.Attempt = port.Attempt()
		return TurnDecision{Status: "failed"}, port.FailBlocked(completion)
	}
	attempt, exhausted := port.NoteBlocked(completion.Fingerprint)
	completion.Attempt = attempt
	if exhausted {
		return TurnDecision{Status: "failed"}, port.FailBlocked(completion)
	}
	nudge, err := port.Nudge(completion)
	if err != nil {
		return TurnDecision{}, err
	}
	return TurnDecision{Status: "continue", Nudge: nudge}, port.Save()
}
