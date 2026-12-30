// Package internal holds the pure bonus-policy rules: defaults, read-side
// normalization and persistence validation. No port, no clock, no IO.
package internal

import (
	"fmt"

	"bashart/backend/capability/affiliate/api"
)

// DefaultPolicy returns the built-in fail-safe bonus policy used when no
// policy row is configured or the load fails. Zero amounts disable the grant.
func DefaultPolicy() api.BonusPolicy {
	return api.BonusPolicy{
		SignupBonusMicrocredits:  api.DefaultSignupBonusMicrocredits,
		CheckinBonusMicrocredits: api.DefaultCheckinBonusMicrocredits,
		Revision:                 0,
	}
}

// Normalize clamps negative leaves to zero and caps leaves at the policy
// ceiling. It never rejects a document: read-side normalization is forgiving,
// and persistence validation runs in Validate. The revision is untouched.
func Normalize(policy api.BonusPolicy) api.BonusPolicy {
	clamp := func(value int64) int64 {
		if value < 0 {
			return 0
		}
		if value > api.MaxBonusMicrocredits {
			return api.MaxBonusMicrocredits
		}
		return value
	}
	policy.SignupBonusMicrocredits = clamp(policy.SignupBonusMicrocredits)
	policy.CheckinBonusMicrocredits = clamp(policy.CheckinBonusMicrocredits)
	return policy
}

// Validate checks the bonus amounts before a document is persisted. Every
// failure wraps api.ErrInvalidRequest so the transport maps it to 400.
func Validate(policy api.BonusPolicy) error {
	if policy.SignupBonusMicrocredits < 0 || policy.SignupBonusMicrocredits > api.MaxBonusMicrocredits {
		return Invalid("affiliate: signup_bonus_microcredits must be in [0, %d]", api.MaxBonusMicrocredits)
	}
	if policy.CheckinBonusMicrocredits < 0 || policy.CheckinBonusMicrocredits > api.MaxBonusMicrocredits {
		return Invalid("affiliate: checkin_bonus_microcredits must be in [0, %d]", api.MaxBonusMicrocredits)
	}
	return nil
}

// Invalid classifies a caller mistake.
func Invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrInvalidRequest, fmt.Sprintf(format, args...))
}
