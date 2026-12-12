package policysettings

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
)

type registeredDefinition struct {
	key         string
	auditAction string
	newValue    func() any
	decode      func(context.Context, []byte) (any, error)
}

// Registry holds registered definitions by key with type erasure at the
// storage boundary. Registration stays type-safe through RegisterTyped: the
// decode closure always returns the registered T, and callers type-assert the
// result of Decode.
type Registry struct {
	entries map[string]registeredDefinition
}

func NewRegistry() *Registry {
	return &Registry{entries: map[string]registeredDefinition{}}
}

// RegisterTyped registers a concrete Definition[T].
func RegisterTyped[T any](r *Registry, def Definition[T]) error {
	key := strings.TrimSpace(def.Key)
	if key == "" {
		return errors.New("policysettings: key must not be empty")
	}
	if def.Default == nil {
		return fmt.Errorf("policysettings: %q must define a default", key)
	}
	if def.Validate == nil {
		return fmt.Errorf("policysettings: %q must define a validator", key)
	}
	if r.entries == nil {
		r.entries = map[string]registeredDefinition{}
	}
	if _, exists := r.entries[key]; exists {
		return fmt.Errorf("policysettings: duplicate key %q", key)
	}
	r.entries[key] = registeredDefinition{
		key:         key,
		auditAction: def.AuditAction,
		newValue:    func() any { return def.Default() },
		decode: func(ctx context.Context, raw []byte) (any, error) {
			return def.Decode(ctx, raw)
		},
	}
	return nil
}

// Keys returns registered keys in sorted order.
func (r *Registry) Keys() []string {
	keys := make([]string, 0, len(r.entries))
	for key := range r.entries {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// Decode decodes one registered key. Unknown keys return ErrUnknownSetting.
func (r *Registry) Decode(ctx context.Context, key string, raw []byte) (any, error) {
	entry, ok := r.entries[key]
	if !ok {
		return nil, &ErrUnknownSetting{Key: key}
	}
	return entry.decode(ctx, raw)
}

// Default returns a fresh default value for a registered key.
func (r *Registry) Default(key string) (any, error) {
	entry, ok := r.entries[key]
	if !ok {
		return nil, &ErrUnknownSetting{Key: key}
	}
	return entry.newValue(), nil
}

// ValidateRegistered strictly decodes and validates every existing row. It is
// read-only: it never repairs or overwrites a corrupt setting. Missing and
// tombstoned rows are skipped.
func (r *Registry) ValidateRegistered(ctx context.Context, store Store) error {
	for _, key := range r.Keys() {
		raw, _, err := store.Load(ctx, key)
		if err != nil {
			return wrapStoreError(err)
		}
		if raw == nil {
			continue
		}
		if _, err := r.entries[key].decode(ctx, raw); err != nil {
			return err
		}
	}
	return nil
}

func wrapStoreError(err error) error {
	if err == nil {
		return nil
	}
	var unavailable *ErrStoreUnavailable
	var conflict *ErrRevisionConflict
	var invalid *ErrInvalidSetting
	var unknown *ErrUnknownSetting
	if errors.As(err, &unavailable) || errors.As(err, &conflict) || errors.As(err, &invalid) || errors.As(err, &unknown) {
		return err
	}
	return &ErrStoreUnavailable{Cause: err}
}
