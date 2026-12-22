// Package internal holds the capacity policy's pure evaluation and validation
// rules. It has no IO, no sibling capability import and no state: every result
// is a function of the policy document and the account identifiers passed in.
package internal

import (
	"fmt"
	"time"

	"bashart/backend/capability/storagequota/api"
)

// DefaultPolicy returns the built-in fail-safe policy used when no policy row
// is configured, the load fails, or the account has no plan match. The values
// mirror the legacy hard-coded caliber so an unpinned deployment behaves as
// before.
func DefaultPolicy() api.StorageQuotaPolicy {
	return api.StorageQuotaPolicy{
		DefaultBaseBytes: api.DefaultBaseBytes,
		GracePeriodDays:  api.DefaultGracePeriodDays,
		DailyUploadBytes: api.DefaultDailyUploadBytes,
		MaxUploadBytes:   api.DefaultMaxUploadBytes,
		MaxUserBytes:     api.DefaultMaxUserBytes,
		Plans:            []api.PlanCapacity{},
		Overrides:        []api.UserCapacityOverride{},
	}
}

// ResolveBase picks one account's base capacity. Order: per-user override →
// plan tier → DefaultBaseBytes. It also returns any per-user MaxBytes override
// (nil when the account has no override). A negative leaf is clamped to zero.
func ResolveBase(policy api.StorageQuotaPolicy, planCode, userID string) (int64, *int64) {
	for _, override := range policy.Overrides {
		if override.UserID != userID {
			continue
		}
		if override.BaseBytes != nil {
			base := *override.BaseBytes
			if base < 0 {
				base = 0
			}
			return base, override.MaxBytes
		}
		return planBase(policy, planCode), override.MaxBytes
	}
	return planBase(policy, planCode), nil
}

// planBase matches the resolved plan code against the tier table, falling back
// to the policy default base.
func planBase(policy api.StorageQuotaPolicy, planCode string) int64 {
	if planCode != "" {
		for _, plan := range policy.Plans {
			if plan.PlanCode == planCode {
				if plan.BaseBytes < 0 {
					return 0
				}
				return plan.BaseBytes
			}
		}
	}
	if policy.DefaultBaseBytes < 0 {
		return 0
	}
	return policy.DefaultBaseBytes
}

// EffectiveLimit caps the effective capacity: min(MaxUserBytes, base + active
// grants, per-user MaxBytes override). Negative inputs are clamped at zero;
// the base + grant sum that overflows wraps back to the ceiling rather than a
// negative total.
func EffectiveLimit(policy api.StorageQuotaPolicy, base, granted int64, maxOverride *int64) int64 {
	if base < 0 {
		base = 0
	}
	if granted < 0 {
		granted = 0
	}
	total := base + granted
	if total < 0 {
		total = 0
	}
	ceiling := policy.MaxUserBytes
	if ceiling <= 0 {
		ceiling = api.DefaultMaxUserBytes
	}
	if maxOverride != nil && *maxOverride >= 0 && *maxOverride < ceiling {
		ceiling = *maxOverride
	}
	if total > ceiling {
		total = ceiling
	}
	return total
}

// GracePeriod translates the configured grace window into a duration. A
// non-positive or out-of-range value falls back to the built-in default; the
// window is never allowed past MaxGracePeriodDays.
func GracePeriod(policy api.StorageQuotaPolicy) time.Duration {
	days := policy.GracePeriodDays
	if days <= 0 {
		days = api.DefaultGracePeriodDays
	}
	if days > api.MaxGracePeriodDays {
		days = api.MaxGracePeriodDays
	}
	return time.Duration(days) * 24 * time.Hour
}

// Normalize fills zero/negative numeric leaves from the built-in defaults and
// ensures the slice leaves are non-nil. It never rejects a document: read-side
// normalization is deliberately forgiving, and persistence validation runs in
// Validate.
func Normalize(policy api.StorageQuotaPolicy) api.StorageQuotaPolicy {
	out := policy
	if out.DefaultBaseBytes <= 0 {
		out.DefaultBaseBytes = api.DefaultBaseBytes
	}
	if out.DailyUploadBytes <= 0 {
		out.DailyUploadBytes = api.DefaultDailyUploadBytes
	}
	if out.MaxUploadBytes <= 0 {
		out.MaxUploadBytes = api.DefaultMaxUploadBytes
	}
	if out.MaxUserBytes <= 0 {
		out.MaxUserBytes = api.DefaultMaxUserBytes
	}
	if out.GracePeriodDays <= 0 {
		out.GracePeriodDays = api.DefaultGracePeriodDays
	}
	if out.Plans == nil {
		out.Plans = []api.PlanCapacity{}
	}
	if out.Overrides == nil {
		out.Overrides = []api.UserCapacityOverride{}
	}
	return out
}

// Validate checks ranges, identifiers and uniqueness before a policy is
// persisted. Every failure wraps api.ErrInvalidPolicy so the transport maps it
// to 400; the message carries the offending field for the operator.
func Validate(policy api.StorageQuotaPolicy) error {
	if policy.DefaultBaseBytes < 0 {
		return fmt.Errorf("%w: default_base_bytes must be non-negative", api.ErrInvalidPolicy)
	}
	if policy.DailyUploadBytes < 0 {
		return fmt.Errorf("%w: daily_upload_bytes must be non-negative", api.ErrInvalidPolicy)
	}
	if policy.MaxUploadBytes < 0 {
		return fmt.Errorf("%w: max_upload_bytes must be non-negative", api.ErrInvalidPolicy)
	}
	if policy.MaxUserBytes < 0 {
		return fmt.Errorf("%w: max_user_bytes must be non-negative", api.ErrInvalidPolicy)
	}
	if policy.GracePeriodDays < 0 || policy.GracePeriodDays > api.MaxGracePeriodDays {
		return fmt.Errorf("%w: grace_period_days must be in [0, %d]", api.ErrInvalidPolicy, api.MaxGracePeriodDays)
	}
	if policy.MaxUploadBytes > policy.MaxUserBytes {
		return fmt.Errorf("%w: max_upload_bytes cannot exceed max_user_bytes", api.ErrInvalidPolicy)
	}

	seenPlans := make(map[string]struct{}, len(policy.Plans))
	for i, plan := range policy.Plans {
		if plan.PlanCode == "" {
			return fmt.Errorf("%w: plans[%d].plan_code is required", api.ErrInvalidPolicy, i)
		}
		if _, dup := seenPlans[plan.PlanCode]; dup {
			return fmt.Errorf("%w: plan_code %q is duplicated", api.ErrInvalidPolicy, plan.PlanCode)
		}
		seenPlans[plan.PlanCode] = struct{}{}
		if plan.BaseBytes < 0 {
			return fmt.Errorf("%w: plans[%d].base_bytes must be non-negative", api.ErrInvalidPolicy, i)
		}
	}

	seenUsers := make(map[string]struct{}, len(policy.Overrides))
	for i, override := range policy.Overrides {
		if override.UserID == "" {
			return fmt.Errorf("%w: overrides[%d].user_id is required", api.ErrInvalidPolicy, i)
		}
		if _, dup := seenUsers[override.UserID]; dup {
			return fmt.Errorf("%w: user_id %q is duplicated", api.ErrInvalidPolicy, override.UserID)
		}
		seenUsers[override.UserID] = struct{}{}
		if override.BaseBytes != nil && *override.BaseBytes < 0 {
			return fmt.Errorf("%w: overrides[%d].base_bytes must be non-negative", api.ErrInvalidPolicy, i)
		}
		if override.MaxBytes != nil && *override.MaxBytes < 0 {
			return fmt.Errorf("%w: overrides[%d].max_bytes must be non-negative", api.ErrInvalidPolicy, i)
		}
		if override.BaseBytes != nil && override.MaxBytes != nil && *override.MaxBytes < *override.BaseBytes {
			return fmt.Errorf("%w: overrides[%d].max_bytes cannot be below base_bytes", api.ErrInvalidPolicy, i)
		}
	}
	return nil
}
