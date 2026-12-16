// Package internal holds the pure quota arithmetic of the quota subpackage:
// the daily budget rule, the seven day over-limit grace rule and the shared
// counter key layout. No IO, no state.
package internal

import (
	"errors"
	"fmt"
	"time"

	"bashart/backend/capability/assets/api"
)

// Day is the UTC calendar day a reservation is booked on. One definition for
// every instance, so two hosts never disagree about "today".
func Day(t time.Time) string { return t.UTC().Format("2006-01-02") }

// DayKey is the shared atomic counter key of one user and one day.
func DayKey(userID, day string) string {
	return "assets:quota:day:" + userID + ":" + day
}

// UntilEndOfDay is the TTL of the day counter: it must not outlive its day.
func UntilEndOfDay(t time.Time) time.Duration {
	utc := t.UTC()
	end := time.Date(utc.Year(), utc.Month(), utc.Day(), 0, 0, 0, 0, time.UTC).Add(24 * time.Hour)
	if !end.After(utc) {
		return time.Minute
	}
	return end.Sub(utc)
}

// DayTTL is the remaining lifetime of the shared counter of one UTC day: until
// that day ends. It is zero when the day is already over (and its key expired),
// which tells a rollback that there is no live counter left to adjust.
func DayTTL(day string, now time.Time) time.Duration {
	start, err := time.Parse("2006-01-02", day)
	if err != nil {
		return 0
	}
	end := start.Add(24 * time.Hour)
	if !end.After(now) {
		return 0
	}
	return end.Sub(now)
}

// GraceExpired reports whether the seven day write grace is over. The window is
// half-open: writes are still allowed one nanosecond before overSince+grace and
// refused from overSince+grace onwards.
func GraceExpired(overSince, now time.Time) bool {
	if overSince.IsZero() {
		return false
	}
	return !now.Before(overSince.Add(api.StorageOverLimitGracePeriod))
}

// EffectiveGrant resolves the stored grant to the capacity the rule applies.
// A missing or zero grant is NOT unlimited: it selects the finite default base
// grant. Only a positive user_storage_grants row replaces that default.
func EffectiveGrant(granted int64) int64 {
	if granted > 0 {
		return granted
	}
	return api.DefaultStorageGrantBytes
}

// Evaluate is the single write-admission rule of the capability. size is the
// number of bytes the caller is about to add; zero asks whether the account is
// currently writable without adding any bytes (ingest passes the remainder not
// covered by the upload's own live reservation, which is already counted in
// reserved and dailyUsed). Negative sizes are invalid.
func Evaluate(used, reserved, granted, dailyUsed, dailyBudget int64, overSince, now time.Time, size int64) error {
	if size < 0 {
		return fmt.Errorf("%w: size must not be negative", api.ErrInvalidInput)
	}
	if dailyBudget > 0 && dailyUsed+size > dailyBudget {
		return fmt.Errorf("%w: daily budget %d bytes, already used %d, requested %d",
			api.ErrDailyBudgetExceeded, dailyBudget, dailyUsed, size)
	}
	granted = EffectiveGrant(granted)
	if used+reserved+size <= granted {
		return nil
	}
	// First breach: the grace window starts now and the write is still allowed.
	if overSince.IsZero() {
		return nil
	}
	if !GraceExpired(overSince, now) {
		return nil
	}
	return fmt.Errorf("%w: used %d + reserved %d of %d, grace expired at %s",
		api.ErrOverLimit, used, reserved, granted, overSince.Add(api.StorageOverLimitGracePeriod).UTC().Format(time.RFC3339))
}

// BuildStatus projects the same inputs onto the read model.
func BuildStatus(userID string, used, reserved, granted, dailyUsed, dailyBudget int64, overSince, now time.Time) api.QuotaStatus {
	granted = EffectiveGrant(granted)
	return api.QuotaStatus{
		UserID:           userID,
		UsedBytes:        used,
		ReservedBytes:    reserved,
		GrantedBytes:     granted,
		DailyUsedBytes:   dailyUsed,
		DailyBudgetBytes: dailyBudget,
		OverLimitSince:   overSince,
		OverLimit:        used+reserved > granted || !overSince.IsZero(),
		GraceExpired:     GraceExpired(overSince, now),
	}
}

// StoreError wraps a persistence failure in the capability sentinel.
func StoreError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, api.ErrStoreUnavailable) || errors.Is(err, api.ErrNotFound) {
		return err
	}
	return fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
}
