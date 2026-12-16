package internal

import (
	"fmt"
	"sort"
	"strings"

	"bashart/backend/capability/protocol/api"
)

// Deps is the internal constructor input.
type Deps struct {
	Adapters []api.Adapter
}

// T is an immutable adapter lookup table.
type T struct {
	byID    map[string]api.Adapter
	byAlias map[string]api.Adapter
	all     []api.Adapter
}

// New validates and freezes the adapter set.
func New(deps Deps) (*T, error) {
	t := &T{byID: map[string]api.Adapter{}, byAlias: map[string]api.Adapter{}}
	for _, adapter := range deps.Adapters {
		if adapter == nil {
			return nil, fmt.Errorf("%w: nil adapter", api.ErrInvalidMetadata)
		}
		meta := adapter.Metadata()
		meta.ID = strings.TrimSpace(meta.ID)
		meta.Version = strings.TrimSpace(meta.Version)
		if meta.ID == "" || meta.Version == "" {
			return nil, fmt.Errorf("%w: %q", api.ErrInvalidMetadata, meta.ID)
		}
		if _, exists := t.byID[meta.ID]; exists {
			return nil, fmt.Errorf("%w: id %q", api.ErrDuplicateAdapter, meta.ID)
		}
		if _, exists := t.byAlias[meta.ID]; exists {
			return nil, fmt.Errorf("%w: id shadows alias %q", api.ErrDuplicateAdapter, meta.ID)
		}
		for _, raw := range meta.LegacyAliases {
			alias := strings.TrimSpace(raw)
			if alias == "" {
				continue
			}
			if alias == meta.ID {
				continue
			}
			if _, exists := t.byID[alias]; exists {
				return nil, fmt.Errorf("%w: alias %q", api.ErrDuplicateAdapter, alias)
			}
			if _, exists := t.byAlias[alias]; exists {
				return nil, fmt.Errorf("%w: alias %q", api.ErrDuplicateAdapter, alias)
			}
			t.byAlias[alias] = adapter
		}
		t.byID[meta.ID] = adapter
		t.all = append(t.all, adapter)
	}
	sort.Slice(t.all, func(i, j int) bool { return t.all[i].Metadata().ID < t.all[j].Metadata().ID })
	return t, nil
}

// Resolve returns an exact id match first, then a legacy alias.
func (t *T) Resolve(id string) (api.Adapter, bool) {
	id = strings.TrimSpace(id)
	if adapter, ok := t.byID[id]; ok {
		return adapter, true
	}
	adapter, ok := t.byAlias[id]
	return adapter, ok
}

// List filters adapters without consulting mutable process state.
func (t *T) List(surface api.Surface, capability api.Capability, includeUnavailable bool) []api.Metadata {
	out := make([]api.Metadata, 0, len(t.all))
	for _, adapter := range t.all {
		meta := adapter.Metadata()
		if !includeUnavailable && (!meta.Enabled || strings.TrimSpace(meta.UnavailableReason) != "") {
			continue
		}
		if !containsCapability(meta.Categories, capability) {
			continue
		}
		if surface != "" && !containsSurface(meta.Scopes, surface) {
			continue
		}
		out = append(out, meta)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// IsCapability reports whether the resolved adapter is enabled and serves capability.
func (t *T) IsCapability(id string, capability api.Capability) bool {
	adapter, ok := t.Resolve(id)
	if !ok {
		return false
	}
	meta := adapter.Metadata()
	return meta.Enabled && strings.TrimSpace(meta.UnavailableReason) == "" && containsCapability(meta.Categories, capability)
}

func containsCapability(values []api.Capability, want api.Capability) bool {
	if want == "" {
		return true
	}
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func containsSurface(values []api.Surface, want api.Surface) bool {
	if want == "" {
		return true
	}
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
