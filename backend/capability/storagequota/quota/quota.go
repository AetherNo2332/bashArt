// axis: storagequota.quota | root: T

// Package quota enforces the admission invariant: effective capacity, the daily
// upload budget, the over-limit grace clock, and the reservation lifecycle.
// Persistence lives behind the narrow RowsPort; the evaluation rules live in
// internal/ and stay pure. Capacity facts are resolved through the injected
// policy reader; a nil reader serves the built-in default policy.
package quota

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"time"

	"bashart/backend/capability/storagequota/api"
	"bashart/backend/capability/storagequota/quota/internal"
	"bashart/backend/foundation/id"
)

// RowsPort is the narrow persistence slice the admission invariant needs. The
// store adapter satisfies it; tests substitute an in-memory fake.
type RowsPort interface {
	InsertReservation(ctx context.Context, r api.Reservation) error
	Reservation(ctx context.Context, userID, uploadKey string) (api.Reservation, error)
	ReleaseReservation(ctx context.Context, userID, uploadKey string) (api.Reservation, error)
	Usage(ctx context.Context, userID, day string, now time.Time) (reserved, daily int64, err error)
	State(ctx context.Context, userID string) (used, granted int64, overSince time.Time, err error)
	CommitUsage(ctx context.Context, userID string, size int64, now time.Time) (time.Time, error)
	ReclaimUsage(ctx context.Context, userID string, size int64, now time.Time) error
}

// PolicyReader is the capacity-policy slice the admission invariant consumes.
// It is kept local so a sibling capability's contract type never crosses this
// boundary; the module injects the policy facade behind it.
type PolicyReader interface {
	// Policy reads the current policy document (already normalized).
	Policy(ctx context.Context) (api.StorageQuotaPolicy, int64, error)
	// ResolveBase resolves the account's base capacity, its plan code and any
	// per-user MaxBytes override.
	ResolveBase(ctx context.Context, userID string) (base int64, planCode string, maxOverride *int64, err error)
	// EffectiveLimit caps the effective capacity at the policy max and any
	// per-user MaxBytes override.
	EffectiveLimit(policy api.StorageQuotaPolicy, base, granted int64, maxOverride *int64) int64
	// GracePeriod translates the configured grace window into a duration.
	GracePeriod(policy api.StorageQuotaPolicy) time.Duration
}

// Deps freezes the quota invariant's external inputs. RowsPort is the only
// stateful fact; Now, NewID, the policy reader and the exclusion lookup are
// injected for deterministic tests.
type Deps struct {
	Rows RowsPort
	Now  func() time.Time
	// NewID mints reservation identities. Nil falls back to a crypto-random
	// UUIDv4 generator seeded from Now.
	NewID func() (string, error)
	// ReservationTTL is the uncommitted reservation lifetime; zero falls back
	// to the api default.
	ReservationTTL time.Duration
	// Policy resolves the capacity policy per account. Nil serves the built-in
	// default policy.
	Policy PolicyReader
	// ExcludedBytes returns the ready bytes bound to the caller's own
	// (user-scope) OSS location, excluded from the account quota net caliber.
	// Nil treats the exclusion as zero.
	ExcludedBytes func(ctx context.Context, userID string) (int64, error)
}

// T is the immutable quota invariant holder. It holds no mutable state: every
// fact is read through Rows and the policy reader at call time.
type T struct {
	rows          RowsPort
	now           func() time.Time
	newID         func() (string, error)
	ttl           time.Duration
	policy        PolicyReader
	excludedBytes func(ctx context.Context, userID string) (int64, error)
}

// New validates and freezes the quota holder. A missing Rows port or clock is
// an immediate construction error; other defaults are filled in.
func New(deps Deps) (*T, error) {
	if deps.Rows == nil {
		return nil, fmt.Errorf("quota: Rows port is required")
	}
	if deps.Now == nil {
		return nil, fmt.Errorf("quota: Now clock is required")
	}
	newID := deps.NewID
	if newID == nil {
		gen, err := id.New(id.Deps{Now: deps.Now, Rand: rand.Reader})
		if err != nil {
			return nil, fmt.Errorf("quota: id generator: %w", err)
		}
		newID = gen.UUIDv4
	}
	ttl := deps.ReservationTTL
	if ttl == 0 {
		ttl = api.ReservationTTL
	}
	return &T{
		rows:          deps.Rows,
		now:           deps.Now,
		newID:         newID,
		ttl:           ttl,
		policy:        deps.Policy,
		excludedBytes: deps.ExcludedBytes,
	}, nil
}

// defaultPolicy builds the built-in fail-safe policy from the api constants.
func defaultPolicy() api.StorageQuotaPolicy {
	return api.StorageQuotaPolicy{
		DefaultBaseBytes: api.DefaultBaseBytes,
		GracePeriodDays:  api.DefaultGracePeriodDays,
		DailyUploadBytes: api.DefaultDailyUploadBytes,
		MaxUploadBytes:   api.DefaultMaxUploadBytes,
		MaxUserBytes:     api.DefaultMaxUserBytes,
		Plans:            []api.PlanCapacity{},
		Overrides:        []api.UserCapacityOverride{},
	}
}

// currentPolicy reads the policy through the injected reader; a nil reader or a
// reader failure falls back to the built-in default rather than failing closed.
func (t *T) currentPolicy(ctx context.Context) (api.StorageQuotaPolicy, error) {
	if t.policy == nil {
		return defaultPolicy(), nil
	}
	policy, _, err := t.policy.Policy(ctx)
	if err != nil {
		return defaultPolicy(), nil
	}
	return policy, nil
}

// effective caps base + active grants at the policy max and any per-user
// override. The nil-reader path clamps to the built-in max user capacity.
func (t *T) effective(policy api.StorageQuotaPolicy, base, granted int64, maxOverride *int64) int64 {
	if t.policy == nil {
		if base < 0 {
			base = 0
		}
		if granted < 0 {
			granted = 0
		}
		total := base + granted
		if total < 0 {
			total = 0
		}
		if total > policy.MaxUserBytes {
			total = policy.MaxUserBytes
		}
		return total
	}
	return t.policy.EffectiveLimit(policy, base, granted, maxOverride)
}

// grace resolves the policy grace duration; the nil-reader path uses the
// built-in default window.
func (t *T) grace(policy api.StorageQuotaPolicy) time.Duration {
	if t.policy == nil {
		return time.Duration(api.DefaultGracePeriodDays) * 24 * time.Hour
	}
	return t.policy.GracePeriod(policy)
}

// facts reads the current policy plus gross committed used, reserved, granted,
// daily usage, the grace clock, the resolved base and the policy-capped
// effective capacity for one account in one instant. The returned used is the
// net caliber: gross committed minus the user-scope bound bytes supplied by
// the exclusion port.
func (t *T) facts(ctx context.Context, userID string) (policy api.StorageQuotaPolicy, used, reserved, granted, dailyUsed int64, overSince time.Time, base, effective int64, grace time.Duration, err error) {
	now := t.now()
	gross, granted, overSince, err := t.rows.State(ctx, userID)
	if err != nil {
		return api.StorageQuotaPolicy{}, 0, 0, 0, 0, time.Time{}, 0, 0, 0, err
	}
	reserved, dailyUsed, err = t.rows.Usage(ctx, userID, internal.DayKey(now), now)
	if err != nil {
		return api.StorageQuotaPolicy{}, 0, 0, 0, 0, time.Time{}, 0, 0, 0, err
	}
	excluded := int64(0)
	if t.excludedBytes != nil {
		excluded, err = t.excludedBytes(ctx, userID)
		if err != nil {
			return api.StorageQuotaPolicy{}, 0, 0, 0, 0, time.Time{}, 0, 0, 0, err
		}
	}
	used = gross - excluded
	if used < 0 {
		used = 0
	}
	policy, err = t.currentPolicy(ctx)
	if err != nil {
		return api.StorageQuotaPolicy{}, 0, 0, 0, 0, time.Time{}, 0, 0, 0, err
	}
	var maxOverride *int64
	if t.policy != nil {
		base, _, maxOverride, err = t.policy.ResolveBase(ctx, userID)
		if err != nil {
			return api.StorageQuotaPolicy{}, 0, 0, 0, 0, time.Time{}, 0, 0, 0, err
		}
	} else {
		base = policy.DefaultBaseBytes
	}
	effective = t.effective(policy, base, granted, maxOverride)
	grace = t.grace(policy)
	return policy, used, reserved, granted, dailyUsed, overSince, base, effective, grace, nil
}

// Status assembles the quota read model for one account.
func (t *T) Status(ctx context.Context, userID string) (api.QuotaStatus, error) {
	if userID == "" {
		return api.QuotaStatus{}, api.ErrInvalidInput
	}
	policy, used, reserved, granted, dailyUsed, overSince, base, effective, grace, err := t.facts(ctx, userID)
	if err != nil {
		return api.QuotaStatus{}, err
	}
	return internal.BuildStatus(userID, base, effective, used, reserved, granted, dailyUsed, policy.DailyUploadBytes, overSince, grace, t.now()), nil
}

// CanWrite evaluates an admitted size against the current facts without
// recording a reservation.
func (t *T) CanWrite(ctx context.Context, userID string, size int64) error {
	if userID == "" {
		return api.ErrInvalidInput
	}
	policy, used, reserved, _, dailyUsed, overSince, _, effective, grace, err := t.facts(ctx, userID)
	if err != nil {
		return err
	}
	return internal.Evaluate(used, reserved, effective, dailyUsed, policy.DailyUploadBytes, overSince, t.now(), grace, size)
}

// ReserveUpload records one admission promise before bytes move. It is
// idempotent on (user_id, upload_key): a live reservation of the same size is
// returned unchanged; a live reservation of another size is refused; an
// expired one is released and replaced.
func (t *T) ReserveUpload(ctx context.Context, req api.UploadReserveRequest) (api.Reservation, error) {
	if req.UserID == "" || req.UploadKey == "" {
		return api.Reservation{}, api.ErrInvalidInput
	}
	if req.SizeBytes <= 0 {
		return api.Reservation{}, api.ErrInvalidInput
	}
	now := t.now()

	if existing, err := t.rows.Reservation(ctx, req.UserID, req.UploadKey); err == nil {
		if now.Before(existing.ExpiresAt) {
			if existing.Size == req.SizeBytes {
				return existing, nil
			}
			return api.Reservation{}, api.ErrInvalidInput
		}
		// Expired: release it before replacing.
		_, _ = t.rows.ReleaseReservation(ctx, req.UserID, req.UploadKey)
	} else if !errors.Is(err, api.ErrNotFound) {
		return api.Reservation{}, err
	}

	policy, used, reserved, _, dailyUsed, overSince, _, effective, grace, err := t.facts(ctx, req.UserID)
	if err != nil {
		return api.Reservation{}, err
	}
	if err := internal.Evaluate(used, reserved, effective, dailyUsed, policy.DailyUploadBytes, overSince, now, grace, req.SizeBytes); err != nil {
		return api.Reservation{}, err
	}

	id, err := t.newID()
	if err != nil {
		return api.Reservation{}, api.ErrStoreUnavailable
	}
	reservation := api.Reservation{
		ID:        id,
		UserID:    req.UserID,
		UploadKey: req.UploadKey,
		Size:      req.SizeBytes,
		Day:       internal.DayKey(now),
		ExpiresAt: now.Add(t.ttl),
		CreatedAt: now,
	}
	if err := t.rows.InsertReservation(ctx, reservation); err != nil {
		if errors.Is(err, api.ErrInvalidInput) {
			// A live reservation won the unique-key race: return its row.
			if winner, readErr := t.rows.Reservation(ctx, req.UserID, req.UploadKey); readErr == nil {
				return winner, nil
			}
		}
		return api.Reservation{}, err
	}
	return reservation, nil
}

// ReleaseUpload releases the promise of an upload that will not complete.
func (t *T) ReleaseUpload(ctx context.Context, userID, uploadKey string) error {
	if userID == "" || uploadKey == "" {
		return api.ErrInvalidInput
	}
	_, err := t.rows.ReleaseReservation(ctx, userID, uploadKey)
	if errors.Is(err, api.ErrNotFound) {
		return nil
	}
	return err
}

// CommitUpload consumes the live promise and moves the size onto the committed
// used counter. A missing promise does not block the counter update.
func (t *T) CommitUpload(ctx context.Context, userID, uploadKey string, size int64) error {
	if userID == "" || size <= 0 {
		return api.ErrInvalidInput
	}
	if uploadKey != "" {
		if _, err := t.rows.ReleaseReservation(ctx, userID, uploadKey); err != nil && !errors.Is(err, api.ErrNotFound) {
			return err
		}
	}
	_, err := t.rows.CommitUsage(ctx, userID, size, t.now())
	return err
}

// ReclaimUsed subtracts bytes freed by a committed resource being deleted and
// clears the grace clock once back within the grant.
func (t *T) ReclaimUsed(ctx context.Context, userID string, size int64) error {
	if userID == "" || size <= 0 {
		return api.ErrInvalidInput
	}
	return t.rows.ReclaimUsage(ctx, userID, size, t.now())
}
