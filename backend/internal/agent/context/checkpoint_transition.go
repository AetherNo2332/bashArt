package context

import "yingce/backend/internal/generation"

// CheckpointTransition describes only owned context fields. The host applies it
// to the current CAS row and retains canonical messages selected by TailIndex.
type CheckpointTransition struct {
	Checkpoint     Checkpoint
	History        []generation.TextMessage
	NativeTail     bool
	TailIndex      int
	Status         string
	CountIncrement int
	Resume         bool
	RetainedTurns  int
	DroppedTurns   int
}
type CheckpointTransitionFacts struct {
	Checkpoint     Checkpoint
	Mode           string
	Messages       []HistoryMessage
	CurrentStatus  string
	KeepTerminal   bool
	Pending        bool
	Resume         bool
	PiOperationID  string
	FirstKeptIndex int
}

func PlanCheckpoint(facts CheckpointTransitionFacts) (CheckpointTransition, error) {
	checkpoint := BoundCheckpoint(facts.Checkpoint)
	if facts.Mode == "pi-native" {
		checkpoint.HistorySummary = facts.Checkpoint.HistorySummary
	}
	recent := CompleteTurnTail(facts.Messages, KeepContextPairs)
	native := facts.Pending && facts.PiOperationID != "" && facts.FirstKeptIndex >= 0 && facts.FirstKeptIndex <= len(facts.Messages)
	if native {
		recent = nil
		for _, message := range facts.Messages[facts.FirstKeptIndex:] {
			recent = append(recent, generation.TextMessage{Role: message.Role, Content: message.Content})
		}
	}
	history, err := CheckpointHistory(checkpoint, recent)
	if err != nil {
		return CheckpointTransition{}, err
	}
	status := facts.CurrentStatus
	resume := facts.Pending && facts.Resume
	increment := 0
	if resume {
		increment = 1
		if status != "cancelled" && status != "failed" {
			status = "running"
		}
	} else if !facts.KeepTerminal {
		status = "completed"
	}
	retained := RetainedTurnCount(recent)
	return CheckpointTransition{Checkpoint: checkpoint, History: history, NativeTail: native, TailIndex: facts.FirstKeptIndex, Status: status, CountIncrement: increment, Resume: resume, RetainedTurns: retained, DroppedTurns: max(0, ConversationTurnCount(facts.Messages)-retained)}, nil
}
