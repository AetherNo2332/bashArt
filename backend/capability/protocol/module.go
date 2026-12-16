package protocol

import (
	"bashart/backend/capability/protocol/api"
	"bashart/backend/capability/protocol/manifest"
	"bashart/backend/capability/protocol/registry"
)

// Module is the protocol capability aggregate. It holds one frozen registry and
// exposes no registration method after construction.
type Module struct {
	registry *registry.T
}

// New is the only constructor of capability/protocol.
func New(deps api.Deps) (*Module, error) {
	adapters := append([]api.Adapter(nil), deps.Adapters...)
	for _, raw := range deps.Manifests {
		parsed, err := manifest.New(manifest.Deps{Data: raw})
		if err != nil {
			return nil, err
		}
		adapter, err := parsed.Adapter()
		if err != nil {
			return nil, err
		}
		adapters = append(adapters, adapter)
	}
	reg, err := registry.New(registry.Deps{Adapters: adapters})
	if err != nil {
		return nil, err
	}
	return &Module{registry: reg}, nil
}

// Resolve resolves an exact id or legacy alias.
func (m *Module) Resolve(id string) (api.Adapter, bool) { return m.registry.Resolve(id) }

// List returns installed adapters matching the requested filters.
func (m *Module) List(surface api.Surface, capability api.Capability, includeUnavailable bool) []api.Metadata {
	return m.registry.List(surface, capability, includeUnavailable)
}

// IsCapability reports whether id is an enabled adapter for capability.
func (m *Module) IsCapability(id string, capability api.Capability) bool {
	return m.registry.IsCapability(id, capability)
}

var _ api.Registry = (*Module)(nil)
