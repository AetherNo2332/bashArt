package text

import (
	protocolapi "bashart/backend/capability/protocol/api"
	"bashart/backend/capability/provider/text/internal"
)

// Deps selects one explicit built-in adapter. There is no implicit fallback
// chain: an unknown kind is an error.
type Deps struct {
	Kind string
}

// New builds the requested text adapter (chat-completion, openai-response or
// claude-api).
func New(deps Deps) (protocolapi.Adapter, error) {
	adapter, err := internal.New(internal.Deps{Kind: deps.Kind})
	if err != nil {
		return nil, err
	}
	return adapter, nil
}
