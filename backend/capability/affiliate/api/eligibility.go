// axis: affiliate.api.eligibility | root: EligibilityReader

package api

import "context"

// EligibilityView is the caller-facing eligibility verdict. Available is the
// shared predicate result: the policy is enabled and, in assigned mode, the
// caller is an approved promoter. The raw policy snapshot rides along so the
// client can render the disabled / unavailable state without a second read.
type EligibilityView struct {
	Available bool   `json:"available"`
	Enabled   bool   `json:"enabled"`
	Mode      string `json:"mode"`
	RateBPS   int64  `json:"rate_bps"`
}

// EligibilityReader exposes the eligibility verdict read axis.
type EligibilityReader interface {
	Eligibility(ctx context.Context, userID string) (EligibilityView, error)
}
