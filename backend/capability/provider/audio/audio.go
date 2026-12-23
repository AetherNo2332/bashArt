// axis: provider.audio | root: Adapter

package audio

import (
	protocolapi "bashart/backend/capability/protocol/api"
	"bashart/backend/capability/provider/audio/internal"
)

// Deps selects one explicit built-in audio adapter kind.
type Deps struct {
	Kind string
}

// New builds the audio adapter (openai, async or doubao-tts).
func New(deps Deps) (protocolapi.Adapter, error) {
	adapter, err := internal.New(internal.Deps{Kind: deps.Kind})
	if err != nil {
		return nil, err
	}
	return adapter, nil
}
