package agentprofiles

import (
	"fmt"
	"slices"
)

// DefinitionKey identifies one exact definition version.
type DefinitionKey struct {
	ID      string
	Version int
}

// DefinitionMeta is the registry-indexed subset of a business Agent definition:
// the identity fields needed to key, diff and resolve versions. Runtime
// bindings such as the tool catalog and object authorizers stay in the caller.
type DefinitionMeta struct {
	ID           string
	Version      int
	BusinessType string
	IsDefault    bool
}

// Definition is the pure-data subset of a registered business Agent definition.
// Executable bindings are caller-owned; a caller projects them through
// DefinitionMeta so this package never imports its tool registry or authorizer.
type Definition struct {
	ID                 string
	Version            int
	BusinessType       string
	IsDefault          bool
	BusinessTools      []string
	SkillIDs           []string
	DefaultSkillScopes []string
	AllowUserSkills    bool
	MemoryPolicy       string
	InteractionPolicy  string
	ReadOnly           bool
}

// Meta returns the registry-indexed subset of the definition.
func (d Definition) Meta() DefinitionMeta {
	return DefinitionMeta{ID: d.ID, Version: d.Version, BusinessType: d.BusinessType, IsDefault: d.IsDefault}
}

// Key returns the exact version identity of the definition.
func (d Definition) Key() DefinitionKey {
	return DefinitionKey{ID: d.ID, Version: d.Version}
}

// Clone returns a definition whose mutable slices are independent of d.
func (d Definition) Clone() Definition {
	d.BusinessTools = slices.Clone(d.BusinessTools)
	d.SkillIDs = slices.Clone(d.SkillIDs)
	d.DefaultSkillScopes = slices.Clone(d.DefaultSkillScopes)
	return d
}

// DefinitionRegistry is a validated, version-indexed collection of business
// Agent definitions of type V. V stays caller-owned: the registry reads its
// identity through meta, stores an isolated copy through clone, and never
// imports the caller's tool registry or object authorizer.
type DefinitionRegistry[V any] struct {
	meta     func(V) DefinitionMeta
	clone    func(V) V
	defaults map[string]string
	latest   map[string]V
	versions map[DefinitionKey]V
	ordered  []V
}

// NewDefinitionRegistry builds and validates a registry. It fails closed on a
// duplicate or conflicting definition version, on two definitions claiming the
// same business default, and on a business type without a default definition.
func NewDefinitionRegistry[V any](definitions []V, meta func(V) DefinitionMeta, clone func(V) V) (*DefinitionRegistry[V], error) {
	if meta == nil || clone == nil {
		return nil, fmt.Errorf("Agent definition registry requires meta and clone projections")
	}
	registry := &DefinitionRegistry[V]{
		meta:     meta,
		clone:    clone,
		defaults: map[string]string{},
		latest:   map[string]V{},
		versions: map[DefinitionKey]V{},
	}
	for _, definition := range definitions {
		if err := registry.Add(definition); err != nil {
			return nil, err
		}
	}
	if err := registry.ValidateDefaults(); err != nil {
		return nil, err
	}
	return registry, nil
}

// Add validates and indexes one definition. A definition that reuses an
// existing ID with a different business type, or an existing ID/version pair,
// is rejected; the highest version per ID becomes the latest definition.
func (r *DefinitionRegistry[V]) Add(definition V) error {
	meta := r.meta(definition)
	if meta.ID == "" || meta.Version <= 0 || meta.BusinessType == "" {
		return fmt.Errorf("invalid Agent definition %q v%d", meta.ID, meta.Version)
	}
	key := DefinitionKey{ID: meta.ID, Version: meta.Version}
	previous, hasPrevious := r.latest[meta.ID]
	if _, exists := r.versions[key]; exists || (hasPrevious && r.meta(previous).BusinessType != meta.BusinessType) {
		return fmt.Errorf("duplicate or conflicting Agent definition %q v%d", meta.ID, meta.Version)
	}
	if meta.IsDefault {
		if existing := r.defaults[meta.BusinessType]; existing != "" && existing != meta.ID {
			return fmt.Errorf("duplicate default Agent definitions for %q", meta.BusinessType)
		}
		r.defaults[meta.BusinessType] = meta.ID
	}
	stored := r.clone(definition)
	r.versions[key] = stored
	if !hasPrevious || r.meta(previous).Version < meta.Version {
		r.latest[meta.ID] = stored
	}
	r.ordered = append(r.ordered, stored)
	return nil
}

// ValidateDefaults rejects business types whose registered definitions never
// declared a default profile.
func (r *DefinitionRegistry[V]) ValidateDefaults() error {
	for _, definition := range r.latest {
		if businessType := r.meta(definition).BusinessType; r.defaults[businessType] == "" {
			return fmt.Errorf("missing default Agent definition for %q", businessType)
		}
	}
	return nil
}

// Resolve returns the latest definition for businessType and optional id. An
// empty id selects the business default. The result is cloned so callers cannot
// mutate registry state.
func (r *DefinitionRegistry[V]) Resolve(businessType, id string) (V, bool) {
	if r == nil {
		var zero V
		return zero, false
	}
	if id == "" {
		id = r.defaults[businessType]
	}
	definition, ok := r.latest[id]
	if !ok || r.meta(definition).BusinessType != businessType {
		var zero V
		return zero, false
	}
	return r.clone(definition), true
}

// Frozen returns the exact definition version frozen into a run, even when a
// newer version has been registered since.
func (r *DefinitionRegistry[V]) Frozen(id string, version int) (V, bool) {
	if r == nil {
		var zero V
		return zero, false
	}
	definition, ok := r.versions[DefinitionKey{ID: id, Version: version}]
	if !ok {
		var zero V
		return zero, false
	}
	return r.clone(definition), true
}

// All returns every indexed definition in registration order, each cloned.
func (r *DefinitionRegistry[V]) All() []V {
	if r == nil {
		return nil
	}
	out := make([]V, 0, len(r.ordered))
	for _, definition := range r.ordered {
		out = append(out, r.clone(definition))
	}
	return out
}

// Latest exposes the latest definition per ID so callers can index their own
// payload state next to it. The map is registry-owned and read-only for callers.
func (r *DefinitionRegistry[V]) Latest() map[string]V {
	return r.latest
}

// Versions exposes the exact-version index for the same read-only purpose.
func (r *DefinitionRegistry[V]) Versions() map[DefinitionKey]V {
	return r.versions
}
