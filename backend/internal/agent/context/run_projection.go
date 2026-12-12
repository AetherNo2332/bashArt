package context

import "encoding/json"

// ProjectRunMessages verifies frozen source contents and assembles them around
// the original protocol messages without dropping tool or provider fields.
func ProjectRunMessages(messages []json.RawMessage, contents map[string]string) ([]json.RawMessage, error) {
	steps, err := ProjectRunMessageSteps(messages, contents)
	if err != nil {
		return nil, err
	}
	return assembleProjectedMessages(messages, steps)
}

// ProjectRunMessageSteps retains source positions so callers preserve concrete
// in-process values in messages which do not change.
func ProjectRunMessageSteps(messages []json.RawMessage, contents map[string]string) ([]RunContextStep, error) {
	projected, err := ProjectMessages(messages)
	if err != nil {
		return nil, err
	}
	facts := make([]RunContextMessage, 0, len(projected))
	for _, message := range projected {
		history := message.History
		facts = append(facts, RunContextMessage{Source: history.Source, Role: history.Role, Content: history.Content})
	}
	if err := VerifyRunContext(facts, contents); err != nil {
		return nil, err
	}
	return AssembleRunContext(facts, contents), nil
}

func assembleProjectedMessages(messages []json.RawMessage, steps []RunContextStep) ([]json.RawMessage, error) {
	result := make([]json.RawMessage, 0, len(steps))
	for _, step := range steps {
		if step.OriginalIndex >= 0 {
			result = append(result, append(json.RawMessage(nil), messages[step.OriginalIndex]...))
			continue
		}
		raw, err := json.Marshal(struct {
			Role    string `json:"role"`
			Content string `json:"content"`
			Source  string `json:"agentContextSource"`
		}{"user", step.Content, step.Source})
		if err != nil {
			return nil, err
		}
		result = append(result, raw)
	}
	return result, nil
}

type CompactionProjection struct {
	Request CompactionRequest
	Event   ContextEvent
	Needed  bool
}

// ProjectCompaction derives message and byte facts from one canonical source so
// threshold decisions and the requested event cannot describe different input.
func ProjectCompaction(facts CompactionFacts, messages []json.RawMessage) (CompactionProjection, error) {
	projected, err := ProjectMessages(messages)
	if err != nil {
		return CompactionProjection{}, err
	}
	raw, err := json.Marshal(messages)
	if err != nil {
		return CompactionProjection{}, err
	}
	facts.Messages = projectedHistory(projected)
	facts.SourceBytes = len(raw)
	request, payload, needed := PlanCompaction(facts)
	return CompactionProjection{Request: request, Event: ContextEvent{Type: "context_compaction_requested", Payload: payload}, Needed: needed}, nil
}
