// Package internal holds the pure quota evaluation and read-model assembly:
// no IO, no state, no resource or location names branching. Facts are read by
// the facade from the store port and handed in as values.
package internal

import (
	"time"

	"bashart/backend/capability/storagequota/api"
)

// GraceExpired reports whether the over-limit grace window has run out. A
// zero over-since means the clock has never started: the window is not
// expired. The grace duration comes from the capacity policy.
func GraceExpired(overSince, now time.Time, grace time.Duration) bool {
	if overSince.IsZero() {
		return false
	}
	return now.After(overSince.Add(grace))
}

// Evaluate answers whether an upload of size bytes may be admitted against
// the current facts. The daily budget is checked first; the storage grant is
// checked second. A first breach (no over-limit clock yet) is admitted to
// start the grace window; an active breach inside the grace window stays
// admitted; after the window the write is refused.
func Evaluate(used, reserved, effective, dailyUsed, dailyBudget int64, overSince, now time.Time, grace time.Duration, size int64) error {
	if size <= 0 {
		return api.ErrInvalidInput
	}
	if dailyBudget > 0 && dailyUsed+size > dailyBudget {
		return api.ErrDailyBudgetExceeded
	}
	if used+reserved+size <= effective {
		return nil
	}
	if overSince.IsZero() {
		return nil // first breach: admitted to open the grace window
	}
	if !GraceExpired(overSince, now, grace) {
		return nil // still inside the grace window
	}
	return api.ErrOverLimit
}

// BuildStatus assembles the quota read model from facts read at one instant.
// Effective is the policy-capped capacity; OverLimit is true either once the
// clock has started or the current facts still exceed the effective grant;
// ReadOnly follows the grace-expired verdict of the clock.
func BuildStatus(userID string, base, effective, used, reserved, granted, dailyUsed, dailyBudget int64, overSince time.Time, grace time.Duration, now time.Time) api.QuotaStatus {
	over := !overSince.IsZero() || used+reserved > effective
	graceExpired := over && !overSince.IsZero() && GraceExpired(overSince, now, grace)
	return api.QuotaStatus{
		UserID:           userID,
		UsedBytes:        used,
		ReservedBytes:    reserved,
		EffectiveBytes:   effective,
		BaseBytes:        base,
		DailyUsedBytes:   dailyUsed,
		DailyBudgetBytes: dailyBudget,
		OverLimitSince:   overSince,
		OverLimit:        over,
		GraceExpired:     graceExpired,
		ReadOnly:         graceExpired,
	}
}

// DayKey returns the UTC calendar day a timestamp belongs to, used for the
// per-day upload budget ledger partition.
func DayKey(now time.Time) string {
	return now.UTC().Format("2006-01-02")
}
