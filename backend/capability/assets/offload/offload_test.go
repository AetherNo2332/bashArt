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

// fakeResolver returns a legacy backend with no object handle: the offload
// invariant keeps the injected current-default driver. Bound-backend tests
// inject a resolver returning their own driver.
type fakeResolver struct {
	backend api.LocationBackend
	err     error
}

func (f *fakeResolver) Resolve(_ context.Context, _ api.Resource) (api.LocationBackend, error) {
	return f.backend, f.err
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
	jobs     map[string]api.OffloadJob
	claimed  []api.OffloadJob
	finished []string
}

func (f *fakeJobs) EnqueueOffloadJob(_ context.Context, job api.OffloadJob) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.enqueued = append(f.enqueued, job)
	if f.jobs == nil {
		f.jobs = map[string]api.OffloadJob{}
	}
	// One row per resource, like the SQL upsert: a new fallback for the same
	// local copy replaces the previous record.
	for id, existing := range f.jobs {
		if existing.ResourceID == job.ResourceID {
			delete(f.jobs, id)
		}
	}
	f.jobs[job.ID] = job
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
	if job, ok := f.jobs[id]; ok {
		job.Status = status
		f.jobs[id] = job
	}
	return nil
}

// LocalOffloadBytes sums the rows whose local copy still occupies disk.
func (f *fakeJobs) LocalOffloadBytes(_ context.Context) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var total int64
	for _, job := range f.jobs {
		switch job.Status {
		case "pending", "failed", "done":
			total += job.Size
		}
	}
	return total, nil
}

// fakeResources is the narrow resource read port of the offload retry.
type fakeResources struct {
	mu   sync.Mutex
	rows map[string]api.Resource
}

func (f *fakeResources) Resource(_ context.Context, userID, resourceID string) (api.Resource, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	row, ok := f.rows[resourceID]
	if !ok || row.UserID != userID {
		return api.Resource{}, api.ErrNotFound
	}
	return row, nil
}

func (f *fakeResources) SwitchResourceToObjectStorage(_ context.Context, userID, resourceID, expectedObjectKey string, _ time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	row, ok := f.rows[resourceID]
	if !ok || row.UserID != userID {
		return false, nil
	}
	location := row.StorageLocation
	if location == "" {
		location = "local"
	}
	if location != "local" || row.ObjectKey != expectedObjectKey {
		return false, nil
	}
	row.StorageLocation = "object_storage"
	row.PlaybackStatus = "none"
	row.PlaybackObjectKey = ""
	f.rows[resourceID] = row
	return true, nil
}

type harness struct {
	objects   *fakeObjects
	local     *fakeLocal
	counters  *fakeCounters
	jobs      *fakeJobs
	resources *fakeResources
	resolver  resolver
	now       time.Time
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	return &harness{
		objects:  &fakeObjects{},
		local:    &fakeLocal{free: 100 << 30, data: []byte("bytes")},
		counters: &fakeCounters{values: map[string]int64{}},
		jobs:     &fakeJobs{},
		resolver: &fakeResolver{backend: api.LocationBackend{Legacy: true}},
		resources: &fakeResources{rows: map[string]api.Resource{
			"r1": {ID: "r1", UserID: "u1", ObjectKey: "objects/u1/r1", StorageLocation: "local",
				PlaybackStatus: "ready", PlaybackObjectKey: "playback/r1"},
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
		Resolver:  h.resolver,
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
	if h.jobs.enqueued[0].Size != request().Size {
		t.Fatalf("job size = %d, want %d", h.jobs.enqueued[0].Size, request().Size)
	}
	// A successful transfer switches the resource row to object storage and
	// drops the local-only playback copy.
	row, _ := h.resources.Resource(context.Background(), "u1", "r1")
	if row.StorageLocation != "object_storage" || row.PlaybackStatus != "none" || row.PlaybackObjectKey != "" {
		t.Fatalf("resource not switched: %+v", row)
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
	h.jobs.jobs = map[string]api.OffloadJob{
		"seed": {ID: "seed", Status: "done", Size: 10 << 30},
	}
	inner := h.offload(t)
	_, err := inner.Fallback(context.Background(), request())
	if !errors.Is(err, api.ErrOffloadBudgetExceeded) {
		t.Fatalf("want ErrOffloadBudgetExceeded, got %v", err)
	}
	if len(h.objects.puts) != 0 {
		t.Fatal("transferred although the local budget is full")
	}
	if len(h.jobs.enqueued) != 0 {
		t.Fatalf("enqueued a local copy although the budget is full: %+v", h.jobs.enqueued)
	}
}

func TestFallback_RefusesWhenDiskReserveWouldBeEaten(t *testing.T) {
	h := newHarness(t)
	h.local.free = 5 << 30
	inner := h.offload(t)
	_, err := inner.Fallback(context.Background(), request())
	if !errors.Is(err, api.ErrOffloadBudgetExceeded) {
		t.Fatalf("want ErrOffloadBudgetExceeded, got %v", err)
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
	row, _ := h.resources.Resource(context.Background(), "u1", "r1")
	if row.StorageLocation != "object_storage" {
		t.Fatalf("drain retry did not switch the resource: %+v", row)
	}
}

func TestDrain_RequiresOwner(t *testing.T) {
	h := newHarness(t)
	inner := h.offload(t)
	if _, err := inner.Drain(context.Background(), "", 10); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

// The breaker decides whether the transfer is attempted; it never bypasses the
// local budget. With the breaker open and the budget full, the write is refused
// instead of quietly enqueuing another local copy.
func TestFallback_OpenBreakerStillHonoursTheLocalBudget(t *testing.T) {
	h := newHarness(t)
	h.counters.values["assets:offload:breaker_open"] = 1
	h.jobs.jobs = map[string]api.OffloadJob{
		"seed": {ID: "seed", Status: "done", Size: 10 << 30},
	}
	inner := h.offload(t)
	if _, err := inner.Fallback(context.Background(), request()); !errors.Is(err, api.ErrOffloadBudgetExceeded) {
		t.Fatalf("open breaker bypassed the budget: %v", err)
	}
	if len(h.jobs.enqueued) != 0 {
		t.Fatalf("open breaker enqueued a copy over budget: %+v", h.jobs.enqueued)
	}
	if len(h.objects.puts) != 0 {
		t.Fatalf("object storage contacted with the breaker open: %v", h.objects.puts)
	}
}

// The same holds for the minimum free-space reserve: an open breaker must not
// accept a copy that would eat into the disk reserve.
func TestFallback_OpenBreakerStillHonoursTheDiskReserve(t *testing.T) {
	h := newHarness(t)
	h.counters.values["assets:offload:breaker_open"] = 1
	h.local.free = 5 << 30
	inner := h.offload(t)
	if _, err := inner.Fallback(context.Background(), request()); !errors.Is(err, api.ErrOffloadBudgetExceeded) {
		t.Fatalf("open breaker bypassed the disk reserve: %v", err)
	}
	if len(h.jobs.enqueued) != 0 {
		t.Fatalf("open breaker enqueued a copy over the disk reserve: %+v", h.jobs.enqueued)
	}
}

// The budget counts local copies that really occupy disk: a failed transfer and
// a done copy in its retention window both count, and the removed cleanup frees
// the bytes.
func TestFallback_BudgetCountsRetainedLocalCopiesUntilCleanup(t *testing.T) {
	h := newHarness(t)
	inner := h.offload(t)
	h.objects.err = errors.New("oss down")
	if _, err := inner.Fallback(context.Background(), request()); err != nil {
		t.Fatalf("failed fallback: %v", err)
	}
	if used, _ := h.jobs.LocalOffloadBytes(context.Background()); used != request().Size {
		t.Fatalf("failed local copy not counted: %d", used)
	}
	// Recovery: the retry transfers, switches the row and keeps the local copy
	// counted until the retention sweep removes it.
	h.objects.err = nil
	jobID := h.jobs.enqueued[0].ID
	h.jobs.claimed = []api.OffloadJob{{ID: jobID, ResourceID: "r1", UserID: "u1", LocalPath: "/var/lib/assets/r1", Status: "failed", Attempts: 1, Size: request().Size}}
	if n, err := inner.Drain(context.Background(), "owner-a", 10); err != nil || n != 1 {
		t.Fatalf("drain retry = %d, %v", n, err)
	}
	if used, _ := h.jobs.LocalOffloadBytes(context.Background()); used != request().Size {
		t.Fatalf("done copy in retention should still count: %d", used)
	}
	// Retention over: remove the local copy and close the job -> budget freed.
	h.jobs.claimed = []api.OffloadJob{{ID: jobID, ResourceID: "r1", UserID: "u1", LocalPath: "/var/lib/assets/r1", Status: "done", Attempts: 2, Size: request().Size}}
	if n, err := inner.Drain(context.Background(), "owner-a", 10); err != nil || n != 1 {
		t.Fatalf("drain cleanup = %d, %v", n, err)
	}
	if used, _ := h.jobs.LocalOffloadBytes(context.Background()); used != 0 {
		t.Fatalf("removed local copy still counted: %d", used)
	}
}

// A transfer that completes after the resource row changed must not claim the
// switch succeeded: the row keeps its local location and a failed job retains
// the local copy.
func TestFallback_ReportsAResourceThatNoLongerMatches(t *testing.T) {
	h := newHarness(t)
	h.resources.rows["r1"] = api.Resource{ID: "r1", UserID: "u1", ObjectKey: "objects/u1/other", StorageLocation: "local"}
	inner := h.offload(t)
	got, err := inner.Fallback(context.Background(), request())
	if err != nil {
		t.Fatalf("fallback: %v", err)
	}
	if got.Offloaded || got.Reason != "resource_changed" {
		t.Fatalf("result = %+v", got)
	}
	row, _ := h.resources.Resource(context.Background(), "u1", "r1")
	if row.StorageLocation != "local" {
		t.Fatalf("row switched despite a different object key: %+v", row)
	}
	if len(h.jobs.enqueued) != 1 || h.jobs.enqueued[0].Status != "failed" {
		t.Fatalf("jobs = %+v", h.jobs.enqueued)
	}
}

// driverObjects is a full api.Objects handle for the bound-backend test: the
// narrow fakeObjects above only implements the put port this invariant uses.
type driverObjects struct {
	mu   sync.Mutex
	puts []string
}

func (f *driverObjects) Put(_ context.Context, key string, _ []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.puts = append(f.puts, key)
	return nil
}
func (f *driverObjects) Read(context.Context, string) ([]byte, error)     { return nil, nil }
func (f *driverObjects) Delete(context.Context, string) error               { return nil }
func (f *driverObjects) Join(context.Context, string, []string) error      { return nil }
func (f *driverObjects) ReadHead(context.Context, string, int64) ([]byte, error) {
	return nil, nil
}
func (f *driverObjects) Verify(context.Context, string, []byte) (bool, string, int64, error) {
	return false, "", 0, nil
}

// A drain retry for a resource bound to location A writes through A's own driver
// after the platform moved to B; the current-default driver B must not be touched.
func TestDrain_OffloadsThroughBoundLocationDriver(t *testing.T) {
	h := newHarness(t)
	driverA := &driverObjects{}
	h.resolver = &fakeResolver{backend: api.LocationBackend{Objects: driverA, Bucket: "media-a", Endpoint: "https://oss-a.example.com"}}
	inner := h.offload(t)
	h.jobs.claimed = []api.OffloadJob{{ID: "j1", ResourceID: "r1", UserID: "u1", LocalPath: "/var/lib/assets/r1", Status: "failed", Attempts: 1}}
	n, err := inner.Drain(context.Background(), "owner-a", 10)
	if err != nil || n != 1 {
		t.Fatalf("drain = %d, %v", n, err)
	}
	if len(driverA.puts) != 1 || driverA.puts[0] != "objects/u1/r1" {
		t.Fatalf("driver A puts = %v, want the bound location's driver", driverA.puts)
	}
	if len(h.objects.puts) != 0 {
		t.Fatalf("current-default driver B was touched: %v", h.objects.puts)
	}
}

// When the bound location cannot be resolved, the fallback keeps the bytes local
// and records a failed retry job with the classified cause; the row is never
// switched to the current provider and the default driver is not contacted.
func TestFallback_KeepsLocalWhenLocationResolutionFails(t *testing.T) {
	h := newHarness(t)
	h.resolver = &fakeResolver{err: api.ErrLocationUnavailable}
	inner := h.offload(t)
	got, err := inner.Fallback(context.Background(), request())
	if err != nil {
		t.Fatalf("fallback: %v", err)
	}
	if got.Offloaded || got.Reason != "object_store_failed" {
		t.Fatalf("result = %+v", got)
	}
	if len(h.objects.puts) != 0 {
		t.Fatalf("default driver was contacted after a location resolution failure: %v", h.objects.puts)
	}
	if len(h.jobs.enqueued) != 1 || h.jobs.enqueued[0].Status != "failed" {
		t.Fatalf("failed retry job = %+v", h.jobs.enqueued)
	}
	row, _ := h.resources.Resource(context.Background(), "u1", "r1")
	if row.StorageLocation != "local" {
		t.Fatalf("row switched despite the unavailable location: %+v", row)
	}
}
