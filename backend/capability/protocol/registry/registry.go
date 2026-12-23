// axis: protocol.registry | root: T

package registry

import (
	"bashart/backend/capability/protocol/api"
	"bashart/backend/capability/protocol/registry/internal"
)

// Deps carries the explicit adapter set. The set is copied and frozen by New.
type Deps struct {
	Adapters []api.Adapter
}

// T is a frozen registry. It has no mutating methods.
type T struct {
	inner *internal.T
}

// New validates every adapter and freezes the lookup tables.
func New(deps Deps) (*T, error) {
	inner, err := internal.New(internal.Deps{Adapters: deps.Adapters})
	if err != nil {
		return nil, err
	}
	return &T{inner: inner}, nil
}

// Resolve resolves an exact id or legacy alias.
func (t *T) Resolve(id string) (api.Adapter, bool) { return t.inner.Resolve(id) }

// List returns matching metadata in deterministic id order.
func (t *T) List(surface api.Surface, capability api.Capability, includeUnavailable bool) []api.Metadata {
	return t.inner.List(surface, capability, includeUnavailable)
}

// IsCapability reports whether id resolves to an enabled adapter for capability.
func (t *T) IsCapability(id string, capability api.Capability) bool {
	return t.inner.IsCapability(id, capability)
}
