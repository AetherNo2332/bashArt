package quota

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/storagequota/api"
)

type fakeRows struct {
	reservations map[string]api.Reservation
	used         int64
	excluded     int64
	granted      int64
	overSince    time.Time
	now          time.Time
}

func newFakeRows() *fakeRows {
	return &fakeRows{reservations: map[string]api.Reservation{}, now: time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)}
}

func (f *fakeRows) rkey(userID, uploadKey string) string { return userID + "|" + uploadKey }

func (f *fakeRows) InsertReservation(_ context.Context, r api.Reservation) error {
	if _, ok := f.reservations[f.rkey(r.UserID, r.UploadKey)]; ok {
		return api.ErrInvalidInput
	}
	f.reservations[f.rkey(r.UserID, r.UploadKey)] = r
	return nil
}

func (f *fakeRows) Reservation(_ context.Context, userID, uploadKey string) (api.Reservation, error) {
	r, ok := f.reservations[f.rkey(userID, uploadKey)]
	if !ok {
		return api.Reservation{}, api.ErrNotFound
	}
	return r, nil
}

func (f *fakeRows) ReleaseReservation(_ context.Context, userID, uploadKey string) (api.Reservation, error) {
	k := f.rkey(userID, uploadKey)
	r, ok := f.reservations[k]
	if !ok {
		return api.Reservation{}, api.ErrNotFound
	}
	delete(f.reservations, k)
	return r, nil
}

func (f *fakeRows) Usage(_ context.Context, _, _ string, _ time.Time) (reserved, daily int64, err error) {
	for _, r := range f.reservations {
		reserved += r.Size
		daily += r.Size
	}
	return reserved, daily, nil
}

func (f *fakeRows) State(_ context.Context, _ string) (used, granted int64, overSince time.Time, err error) {
	return f.used, f.granted, f.overSince, nil
}

func (f *fakeRows) CommitUsage(_ context.Context, _ string, size int64, _ time.Time) (time.Time, error) {
	f.used += size
	return f.overSince, nil
}

func (f *fakeRows) ReclaimUsage(_ context.Context, _ string, size int64, _ time.Time) error {
	f.used -= size
	if f.used < 0 {
		f.used = 0
	}
	f.overSince = time.Time{}
	return nil
}

// fakePolicy is a local PolicyReader test double. Effective and grace follow
// the same pure rules as the policy facade.
type fakePolicy struct {
	policy      api.StorageQuotaPolicy
	base        int64
	maxOverride *int64
}

func (f *fakePolicy) Policy(_ context.Context) (api.StorageQuotaPolicy, int64, error) {
	return f.policy, 1, nil
}

func (f *fakePolicy) ResolveBase(_ context.Context, _ string) (int64, string, *int64, error) {
	return f.base, "", f.maxOverride, nil
}

func (f *fakePolicy) EffectiveLimit(p api.StorageQuotaPolicy, base, granted int64, maxOverride *int64) int64 {
	total := base
	if granted > 0 {
		total += granted
	}
	if total < 0 {
		total = 0
	}
	ceiling := p.MaxUserBytes
	if maxOverride != nil && *maxOverride < ceiling {
		ceiling = *maxOverride
	}
	if total > ceiling {
		total = ceiling
	}
	return total
}

func (f *fakePolicy) GracePeriod(p api.StorageQuotaPolicy) time.Duration {
	days := p.GracePeriodDays
	if days <= 0 {
		days = api.DefaultGracePeriodDays
	}
	if days > api.MaxGracePeriodDays {
		days = api.MaxGracePeriodDays
	}
	return time.Duration(days) * 24 * time.Hour
}

func newTestQuota(t *testing.T, rows *fakeRows) *T {
	t.Helper()
	q, err := New(Deps{
		Rows: rows,
		Now:  func() time.Time { return rows.now },
		ExcludedBytes: func(_ context.Context, _ string) (int64, error) {
			return rows.excluded, nil
		},
	})
	if err != nil {
		t.Fatalf("new quota: %v", err)
	}
	return q
}

func TestReserveIdempotentAndSizeRefused(t *testing.T) {
	ctx := context.Background()
	rows := newFakeRows()
	q := newTestQuota(t, rows)

	first, err := q.ReserveUpload(ctx, api.UploadReserveRequest{UserID: "u1", UploadKey: "k1", SizeBytes: 100})
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	again, err := q.ReserveUpload(ctx, api.UploadReserveRequest{UserID: "u1", UploadKey: "k1", SizeBytes: 100})
	if err != nil {
		t.Fatalf("idempotent reserve: %v", err)
	}
	if again.ID != first.ID {
		t.Fatal("same-size reservation should be returned unchanged")
	}

	if _, err := q.ReserveUpload(ctx, api.UploadReserveRequest{UserID: "u1", UploadKey: "k1", SizeBytes: 200}); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("different size = %v, want ErrInvalidInput", err)
	}
}

func TestExpiredReservationReplaced(t *testing.T) {
	ctx := context.Background()
	rows := newFakeRows()
	q := newTestQuota(t, rows)

	if _, err := q.ReserveUpload(ctx, api.UploadReserveRequest{UserID: "u1", UploadKey: "k1", SizeBytes: 100}); err != nil {
		t.Fatalf("reserve: %v", err)
	}
	rows.now = rows.now.Add(api.ReservationTTL + time.Minute)
	second, err := q.ReserveUpload(ctx, api.UploadReserveRequest{UserID: "u1", UploadKey: "k1", SizeBytes: 120})
	if err != nil {
		t.Fatalf("replace expired: %v", err)
	}
	if second.Size != 120 || len(rows.reservations) != 1 {
		t.Fatalf("replaced reservation = %+v, rows=%d", second, len(rows.reservations))
	}
}

func TestCommitAndReclaim(t *testing.T) {
	ctx := context.Background()
	rows := newFakeRows()
	q := newTestQuota(t, rows)

	if _, err := q.ReserveUpload(ctx, api.UploadReserveRequest{UserID: "u1", UploadKey: "k1", SizeBytes: 100}); err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if err := q.CommitUpload(ctx, "u1", "k1", 100); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if rows.used != 100 {
		t.Fatalf("used = %d, want 100", rows.used)
	}
	if len(rows.reservations) != 0 {
		t.Fatalf("reservations after commit = %d, want 0", len(rows.reservations))
	}
	if err := q.ReclaimUsed(ctx, "u1", 40); err != nil {
		t.Fatalf("reclaim: %v", err)
	}
	if rows.used != 60 {
		t.Fatalf("used after reclaim = %d, want 60", rows.used)
	}
}

func TestStatusReadOnlyAfterExpiredGrace(t *testing.T) {
	ctx := context.Background()
	rows := newFakeRows()
	rows.used = api.DefaultBaseBytes + 1<<30
	rows.overSince = rows.now.Add(-api.StorageOverLimitGracePeriod).Add(-time.Minute)
	q := newTestQuota(t, rows)

	st, err := q.Status(ctx, "u1")
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if !st.ReadOnly || !st.GraceExpired || !st.OverLimit {
		t.Fatalf("status = %+v, want read-only", st)
	}
	if err := q.CanWrite(ctx, "u1", 10); !errors.Is(err, api.ErrOverLimit) {
		t.Fatalf("can write = %v, want ErrOverLimit", err)
	}
}

func TestNetCaliberSubtractsUserScopeBound(t *testing.T) {
	ctx := context.Background()
	rows := newFakeRows()
	rows.used = 1000  // gross committed
	rows.excluded = 300 // ready bytes bound to a user-scope OSS location
	q := newTestQuota(t, rows)

	st, err := q.Status(ctx, "u1")
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if st.UsedBytes != 700 {
		t.Fatalf("net used = %d, want 700 (gross 1000 minus excluded 300)", st.UsedBytes)
	}
}

func TestDailyBudgetRefused(t *testing.T) {
	ctx := context.Background()
	rows := newFakeRows()
	budgetPolicy := api.StorageQuotaPolicy{
		DefaultBaseBytes: api.DefaultBaseBytes,
		GracePeriodDays:  api.DefaultGracePeriodDays,
		DailyUploadBytes: 100,
		MaxUploadBytes:   api.DefaultMaxUploadBytes,
		MaxUserBytes:     api.DefaultMaxUserBytes,
	}
	q, err := New(Deps{
		Rows:  rows,
		Now:   func() time.Time { return rows.now },
		Policy: &fakePolicy{policy: budgetPolicy, base: budgetPolicy.DefaultBaseBytes},
	})
	if err != nil {
		t.Fatalf("new quota: %v", err)
	}
	rows.used = 0
	if _, err := q.ReserveUpload(ctx, api.UploadReserveRequest{UserID: "u1", UploadKey: "k1", SizeBytes: 90}); err != nil {
		t.Fatalf("first reserve: %v", err)
	}
	if _, err := q.ReserveUpload(ctx, api.UploadReserveRequest{UserID: "u1", UploadKey: "k2", SizeBytes: 20}); !errors.Is(err, api.ErrDailyBudgetExceeded) {
		t.Fatalf("second reserve = %v, want ErrDailyBudgetExceeded", err)
	}
}
