// Package internal holds the assets runtime policy's pure defaults,
// validation and value resolution. It has no IO, no sibling capability import
// and no state: every result is a function of the policy document passed in.
package internal

import (
	"fmt"
	"time"

	"bashart/backend/capability/assets/api"
)

// DefaultPolicy returns the built-in fail-safe policy document. It mirrors the
// legacy runtime_policy storage/resource defaults so an unpinned deployment
// behaves as before.
func DefaultPolicy() api.AssetsPolicy {
	days := api.DefaultRecycleBinRetentionDays
	return api.AssetsPolicy{
		TransferTimeoutSeconds:      api.DefaultTransferTimeoutSeconds,
		AccessURLTTLSeconds:         api.DefaultAccessURLTTLSeconds,
		ProviderAccessURLTTLSeconds: api.DefaultProviderAccessURLTTLSeconds,
		NonSeekableBufferMB:         api.DefaultNonSeekableBufferMB,
		ErrorBodyKB:                 api.DefaultErrorBodyKB,
		RecycleBinRetentionDays:     &days,
	}
}

func transferTimeoutSeconds(v int) int {
	if v <= 0 {
		return api.DefaultTransferTimeoutSeconds
	}
	if v > api.MaxTransferTimeoutSeconds {
		return api.MaxTransferTimeoutSeconds
	}
	return v
}

func accessURLTTLSeconds(v int) int {
	if v <= 0 {
		return api.DefaultAccessURLTTLSeconds
	}
	if v > api.MaxAccessURLTTLSeconds {
		return api.MaxAccessURLTTLSeconds
	}
	return v
}

func providerAccessURLTTLSeconds(v int) int {
	if v <= 0 {
		return api.DefaultProviderAccessURLTTLSeconds
	}
	if v > api.MaxProviderAccessURLTTLSeconds {
		return api.MaxProviderAccessURLTTLSeconds
	}
	return v
}

func nonSeekableBufferMB(v int) int {
	if v <= 0 {
		return api.DefaultNonSeekableBufferMB
	}
	if v > api.MaxNonSeekableBufferMB {
		return api.MaxNonSeekableBufferMB
	}
	return v
}

func errorBodyKB(v int) int {
	if v <= 0 {
		return api.DefaultErrorBodyKB
	}
	if v > api.MaxErrorBodyKB {
		return api.MaxErrorBodyKB
	}
	return v
}

func recycleBinRetentionDays(policy api.AssetsPolicy) int {
	if policy.RecycleBinRetentionDays == nil {
		return api.DefaultRecycleBinRetentionDays
	}
	days := *policy.RecycleBinRetentionDays
	if days < 0 {
		return api.DefaultRecycleBinRetentionDays
	}
	if days > api.MaxRecycleBinRetentionDays {
		return api.MaxRecycleBinRetentionDays
	}
	return days
}

// Normalize fills missing/zero numeric leaves from the built-in defaults and
// gives an absent recycle retention leaf the default (30 days) while keeping an
// explicit zero ("never clean up"). It never rejects a document: read-side
// normalization is deliberately forgiving and persistence validation runs in
// Validate.
func Normalize(policy api.AssetsPolicy) api.AssetsPolicy {
	out := policy
	out.TransferTimeoutSeconds = transferTimeoutSeconds(policy.TransferTimeoutSeconds)
	out.AccessURLTTLSeconds = accessURLTTLSeconds(policy.AccessURLTTLSeconds)
	out.ProviderAccessURLTTLSeconds = providerAccessURLTTLSeconds(policy.ProviderAccessURLTTLSeconds)
	out.NonSeekableBufferMB = nonSeekableBufferMB(policy.NonSeekableBufferMB)
	out.ErrorBodyKB = errorBodyKB(policy.ErrorBodyKB)
	days := recycleBinRetentionDays(policy)
	out.RecycleBinRetentionDays = &days
	return out
}

// Validate checks ranges before a policy document is persisted. Every failure
// wraps api.ErrInvalidPolicy so the transport maps it to 400; the message
// names the offending field for the operator. An absent recycle retention leaf
// (nil) is accepted and normalized to the default; an explicit zero is valid
// and means "never clean up".
func Validate(policy api.AssetsPolicy) error {
	if policy.TransferTimeoutSeconds < api.MinTransferTimeoutSeconds || policy.TransferTimeoutSeconds > api.MaxTransferTimeoutSeconds {
		return fmt.Errorf("%w: transfer_timeout_seconds must be in [%d, %d]", api.ErrInvalidPolicy, api.MinTransferTimeoutSeconds, api.MaxTransferTimeoutSeconds)
	}
	if policy.AccessURLTTLSeconds < api.MinAccessURLTTLSeconds || policy.AccessURLTTLSeconds > api.MaxAccessURLTTLSeconds {
		return fmt.Errorf("%w: access_url_ttl_seconds must be in [%d, %d]", api.ErrInvalidPolicy, api.MinAccessURLTTLSeconds, api.MaxAccessURLTTLSeconds)
	}
	if policy.ProviderAccessURLTTLSeconds < api.MinProviderAccessURLTTLSeconds || policy.ProviderAccessURLTTLSeconds > api.MaxProviderAccessURLTTLSeconds {
		return fmt.Errorf("%w: provider_access_url_ttl_seconds must be in [%d, %d]", api.ErrInvalidPolicy, api.MinProviderAccessURLTTLSeconds, api.MaxProviderAccessURLTTLSeconds)
	}
	if policy.NonSeekableBufferMB < api.MinNonSeekableBufferMB || policy.NonSeekableBufferMB > api.MaxNonSeekableBufferMB {
		return fmt.Errorf("%w: non_seekable_buffer_mb must be in [%d, %d]", api.ErrInvalidPolicy, api.MinNonSeekableBufferMB, api.MaxNonSeekableBufferMB)
	}
	if policy.ErrorBodyKB < api.MinErrorBodyKB || policy.ErrorBodyKB > api.MaxErrorBodyKB {
		return fmt.Errorf("%w: error_body_kb must be in [%d, %d]", api.ErrInvalidPolicy, api.MinErrorBodyKB, api.MaxErrorBodyKB)
	}
	if policy.RecycleBinRetentionDays != nil {
		days := *policy.RecycleBinRetentionDays
		if days < api.MinRecycleBinRetentionDays || days > api.MaxRecycleBinRetentionDays {
			return fmt.Errorf("%w: recycle_bin_retention_days must be in [%d, %d]", api.ErrInvalidPolicy, api.MinRecycleBinRetentionDays, api.MaxRecycleBinRetentionDays)
		}
	}
	return nil
}

// TransferTimeout resolves the object-storage transfer timeout, falling back
// to the default on an absent/zero value and clamping at the ceiling.
func TransferTimeout(policy api.AssetsPolicy) time.Duration {
	return time.Duration(transferTimeoutSeconds(policy.TransferTimeoutSeconds)) * time.Second
}

// AccessURLTTL resolves the browser signed-URL lifetime.
func AccessURLTTL(policy api.AssetsPolicy) time.Duration {
	return time.Duration(accessURLTTLSeconds(policy.AccessURLTTLSeconds)) * time.Second
}

// ProviderAccessURLTTL resolves the lifetime of URLs handed to external
// providers (models and other services).
func ProviderAccessURLTTL(policy api.AssetsPolicy) time.Duration {
	return time.Duration(providerAccessURLTTLSeconds(policy.ProviderAccessURLTTLSeconds)) * time.Second
}

// NonSeekableBufferBytes resolves the in-memory ceiling (bytes) for buffering
// non-seekable uploads against S3-compatible stores.
func NonSeekableBufferBytes(policy api.AssetsPolicy) int64 {
	return int64(nonSeekableBufferMB(policy.NonSeekableBufferMB)) << 20
}

// ErrorBodyBytes resolves the byte ceiling retained from a non-2xx
// object-storage response body for diagnostics.
func ErrorBodyBytes(policy api.AssetsPolicy) int64 {
	return int64(errorBodyKB(policy.ErrorBodyKB)) << 10
}

// RecycleBinRetentionDays resolves the recycle-bin retention window in days.
// An absent/negative leaf falls back to the default; an explicit zero means
// "never clean up" and is preserved.
func RecycleBinRetentionDays(policy api.AssetsPolicy) int {
	return recycleBinRetentionDays(policy)
}

// RecycleBinRetention translates the retention window into a duration. Zero
// means automatic cleanup is disabled.
func RecycleBinRetention(policy api.AssetsPolicy) time.Duration {
	return time.Duration(recycleBinRetentionDays(policy)) * 24 * time.Hour
}
