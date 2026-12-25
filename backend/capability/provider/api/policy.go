// axis: provider.api.policy | root: ProviderPolicy

package api

import "context"

// KeyProviderPolicy is the single provider-owned policy document key. It
// replaces the legacy runtime_policy.request leaves and carries the provider
// outbound policy as one JSON document: the upstream request timeout and error
// body read ceiling.
const KeyProviderPolicy = "provider.policy"

// Bounds and built-in defaults of the provider outbound policy. They mirror
// the legacy runtime_policy.request caliber so an unpinned deployment behaves
// as before: timeout 300s within [10, 600], max error body 64 KB within
// [4, 1024].
const (
	DefaultUpstreamRequestTimeoutSeconds = 300
	MinUpstreamRequestTimeoutSeconds     = 10
	MaxUpstreamRequestTimeoutSeconds     = 600

	DefaultMaxErrorBodyKB = 64
	MinMaxErrorBodyKB     = 4
	MaxMaxErrorBodyKB     = 1024
)

// ProviderPolicy is the provider outbound policy document stored under
// KeyProviderPolicy. UpstreamRequestTimeoutSeconds bounds one outbound
// provider/upstream request and MaxErrorBodyKB bounds how much upstream error
// body is read. Zero means "absent": it passes validation as absent and is
// filled from the built-in default when the document is read or saved; a
// negative, below-floor or over-ceiling value is rejected before anything is
// persisted.
type ProviderPolicy struct {
	UpstreamRequestTimeoutSeconds int `json:"upstream_request_timeout_seconds"`
	MaxErrorBodyKB                int `json:"max_error_body_kb"`
}

// PolicyAdmin owns the administrator read/write path for the provider
// outbound policy document. Reads return the policy plus its revision; writes
// are CAS: a stale expected revision fails with the injected store's conflict
// error, an out-of-range document is ErrInvalidPolicy.
type PolicyAdmin interface {
	// GetPolicy reads the current policy document and its revision.
	GetPolicy(ctx context.Context) (ProviderPolicy, int64, error)
	// SavePolicy validates, normalizes and persists one policy document under
	// CAS, returning the new revision.
	SavePolicy(ctx context.Context, actorID string, policy ProviderPolicy, expectedRevision int64) (int64, error)
	// ResetPolicy restores the built-in default policy under CAS, returning the
	// new revision.
	ResetPolicy(ctx context.Context, actorID string, expectedRevision int64) (int64, error)
}
