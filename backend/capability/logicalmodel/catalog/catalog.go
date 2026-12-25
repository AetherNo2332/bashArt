// axis: logicalmodel.catalog | root: T

package catalog

import (
	"context"
	"encoding/json"
	"time"

	"bashart/backend/capability/logicalmodel/api"
	"bashart/backend/capability/logicalmodel/catalog/internal"
)

// Store is the narrow catalog port: directory reads plus one atomic publish.
type Store interface {
	Model(ctx context.Context, id string) (api.LogicalModel, error)
	ModelByCode(ctx context.Context, code string) (api.LogicalModel, error)
	ModelByLegacyID(ctx context.Context, legacyID string) (api.LogicalModel, error)
	PublishRevision(ctx context.Context, modelID string, spec, defaults json.RawMessage, actor string, now time.Time) (api.Revision, error)
}

// Deps is the complete dependency statement.
type Deps struct {
	Store Store
	Now   func() time.Time
}

// T owns the immutable-revision invariant and legacy-alias lookup.
type T struct {
	inner *internal.T
}

// New validates the port.
func New(deps Deps) (*T, error) {
	inner, err := internal.New(internal.Deps{Store: deps.Store, Now: deps.Now})
	if err != nil {
		return nil, err
	}
	return &T{inner: inner}, nil
}

// Publish inserts a new revision and atomically advances the active pointer.
func (t *T) Publish(ctx context.Context, modelID string, spec, defaults json.RawMessage, actor string) (api.Revision, error) {
	return t.inner.Publish(ctx, modelID, spec, defaults, actor)
}

// Resolve resolves a public code first and a legacy model id second.
func (t *T) Resolve(ctx context.Context, identifier string) (api.LogicalModel, error) {
	return t.inner.Resolve(ctx, identifier)
}

// ValidateRevision rejects malformed spec/default JSON before publish.
func (t *T) ValidateRevision(spec, defaults json.RawMessage) error {
	return t.inner.ValidateRevision(spec, defaults)
}
