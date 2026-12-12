package sessionconversation

import (
	"encoding/json"

	"yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/model"
)

// HistoryPorts are the composition callbacks the history owner borrows instead
// of holding the bootstrap host. Nil callbacks fail closed in the History
// methods that use them.
type HistoryPorts struct {
	Binding   func(string, runtime.AgentConversationSelector) (model.AgentConversationBinding, error)
	Scope     func(runtime.BusinessScope) runtime.BusinessScope
	RunJSONFn func(string, string) (json.RawMessage, error)
}

func (p HistoryPorts) ConversationBinding(userID string, selector runtime.AgentConversationSelector) (model.AgentConversationBinding, error) {
	return p.Binding(userID, selector)
}

func (p HistoryPorts) PublicScope(scope runtime.BusinessScope) runtime.BusinessScope {
	return p.Scope(scope)
}

func (p HistoryPorts) RunJSON(userID, id string) (json.RawMessage, error) {
	return p.RunJSONFn(userID, id)
}
