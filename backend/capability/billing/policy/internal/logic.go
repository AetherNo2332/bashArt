// Package internal holds the credit policy's pure default, normalization and
// validation rules. It has no IO, no sibling capability import and no state:
// every result is a function of the policy document passed in.
package internal

import (
	"fmt"

	"bashart/backend/capability/billing/api"
)

// DefaultPolicy returns the built-in fail-safe policy used when no policy row
// is configured, the policy store is nil, or a read fails. Both bonus amounts
// default to zero so no credits are minted until an administrator configures
// them explicitly; Enabled defaults to true and DailyCheckinEnabled to false.
func DefaultPolicy() api.CreditPolicy {
	return api.CreditPolicy{
		SignupBonusMicrocredits:  0,
		CheckinBonusMicrocredits: 0,
		Enabled:                  true,
		DailyCheckinEnabled:      false,
	}
}

// Normalize clamps negative bonus amounts to zero for forgiving read-side
// handling while preserving the explicit boolean switches (Enabled and
// DailyCheckinEnabled) unchanged so a deliberate false is never overwritten.
// Persistence validation runs in Validate before Normalize is called.
func Normalize(policy api.CreditPolicy) api.CreditPolicy {
	out := policy
	if out.SignupBonusMicrocredits < 0 {
		out.SignupBonusMicrocredits = 0
	}
	if out.CheckinBonusMicrocredits < 0 {
		out.CheckinBonusMicrocredits = 0
	}
	return out
}

// Validate rejects negative bonus amounts before a policy is persisted. Every
// failure wraps api.ErrInvalidRequest so the transport maps it to 400; the
// message names the offending field for the operator.
func Validate(policy api.CreditPolicy) error {
	if policy.SignupBonusMicrocredits < 0 {
		return fmt.Errorf("%w: signup_bonus_microcredits must be non-negative", api.ErrInvalidRequest)
	}
	if policy.CheckinBonusMicrocredits < 0 {
		return fmt.Errorf("%w: checkin_bonus_microcredits must be non-negative", api.ErrInvalidRequest)
	}
	return nil
}
