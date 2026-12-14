package offload

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
)

type fakeObjects struct {
	mu   sync.Mutex
	puts []string
	err  error
}

func (f *fakeObjects) Put(_ context.Context, key string, _ []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.puts = append(f.puts, key)
	return nil
}

type fakeLocal struct {
	mu        sync.Mutex
	free      int64
	data      []byte
	readErr   error
	removed   []string
	removeErr error
}

func (f *fakeLocal) FreeBytes(_ context.Context, _ string) (int64, error) { return f.free, nil }

func (f *fakeLocal) Read(_ context.Context, _ string) ([]byte, error) {
	if f.readErr != nil {
		return nil, f.readErr
	}
	return f.data, nil
}

func (f *fakeLocal) Remove(_ context.Context, path string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.removeErr != nil {
		return f.removeErr
	}
	f.removed = append(f.removed, path)
	return nil
}

type fakeCounters struct {
	mu     sync.Mutex
	values map[string]int64
}

func (f *fakeCounters) Incr(_ context.Context, key string, delta int64, _ time.Duration) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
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
	for _, k := range keys {
		delete(f.values, k)
	}
	return nil
}

type fakeJobs struct {
	mu       sync.Mutex
	enqueued []api.OffloadJob
	claimed  []api.OffloadJob
	finished []string
}

func (f *fakeJobs) EnqueueOffloadJob(_ context.Context, job api.OffloadJob) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.enqueued = append(f.enqueued, job)
	return nil
}

func (f *fakeJobs) ClaimOffloadJobs(_ context.Context, _ string, _ time.Time, limit int, _ time.Duration) ([]api.OffloadJob, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.claimed) > limit {
		return f.claimed[:limit], nil
	}
	return f.claimed, nil
}

func (f *fakeJobs) FinishOffloadJob(_ context.Context, id, status, _ string, _ int, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.finished = append(f.finished, id+":"+status)
	return nil
}

// fakeResources is the narrow resource read port of the offload retry.
type fakeResources struct {
	rows map[string]api.Resource
}

func (f *fakeResources) Resource(_ context.Context, userID, resourceID string) (api.Resource, error) {
	row, ok := f.rows[resourceID]
	if !ok || row.UserID != userID {
		return api.Resource{}, api.ErrNotFound
	}
	return row, nil
}

type harness struct {
	objects   *fakeObjects
	local     *fakeLocal
	counters  *fakeCounters
	jobs      *fakeJobs
	resources *fakeResources
	now       time.Time
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	return &harness{
		objects:  &fakeObjects{},
		local:    &fakeLocal{free: 100 << 30, data: []byte("bytes")},
		counters: &fakeCounters{values: map[string]int64{}},
		jobs:     &fakeJobs{},
		resources: &fakeResources{rows: map[string]api.Resource{
			"r1": {ID: "r1", UserID: "u1"},
		}},
		now: time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC),
	}
}

func (h *harness) offload(t *testing.T) *T {
	t.Helper()
	var seq int
	var mu sync.Mutex
	inner, err := New(Deps{
		Objects:   h.objects,
		Local:     h.local,
		Counters:  h.counters,
		Jobs:      h.jobs,
		Resources: h.resources,
		Now:       func() time.Time { return h.now },
		NewID: func() (string, error) {
			mu.Lock()
			defer mu.Unlock()
			seq++
			return "off-" + string(rune('0'+seq)), nil
		},
		BudgetBytes:  10 << 30,
		MinFreeBytes: 5 << 30,
		Retention:    15 * time.Minute,
		Batch:        32,
		Lease:        2 * time.Minute,
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return inner
}

func request() Request {
	return Request{UserID: "u1", ResourceID: "r1", ObjectKey: "objects/u1/r1", LocalPath: "/var/lib/assets/r1", Dir: "/var/lib/assets", Size: 1 << 20}
}

func TestNew_RequiresEveryPort(t *testing.T) {
	if _, err := New(Deps{}); err == nil {
		t.Fatal("empty Deps accepted")
	}
}

func TestFallback_TransfersAndKeepsTheLocalCopyFor15Minutes(t *testing.T) {
	h := newHarness(t)
	inner := h.offload(t)
	got, err := inner.Fallback(context.Background(), request())
	if err != nil {
		t.Fatalf("fallback: %v", err)
	}
	if !got.Offloaded {
		t.Fatalf("result = %+v", got)
	}
	if want := h.now.Add(15 * time.Minute); !got.KeepUntil.Equal(want) {
		t.Fatalf("keep until = %v, want %v", got.KeepUntil, want)
	}
	if len(h.objects.puts) != 1 {
		t.Fatalf("puts = %v", h.objects.puts)
	}
	if len(h.jobs.enqueued) != 1 || h.jobs.enqueued[0].Status != "done" {
		t.Fatalf("jobs = %+v", h.jobs.enqueued)
	}
}

// The breaker is shared state: three failures inside the window open it for
// every instance, and an open breaker sends the write straight to local disk.
func TestFallback_OpenBreakerKeepsBytesLocal(t *testing.T) {
	h := newHarness(t)
	inner := h.offload(t)
	h.objects.err = errors.New("oss down")
	for i := 0; i < 3; i++ {
		if _, err := inner.Fallback(context.Background(), request()); err != nil {
			t.Fatalf("failure %d: %v", i, err)
		}
	}
	if h.counters.values["assets:offload:breaker_open"] == 0 {
		t.Fatalf("breaker not opened: %v", h.counters.values)
	}
	h.objects.err = nil
	before := len(h.objects.puts)
	got, err := inner.Fallback(context.Background(), request())
	if err != nil {
		t.Fatalf("fallback: %v", err)
	}
	if got.Offloaded {
		t.Fatal("open breaker still wrote to object storage")
	}
	if got.Reason != "breaker_open" {
		t.Fatalf("reason = %q", got.Reason)
	}
	if len(h.objects.puts) != before {
		t.Fatal("object storage was contacted while the breaker was open")
	}
	if got.LocalPath != request().LocalPath || got.KeepUntil.IsZero() {
		t.Fatalf("local copy not retained: %+v", got)
	}
}

func TestFallback_RefusesWhenLocalBudgetIsFull(t *testing.T) {
	h := newHarness(t)
	h.counters.values["assets:offload:local_bytes"] = 10 << 30
	inner := h.offload(t)
	_, err := inner.Fallback(context.Background(), request())
	if !errors.Is(err, api.ErrQuotaExceeded) {
		t.Fatalf("want ErrQuotaExceeded, got %v", err)
	}
	if len(h.objects.puts) != 0 {
		t.Fatal("transferred although the local budget is full")
	}
}

func TestFallback_RefusesWhenDiskReserveWouldBeEaten(t *testing.T) {
	h := newHarness(t)
	h.local.free = 5 << 30
	inner := h.offload(t)
	_, err := inner.Fallback(context.Background(), request())
	if !errors.Is(err, api.ErrQuotaExceeded) {
		t.Fatalf("want ErrQuotaExceeded, got %v", err)
	}
}

func TestDrain_RemovesTheLocalCopyAfterRetention(t *testing.T) {
	h := newHarness(t)
	inner := h.offload(t)
	h.jobs.claimed = []api.OffloadJob{{ID: "j1", ResourceID: "r1", UserID: "u1", LocalPath: "/var/lib/assets/r1", Status: "done", Attempts: 1}}
	n, err := inner.Drain(context.Background(), "owner-a", 10)
	if err != nil || n != 1 {
		t.Fatalf("drain = %d, %v", n, err)
	}
	if len(h.local.removed) != 1 || h.local.removed[0] != "/var/lib/assets/r1" {
		t.Fatalf("removed = %v", h.local.removed)
	}
	if len(h.jobs.finished) != 1 || h.jobs.finished[0] != "j1:removed" {
		t.Fatalf("finished = %v", h.jobs.finished)
	}
}

func TestDrain_RetriesFailedTransfer(t *testing.T) {
	h := newHarness(t)
	inner := h.offload(t)
	h.jobs.claimed = []api.OffloadJob{{ID: "j1", ResourceID: "r1", UserID: "u1", LocalPath: "/var/lib/assets/r1", Status: "failed", Attempts: 1}}
	n, err := inner.Drain(context.Background(), "owner-a", 10)
	if err != nil || n != 1 {
		t.Fatalf("drain = %d, %v", n, err)
	}
	if len(h.objects.puts) != 1 {
		t.Fatalf("puts = %v", h.objects.puts)
	}
	if len(h.jobs.finished) != 1 || h.jobs.finished[0] != "j1:done" {
		t.Fatalf("finished = %v", h.jobs.finished)
	}
}

func TestDrain_RequiresOwner(t *testing.T) {
	h := newHarness(t)
	inner := h.offload(t)
	if _, err := inner.Drain(context.Background(), "", 10); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}
