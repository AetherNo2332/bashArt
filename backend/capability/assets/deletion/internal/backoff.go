// Package internal holds the pure deletion arithmetic: the retry backoff, the
// claim limit and the error wrapper. No IO, no state.
package internal

import (
	"errors"
	"fmt"
	"time"

	"bashart/backend/capability/assets/api"
)

// Backoff is the outbox retry delay: 2^(min(attempts-1, maxShift)) * unit.
func Backoff(attempts int, unit time.Duration, maxShift int) time.Duration {
	if attempts < 1 {
		attempts = 1
	}
	if maxShift < 0 {
		maxShift = 0
	}
	shift := attempts - 1
	if shift > maxShift {
		shift = maxShift
	}
	if unit <= 0 {
		unit = 15 * time.Second
	}
	return unit * time.Duration(int64(1)<<uint(shift))
}

// ClaimLimit clamps a sweep to the batch size. A non-positive request means
// "one batch".
func ClaimLimit(limit, batch int) int {
	if batch <= 0 {
		batch = 32
	}
	if limit <= 0 || limit > batch {
		return batch
	}
	return limit
}

// NextAttempt is the instant a failed job may be claimed again.
func NextAttempt(now time.Time, attempts int, unit time.Duration, maxShift int) time.Time {
	return now.Add(Backoff(attempts, unit, maxShift)).UTC()
}

// StoreError wraps a persistence failure in the capability sentinel.
func StoreError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, api.ErrStoreUnavailable) || errors.Is(err, api.ErrNotFound) ||
		errors.Is(err, api.ErrInvalidInput) || errors.Is(err, api.ErrDeletionPending) ||
		errors.Is(err, api.ErrReferenced) {
		return err
	}
	return fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
}
