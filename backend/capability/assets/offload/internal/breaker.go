// Package internal holds the pure OSS-offload policy: the shared sliding-window
// breaker, the local budget rule, the retry backoff and the retention clock. No
// IO, no state.
package internal

import (
	"context"
	"errors"
	"fmt"
	"time"

	"bashart/backend/capability/assets/api"
)

// Shared breaker keys. The breaker lives in the shared cache, never in the
// process: every instance sees the same failures and the same open window.
const (
	FailureKey = "assets:offload:failures"
	OpenKey    = "assets:offload:breaker_open"
	BudgetKey  = "assets:offload:local_bytes"
)

// The breaker policy is fixed by the capability spec: 3 failures inside 5
// minutes open it for 5 minutes.
const (
	BreakerWindow   = 5 * time.Minute
	BreakerFailures = int64(3)
	BreakerOpenFor  = 5 * time.Minute
)

// KV is the narrow shared-cache port the breaker needs.
type KV interface {
	Incr(ctx context.Context, key string, delta int64, ttl time.Duration) (int64, error)
	Get(ctx context.Context, key string) (int64, bool, error)
	Del(ctx context.Context, keys ...string) error
}

// BreakerOpen reports whether the breaker is currently open for every instance.
func BreakerOpen(ctx context.Context, kv KV) bool {
	count, ok, err := kv.Get(ctx, OpenKey)
	if err != nil {
		// A cache outage must not silently disable the fallback: an unreadable
		// breaker is treated as open so writes go to the local safety net.
		return true
	}
	return ok && count > 0
}

// RecordFailure advances the sliding window and opens the breaker on the third
// failure inside the window.
func RecordFailure(ctx context.Context, kv KV) bool {
	count, err := kv.Incr(ctx, FailureKey, 1, BreakerWindow)
	if err != nil {
		return false
	}
	if count < BreakerFailures {
		return false
	}
	if _, err := kv.Incr(ctx, OpenKey, 1, BreakerOpenFor); err != nil {
		return false
	}
	return true
}

// RecordSuccess clears the failure window.
func RecordSuccess(ctx context.Context, kv KV) {
	_ = kv.Del(ctx, FailureKey)
}

// BudgetExceeded reports whether one more local copy would pass the local
// fallback budget.
func BudgetExceeded(used, size, budget int64) bool {
	if budget <= 0 {
		return false
	}
	return used+size > budget
}

// DiskTooSmall reports whether the copy would eat into the reserved free space.
func DiskTooSmall(free, size, minFree int64) bool {
	return free-size < minFree
}

// Backoff is the retry delay of a failed transfer: 2^(min(attempts-1,8)) * 15 s.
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

// ClaimLimit clamps a sweep to the batch size.
func ClaimLimit(limit, batch int) int {
	if batch <= 0 {
		batch = 32
	}
	if limit <= 0 || limit > batch {
		return batch
	}
	return limit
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
