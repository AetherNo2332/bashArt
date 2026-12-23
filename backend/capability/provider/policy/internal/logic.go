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
// value mirrors the legacy runtime_policy request-group default: 300 seconds.
func DefaultPolicy() api.ProviderPolicy {
	return api.ProviderPolicy{
		UpstreamRequestTimeoutSeconds: api.DefaultUpstreamRequestTimeoutSeconds,
	}
}

// Normalize fills an absent (zero), negative or out-of-range leaf from the
// built-in default. Read-side normalization is deliberately forgiving and
// never rejects a document; persistence validation runs in Validate.
func Normalize(policy api.ProviderPolicy) api.ProviderPolicy {
	out := policy
	out.UpstreamRequestTimeoutSeconds = normalizedSeconds(out.UpstreamRequestTimeoutSeconds)
	return out
}

func normalizedSeconds(value int) int {
	if value < api.MinUpstreamRequestTimeoutSeconds || value > api.MaxUpstreamRequestTimeoutSeconds {
		return api.DefaultUpstreamRequestTimeoutSeconds
	}
	return value
}

// Validate checks the leaf range before a policy is persisted. A zero leaf is
// treated as absent and filled from the built-in default on save; a negative,
// below-floor or over-ceiling leaf is rejected. Every failure wraps
// api.ErrInvalidPolicy so the transport maps it to 400.
func Validate(policy api.ProviderPolicy) error {
	value := policy.UpstreamRequestTimeoutSeconds
	if value == 0 {
		return nil
	}
	if value < api.MinUpstreamRequestTimeoutSeconds || value > api.MaxUpstreamRequestTimeoutSeconds {
		return fmt.Errorf("%w: upstream_request_timeout_seconds must be 0 (absent) or in [%d, %d]",
			api.ErrInvalidPolicy, api.MinUpstreamRequestTimeoutSeconds, api.MaxUpstreamRequestTimeoutSeconds)
	}
	return nil
}

// UpstreamRequestTimeout resolves the effective per-request upstream timeout.
// An absent or out-of-range value falls back to the built-in default.
func UpstreamRequestTimeout(policy api.ProviderPolicy) time.Duration {
	return time.Duration(normalizedSeconds(policy.UpstreamRequestTimeoutSeconds)) * time.Second
}
