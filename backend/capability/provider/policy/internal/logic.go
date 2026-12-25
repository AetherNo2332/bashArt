// Package internal holds the provider outbound-policy's pure defaults,
// validation, normalization and timeout evaluation rules. It has no IO, no
// state and no sibling capability import: every result is a function of the
// policy document passed in.
package internal

import (
	"fmt"
	"time"

	"bashart/backend/capability/provider/api"
)

// DefaultPolicy returns the built-in fail-safe policy used when no policy row
// is configured, the load fails, or the leaf is absent or out of range. The
// values mirror the legacy runtime_policy request-group defaults: 300 seconds
// timeout and 64 KB error body ceiling.
func DefaultPolicy() api.ProviderPolicy {
	return api.ProviderPolicy{
		UpstreamRequestTimeoutSeconds: api.DefaultUpstreamRequestTimeoutSeconds,
		MaxErrorBodyKB:                api.DefaultMaxErrorBodyKB,
	}
}

// Normalize fills an absent (zero), negative or out-of-range leaf from the
// built-in default. Read-side normalization is deliberately forgiving and
// never rejects a document; persistence validation runs in Validate.
func Normalize(policy api.ProviderPolicy) api.ProviderPolicy {
	out := policy
	out.UpstreamRequestTimeoutSeconds = normalizedSeconds(out.UpstreamRequestTimeoutSeconds)
	out.MaxErrorBodyKB = normalizedMaxErrorBodyKB(out.MaxErrorBodyKB)
	return out
}

func normalizedSeconds(value int) int {
	if value < api.MinUpstreamRequestTimeoutSeconds || value > api.MaxUpstreamRequestTimeoutSeconds {
		return api.DefaultUpstreamRequestTimeoutSeconds
	}
	return value
}

func normalizedMaxErrorBodyKB(value int) int {
	if value < api.MinMaxErrorBodyKB || value > api.MaxMaxErrorBodyKB {
		return api.DefaultMaxErrorBodyKB
	}
	return value
}

// Validate checks leaf ranges before a policy is persisted. A zero leaf is
// treated as absent and filled from the built-in default on save; a negative,
// below-floor or over-ceiling leaf is rejected. Every failure wraps
// api.ErrInvalidPolicy so the transport maps it to 400.
func Validate(policy api.ProviderPolicy) error {
	if value := policy.UpstreamRequestTimeoutSeconds; value != 0 &&
		(value < api.MinUpstreamRequestTimeoutSeconds || value > api.MaxUpstreamRequestTimeoutSeconds) {
		return fmt.Errorf("%w: upstream_request_timeout_seconds must be 0 (absent) or in [%d, %d]",
			api.ErrInvalidPolicy, api.MinUpstreamRequestTimeoutSeconds, api.MaxUpstreamRequestTimeoutSeconds)
	}
	if value := policy.MaxErrorBodyKB; value != 0 &&
		(value < api.MinMaxErrorBodyKB || value > api.MaxMaxErrorBodyKB) {
		return fmt.Errorf("%w: max_error_body_kb must be 0 (absent) or in [%d, %d]",
			api.ErrInvalidPolicy, api.MinMaxErrorBodyKB, api.MaxMaxErrorBodyKB)
	}
	return nil
}

// UpstreamRequestTimeout resolves the effective per-request upstream timeout.
// An absent or out-of-range value falls back to the built-in default.
func UpstreamRequestTimeout(policy api.ProviderPolicy) time.Duration {
	return time.Duration(normalizedSeconds(policy.UpstreamRequestTimeoutSeconds)) * time.Second
}
