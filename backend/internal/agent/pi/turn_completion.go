package pi

import agentruntime "yingce/backend/internal/agent/runtime"

// CompletionPort is bound to the existing run CAS. Each effect updates the
// caller's live checkpoint; no state snapshot is replaced by this owner.
// Function fields keep the port narrow without a large receiver.
type CompletionPort struct {
	RecordStop      func() error
	Retry           func() (TurnDecision, error)
	FailStop        func() (TurnDecision, error)
	AppendAssistant func() (agentruntime.CompletionBlock, error)
	Observe         func() error
	Complete        func() error
	BudgetExhausted func() bool
	Attempt         func() int
	NoteBlocked     func(string) (int, bool)
	FailBlocked     func(agentruntime.CompletionBlock) error
	Nudge           func(agentruntime.CompletionBlock) (string, error)
	Save            func() error
}

func missingCompletionPort(port CompletionPort) bool {
	return port.RecordStop == nil || port.Retry == nil || port.FailStop == nil ||
		port.AppendAssistant == nil || port.Observe == nil || port.Complete == nil ||
		port.BudgetExhausted == nil || port.Attempt == nil || port.NoteBlocked == nil ||
		port.FailBlocked == nil || port.Nudge == nil || port.Save == nil
}

func CompleteNoToolTurn(port CompletionPort, disposition string) (TurnDecision, error) {
	if missingCompletionPort(port) {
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
