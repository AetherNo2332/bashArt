package protocol

import (
	"bashart/backend/capability/protocol/api"
	"bashart/backend/capability/protocol/manifest"
)

// LoadManifest parses a declarative manifest into one immutable adapter. It is
// a pure convenience for callers that build the explicit registry deps.
func LoadManifest(data []byte) (api.Adapter, error) {
	parsed, err := manifest.New(manifest.Deps{Data: data})
	if err != nil {
		return nil, err
	}
	return parsed.Adapter()
}
