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

// fakeCounters is a zero-IO api.KV.
type fakeCounters struct {
	mu      sync.Mutex
	values  map[string]int64
	incrErr error
	next    int64
	dels    []string
}

func (f *fakeCounters) Incr(_ context.Context, key string, delta int64, _ time.Duration) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.incrErr != nil {
		return 0, f.incrErr
	}
	if f.next != 0 {
		return f.next, nil
	}
	if f.values == nil {
		f.values = map[string]int64{}
	}
	f.values[key] += delta
	return f.values[key], nil
}

func (f *fakeCounters) Get(_ context.Context, key string) (int64, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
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
	rows := &fakeReservations{states: map[string]stateRow{"u1": {granted: 1 << 40}}}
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
	rows := &fakeReservations{states: map[string]stateRow{"u1": {granted: 1 << 40}}}
	// The durable rows are still empty (the request is the first of the day), so
	// only the shared atomic counter can report the overflow. That is exactly the
	// cross-instance race the counter exists for.
	counters := &fakeCounters{values: map[string]int64{}, next: 120}
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	inner := newQuota(t, rows, counters, now, 100)
	_, err := inner.Reserve(context.Background(), api.UploadRequest{UserID: "u1", UploadKey: "k2", TotalSize: 60})
	if !errors.Is(err, api.ErrDailyBudgetExceeded) {
		t.Fatalf("want ErrDailyBudgetExceeded, got %v", err)
	}
	if len(counters.dels) == 0 {
		t.Fatal("rejected reservation did not invalidate the shared counter")
	}
	if len(rows.rows) != 0 {
		t.Fatalf("reservation inserted after the counter refused: %+v", rows.rows)
	}
}

func TestReserve_WritesReservationAndCounter(t *testing.T) {
	rows := &fakeReservations{states: map[string]stateRow{"u1": {granted: 1 << 40}}}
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
	if len(rows.rows) != 1 || rows.rows[0].Size != 42 {
		t.Fatalf("row not inserted: %+v", rows.rows)
	}
	if counters.values["assets:quota:day:u1:2026-12-14"] != 42 {
		t.Fatalf("shared counter not incremented: %+v", counters.values)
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
		states:    map[string]stateRow{"u1": {granted: 1 << 40}},
		insertErr: errors.New("disk gone"),
	}
	inner := newQuota(t, rows, &fakeCounters{}, time.Now(), 0)
	_, err := inner.Reserve(context.Background(), api.UploadRequest{UserID: "u1", UploadKey: "k", TotalSize: 1})
	if !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("want ErrStoreUnavailable, got %v", err)
	}
}
