// axis: provider.transport | root: Fetch

package transport

import (
	"context"
	"time"

	"bashart/backend/capability/provider/api"
	"bashart/backend/capability/provider/transport/internal"
)

// Fetch is the transport-neutral outbound port. The production adapter in
// assembly/ calls foundation/outbound.Client behind this interface.
type Fetch interface {
	Do(ctx context.Context, request api.FetchRequest) (api.FetchResponse, error)
}

// Deps is the transport dependency statement.
type Deps struct {
	Fetch Fetch
	// Timeout resolves the per-request timeout; nil or non-positive falls back
	// to the internal default.
	Timeout func() time.Duration
}

// T executes a RequestSpec through the injected Fetch port.
type T struct {
	inner *internal.T
}

// New validates the Fetch port.
func New(deps Deps) (*T, error) {
	inner, err := internal.New(internal.Deps{Fetch: deps.Fetch, Timeout: deps.Timeout})
	if err != nil {
		return nil, err
	}
	return &T{inner: inner}, nil
}

// Execute sends one bounded upstream request.
func (t *T) Execute(ctx context.Context, request api.ExecuteRequest) (api.ExecuteResult, error) {
	return t.inner.Execute(ctx, request)
}
