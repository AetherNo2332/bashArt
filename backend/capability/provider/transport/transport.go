package transport

import (
	"context"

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
}

// T executes a RequestSpec through the injected Fetch port.
type T struct {
	inner *internal.T
}

// New validates the Fetch port.
func New(deps Deps) (*T, error) {
	inner, err := internal.New(internal.Deps{Fetch: deps.Fetch})
	if err != nil {
		return nil, err
	}
	return &T{inner: inner}, nil
}

// Execute sends one bounded upstream request (5m timeout, 64 MiB cap).
func (t *T) Execute(ctx context.Context, request api.ExecuteRequest) (api.ExecuteResult, error) {
	return t.inner.Execute(ctx, request)
}
