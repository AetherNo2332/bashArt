package protocol

import (
	"encoding/json"
	"fmt"

	"bashart/backend/capability/protocol/api"
	"bashart/backend/capability/protocol/manifest"
	"bashart/backend/capability/protocol/manifests"
	"bashart/backend/capability/protocol/registry"
)

// Module is the protocol capability aggregate. It holds one frozen registry and
// exposes no registration method after construction.
type Module struct {
	registry     *registry.T
	capabilities map[string]api.CapabilitySpec
}

// capabilityCategories is the category-scoped declaration shape. The wire DTO
// is flat, so a multi-category declaration resolves in a fixed order.
type capabilityCategories struct {
	Text  *api.CapabilitySpec `json:"text,omitempty"`
	Image *api.CapabilitySpec `json:"image,omitempty"`
	Video *api.CapabilitySpec `json:"video,omitempty"`
	Audio *api.CapabilitySpec `json:"audio,omitempty"`
}

// capabilityDocument is the narrow projection used by New: only id and the
// category-scoped declarations are read. Request/response wire fields stay in
// the JSON files and are never turned into adapters from this source.
type capabilityDocument struct {
	ID           string                `json:"id"`
	Capabilities *capabilityCategories `json:"capabilities,omitempty"`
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
	specs, err := loadCapabilitySpecs()
	if err != nil {
		return nil, err
	}
	return &Module{registry: reg, capabilities: specs}, nil
}

func loadCapabilitySpecs() (map[string]api.CapabilitySpec, error) {
	specs := map[string]api.CapabilitySpec{}
	for _, raw := range manifests.Documents() {
		var doc capabilityDocument
		if err := json.Unmarshal(raw, &doc); err != nil {
			return nil, fmt.Errorf("%w: capability declaration decode: %v", api.ErrInvalidManifest, err)
		}
		if doc.ID == "" {
			return nil, fmt.Errorf("%w: capability declaration has no id", api.ErrInvalidManifest)
		}
		if doc.Capabilities == nil {
			continue
		}
		spec := firstDeclaredSpec(doc.Capabilities)
		if spec == nil {
			continue
		}
		if _, exists := specs[doc.ID]; exists {
			return nil, fmt.Errorf("%w: duplicate capability declaration %q", api.ErrInvalidManifest, doc.ID)
		}
		specs[doc.ID] = *spec
	}
	return specs, nil
}

// firstDeclaredSpec picks the first category present in a fixed order; the
// wire DTO is flat, so a multi-category declaration resolves deterministically.
func firstDeclaredSpec(caps *capabilityCategories) *api.CapabilitySpec {
	for _, spec := range []*api.CapabilitySpec{caps.Text, caps.Image, caps.Video, caps.Audio} {
		if spec != nil {
			return spec
		}
	}
	return nil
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

// Capabilities returns the declared capability spec for id, or nil on a miss.
func (m *Module) Capabilities(id string) *api.CapabilitySpec {
	spec, ok := m.capabilities[id]
	if !ok {
		return nil
	}
	return &spec
}

var (
	_ api.Registry           = (*Module)(nil)
	_ api.CapabilityProvider = (*Module)(nil)
)
