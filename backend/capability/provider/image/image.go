// axis: provider.image | root: Adapter

package image

import (
	protocolapi "bashart/backend/capability/protocol/api"
	"bashart/backend/capability/provider/image/internal"
)

// Deps selects one explicit built-in image adapter kind.
type Deps struct {
	Kind string
}

// New builds the image adapter (openai, gemini, ark, grok or jimeng).
func New(deps Deps) (protocolapi.Adapter, error) {
	adapter, err := internal.New(internal.Deps{Kind: deps.Kind})
	if err != nil {
		return nil, err
	}
	return adapter, nil
}
