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
	mu        sync.Mutex
	states    map[string]stateRow
	rows      []api.Reservation
	insertErr error
	usageErr  error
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
}

func (f *fakeCounters) Incr(_ context.Context, key string, delta int64, _ time.Duration) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.incrErr != nil {
		return 0, f.incrErr
	}
	if f.values == nil {
		f.values = map[string]int64{}
	}
	f.incrDeltas = append(f.incrDeltas, delta)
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
