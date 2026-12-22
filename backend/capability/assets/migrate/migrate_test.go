package migrate

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
	"bashart/backend/capability/assets/migrate/internal"
)

// --- fakes ---------------------------------------------------------------

type fakeObjects struct {
	data         map[string][]byte
	putErr       error
	readOverride []byte
	readErr      error
	puts         int
}

func (o *fakeObjects) Put(_ context.Context, key string, data []byte) error {
	if o.putErr != nil {
		return o.putErr
	}
	o.puts++
	o.data[key] = append([]byte(nil), data...)
	return nil
}

func (o *fakeObjects) Read(_ context.Context, key string) ([]byte, error) {
	if o.readErr != nil {
		return nil, o.readErr
	}
	if o.readOverride != nil {
		return append([]byte(nil), o.readOverride...), nil
	}
	bytes, ok := o.data[key]
	if !ok {
		return nil, api.ErrNotFound
	}
	return append([]byte(nil), bytes...), nil
}

func (o *fakeObjects) Delete(context.Context, string) error { return nil }
func (o *fakeObjects) Join(context.Context, string, []string) error {
	return nil
}
func (o *fakeObjects) ReadHead(_ context.Context, key string, limit int64) ([]byte, error) {
	bytes, err := o.Read(context.Background(), key)
	if err != nil {
		return nil, err
	}
	if int64(len(bytes)) > limit {
		bytes = bytes[:limit]
	}
	return bytes, nil
}
func (o *fakeObjects) Verify(context.Context, string, []byte) (bool, string, int64, error) {
	return true, "", 0, nil
}

type fakeJobs struct {
	mu        sync.Mutex
	jobs      map[string]Job
	resources map[string]api.Resource
	snapshots map[string]api.LocationSnapshot
	legacy    map[string]api.LocationSnapshot
	backends  map[string]api.LocationBackend
	now       time.Time
}

func (f *fakeJobs) InsertMigrationJob(_ context.Context, job Job) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, existing := range f.jobs {
		if existing.ResourceID == job.ResourceID && existing.TargetLocationID == job.TargetLocationID {
			return false, nil
		}
	}
	f.jobs[job.ID] = job
	return true, nil
}

func (f *fakeJobs) ClaimMigrationJobs(_ context.Context, owner string, now time.Time, limit int, lease time.Duration) ([]Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Job, 0)
	for _, j := range f.jobs {
		if j.Status != internal.StatusPending && j.Status != internal.StatusFailed {
			continue
		}
		if j.NextAttemptAt.After(now) {
			continue
		}
		if j.LeaseOwner != "" && j.LeaseExpiresAt.After(now) {
			continue
		}
		j.LeaseOwner = owner
		j.LeaseExpiresAt = now.Add(lease)
		f.jobs[j.ID] = j
		out = append(out, j)
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *fakeJobs) FinishMigrationJob(_ context.Context, id, status, lastError, _ string, attempts int, next, completedAt time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	job, ok := f.jobs[id]
	if !ok {
		return api.ErrNotFound
	}
	job.Status = status
	job.LastError = lastError
	job.Attempts = attempts
	job.NextAttemptAt = next
	if !completedAt.IsZero() {
		job.CompletedAt = completedAt
	} else {
		job.CompletedAt = time.Time{}
	}
	job.LeaseOwner = ""
	job.LeaseExpiresAt = time.Time{}
	f.jobs[id] = job
	return nil
}

func (f *fakeJobs) SucceedMigrationJob(_ context.Context, job Job, snapshot api.LocationSnapshot, now time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	res, ok := f.resources[job.ResourceID]
	if !ok {
		return false, nil
	}
	if res.StorageLocID != "" && res.StorageLocID != job.SourceLocationID {
		return false, nil
	}
	res.StorageLocID = snapshot.LocationID
	res.Provider = snapshot.Provider
	res.Bucket = snapshot.Bucket
	res.PublicURL = snapshot.PublicBaseURL
	f.resources[job.ResourceID] = res

	closed, ok := f.jobs[job.ID]
	if !ok {
		return false, nil
	}
	closed.Status = internal.StatusSucceeded
	closed.LastError = ""
	closed.Attempts = job.Attempts + 1
	closed.CompletedAt = now
	closed.LeaseOwner = ""
	closed.LeaseExpiresAt = time.Time{}
	f.jobs[job.ID] = closed
	return true, nil
}

func (f *fakeJobs) ListMigrationJobs(_ context.Context, filter Filter) (Page, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	matched := make([]Job, 0)
	for _, j := range f.jobs {
		if filter.Status != "" && j.Status != filter.Status {
			continue
		}
		if filter.ResourceID != "" && j.ResourceID != filter.ResourceID {
			continue
		}
		if filter.SourceLocationID != "" && j.SourceLocationID != filter.SourceLocationID {
			continue
		}
		if filter.TargetLocationID != "" && j.TargetLocationID != filter.TargetLocationID {
			continue
		}
		matched = append(matched, j)
	}
	page, pageSize := filter.Page, filter.PageSize
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	total := int64(len(matched))
	start := (page - 1) * pageSize
	if start > len(matched) {
		start = len(matched)
	}
	end := start + pageSize
	if end > len(matched) {
		end = len(matched)
	}
	return Page{Items: matched[start:end], Total: total, Page: page, PageSize: pageSize}, nil
}

func (f *fakeJobs) ListResourcesForMigration(_ context.Context, targetLocationID string, limit int) ([]api.Resource, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]api.Resource, 0)
	for _, res := range f.resources {
		if res.ObjectKey == "" || res.Status != api.ResourceStatusReady {
			continue
		}
		if res.StorageLocID == targetLocationID {
			continue
		}
		out = append(out, res)
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *fakeJobs) GetMigrationJob(_ context.Context, id string) (Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	job, ok := f.jobs[id]
	if !ok {
		return Job{}, api.ErrNotFound
	}
	return job, nil
}

func (f *fakeJobs) ResetMigrationJob(_ context.Context, id string, next time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	job, ok := f.jobs[id]
	if !ok {
		return api.ErrNotFound
	}
	if job.Status != internal.StatusFailed {
		return api.ErrNotFound
	}
	job.Status = internal.StatusPending
	job.Attempts = 0
	job.LastError = ""
	job.LeaseOwner = ""
	job.LeaseExpiresAt = time.Time{}
	job.CompletedAt = time.Time{}
	job.NextAttemptAt = next
	f.jobs[id] = job
	return nil
}

// adapter fakes split the four ports the way the facade declares them.
type fakeResources struct{ owner *fakeJobs }
type fakeSnapshots struct{ owner *fakeJobs }
type fakeBackends struct{ owner *fakeJobs }

func (r fakeResources) ResourceByID(_ context.Context, id string) (api.Resource, error) {
	r.owner.mu.Lock()
	defer r.owner.mu.Unlock()
	res, ok := r.owner.resources[id]
	if !ok {
		return api.Resource{}, api.ErrNotFound
	}
	return res, nil
}

func (s fakeSnapshots) ResolveSnapshotByID(_ context.Context, id string) (api.LocationSnapshot, error) {
	s.owner.mu.Lock()
	defer s.owner.mu.Unlock()
	snap, ok := s.owner.snapshots[id]
	if !ok {
		return api.LocationSnapshot{}, api.ErrLocationUnavailable
	}
	return snap, nil
}

func (s fakeSnapshots) FindLegacySnapshotByPlacement(_ context.Context, provider, _, bucket string) (api.LocationSnapshot, error) {
	s.owner.mu.Lock()
	defer s.owner.mu.Unlock()
	key := provider + "|" + bucket
	snap, ok := s.owner.legacy[key]
	if !ok {
		return api.LocationSnapshot{}, api.ErrLocationUnavailable
	}
	return snap, nil
}

func (b fakeBackends) Backend(_ context.Context, snap api.LocationSnapshot) (api.LocationBackend, error) {
	b.owner.mu.Lock()
	defer b.owner.mu.Unlock()
	backend, ok := b.owner.backends[snap.LocationID]
	if !ok {
		return api.LocationBackend{}, api.ErrLocationUnavailable
	}
	return backend, nil
}

// newTestT builds a facade over a fresh in-memory fake. The returned job map,
// resource map and backend map stay mutable for assertions.
func newTestT(maxRetries int) (*T, *fakeJobs) {
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	f := &fakeJobs{
		jobs:      map[string]Job{},
		resources: map[string]api.Resource{},
		snapshots: map[string]api.LocationSnapshot{},
		legacy:    map[string]api.LocationSnapshot{},
		backends:  map[string]api.LocationBackend{},
		now:       now,
	}
	t, err := New(Deps{
		Jobs:       f,
		Resources:  fakeResources{f},
		Snapshots:  fakeSnapshots{f},
		Backends:   fakeBackends{f},
		Now:        func() time.Time { return f.now },
		NewID:      func() (string, error) { return "jid", nil },
		MaxRetries: maxRetries,
	})
	if err != nil {
		panic(err)
	}
	return t, f
}

// helpers

func seedBackend(f *fakeJobs, locID, provider, bucket, publicURL string, data map[string][]byte) {
	f.snapshots[locID] = api.LocationSnapshot{LocationID: locID, Provider: provider, Bucket: bucket, PublicBaseURL: publicURL}
	f.backends[locID] = api.LocationBackend{Objects: &fakeObjects{data: data}}
}

func jobSeed(f *fakeJobs, id, resourceID, source, target, key string) Job {
	job := Job{
		ID: id, ResourceID: resourceID, UserID: "u1",
		SourceLocationID: source, TargetLocationID: target, SourceObjectKey: key,
		Status: internal.StatusPending, NextAttemptAt: f.now,
	}
	f.jobs[id] = job
	return job
}

// --- tests ---------------------------------------------------------------

func TestDrainSuccessSwitchesBinding(t *testing.T) {
	t.Parallel()
	tm, f := newTestT(5)
	f.resources["r1"] = api.Resource{ID: "r1", UserID: "u1", ObjectKey: "k1", StoredBytes: 3, SizeBytes: 3,
		StorageLocID: "loc-a", Provider: "oss", Bucket: "b1", Status: api.ResourceStatusReady}
	seedBackend(f, "loc-a", "oss", "b1", "", map[string][]byte{"k1": []byte("abc")})
	seedBackend(f, "loc-b", "oss2", "b2", "https://cdn/b2", map[string][]byte{})
	jobSeed(f, "j1", "r1", "loc-a", "loc-b", "k1")

	processed, err := tm.Drain(context.Background(), "w1", 10)
	if err != nil {
		t.Fatalf("drain: %v", err)
	}
	if processed != 1 {
		t.Fatalf("processed = %d, want 1", processed)
	}

	backend := f.backends["loc-b"].Objects.(*fakeObjects)
	if got := string(backend.data["k1"]); got != "abc" {
		t.Fatalf("target object = %q, want abc", got)
	}
	closed := f.jobs["j1"]
	if closed.Status != internal.StatusSucceeded {
		t.Fatalf("job status = %q, want succeeded", closed.Status)
	}
	res := f.resources["r1"]
	if res.StorageLocID != "loc-b" || res.Provider != "oss2" || res.Bucket != "b2" || res.PublicURL != "https://cdn/b2" {
		t.Fatalf("resource binding = %+v, want loc-b/oss2/b2/https://cdn/b2", res)
	}
}

func TestDrainTargetFailureKeepsSource(t *testing.T) {
	t.Parallel()
	tm, f := newTestT(5)
	f.resources["r1"] = api.Resource{ID: "r1", UserID: "u1", ObjectKey: "k1", StoredBytes: 3, SizeBytes: 3,
		StorageLocID: "loc-a", Provider: "oss", Bucket: "b1", Status: api.ResourceStatusReady}
	seedBackend(f, "loc-a", "oss", "b1", "", map[string][]byte{"k1": []byte("abc")})
	seedBackend(f, "loc-b", "oss2", "b2", "", map[string][]byte{})
	f.backends["loc-b"] = api.LocationBackend{Objects: &fakeObjects{data: map[string][]byte{}, putErr: errors.New("boom")}}
	jobSeed(f, "j1", "r1", "loc-a", "loc-b", "k1")

	if _, err := tm.Drain(context.Background(), "w1", 10); err != nil {
		t.Fatalf("drain: %v", err)
	}
	closed := f.jobs["j1"]
	if closed.Status != internal.StatusPending {
		t.Fatalf("job status = %q, want pending", closed.Status)
	}
	if closed.Attempts != 1 || closed.LastError == "" {
		t.Fatalf("attempts/error = %d/%q, want 1/non-empty", closed.Attempts, closed.LastError)
	}
	res := f.resources["r1"]
	if res.StorageLocID != "loc-a" {
		t.Fatalf("resource binding = %q, want loc-a (source kept)", res.StorageLocID)
	}
}

func TestDrainReadBackMismatchKeepsSource(t *testing.T) {
	t.Parallel()
	tm, f := newTestT(5)
	f.resources["r1"] = api.Resource{ID: "r1", UserID: "u1", ObjectKey: "k1", StoredBytes: 3, SizeBytes: 3,
		StorageLocID: "loc-a", Provider: "oss", Bucket: "b1", Status: api.ResourceStatusReady}
	seedBackend(f, "loc-a", "oss", "b1", "", map[string][]byte{"k1": []byte("abc")})
	seedBackend(f, "loc-b", "oss2", "b2", "", map[string][]byte{})
	f.backends["loc-b"] = api.LocationBackend{Objects: &fakeObjects{
		data: map[string][]byte{"k1": []byte("abc")}, readOverride: []byte("xyz"),
	}}
	jobSeed(f, "j1", "r1", "loc-a", "loc-b", "k1")

	if _, err := tm.Drain(context.Background(), "w1", 10); err != nil {
		t.Fatalf("drain: %v", err)
	}
	closed := f.jobs["j1"]
	if closed.Status != internal.StatusPending || closed.LastError == "" {
		t.Fatalf("job = %q/%q, want pending/non-empty", closed.Status, closed.LastError)
	}
	if res := f.resources["r1"]; res.StorageLocID != "loc-a" {
		t.Fatalf("resource binding = %q, want loc-a", res.StorageLocID)
	}
}

func TestDrainRetryCapEndsTerminalFailed(t *testing.T) {
	t.Parallel()
	tm, f := newTestT(2)
	f.resources["r1"] = api.Resource{ID: "r1", UserID: "u1", ObjectKey: "k1", StoredBytes: 3, SizeBytes: 3,
		StorageLocID: "loc-a", Provider: "oss", Bucket: "b1", Status: api.ResourceStatusReady}
	seedBackend(f, "loc-a", "oss", "b1", "", map[string][]byte{"k1": []byte("abc")})
	seedBackend(f, "loc-b", "oss2", "b2", "", map[string][]byte{})
	f.backends["loc-b"] = api.LocationBackend{Objects: &fakeObjects{data: map[string][]byte{}, putErr: errors.New("boom")}}
	jobSeed(f, "j1", "r1", "loc-a", "loc-b", "k1")

	// First attempt: retryable pending.
	if _, err := tm.Drain(context.Background(), "w1", 10); err != nil {
		t.Fatalf("first drain: %v", err)
	}
	if got := f.jobs["j1"].Status; got != internal.StatusPending {
		t.Fatalf("first status = %q, want pending", got)
	}

	// Advance past the backoff, second attempt spends the budget.
	f.now = f.now.Add(time.Hour)
	if _, err := tm.Drain(context.Background(), "w1", 10); err != nil {
		t.Fatalf("second drain: %v", err)
	}
	closed := f.jobs["j1"]
	if closed.Status != internal.StatusFailed {
		t.Fatalf("job status = %q, want failed", closed.Status)
	}
	if closed.Attempts != 2 || closed.CompletedAt.IsZero() {
		t.Fatalf("attempts/completed = %d/%v, want 2/non-zero", closed.Attempts, closed.CompletedAt)
	}
	if res := f.resources["r1"]; res.StorageLocID != "loc-a" {
		t.Fatalf("resource binding = %q, want loc-a", res.StorageLocID)
	}
}

func TestLeaseMutexAndExpiryReclaim(t *testing.T) {
	t.Parallel()
	tm, f := newTestT(5)
	f.resources["r1"] = api.Resource{ID: "r1", UserID: "u1", ObjectKey: "k1", StoredBytes: 3, SizeBytes: 3,
		StorageLocID: "loc-a", Provider: "oss", Bucket: "b1", Status: api.ResourceStatusReady}
	seedBackend(f, "loc-a", "oss", "b1", "", map[string][]byte{"k1": []byte("abc")})
	seedBackend(f, "loc-b", "oss2", "b2", "", map[string][]byte{})
	// The target write fails, so the job stays pending under w1's active lease.
	f.backends["loc-b"] = api.LocationBackend{Objects: &fakeObjects{
		data: map[string][]byte{}, putErr: errors.New("boom"),
	}}
	jobSeed(f, "j1", "r1", "loc-a", "loc-b", "k1")

	first, err := tm.Drain(context.Background(), "w1", 10)
	if err != nil {
		t.Fatalf("first drain: %v", err)
	}
	if first != 1 {
		t.Fatalf("first processed = %d, want 1", first)
	}

	// Lease still active: second owner cannot claim the same job.
	second, err := tm.Drain(context.Background(), "w2", 10)
	if err != nil {
		t.Fatalf("second drain: %v", err)
	}
	if second != 0 {
		t.Fatalf("second processed = %d, want 0 (mutex)", second)
	}

	// Lease and backoff expired: w2 can reclaim the job.
	f.now = f.now.Add(3 * time.Minute)
	reclaim, err := tm.Drain(context.Background(), "w2", 10)
	if err != nil {
		t.Fatalf("reclaim drain: %v", err)
	}
	if reclaim != 1 {
		t.Fatalf("reclaim processed = %d, want 1", reclaim)
	}
	if res := f.resources["r1"]; res.StorageLocID != "loc-a" {
		t.Fatalf("resource binding = %q, want loc-a", res.StorageLocID)
	}
}

func TestIdempotentRerunDoesNotSecondCopy(t *testing.T) {
	t.Parallel()
	tm, f := newTestT(5)
	f.resources["r1"] = api.Resource{ID: "r1", UserID: "u1", ObjectKey: "k1", StoredBytes: 3, SizeBytes: 3,
		StorageLocID: "loc-a", Provider: "oss", Bucket: "b1", Status: api.ResourceStatusReady}
	seedBackend(f, "loc-a", "oss", "b1", "", map[string][]byte{"k1": []byte("abc")})
	// Target already holds the matching bytes.
	target := &fakeObjects{data: map[string][]byte{"k1": []byte("abc")}}
	f.snapshots["loc-b"] = api.LocationSnapshot{LocationID: "loc-b", Provider: "oss2", Bucket: "b2"}
	f.backends["loc-b"] = api.LocationBackend{Objects: target}
	jobSeed(f, "j1", "r1", "loc-a", "loc-b", "k1")

	if _, err := tm.Drain(context.Background(), "w1", 10); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if target.puts != 0 {
		t.Fatalf("target puts = %d, want 0 (already present)", target.puts)
	}
	if f.jobs["j1"].Status != internal.StatusSucceeded {
		t.Fatalf("job status = %q, want succeeded", f.jobs["j1"].Status)
	}
}

func TestListFilterAndPagination(t *testing.T) {
	t.Parallel()
	tm, f := newTestT(5)
	for i := 0; i < 4; i++ {
		job := jobSeed(f, "j"+string(rune('a'+i)), "r1", "loc-a", "loc-b", "k1")
		if i%2 == 0 {
			job.Status = internal.StatusSucceeded
			f.jobs[job.ID] = job
		}
	}

	page, err := tm.List(context.Background(), Filter{TargetLocationID: "loc-b", Page: 1, PageSize: 2})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if page.Total != 4 || len(page.Items) != 2 {
		t.Fatalf("page = total %d items %d, want 4/2", page.Total, len(page.Items))
	}

	page, err = tm.List(context.Background(), Filter{Status: internal.StatusSucceeded})
	if err != nil {
		t.Fatalf("list status: %v", err)
	}
	if page.Total != 2 {
		t.Fatalf("succeeded total = %d, want 2", page.Total)
	}
}

func TestBackfillIdempotentAndSkipsUnresolvedSource(t *testing.T) {
	t.Parallel()
	tm, f := newTestT(5)
	// r1: unbound legacy, source snapshot resolvable by provider/bucket.
	f.resources["r1"] = api.Resource{ID: "r1", UserID: "u1", ObjectKey: "k1", StoredBytes: 3, SizeBytes: 3,
		Provider: "oss", Bucket: "b1", Status: api.ResourceStatusReady}
	// r2: unbound legacy, no matching snapshot (fail-closed skip).
	f.resources["r2"] = api.Resource{ID: "r2", UserID: "u1", ObjectKey: "k2", StoredBytes: 3, SizeBytes: 3,
		Provider: "unknown", Bucket: "", Status: api.ResourceStatusReady}
	// r3: already bound to the target, excluded.
	f.resources["r3"] = api.Resource{ID: "r3", UserID: "u1", ObjectKey: "k3", StoredBytes: 3, SizeBytes: 3,
		StorageLocID: "loc-b", Provider: "oss2", Bucket: "b2", Status: api.ResourceStatusReady}
	f.legacy["oss|b1"] = api.LocationSnapshot{LocationID: "loc-a", Provider: "oss", Bucket: "b1"}

	enqueued, skipped, err := tm.Backfill(context.Background(), "loc-b", 10)
	if err != nil {
		t.Fatalf("backfill: %v", err)
	}
	if enqueued != 1 || skipped != 1 {
		t.Fatalf("enqueued/skipped = %d/%d, want 1/1", enqueued, skipped)
	}
	if len(f.jobs) != 1 {
		t.Fatalf("jobs = %d, want 1", len(f.jobs))
	}
	var job Job
	for _, job = range f.jobs {
	}
	if job.ResourceID != "r1" || job.SourceLocationID != "loc-a" || job.TargetLocationID != "loc-b" {
		t.Fatalf("backfilled job = %+v", job)
	}

	// Second backfill is idempotent: no duplicate job for r1; r2 still skipped.
	enqueued, skipped, err = tm.Backfill(context.Background(), "loc-b", 10)
	if err != nil {
		t.Fatalf("second backfill: %v", err)
	}
	if enqueued != 0 || skipped != 1 {
		t.Fatalf("second enqueued/skipped = %d/%d, want 0/1", enqueued, skipped)
	}
	if len(f.jobs) != 1 {
		t.Fatalf("jobs after second backfill = %d, want 1", len(f.jobs))
	}
}
