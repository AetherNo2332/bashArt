// Package quota owns one invariant: a write is admitted only when the daily
// upload budget and the storage grant (plus the seven day over-limit grace)
// allow it. All of its state lives in the injected row and counter ports, so
// the answer is identical on every instance.
package quota

import (
	"context"
	"errors"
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
	Reservation(ctx context.Context, userID, uploadKey string) (api.Reservation, error)
	Release(ctx context.Context, userID, uploadKey string, now time.Time) (api.Reservation, error)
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
// durable fact; the shared counter is the fast path, rolled back on any failure.
// It is idempotent on (user_id, upload_key): a live reservation of the same size
// is returned unchanged, a live reservation of another size is ErrInvalidInput,
// and an expired one is released (subtracting only its own share of the day
// counter) and replaced.
func (t *T) Reserve(ctx context.Context, req api.UploadRequest) (api.Reservation, error) {
	if req.UserID == "" || req.UploadKey == "" {
		return api.Reservation{}, fmt.Errorf("%w: user_id and upload_key are required", api.ErrInvalidInput)
	}
	if req.TotalSize <= 0 {
		return api.Reservation{}, fmt.Errorf("%w: total_size must be positive", api.ErrInvalidInput)
	}
	now := t.now()
	day := internal.Day(now)
	key := internal.DayKey(req.UserID, day)

	existing, err := t.reservations.Reservation(ctx, req.UserID, req.UploadKey)
	switch {
	case err == nil:
		if existing.ExpiresAt.After(now) {
			// A live reservation is only the same booking when the size matches;
			// silently keeping a smaller promise would under-reserve the upload.
			if existing.Size != req.TotalSize {
				return api.Reservation{}, fmt.Errorf("%w: upload %q already has a live %d byte reservation, requested %d",
					api.ErrInvalidInput, req.UploadKey, existing.Size, req.TotalSize)
			}
			return existing, nil
		}
		// The old promise expired: drop its row, roll back only its share of the
		// day counter, then admit this request as a fresh reservation.
		released, relErr := t.reservations.Release(ctx, req.UserID, req.UploadKey, now)
		if relErr != nil && !errors.Is(relErr, api.ErrNotFound) {
			return api.Reservation{}, internal.StoreError(relErr)
		}
		if relErr == nil {
			t.rollbackCounter(ctx, released, now)
		}
	case errors.Is(err, api.ErrNotFound):
	default:
		return api.Reservation{}, internal.StoreError(err)
	}

	f, err := t.read(ctx, req.UserID)
	if err != nil {
		return api.Reservation{}, err
	}
	if err := internal.Evaluate(f.used, f.reserved, f.granted, f.dailyUsed, t.dailyBudget, f.overSince, now, req.TotalSize); err != nil {
		return api.Reservation{}, err
	}

	// Atomic shared counter first: it is the cross-instance fast path. A counter
	// failure degrades to the durable row instead of blocking the upload.
	count, kvErr := t.counters.Incr(ctx, key, req.TotalSize, internal.UntilEndOfDay(now))
	if kvErr == nil && t.dailyBudget > 0 && count > t.dailyBudget {
		// Roll back only this request's increment: deleting the whole key would
		// erase the day's other reservations from the fast path.
		t.undoCounter(ctx, key, req.TotalSize, internal.UntilEndOfDay(now))
		return api.Reservation{}, fmt.Errorf("%w: daily budget %d bytes, counter reached %d",
			api.ErrDailyBudgetExceeded, t.dailyBudget, count)
	}

	// rollback undoes exactly the increment this call made.
	rollback := func() {
		if kvErr == nil {
			t.undoCounter(ctx, key, req.TotalSize, internal.UntilEndOfDay(now))
		}
	}

	id, err := t.newID()
	if err != nil {
		rollback()
		return api.Reservation{}, err
	}
	reservation := api.Reservation{
		ID:        id,
		UserID:    req.UserID,
		UploadKey: req.UploadKey,
		Size:      req.TotalSize,
		Day:       day,
		ExpiresAt: now.Add(t.reservationTTL),
		CreatedAt: now,
	}
	if err := t.reservations.Insert(ctx, reservation); err != nil {
		rollback()
		// A concurrent Reserve for the same upload won the unique
		// (user_id, upload_key) index: return the live winner without charging.
		if winner, readErr := t.reservations.Reservation(ctx, req.UserID, req.UploadKey); readErr == nil && winner.ExpiresAt.After(now) {
			return winner, nil
		}
		return api.Reservation{}, internal.StoreError(err)
	}
	return reservation, nil
}

// Release cancels one uncommitted reservation and returns exactly its share of
// the shared day counter. Idempotent on (user_id, upload_key): an absent or
// already-released reservation is a no-op, so a retry can never subtract the
// same reservation twice. Only the caller whose durable Release removed the row
// receives the released reservation and therefore rolls the counter back; the
// rest of the day's counter (including bytes of uploads already consumed today,
// which only the counter remembers) survives. The subtraction is clamped at
// zero and expires at the end of the reservation's UTC day.
func (t *T) Release(ctx context.Context, userID, uploadKey string) error {
	if userID == "" || uploadKey == "" {
		return fmt.Errorf("%w: user_id and upload_key are required", api.ErrInvalidInput)
	}
	now := t.now()
	released, err := t.reservations.Release(ctx, userID, uploadKey, now)
	if errors.Is(err, api.ErrNotFound) {
		return nil
	}
	if err != nil {
		return internal.StoreError(err)
	}
	t.rollbackCounter(ctx, released, now)
	return nil
}

// undoCounter subtracts delta from one day counter, clamping a negative result
// back to zero (a concurrent rollback may already have taken the count below
// it). It never deletes the key: the counter also carries the bytes of today's
// already-consumed reservations, which only the counter remembers.
func (t *T) undoCounter(ctx context.Context, key string, delta int64, ttl time.Duration) {
	if delta <= 0 {
		return
	}
	if remaining, err := t.counters.Incr(ctx, key, -delta, ttl); err == nil && remaining < 0 {
		_, _ = t.counters.Incr(ctx, key, -remaining, ttl)
	}
}

// rollbackCounter returns one released reservation's bytes to the shared day
// counter without touching the rest of the day. Deleting the whole key would
// drop the bytes of uploads that were reserved and then registered earlier
// today (their reservation row is gone, so only the counter remembers them) and
// reset the daily budget. A missing or already-expired counter is left alone:
// the durable live-reservation sum remains the fallback. The subtraction is
// clamped to the current count so the counter never goes negative.
func (t *T) rollbackCounter(ctx context.Context, released api.Reservation, now time.Time) {
	if released.Size <= 0 || released.Day == "" {
		return
	}
	ttl := internal.DayTTL(released.Day, now)
	if ttl <= 0 {
		return
	}
	key := internal.DayKey(released.UserID, released.Day)
	count, ok, err := t.counters.Get(ctx, key)
	if err != nil || !ok {
		return
	}
	delta := released.Size
	if delta > count {
		delta = count
	}
	t.undoCounter(ctx, key, delta, ttl)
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
