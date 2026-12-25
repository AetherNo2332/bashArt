// Package internal holds the identity rate-limit policy's pure defaults,
// normalization and validation rules. It has no IO, no sibling import and no
// state: every result is a function of the policy document passed in.
package internal

import (
	"fmt"

	"bashart/backend/capability/identity/api"
)

// DefaultPolicy returns the built-in fail-safe policy used when no policy row
// is configured or the load fails. The values mirror the legacy runtime_policy
// defaults so an unpinned deployment behaves as before.
func DefaultPolicy() api.IdentityPolicy {
	return api.IdentityPolicy{
		RegisterPerHour:           api.DefaultRegisterPerHour,
		EmailCodePerHour:          api.DefaultEmailCodePerHour,
		LoginIPPerTenMinutes:      api.DefaultLoginIPPerTenMinutes,
		LoginAccountPerTenMinutes: api.DefaultLoginAccountPerTenMinutes,
	}
}

// Normalize fills zero/negative leaves from the built-in defaults. It never
// rejects a document: read-side normalization is deliberately forgiving, and
// persistence validation runs in Validate.
func Normalize(policy api.IdentityPolicy) api.IdentityPolicy {
	out := policy
	if out.RegisterPerHour <= 0 {
		out.RegisterPerHour = api.DefaultRegisterPerHour
	}
	if out.EmailCodePerHour <= 0 {
		out.EmailCodePerHour = api.DefaultEmailCodePerHour
	}
	if out.LoginIPPerTenMinutes <= 0 {
		out.LoginIPPerTenMinutes = api.DefaultLoginIPPerTenMinutes
	}
	if out.LoginAccountPerTenMinutes <= 0 {
		out.LoginAccountPerTenMinutes = api.DefaultLoginAccountPerTenMinutes
	}
	return out
}

// Validate checks every limit is within [MinIdentityRateLimit,
// MaxIdentityRateLimit] before a policy is persisted. Every failure wraps
// api.ErrInvalid; the message names the offending field for the operator.
func Validate(policy api.IdentityPolicy) error {
	for _, leaf := range []struct {
		name  string
		value int64
	}{
		{"register_per_hour", policy.RegisterPerHour},
		{"email_code_per_hour", policy.EmailCodePerHour},
		{"login_ip_per_ten_minutes", policy.LoginIPPerTenMinutes},
		{"login_account_per_ten_minutes", policy.LoginAccountPerTenMinutes},
	} {
		if leaf.value < api.MinIdentityRateLimit || leaf.value > api.MaxIdentityRateLimit {
			return fmt.Errorf("%w: %s must be in [%d, %d]", api.ErrInvalid, leaf.name, api.MinIdentityRateLimit, api.MaxIdentityRateLimit)
		}
	}
	return nil
}
