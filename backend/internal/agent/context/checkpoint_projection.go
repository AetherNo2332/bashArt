package context

import (
	"encoding/json"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
)

type CheckpointProjectionFacts struct {
	Transition CheckpointTransitionFacts
	Messages   []json.RawMessage
	Reason     string
}

// CheckpointProjection contains context-owned updates only. Applying it also
// clears skill reads, active task/draft, pending compaction and the token anchor.
// Persistence and those foreign field assignments remain with the caller.
type CheckpointProjection struct {
	Transition             CheckpointTransition
	Messages               []json.RawMessage
	TextHistory            []generation.TextMessage
	HistoryIncludesCurrent bool
	Events                 []ContextEvent
}

type transitionSize struct {
	SourceBytes     int `json:"sourceBytes"`
	EstimatedTokens int `json:"estimatedTokens"`
	HistoryMessages int `json:"historyMessages"`
	Turns           int `json:"turns"`
}

func messageSize(messages []json.RawMessage, count, turns int) (transitionSize, error) {
	raw, err := json.Marshal(messages)
	return transitionSize{len(raw), EstimateTokens(raw), count, turns}, err
}

// ProjectCheckpoint performs the complete semantic context transition while
// preserving the exact native tail. No run, storage or business DTO crosses it.
func ProjectCheckpoint(facts CheckpointProjectionFacts) (CheckpointProjection, error) {
	projected, err := ProjectMessages(facts.Messages)
	if err != nil {
		return CheckpointProjection{}, err
	}
	facts.Transition.Messages = projectedHistory(projected)
	transition, err := PlanCheckpoint(facts.Transition)
	if err != nil {
		return CheckpointProjection{}, err
	}
	messages, err := encodeTextMessages(transition.History, true)
	if err != nil {
		return CheckpointProjection{}, err
	}
	afterMessages, err := encodeTextMessages(transition.History, false)
	if err != nil {
		return CheckpointProjection{}, err
	}
	if transition.NativeTail {
		messages = append(messages[:2:2], facts.Messages[transition.TailIndex:]...)
		afterMessages = messages
	}
	before, err := messageSize(facts.Messages, len(facts.Messages), ConversationTurnCount(facts.Transition.Messages))
	if err != nil {
		return CheckpointProjection{}, err
	}
	after, err := messageSize(afterMessages, len(transition.History), transition.RetainedTurns)
	if err != nil {
		return CheckpointProjection{}, err
	}
	events, err := checkpointEvents(facts, transition, before, after)
	if err != nil {
		return CheckpointProjection{}, err
	}
	return CheckpointProjection{Transition: transition, Messages: messages, TextHistory: transition.History, HistoryIncludesCurrent: true, Events: events}, nil
}

func checkpointEvents(facts CheckpointProjectionFacts, transition CheckpointTransition, before, after transitionSize) ([]ContextEvent, error) {
	changed, err := json.Marshal(struct {
		Kind   string         `json:"kind"`
		Reason string         `json:"reason"`
		Before transitionSize `json:"before"`
		After  transitionSize `json:"after"`
	}{"semantic_compaction", kernel.FirstNonEmpty(facts.Reason, "semantic_compaction"), before, after})
	if err != nil {
		return nil, err
	}
	compacted, err := json.Marshal(struct {
		Mode               string `json:"mode"`
		Resume             bool   `json:"resume"`
		CompactedTurnCount int    `json:"compactedTurnCount"`
		HistoryMessages    int    `json:"historyMessages"`
		DroppedTurns       int    `json:"droppedTurns"`
		Reason             string `json:"reason,omitempty"`
	}{facts.Transition.Mode, transition.Resume, transition.Checkpoint.CompactedTurnCount, len(transition.History), transition.DroppedTurns, facts.Reason})
	if err != nil {
		return nil, err
	}
	return []ContextEvent{{Type: "context_transition", Payload: changed}, {Type: "context_compacted", Payload: compacted}}, nil
}

// FallbackFromEvents filters durable execution facts before building a fallback
// checkpoint. A pending compaction's turn count overrides a previous checkpoint.
func FallbackFromEvents(facts FallbackFacts, events []EventFact, pendingTurns *int) (Checkpoint, error) {
	filtered, err := CompactionEventFacts(events)
	if err != nil {
		return Checkpoint{}, err
	}
	facts.Events = filtered
	if pendingTurns != nil {
		facts.Turns = *pendingTurns
	}
	checkpoint := FallbackCheckpoint(facts)
	if pendingTurns != nil {
		checkpoint.CompactedTurnCount = *pendingTurns
	}
	return checkpoint, nil
}
