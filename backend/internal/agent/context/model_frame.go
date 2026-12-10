package context

import (
	"encoding/json"

	agentbudget "yingce/backend/internal/agent/budget"
)

// ModelFrameInput is the protocol envelope after the tool owner has selected
// disclosure and plan state. Unknown envelope and message fields are preserved.
type ModelFrameInput struct {
	Envelope       json.RawMessage
	TaskFrame      TaskFrameFacts
	MaxInputTokens int
}

type ModelFrameResult struct {
	Envelope json.RawMessage
	Frame    TaskFrame
	Messages []ModelFrameMessage
}

// ModelFrameMessage identifies retained input messages without decoding their
// in-process values. Inserted messages have OriginalIndex -1.
type ModelFrameMessage struct {
	OriginalIndex int
	Inserted      json.RawMessage
}

type modelFrameFit struct {
	envelope map[string]json.RawMessage
	messages []json.RawMessage
	roles    []string
	indices  []int
}

func (f *modelFrameFit) EstimatedTokens() (int, error) {
	raw, err := f.encode()
	return agentbudget.EstimatedTokens(raw), err
}

func (f *modelFrameFit) MessageCount() int     { return len(f.messages) }
func (f *modelFrameFit) Role(index int) string { return f.roles[index] }
func (f *modelFrameFit) Remove(start, end int) {
	f.messages = append(f.messages[:start:start], f.messages[end:]...)
	f.roles = append(f.roles[:start:start], f.roles[end:]...)
	f.indices = append(f.indices[:start:start], f.indices[end:]...)
}

func (f *modelFrameFit) encode() (json.RawMessage, error) {
	raw, err := json.Marshal(f.messages)
	if err != nil {
		return nil, err
	}
	f.envelope["messages"] = raw
	return json.Marshal(f.envelope)
}

// BuildModelFrame observes authorized task facts, appends one runtime frame and
// fits whole tool rounds. The observation port retains user/scope authority.
func BuildModelFrame(port TaskObservationPort, input ModelFrameInput) (ModelFrameResult, error) {
	var fit modelFrameFit
	if err := json.Unmarshal(input.Envelope, &fit.envelope); err != nil {
		return ModelFrameResult{}, err
	}
	if fit.envelope == nil {
		return ModelFrameResult{}, ErrFrameUnavailable
	}
	if raw := fit.envelope["messages"]; len(raw) > 0 {
		if err := json.Unmarshal(raw, &fit.messages); err != nil {
			return ModelFrameResult{}, err
		}
	}
	projected, err := ProjectMessages(fit.messages)
	if err != nil {
		return ModelFrameResult{}, err
	}
	for index, message := range projected {
		fit.roles = append(fit.roles, message.History.Role)
		fit.indices = append(fit.indices, index)
	}
	frame, err := ObserveTaskFrame(port, input.TaskFrame)
	if err != nil {
		return ModelFrameResult{}, err
	}
	body, err := json.Marshal(frame)
	if err != nil {
		return ModelFrameResult{}, err
	}
	runtime, err := json.Marshal(RuntimeMessage(body))
	if err != nil {
		return ModelFrameResult{}, err
	}
	fit.messages = append(fit.messages, runtime)
	fit.roles = append(fit.roles, "user")
	fit.indices = append(fit.indices, -1)
	if err := FitModelContext(&fit, input.MaxInputTokens); err != nil {
		return ModelFrameResult{}, err
	}
	envelope, err := fit.encode()
	result := ModelFrameResult{Envelope: envelope, Frame: frame}
	for index, original := range fit.indices {
		message := ModelFrameMessage{OriginalIndex: original}
		if original < 0 {
			message.Inserted = fit.messages[index]
		}
		result.Messages = append(result.Messages, message)
	}
	return result, err
}
