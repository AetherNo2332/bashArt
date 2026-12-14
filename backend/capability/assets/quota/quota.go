// Package quota owns one invariant: a write is admitted only when the daily
// upload budget and the storage grant (plus the seven day over-limit grace)
// allow it. All of its state lives in the injected row and counter ports, so
// the answer is identical on every instance.
package quota

import (
	"context"
	"fmt"
	"time"

	"bashart/backend/capability/assets/api"
	"bashart/backend/capability/assets/quota/internal"
)

// reservations is the narrow row port this subpackage needs (satisfied by
// api.Reservations; declared locally because ports belong to the consumer).
type reservations interface {
	Insert(ctx context.Context, r api.Reservation) error
	Usage(ctx context.Context, userID, day string, now time.Time) (capacity, daily int64, err error)
	State(ctx context.Context, userID string) (used, granted int64, overSince time.Time, err error)
}

// counters is the narrow shared-cache port: atomic day counters and their
// invalidation.
type counters interface {
	Incr(ctx context.Context, key string, delta int64, ttl time.Duration) (int64, error)
	Get(ctx context.Context, key string) (int64, bool, error)
	Del(ctx context.Context, keys ...string) error
}

// Deps is the subpackage's complete dependency statement.
type Deps struct {
	Reservations   reservations
	Counters       counters
	Now            func() time.Time
	NewID          func() (string, error)
	DailyBudget    int64
	ReservationTTL time.Duration
}

// T is the quota facade. Its fields are frozen at construction and never
// mutated, so every method may be called concurrently.
type T struct {
	reservations   reservations
	counters       counters
	now            func() time.Time
	newID          func() (string, error)
	dailyBudget    int64
	reservationTTL time.Duration
}

// facts is one consistent read of the quota inputs.
type facts struct {
	used      int64
	granted   int64
	overSince time.Time
	reserved  int64
	dailyUsed int64
}

// New validates the ports and freezes the policy values.
func New(deps Deps) (*T, error) {
	if deps.Reservations == nil || deps.Counters == nil {
		return nil, fmt.Errorf("%w: quota needs Reservations and Counters", api.ErrInvalidInput)
	}
	if deps.Now == nil || deps.NewID == nil {
		return nil, fmt.Errorf("%w: quota needs Now and NewID", api.ErrInvalidInput)
	}
	ttl := deps.ReservationTTL
	if ttl <= 0 {
		ttl = 90 * time.Minute
	}
	return &T{
		reservations:   deps.Reservations,
		counters:       deps.Counters,
		now:            deps.Now,
		newID:          deps.NewID,
		dailyBudget:    deps.DailyBudget,
		reservationTTL: ttl,
	}, nil
}

// Status reports capacity, reserved, daily usage and the grace state.
func (t *T) Status(ctx context.Context, userID string) (api.QuotaStatus, error) {
	if userID == "" {
		return api.QuotaStatus{}, fmt.Errorf("%w: user_id is required", api.ErrInvalidInput)
	}
	f, err := t.read(ctx, userID)
	if err != nil {
		return api.QuotaStatus{}, err
	}
	return internal.BuildStatus(userID, f.used, f.reserved, f.granted, f.dailyUsed, t.dailyBudget, f.overSince, t.now()), nil
}

// CanWrite is the admission check without side effects.
func (t *T) CanWrite(ctx context.Context, userID string, size int64) error {
	if userID == "" {
		return fmt.Errorf("%w: user_id is required", api.ErrInvalidInput)
	}
	f, err := t.read(ctx, userID)
	if err != nil {
		return err
	}
	return internal.Evaluate(f.used, f.reserved, f.granted, f.dailyUsed, t.dailyBudget, f.overSince, t.now(), size)
}

// Reserve admits one upload and records the bytes it promises. The row is the
// durable fact; the shared counter is the fast path, invalidated on any failure.
func (t *T) Reserve(ctx context.Context, req api.UploadRequest) (api.Reservation, error) {
	if req.UserID == "" || req.UploadKey == "" {
		return api.Reservation{}, fmt.Errorf("%w: user_id and upload_key are required", api.ErrInvalidInput)
	}
	if req.TotalSize <= 0 {
		return api.Reservation{}, fmt.Errorf("%w: total_size must be positive", api.ErrInvalidInput)
	}
	now := t.now()
	f, err := t.read(ctx, req.UserID)
	if err != nil {
		return api.Reservation{}, err
	}
	if err := internal.Evaluate(f.used, f.reserved, f.granted, f.dailyUsed, t.dailyBudget, f.overSince, now, req.TotalSize); err != nil {
		return api.Reservation{}, err
	}

	// Atomic shared counter first: it is the cross-instance fast path. A counter
	// failure degrades to the durable row instead of blocking the upload.
	day := internal.Day(now)
	key := internal.DayKey(req.UserID, day)
	count, kvErr := t.counters.Incr(ctx, key, req.TotalSize, internal.UntilEndOfDay(now))
	if kvErr == nil && t.dailyBudget > 0 && count > t.dailyBudget {
		_ = t.counters.Del(ctx, key)
		return api.Reservation{}, fmt.Errorf("%w: daily budget %d bytes, counter reached %d",
			api.ErrDailyBudgetExceeded, t.dailyBudget, count)
	}

	id, err := t.newID()
	if err != nil {
		if kvErr == nil {
			_ = t.counters.Del(ctx, key)
		}
		return api.Reservation{}, err
	}
	reservation := api.Reservation{
		ID:        id,
		UserID:    req.UserID,
		Size:      req.TotalSize,
		Day:       day,
		ExpiresAt: now.Add(t.reservationTTL),
		CreatedAt: now,
	}
	if err := t.reservations.Insert(ctx, reservation); err != nil {
		if kvErr == nil {
			_ = t.counters.Del(ctx, key)
		}
		return api.Reservation{}, internal.StoreError(err)
	}
	return reservation, nil
}

// read loads every quota input once. The shared counter wins over the row when
// it is higher, because it is incremented atomically before the row lands.
func (t *T) read(ctx context.Context, userID string) (facts, error) {
	now := t.now()
	used, granted, overSince, err := t.reservations.State(ctx, userID)
	if err != nil {
		return facts{}, internal.StoreError(err)
	}
	day := internal.Day(now)
	reserved, daily, err := t.reservations.Usage(ctx, userID, day, now)
	if err != nil {
		return facts{}, internal.StoreError(err)
	}
	dailyUsed := daily
	if count, ok, kvErr := t.counters.Get(ctx, internal.DayKey(userID, day)); kvErr == nil && ok && count > dailyUsed {
		dailyUsed = count
	}
	return facts{used: used, granted: granted, overSince: overSince, reserved: reserved, dailyUsed: dailyUsed}, nil
}
