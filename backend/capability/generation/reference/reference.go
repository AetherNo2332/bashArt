// axis: generation.reference | root: T

package reference

import (
	"encoding/json"

	"bashart/backend/capability/generation/api"
	"bashart/backend/capability/generation/reference/internal"
)

// Deps is empty: reference projection is pure.
type Deps struct{}

// T parses and normalizes task references.
type T struct {
	inner *internal.T
}

// New builds the parser.
func New(deps Deps) (*T, error) {
	inner, err := internal.New(internal.Deps{})
	if err != nil {
		return nil, err
	}
	return &T{inner: inner}, nil
}

// ParseTaskReferences accepts both the task input grouping shape and an array
// of reference objects.
func (t *T) ParseTaskReferences(raw json.RawMessage) ([]api.ReferenceInput, error) {
	return t.inner.ParseTaskReferences(raw)
}

// NormalizeReferenceRole canonicalizes first-frame/last-frame spellings.
func (t *T) NormalizeReferenceRole(role string) string { return t.inner.NormalizeReferenceRole(role) }

// ReferenceGroupKey returns the task-input grouping key for a reference.
func (t *T) ReferenceGroupKey(ref api.ReferenceInput) string {
	return t.inner.ReferenceGroupKey(ref)
}
