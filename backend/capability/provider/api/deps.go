package api

import (
	"context"
	"time"
)

// Fetch is the single outbound port. The assembly adapter must call
// foundation/outbound.Client (SSRF guard, timeout, body cap, no redirects).
type Fetch interface {
	Do(ctx context.Context, request FetchRequest) (FetchResponse, error)
}

// Deps is the complete dependency statement of capability/provider.
type Deps struct {
	Fetch Fetch
	// RequestTimeout resolves the per-upstream-request timeout. A nil resolver
	// or a non-positive returned duration falls back to the transport's own
	// fail-closed default. The resolver is consulted per Execute call so a
	// policy change takes effect without a process restart.
	RequestTimeout func() time.Duration
}
