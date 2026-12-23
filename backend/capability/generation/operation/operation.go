// axis: generation.operation | root: T

package operation

import (
	"bashart/backend/capability/generation/api"
	"bashart/backend/capability/generation/operation/internal"
)

// Deps is empty: video-operation derivation is a pure rule.
type Deps struct{}

// T derives the role-aware video operation.
type T struct {
	inner *internal.T
}

// New builds the pure rule object.
func New(deps Deps) (*T, error) {
	inner, err := internal.New(internal.Deps{})
	if err != nil {
		return nil, err
	}
	return &T{inner: inner}, nil
}

// DeriveVideoOperation distinguishes first/last frames from plain reference
// images and refuses an operation the profile does not allow. A nil allowed
// slice means the caller has no profile restriction; an explicitly empty slice
// allows nothing.
func (t *T) DeriveVideoOperation(refs []api.ReferenceInput, allowed []string) (string, error) {
	return t.inner.DeriveVideoOperation(refs, allowed)
}
