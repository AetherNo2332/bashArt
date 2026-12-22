// Package internal holds the pure migration arithmetic: the job state values,
// the retry backoff, the claim limit and the error classification. No IO, no
// state, no driver reference.
package internal

import (
	"errors"
	"fmt"
	"time"

	"bashart/backend/capability/assets/api"
)

// Job state values stored in storage_migration_jobs.status.
const (
	StatusPending   = "pending"
	StatusRunning   = "running"
	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"
)

// Error codes recorded on a failed migration job. The code is a stable machine
// token; the human message rides in last_error.
const (
	CodeNotFound               = "not_found"
	CodeLocationUnavailable    = "location_unavailable"
	CodeCredentialsUnavailable = "credentials_unavailable"
	CodeReadBackMismatch       = "read_back_mismatch"
	CodeObjectStoreFailed      = "object_store_failed"
	CodeResourceChanged        = "resource_changed"
)

// ErrReadBackMismatch marks a target object that could not be read back with
// the expected size/bytes after the copy.
var ErrReadBackMismatch = errors.New("migration read back mismatch")

// Backoff is the retry delay: 2^(min(attempts-1, maxShift)) * unit.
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

// Terminal reports whether an exhausted attempt must close the job failed: the
// retry budget is spent and the row is never claimed again automatically.
func Terminal(attempts, maxRetries int) bool {
	return attempts >= maxRetries
}

// Classify maps a worker error to a stable error code. Unknown failures are
// reported as a generic object-store failure rather than a fabricated cause.
func Classify(err error) string {
	switch {
	case errors.Is(err, api.ErrNotFound):
		return CodeNotFound
	case errors.Is(err, api.ErrLocationUnavailable):
		return CodeLocationUnavailable
	case errors.Is(err, api.ErrCredentialsUnavailable):
		return CodeCredentialsUnavailable
	case errors.Is(err, ErrReadBackMismatch):
		return CodeReadBackMismatch
	default:
		return CodeObjectStoreFailed
	}
}

// StoreError wraps a persistence failure in the capability sentinel.
func StoreError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, api.ErrStoreUnavailable) || errors.Is(err, api.ErrNotFound) ||
		errors.Is(err, api.ErrInvalidInput) {
		return err
	}
	return fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
}
