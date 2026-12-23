// axis: provider.video | root: Adapter

package video

import (
	protocolapi "bashart/backend/capability/protocol/api"
	"bashart/backend/capability/provider/video/internal"
)

// Deps selects one explicit built-in video adapter kind.
type Deps struct {
	Kind string
}

// New builds the video adapter (ark, veo, minimax or newapi).
func New(deps Deps) (protocolapi.Adapter, error) {
	adapter, err := internal.New(internal.Deps{Kind: deps.Kind})
	if err != nil {
		return nil, err
	}
	return adapter, nil
}
