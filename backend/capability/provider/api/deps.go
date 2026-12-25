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

// PolicyStore is the persistence slice for the provider outbound policy
// document (api.KeyProviderPolicy). The adapter is assembled by assembly over
// the policysettings typed settings key; this capability never imports that
// sibling implementation (R2). A nil store, or a load failure, falls back to
// the built-in default policy.
type PolicyStore interface {
	Load(ctx context.Context) (ProviderPolicy, int64, error)
	Save(ctx context.Context, actorID string, policy ProviderPolicy, expectedRevision int64) (int64, error)
	Reset(ctx context.Context, actorID string, expectedRevision int64) (int64, error)
}

// Deps is the complete dependency statement of capability/provider.
type Deps struct {
	Fetch Fetch
	// Policy is the persistence port of the provider outbound policy. Optional:
	// a nil store serves the built-in default policy.
	Policy PolicyStore
	// RequestTimeout resolves the per-upstream-request timeout. A nil resolver
	// or a non-positive returned duration falls back to the transport's own
	// fail-closed default. The resolver is consulted per Execute call so a
	// policy change takes effect without a process restart.
	RequestTimeout func() time.Duration
}
