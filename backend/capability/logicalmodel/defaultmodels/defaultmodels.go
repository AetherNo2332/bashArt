// axis: logicalmodel.defaultmodels | root: T

// Package defaultmodels is the facade of the model-default setting.
// It exposes one constructor and the api.Defaults surface, forwarding every
// call to the pure logic in internal/. It imports only api and its own
// internal subtree: the model predicate is injected (never a sibling import).
package defaultmodels

import (
	"context"
	"time"

	"bashart/backend/capability/logicalmodel/api"
	"bashart/backend/capability/logicalmodel/defaultmodels/internal"
)

// Deps is the complete dependency statement of the facade. Store, ValidateModel
// and Now are forwarded to internal.New, which fails closed on a missing port.
type Deps struct {
	Store         internal.Store
	ValidateModel func(ctx context.Context, modelID, capability string) (bool, error)
	Audit         internal.Audit
	Now           func() time.Time
}

// T is the defaultmodels facade.
type T struct {
	inner *internal.T
}

// New validates the ports and builds the invariant.
func New(deps Deps) (*T, error) {
	inner, err := internal.New(internal.Deps{
		Store:         deps.Store,
		ValidateModel: deps.ValidateModel,
		Audit:         deps.Audit,
		Now:           deps.Now,
	})
	if err != nil {
		return nil, err
	}
	return &T{inner: inner}, nil
}

// Resolve applies the user -> system -> unset priority.
func (t *T) Resolve(ctx context.Context, capability, userID string) (api.ModelDefault, bool, error) {
	return t.inner.Resolve(ctx, capability, userID)
}

// Get returns one exact scope/capability row.
func (t *T) Get(ctx context.Context, scope, scopeID, capability string) (api.ModelDefault, bool, error) {
	return t.inner.Get(ctx, scope, scopeID, capability)
}

// List returns every row under one scope key.
func (t *T) List(ctx context.Context, scope, scopeID string) ([]api.ModelDefault, error) {
	return t.inner.List(ctx, scope, scopeID)
}

// Set validates the model then performs a revision-CAS write.
func (t *T) Set(ctx context.Context, actor, scope, scopeID, capability, modelID string, expectedRevision int64) (api.ModelDefault, error) {
	return t.inner.Set(ctx, actor, scope, scopeID, capability, modelID, expectedRevision)
}

var _ api.Defaults = (*T)(nil)
