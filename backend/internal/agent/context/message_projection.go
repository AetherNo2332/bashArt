package context

import (
	"encoding/json"
	"fmt"

	"yingce/backend/internal/generation"
)

// MessageProjection retains the original protocol value alongside the scalar
// history view. Tool calls, multimodal content and provider fields stay opaque.
type MessageProjection struct {
	Raw     json.RawMessage
	History HistoryMessage
}

func ProjectMessages(messages []json.RawMessage) ([]MessageProjection, error) {
	result := make([]MessageProjection, 0, len(messages))
	for index, raw := range messages {
		var fields struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
			Source  string          `json:"agentContextSource"`
			Calls   json.RawMessage `json:"tool_calls"`
		}
		if err := json.Unmarshal(raw, &fields); err != nil {
			return nil, fmt.Errorf("decode context message %d: %w", index, err)
		}
		var content string
		valid := len(fields.Content) > 0 && string(fields.Content) != "null" && json.Unmarshal(fields.Content, &content) == nil
		result = append(result, MessageProjection{Raw: append(json.RawMessage(nil), raw...), History: HistoryMessage{
			Role: fields.Role, Content: content, ContentValid: valid, Source: fields.Source,
			Transient: IsTransientSource(fields.Source), HasToolCalls: len(fields.Calls) > 0,
		}})
	}
	return result, nil
}

func projectedHistory(messages []MessageProjection) []HistoryMessage {
	history := make([]HistoryMessage, 0, len(messages))
	for _, message := range messages {
		history = append(history, message.History)
	}
	return history
}

func encodeTextMessages(messages []generation.TextMessage, sources bool) ([]json.RawMessage, error) {
	result := make([]json.RawMessage, 0, len(messages))
	for _, message := range messages {
		if !sources {
			message.AgentContextSource = ""
		}
		raw, err := json.Marshal(message)
		if err != nil {
			return nil, err
		}
		result = append(result, raw)
	}
	return result, nil
}

// ContextEvent is an effect to append in the same transaction as its state.
type ContextEvent struct {
	Type    string
	Payload json.RawMessage
}
