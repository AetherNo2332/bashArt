package quota

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
)

type stateRow struct {
	used      int64
	granted   int64
	overSince time.Time
}

// fakeReservations is a zero-IO api.Reservations.
type fakeReservations struct {
	mu         sync.Mutex
	states     map[string]stateRow
	rows       []api.Reservation
	insertErr  error
	usageErr   error
	releaseErr error
}

func (f *fakeReservations) Insert(_ context.Context, r api.Reservation) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.insertErr != nil {
		return f.insertErr
	}
	f.rows = append(f.rows, r)
	return nil
}

func (f *fakeReservations) Usage(_ context.Context, userID, day string, now time.Time) (int64, int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.usageErr != nil {
		return 0, 0, f.usageErr
	}
	var capacity, daily int64
	for _, r := range f.rows {
		if r.UserID != userID || !r.ExpiresAt.After(now) {
			continue
		}
		capacity += r.Size
		if r.Day == day {
			daily += r.Size
		}
	}
	return capacity, daily, nil
}

func (f *fakeReservations) State(_ context.Context, userID string) (int64, int64, time.Time, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	row := f.states[userID]
	return row.used, row.granted, row.overSince, nil
}

func (f *fakeReservations) Reservation(_ context.Context, userID, uploadKey string) (api.Reservation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.rows {
		if r.UserID == userID && r.UploadKey == uploadKey {
			return r, nil
		}
	}
	return api.Reservation{}, api.ErrNotFound
}

func (f *fakeReservations) Release(_ context.Context, userID, uploadKey string, _ time.Time) (api.Reservation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.releaseErr != nil {
		return api.Reservation{}, f.releaseErr
	}
	for i, r := range f.rows {
		if r.UserID == userID && r.UploadKey == uploadKey {
			f.rows = append(f.rows[:i], f.rows[i+1:]...)
			return r, nil
		}
	}
	return api.Reservation{}, api.ErrNotFound
}

// fakeCounters is a zero-IO api.KV. hideGet simulates the cross-instance race
// where the admission read has already happened before another instance's
// increment lands: Get still reports no usage while Incr sees the shared value.
type fakeCounters struct {
	mu         sync.Mutex
	values     map[string]int64
	incrErr    error
	dels       []string
	hideGet    bool
	incrDeltas []int64
	ttls       []time.Duration
}

func (f *fakeCounters) Incr(_ context.Context, key string, delta int64, ttl time.Duration) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.incrErr != nil {
		return 0, f.incrErr
	}
	if f.values == nil {
		f.values = map[string]int64{}
	}
	f.incrDeltas = append(f.incrDeltas, delta)
	f.ttls = append(f.ttls, ttl)
	f.values[key] += delta
	return f.values[key], nil
}

func (f *fakeCounters) Get(_ context.Context, key string) (int64, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.hideGet {
		return 0, false, nil
	}
	v, ok := f.values[key]
	return v, ok, nil
}

func (f *fakeCounters) Del(_ context.Context, keys ...string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dels = append(f.dels, keys...)
	for _, k := range keys {
		delete(f.values, k)
	}
	return nil
}

func newQuota(t *testing.T, rows *fakeReservations, counters *fakeCounters, now time.Time, budget int64) *T {
	t.Helper()
	seq := 0
	inner, err := New(Deps{
		Reservations: rows,
		Counters:     counters,
		Now:          func() time.Time { return now },
		NewID: func() (string, error) {
			seq++
			return "res-" + string(rune('0'+seq)), nil
		},
		DailyBudget: budget,
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return inner
}

func TestNew_RequiresEveryPort(t *testing.T) {
	if _, err := New(Deps{}); err == nil {
		t.Fatal("empty Deps accepted")
	}
	if _, err := New(Deps{Reservations: &fakeReservations{}, Counters: &fakeCounters{}}); err == nil {
		t.Fatal("missing clock/id accepted")
	}
}

func TestCanWrite_RefusesAfterGraceWindowExpires(t *testing.T) {
	overSince := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		now  time.Time
		want error
	}{
		{"one_second_before_grace_end_is_allowed", overSince.Add(api.StorageOverLimitGracePeriod - time.Second), nil},
		{"exactly_at_grace_end_is_refused", overSince.Add(api.StorageOverLimitGracePeriod), api.ErrOverLimit},
		{"one_second_after_grace_end_is_refused", overSince.Add(api.StorageOverLimitGracePeriod + time.Second), api.ErrOverLimit},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rows := &fakeReservations{states: map[string]stateRow{"u1": {used: 900, granted: 1000, overSince: overSince}}}
			inner := newQuota(t, rows, &fakeCounters{}, tc.now, 0)
			err := inner.CanWrite(context.Background(), "u1", 200)
			if tc.want == nil {
				if err != nil {
					t.Fatalf("write refused inside grace: %v", err)
				}
				return
			}
			if !errors.Is(err, tc.want) {
				t.Fatalf("want %v, got %v", tc.want, err)
			}
		})
	}
}

func TestCanWrite_AllowsFirstBreachToStartTheGraceWindow(t *testing.T) {
	rows := &fakeReservations{states: map[string]stateRow{"u1": {used: 900, granted: 1000}}}
	inner := newQuota(t, rows, &fakeCounters{}, time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC), 0)
	if err := inner.CanWrite(context.Background(), "u1", 200); err != nil {
		t.Fatalf("first breach must open the grace window, got %v", err)
	}
}

func TestReserve_RefusesDailyBudgetOverflow(t *testing.T) {
	rows := &fakeReservations{states: map[string]stateRow{"u1": {granted: 1 << 20}}}
	inner := newQuota(t, rows, &fakeCounters{}, time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC), 100)
	err := func() error {
		_, err := inner.Reserve(context.Background(), api.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 101})
		return err
	}()
	if !errors.Is(err, api.ErrDailyBudgetExceeded) {
		t.Fatalf("want ErrDailyBudgetExceeded, got %v", err)
	}
	if len(rows.rows) != 0 {
		t.Fatalf("reservation inserted after budget refusal: %+v", rows.rows)
	}
}

func TestReserve_RefusesWhenCounterCrossesBudget(t *testing.T) {
	rows := &fakeReservations{states: map[string]stateRow{"u1": {granted: 1 << 20}}}
	// The read sees no daily usage (the row sum is 0 and hideGet hides the
	// shared counter), so admission passes. Another instance has already raised
	// the shared counter to 60; this request's +60 crosses the 100 byte budget
	// and must roll back by exactly its own increment, keeping the earlier 60
	// (a Del of the whole day would erase it).
	key := "assets:quota:day:u1:2026-12-14"
	counters := &fakeCounters{values: map[string]int64{key: 60}, hideGet: true}
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	inner := newQuota(t, rows, counters, now, 100)
	_, err := inner.Reserve(context.Background(), api.UploadRequest{UserID: "u1", UploadKey: "k2", TotalSize: 60})
	if !errors.Is(err, api.ErrDailyBudgetExceeded) {
		t.Fatalf("want ErrDailyBudgetExceeded, got %v", err)
	}
	if len(counters.incrDeltas) != 2 || counters.incrDeltas[0] != 60 || counters.incrDeltas[1] != -60 {
		t.Fatalf("counter increments = %v, want [+60 -60]: the overflow rollback branch was not exercised", counters.incrDeltas)
	}
	if counters.values[key] != 60 {
		t.Fatalf("day counter after rollback = %d, want the earlier 60 kept (not wiped)", counters.values[key])
	}
	if len(counters.dels) != 0 {
		t.Fatalf("rejected reservation wiped the whole day counter: %v", counters.dels)
	}
	if len(rows.rows) != 0 {
		t.Fatalf("reservation inserted after the counter refused: %+v", rows.rows)
	}
}

func TestReserve_WritesReservationAndCounter(t *testing.T) {
	rows := &fakeReservations{states: map[string]stateRow{"u1": {granted: 1 << 20}}}
	counters := &fakeCounters{values: map[string]int64{}}
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	inner := newQuota(t, rows, counters, now, 1000)
	got, err := inner.Reserve(context.Background(), api.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 42})
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if got.ID == "" || got.Day != "2026-12-14" || !got.ExpiresAt.After(now) {
		t.Fatalf("reservation not filled: %+v", got)
	}
	if got.UploadKey != "k1" {
		t.Fatalf("reservation is not bound to the upload: %+v", got)
	}
	if len(rows.rows) != 1 || rows.rows[0].Size != 42 {
		t.Fatalf("row not inserted: %+v", rows.rows)
	}
	if counters.values["assets:quota:day:u1:2026-12-14"] != 42 {
		t.Fatalf("shared counter not incremented: %+v", counters.values)
	}
}

func TestReserve_IsIdempotentOnUploadKey(t *testing.T) {
	rows := &fakeReservations{states: map[string]stateRow{"u1": {granted: 1 << 20}}}
	counters := &fakeCounters{values: map[string]int64{}}
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	inner := newQuota(t, rows, counters, now, 1000)
	first, err := inner.Reserve(context.Background(), api.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 42})
	if err != nil {
		t.Fatalf("first reserve: %v", err)
	}
	second, err := inner.Reserve(context.Background(), api.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 42})
	if err != nil {
		t.Fatalf("second reserve: %v", err)
	}
	if second.ID != first.ID || len(rows.rows) != 1 {
		t.Fatalf("re-reserve created a second reservation: %+v vs %+v (%d rows)", second, first, len(rows.rows))
	}
	if counters.values["assets:quota:day:u1:2026-12-14"] != 42 {
		t.Fatalf("re-reserve charged the day counter twice: %+v", counters.values)
	}
}

func TestReserve_ReplacesAnExpiredReservation(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	key := "assets:quota:day:u1:2026-12-14"
	rows := &fakeReservations{
		states: map[string]stateRow{"u1": {granted: 1 << 20}},
		rows: []api.Reservation{{
			ID: "old", UserID: "u1", UploadKey: "k1", Size: 30, Day: "2026-12-14",
			ExpiresAt: now.Add(-time.Minute), CreatedAt: now.Add(-time.Hour),
		}},
	}
	counters := &fakeCounters{values: map[string]int64{key: 30}}
	inner := newQuota(t, rows, counters, now, 1000)
	got, err := inner.Reserve(context.Background(), api.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 50})
	if err != nil {
		t.Fatalf("reserve after expiry: %v", err)
	}
	if got.ID == "old" || got.Size != 50 {
		t.Fatalf("expired reservation was not replaced: %+v", got)
	}
	if len(rows.rows) != 1 || rows.rows[0].ID == "old" || rows.rows[0].Size != 50 {
		t.Fatalf("rows after replacement = %+v", rows.rows)
	}
	if counters.values[key] != 50 {
		t.Fatalf("counter after replacing an expired reservation = %d, want 50", counters.values[key])
	}
	// Only the expired reservation's 30 was subtracted; the day key was not
	// deleted (that would also erase bytes consumed earlier today).
	if len(counters.incrDeltas) != 2 || counters.incrDeltas[0] != -30 || counters.incrDeltas[1] != 50 {
		t.Fatalf("counter increments = %v, want [-30 +50]", counters.incrDeltas)
	}
	if len(counters.dels) != 0 {
		t.Fatalf("expired replacement deleted the whole day counter: %v", counters.dels)
	}
}

func TestReserve_RejectsDifferentSizeForLiveReservation(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	rows := &fakeReservations{
		states: map[string]stateRow{"u1": {granted: 1 << 20}},
		rows: []api.Reservation{{
			ID: "live", UserID: "u1", UploadKey: "k1", Size: 100, Day: "2026-12-14",
			ExpiresAt: now.Add(time.Hour), CreatedAt: now,
		}},
	}
	counters := &fakeCounters{values: map[string]int64{}}
	inner := newQuota(t, rows, counters, now, 1000)
	_, err := inner.Reserve(context.Background(), api.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 9000})
	if !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("a live reservation with another size must be ErrInvalidInput, got %v", err)
	}
	if len(rows.rows) != 1 || rows.rows[0].Size != 100 {
		t.Fatalf("reservation rows changed on a size mismatch: %+v", rows.rows)
	}
	if len(counters.incrDeltas) != 0 {
		t.Fatalf("the day counter was charged on a size mismatch: %v", counters.incrDeltas)
	}
}

func TestCanWrite_ZeroGrantUsesTheFiniteDefault(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	stale := now.Add(-8 * 24 * time.Hour)
	rows := &fakeReservations{states: map[string]stateRow{
		"over":  {used: api.DefaultStorageGrantBytes, granted: 0, overSince: stale},
		"fresh": {used: 0, granted: 0},
	}}
	inner := newQuota(t, rows, &fakeCounters{}, now, 0)
	if err := inner.CanWrite(context.Background(), "over", 1); !errors.Is(err, api.ErrOverLimit) {
		t.Fatalf("granted=0 behaved as unlimited: want ErrOverLimit, got %v", err)
	}
	if err := inner.CanWrite(context.Background(), "fresh", 1<<20); err != nil {
		t.Fatalf("a fresh user lost the default base grant: %v", err)
	}
	status, err := inner.Status(context.Background(), "fresh")
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if status.GrantedBytes != api.DefaultStorageGrantBytes {
		t.Fatalf("granted bytes = %d, want the finite default %d", status.GrantedBytes, api.DefaultStorageGrantBytes)
	}
}

func TestStatus_ReportsGraceExpiredAndReserved(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	overSince := now.Add(-8 * 24 * time.Hour)
	rows := &fakeReservations{
		states: map[string]stateRow{"u1": {used: 100, granted: 500, overSince: overSince}},
		rows:   []api.Reservation{{ID: "r1", UserID: "u1", Size: 50, Day: "2026-12-14", ExpiresAt: now.Add(time.Hour)}},
	}
	inner := newQuota(t, rows, &fakeCounters{}, now, 1000)
	status, err := inner.Status(context.Background(), "u1")
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if status.UsedBytes != 100 || status.ReservedBytes != 50 || status.GrantedBytes != 500 {
		t.Fatalf("status = %+v", status)
	}
	if !status.OverLimit || !status.GraceExpired {
		t.Fatalf("grace state = %+v", status)
	}
	if status.DailyBudgetBytes != 1000 || status.DailyUsedBytes != 50 {
		t.Fatalf("daily = %+v", status)
	}
}

func TestReserve_WrapsStoreFailure(t *testing.T) {
	rows := &fakeReservations{
		states:    map[string]stateRow{"u1": {granted: 1 << 20}},
		insertErr: errors.New("disk gone"),
	}
	inner := newQuota(t, rows, &fakeCounters{}, time.Now(), 0)
	_, err := inner.Reserve(context.Background(), api.UploadRequest{UserID: "u1", UploadKey: "k", TotalSize: 1})
	if !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("want ErrStoreUnavailable, got %v", err)
	}
}

// TestRelease_RollsBackExactlyTheReleasedReservationOnce: cancelling one of two
// reservations returns only its own bytes to the shared day counter. A repeated
// release (or releasing a key that never existed) is a no-op and never subtracts
// again. The day key is adjusted, not deleted, and the rollback keeps its
// end-of-day TTL.
func TestRelease_RollsBackExactlyTheReleasedReservationOnce(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	key := "assets:quota:day:u1:2026-12-14"
	rows := &fakeReservations{states: map[string]stateRow{"u1": {granted: 1 << 20}}}
	counters := &fakeCounters{values: map[string]int64{}}
	inner := newQuota(t, rows, counters, now, 1000)
	ctx := context.Background()
	for _, req := range []api.UploadRequest{
		{UserID: "u1", UploadKey: "k1", TotalSize: 300},
		{UserID: "u1", UploadKey: "k2", TotalSize: 700},
	} {
		if _, err := inner.Reserve(ctx, req); err != nil {
			t.Fatalf("reserve %s: %v", req.UploadKey, err)
		}
	}
	if counters.values[key] != 1000 {
		t.Fatalf("day counter after reserves = %d, want 1000", counters.values[key])
	}

	if err := inner.Release(ctx, "u1", "k1"); err != nil {
		t.Fatalf("release: %v", err)
	}
	if counters.values[key] != 700 {
		t.Fatalf("day counter after release = %d, want 700", counters.values[key])
	}
	if len(counters.incrDeltas) != 3 || counters.incrDeltas[0] != 300 || counters.incrDeltas[1] != 700 || counters.incrDeltas[2] != -300 {
		t.Fatalf("counter increments = %v, want [+300 +700 -300]", counters.incrDeltas)
	}
	if len(counters.dels) != 0 {
		t.Fatalf("release deleted the whole day counter: %v", counters.dels)
	}
	if ttl := counters.ttls[len(counters.ttls)-1]; ttl != 15*time.Hour {
		t.Fatalf("rollback TTL = %v, want 15h (until the end of the reservation's UTC day)", ttl)
	}
	if len(rows.rows) != 1 || rows.rows[0].UploadKey != "k2" {
		t.Fatalf("open reservations after release = %+v, want only k2", rows.rows)
	}

	if err := inner.Release(ctx, "u1", "k1"); err != nil {
		t.Fatalf("repeated release: %v", err)
	}
	if err := inner.Release(ctx, "u1", "never-reserved"); err != nil {
		t.Fatalf("absent release: %v", err)
	}
	if counters.values[key] != 700 {
		t.Fatalf("day counter after repeated release = %d, want 700", counters.values[key])
	}
	if len(counters.incrDeltas) != 3 {
		t.Fatalf("repeated release changed the counter: increments = %v", counters.incrDeltas)
	}
	status, err := inner.Status(ctx, "u1")
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if status.ReservedBytes != 700 || status.DailyUsedBytes != 700 {
		t.Fatalf("after release reserved/daily = %d/%d, want 700/700", status.ReservedBytes, status.DailyUsedBytes)
	}
}

// TestRelease_IsScopedToTheCallingUser: the same upload_key on two accounts is
// two independent reservations; releasing one user's key must not remove the
// other user's row or adjust the other user's day counter.
func TestRelease_IsScopedToTheCallingUser(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	const day = "2026-12-14"
	rows := &fakeReservations{states: map[string]stateRow{
		"u1": {granted: 1 << 20},
		"u2": {granted: 1 << 20},
	}}
	counters := &fakeCounters{values: map[string]int64{}}
	inner := newQuota(t, rows, counters, now, 1000)
	ctx := context.Background()
	if _, err := inner.Reserve(ctx, api.UploadRequest{UserID: "u1", UploadKey: "shared", TotalSize: 300}); err != nil {
		t.Fatalf("reserve u1: %v", err)
	}
	if _, err := inner.Reserve(ctx, api.UploadRequest{UserID: "u2", UploadKey: "shared", TotalSize: 500}); err != nil {
		t.Fatalf("reserve u2: %v", err)
	}
	u1Key, u2Key := "assets:quota:day:u1:"+day, "assets:quota:day:u2:"+day

	if err := inner.Release(ctx, "u1", "shared"); err != nil {
		t.Fatalf("release u1: %v", err)
	}
	if counters.values[u1Key] != 0 || counters.values[u2Key] != 500 {
		t.Fatalf("day counters after releasing u1 = u1:%d u2:%d, want u1:0 u2:500 (u2's counter untouched)",
			counters.values[u1Key], counters.values[u2Key])
	}
	if len(rows.rows) != 1 || rows.rows[0].UserID != "u2" || rows.rows[0].UploadKey != "shared" || rows.rows[0].Size != 500 {
		t.Fatalf("reservations after releasing u1 = %+v, want only u2's", rows.rows)
	}
	if status, err := inner.Status(ctx, "u2"); err != nil {
		t.Fatalf("status u2: %v", err)
	} else if status.ReservedBytes != 500 || status.DailyUsedBytes != 500 {
		t.Fatalf("u2 reserved/daily = %d/%d after u1's release, want 500/500", status.ReservedBytes, status.DailyUsedBytes)
	}
	if status, err := inner.Status(ctx, "u1"); err != nil {
		t.Fatalf("status u1: %v", err)
	} else if status.ReservedBytes != 0 || status.DailyUsedBytes != 0 {
		t.Fatalf("u1 reserved/daily = %d/%d after release, want 0/0", status.ReservedBytes, status.DailyUsedBytes)
	}

	// u1 may reserve the same key again without disturbing u2's live booking.
	if _, err := inner.Reserve(ctx, api.UploadRequest{UserID: "u1", UploadKey: "shared", TotalSize: 120}); err != nil {
		t.Fatalf("u1 re-reserve: %v", err)
	}
	if counters.values[u1Key] != 120 || counters.values[u2Key] != 500 {
		t.Fatalf("day counters after u1 re-reserve = u1:%d u2:%d, want u1:120 u2:500", counters.values[u1Key], counters.values[u2Key])
	}
	if len(rows.rows) != 2 {
		t.Fatalf("reservation rows after u1 re-reserve = %d, want 2", len(rows.rows))
	}
}

// TestRelease_ClampsTheDayCounterAtZero: a counter already below the released
// reservation (for example because another rollback clamped it) is taken to
// zero, never negative, and the day key is kept for its remaining day.
func TestRelease_ClampsTheDayCounterAtZero(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	key := "assets:quota:day:u1:2026-12-14"
	rows := &fakeReservations{
		states: map[string]stateRow{"u1": {granted: 1 << 20}},
		rows: []api.Reservation{{
			ID: "r1", UserID: "u1", UploadKey: "k1", Size: 300, Day: "2026-12-14",
			ExpiresAt: now.Add(time.Hour), CreatedAt: now,
		}},
	}
	counters := &fakeCounters{values: map[string]int64{key: 100}}
	inner := newQuota(t, rows, counters, now, 1000)
	if err := inner.Release(context.Background(), "u1", "k1"); err != nil {
		t.Fatalf("release: %v", err)
	}
	if counters.values[key] != 0 {
		t.Fatalf("day counter after clamped rollback = %d, want 0", counters.values[key])
	}
	if len(counters.incrDeltas) != 1 || counters.incrDeltas[0] != -100 {
		t.Fatalf("counter increments = %v, want one clamped -100", counters.incrDeltas)
	}
	if len(counters.dels) != 0 {
		t.Fatalf("release deleted the day key: %v", counters.dels)
	}
}

func TestRelease_RequiresUserAndUploadKey(t *testing.T) {
	rows := &fakeReservations{}
	counters := &fakeCounters{}
	inner := newQuota(t, rows, counters, time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC), 0)
	for _, tc := range []struct{ user, key string }{{"", "k"}, {"u1", ""}, {"", ""}} {
		if err := inner.Release(context.Background(), tc.user, tc.key); !errors.Is(err, api.ErrInvalidInput) {
			t.Fatalf("Release(%q, %q): want ErrInvalidInput, got %v", tc.user, tc.key, err)
		}
	}
	if len(counters.incrDeltas) != 0 || len(rows.rows) != 0 {
		t.Fatalf("invalid release touched state: increments=%v rows=%v", counters.incrDeltas, rows.rows)
	}
}

// TestRelease_WrapsStoreFailure: a durable-release failure is reported as
// ErrStoreUnavailable and never rolls the day counter back (the row may still
// be live, so subtracting its bytes would free capacity that is still held).
func TestRelease_WrapsStoreFailure(t *testing.T) {
	rows := &fakeReservations{
		states:     map[string]stateRow{"u1": {granted: 1 << 20}},
		releaseErr: errors.New("disk gone"),
	}
	counters := &fakeCounters{values: map[string]int64{"assets:quota:day:u1:2026-12-14": 42}}
	inner := newQuota(t, rows, counters, time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC), 0)
	if err := inner.Release(context.Background(), "u1", "k1"); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("want ErrStoreUnavailable, got %v", err)
	}
	if len(counters.incrDeltas) != 0 || counters.values["assets:quota:day:u1:2026-12-14"] != 42 {
		t.Fatalf("failed release changed the day counter: increments=%v values=%v", counters.incrDeltas, counters.values)
	}
}
