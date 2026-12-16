package api

import "context"

// Fetch is the single outbound port. The assembly adapter must call
// foundation/outbound.Client (SSRF guard, timeout, body cap, no redirects).
type Fetch interface {
	Do(ctx context.Context, request FetchRequest) (FetchResponse, error)
}

// Deps is the complete dependency statement of capability/provider.
type Deps struct {
	Fetch Fetch
}
