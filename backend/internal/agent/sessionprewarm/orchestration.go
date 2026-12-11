package sessionprewarm

import (
	"encoding/json"

	"yingce/backend/internal/agent/runtime"
)

// AdmitRequest applies admission using the request's compiled tool set and the
// caller's read-only catalog. Tool-name ordering is irrelevant to admission.
func AdmitRequest(req *runtime.CloudAgentRequest, declared bool, compiled map[string]bool, readOnly func(string) bool) error {
	if req == nil {
		return ErrUnavailable
	}
	names := make([]string, 0, len(compiled))
	for name := range compiled {
		names = append(names, name)
	}
	read := make([]string, 0, len(req.PrewarmItems))
	for _, item := range req.PrewarmItems {
		if readOnly(item.Tool) {
			read = append(read, item.Tool)
		}
	}
	return Admit(req, declared, names, read)
}

// CloneJSON deep-copies state through its JSON codec and lets the caller restore
// process-only fields the codec omits. The clone never shares authority state.
func CloneJSON[S any](state *S, restore func(next, current *S)) (*S, error) {
	if state == nil {
		return nil, ErrUnavailable
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	next := new(S)
	if err := json.Unmarshal(raw, next); err != nil {
		return nil, err
	}
	if restore != nil {
		restore(next, state)
	}
	return next, nil
}

// InsertMessages places records immediately before the trailing user message.
// It keeps every original message value and their order unchanged.
func InsertMessages[T any](messages, records []T, isUser func(T) bool) []T {
	if len(records) == 0 {
		return messages
	}
	last := len(messages)
	if last > 0 && isUser(messages[last-1]) {
		last--
	}
	next := append([]T{}, messages[:last]...)
	next = append(next, records...)
	return append(next, messages[last:]...)
}
