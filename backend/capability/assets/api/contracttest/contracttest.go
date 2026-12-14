// Package contracttest runs the assets capability contract against any
// implementation. It depends only on api/ plus in-memory fakes, so it is the
// consumer-side proof that the contract is implementable without a database, a
// cache, a disk or an object store.
package contracttest

import (
	"context"
	"encoding/binary"
	"errors"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
)

// Deps is the dependency statement of the capability. It is an alias of the
// contract type so a consumer outside the api/ subtree can hand its fakes to
// the implementation without naming the port declarations directly.
type Deps = api.Deps

// Domain is the full contract surface of the capability.
type Domain interface {
	api.ResourceManager
	api.QuotaChecker
	api.AssetCatalog
	api.MediaProber
}

// SettingLevel is one of the three object-storage setting levels.
type SettingLevel struct {
	Bucket   string
	Endpoint string
	CDN      string
	OK       bool
	Err      error
}

// State is one fake user_storage_states row plus its grant.
type State struct {
	Used      int64
	Granted   int64
	OverSince time.Time
}

// Fake is a zero-IO implementation of every port of api.Deps. Two Module
// instances built over one Fake share every fact, which is exactly what the
// multi-instance contract needs to prove.
type Fake struct {
	mu sync.Mutex

	Objects      map[string][]byte
	KV           map[string]int64
	Reservations []api.Reservation
	Resources    map[string]api.Resource
	Sessions     map[string]api.ChunkState
	DeletionJobs map[string]api.DeletionJob
	OffloadJobs  map[string]api.OffloadJob
	Assets       map[string]api.Asset
	Versions     map[string]api.AssetVersion
	Reps         map[string][]api.AssetRepresentation
	Folders      map[string]api.AssetFolder
	States       map[string]State

	// Failure injection and local-disk simulation for the negative cases.
	DeleteErr  error
	RefSet     map[string]bool
	RefErr     error
	DiskFree   int64
	LocalFiles map[string][]byte
	NowTime    time.Time
	StorageSet [3]SettingLevel
	seq        int
}

// NewFake returns an empty fake plus the api.Deps wired to it.
func NewFake() (*Fake, api.Deps) {
	f := &Fake{
		Objects:      map[string][]byte{},
		KV:           map[string]int64{},
		Resources:    map[string]api.Resource{},
		Sessions:     map[string]api.ChunkState{},
		DeletionJobs: map[string]api.DeletionJob{},
		OffloadJobs:  map[string]api.OffloadJob{},
		Assets:       map[string]api.Asset{},
		Versions:     map[string]api.AssetVersion{},
		Reps:         map[string][]api.AssetRepresentation{},
		Folders:      map[string]api.AssetFolder{},
		States:       map[string]State{},
		RefSet:       map[string]bool{},
		LocalFiles:   map[string][]byte{},
		NowTime:      time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC),
		DiskFree:     100 << 30,
		StorageSet: [3]SettingLevel{
			{Bucket: "assets", Endpoint: "https://oss.example.com", CDN: "https://cdn.example.com", OK: true},
			{Bucket: "assets", Endpoint: "https://oss.example.com", CDN: "https://cdn.example.com", OK: true},
			{Bucket: "assets", Endpoint: "https://oss.example.com", CDN: "https://cdn.example.com", OK: true},
		},
	}
	deps := api.Deps{
		Objects:      f,
		KV:           f,
		Reservations: f,
		Store:        f,
		Refs:         f,
		Clock:        f,
		IDGen:        f,
		Local:        f,
		StorageSetting: func(_ context.Context, _ string) (string, string, string, bool, error) {
			level := f.StorageSet[0]
			return level.Bucket, level.Endpoint, level.CDN, level.OK, level.Err
		},
		UserStorageSetting: func(_ context.Context, _ string) (string, string, string, bool, error) {
			level := f.StorageSet[1]
			return level.Bucket, level.Endpoint, level.CDN, level.OK, level.Err
		},
		SystemStorageSetting: func(_ context.Context) (string, string, string, bool, error) {
			level := f.StorageSet[2]
			return level.Bucket, level.Endpoint, level.CDN, level.OK, level.Err
		},
		SealKey: sealKey(),
	}
	return f, deps
}

// sealKey is a deterministic 32-byte test key.
func sealKey() []byte {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	return key
}

func key(userID, uploadKey string) string { return userID + "|" + uploadKey }

func duplicate() error { return errors.New("duplicate key") }

// ---------------------------------------------------------------- api.Objects

// Put stores one object.
func (f *Fake) Put(_ context.Context, key string, data []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Objects[key] = append([]byte{}, data...)
	return nil
}

// Delete removes one object, or fails with the injected error.
func (f *Fake) Delete(_ context.Context, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.DeleteErr != nil {
		return f.DeleteErr
	}
	delete(f.Objects, key)
	return nil
}

// Join concatenates the stored parts into the final object.
func (f *Fake) Join(_ context.Context, destKey string, partKeys []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	var joined []byte
	for _, key := range partKeys {
		joined = append(joined, f.Objects[key]...)
	}
	f.Objects[destKey] = joined
	return nil
}

// --------------------------------------------------------------------- api.KV

// Incr atomically adds to a shared counter.
func (f *Fake) Incr(_ context.Context, key string, delta int64, _ time.Duration) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.KV[key] += delta
	return f.KV[key], nil
}

// Get reads a shared counter.
func (f *Fake) Get(_ context.Context, key string) (int64, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.KV[key]
	return v, ok, nil
}

// Del invalidates shared counters.
func (f *Fake) Del(_ context.Context, keys ...string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, k := range keys {
		delete(f.KV, k)
	}
	return nil
}

// ------------------------------------------------------------- api.Reservations

// Insert records one reservation.
func (f *Fake) Insert(_ context.Context, r api.Reservation) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Reservations = append(f.Reservations, r)
	return nil
}

// Usage sums the live reservations of a user.
func (f *Fake) Usage(_ context.Context, userID, day string, now time.Time) (int64, int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var capacity, daily int64
	for _, r := range f.Reservations {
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

// State reads the storage state of a user.
func (f *Fake) State(_ context.Context, userID string) (int64, int64, time.Time, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	state := f.States[userID]
	return state.Used, state.Granted, state.OverSince, nil
}

// ------------------------------------------------------------------ api.Store

// InsertResource appends one resource row.
func (f *Fake) InsertResource(_ context.Context, r api.Resource) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, exists := f.Resources[key(r.UserID, r.UploadKey)]; exists {
		return duplicate()
	}
	f.Resources[key(r.UserID, r.UploadKey)] = r
	return nil
}

// Resource reads one resource of a user.
func (f *Fake) Resource(_ context.Context, userID, resourceID string) (api.Resource, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.Resources {
		if r.ID == resourceID && r.UserID == userID {
			return r, nil
		}
	}
	return api.Resource{}, api.ErrNotFound
}

// ResourceByUploadKey reads the resource of an upload identity.
func (f *Fake) ResourceByUploadKey(_ context.Context, userID, uploadKey string) (api.Resource, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.Resources[key(userID, uploadKey)]
	if !ok {
		return api.Resource{}, api.ErrNotFound
	}
	return r, nil
}

// DeleteResourceRow removes one resource row.
func (f *Fake) DeleteResourceRow(_ context.Context, resourceID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for k, r := range f.Resources {
		if r.ID == resourceID {
			delete(f.Resources, k)
			return nil
		}
	}
	return api.ErrNotFound
}

// CommitUsage moves the used counter and starts the grace clock.
func (f *Fake) CommitUsage(_ context.Context, userID string, size int64, now time.Time) (time.Time, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	state := f.States[userID]
	state.Used += size
	if state.Granted > 0 && state.Used > state.Granted && state.OverSince.IsZero() {
		state.OverSince = now
	}
	f.States[userID] = state
	return state.OverSince, nil
}

// Session reads one chunk session.
func (f *Fake) Session(_ context.Context, userID, uploadKey string) (api.ChunkState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.Sessions[key(userID, uploadKey)]
	if !ok {
		return api.ChunkState{}, api.ErrNotFound
	}
	return s, nil
}

// InsertSession appends one chunk session.
func (f *Fake) InsertSession(_ context.Context, s api.ChunkState) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, exists := f.Sessions[key(s.UserID, s.UploadKey)]; exists {
		return duplicate()
	}
	f.Sessions[key(s.UserID, s.UploadKey)] = s
	return nil
}

// UpdateSessionParts rewrites the parts of a session.
func (f *Fake) UpdateSessionParts(_ context.Context, sessionID string, parts []int32, receivedBytes int64, status string, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for k, s := range f.Sessions {
		if s.SessionID != sessionID {
			continue
		}
		s.Parts = append([]int32{}, parts...)
		s.ReceivedBytes = receivedBytes
		s.Status = status
		f.Sessions[k] = s
		return nil
	}
	return api.ErrNotFound
}

// ActiveSessionCount counts the live sessions of a user.
func (f *Fake) ActiveSessionCount(_ context.Context, userID string, now time.Time) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	count := 0
	for _, s := range f.Sessions {
		if s.UserID == userID && s.ExpiresAt.After(now) {
			count++
		}
	}
	return count, nil
}

// FailDeletionJob upserts a failed deletion job.
func (f *Fake) FailDeletionJob(_ context.Context, job api.DeletionJob) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.DeletionJobs[job.ResourceID] = job
	return nil
}

// DoneDeletionJob marks the deletion job of a resource done.
func (f *Fake) DoneDeletionJob(_ context.Context, resourceID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	job := f.DeletionJobs[resourceID]
	job.ResourceID = resourceID
	job.Status = "done"
	f.DeletionJobs[resourceID] = job
	return nil
}

// ClaimDeletionJobs leases due deletion jobs to one owner.
func (f *Fake) ClaimDeletionJobs(_ context.Context, owner string, now time.Time, limit int, lease time.Duration) ([]api.DeletionJob, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []api.DeletionJob
	for k, job := range f.DeletionJobs {
		if len(out) >= limit {
			break
		}
		if job.Status != "pending" && job.Status != "failed" {
			continue
		}
		if job.NextAttemptAt.After(now) {
			continue
		}
		if job.LeaseOwner != "" && job.LeaseExpiresAt.After(now) {
			continue
		}
		job.LeaseOwner = owner
		job.LeaseExpiresAt = now.Add(lease)
		f.DeletionJobs[k] = job
		out = append(out, job)
	}
	return out, nil
}

// EnqueueOffloadJob appends one offload job.
func (f *Fake) EnqueueOffloadJob(_ context.Context, job api.OffloadJob) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.OffloadJobs[job.ID] = job
	return nil
}

// ClaimOffloadJobs leases due offload jobs to one owner.
func (f *Fake) ClaimOffloadJobs(_ context.Context, owner string, now time.Time, limit int, lease time.Duration) ([]api.OffloadJob, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []api.OffloadJob
	for k, job := range f.OffloadJobs {
		if len(out) >= limit {
			break
		}
		if job.NextAttemptAt.After(now) {
			continue
		}
		if job.LeaseOwner != "" && job.LeaseExpiresAt.After(now) {
			continue
		}
		job.LeaseOwner = owner
		job.LeaseExpiresAt = now.Add(lease)
		f.OffloadJobs[k] = job
		out = append(out, job)
	}
	return out, nil
}

// FinishOffloadJob closes one offload job.
func (f *Fake) FinishOffloadJob(_ context.Context, id, status, lastError string, attempts int, next time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	job, ok := f.OffloadJobs[id]
	if !ok {
		return api.ErrNotFound
	}
	job.Status = status
	job.LastError = lastError
	job.Attempts = attempts
	job.NextAttemptAt = next
	job.LeaseOwner = ""
	f.OffloadJobs[id] = job
	return nil
}

// InsertAsset appends one asset row.
func (f *Fake) InsertAsset(_ context.Context, a api.Asset) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Assets[a.ID] = a
	return nil
}

// Asset reads one asset row.
func (f *Fake) Asset(_ context.Context, assetID string) (api.Asset, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	a, ok := f.Assets[assetID]
	if !ok {
		return api.Asset{}, api.ErrNotFound
	}
	return a, nil
}

// AssetVersion reads one version of an asset.
func (f *Fake) AssetVersion(_ context.Context, assetID string, version int32) (api.AssetVersion, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, v := range f.Versions {
		if v.AssetID == assetID && v.Version == version {
			return v, nil
		}
	}
	return api.AssetVersion{}, api.ErrNotFound
}

// Representations lists the derivatives of a version.
func (f *Fake) Representations(_ context.Context, versionID string) ([]api.AssetRepresentation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Reps[versionID], nil
}

// AssetFolder reads one folder row.
func (f *Fake) AssetFolder(_ context.Context, folderID string) (api.AssetFolder, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	folder, ok := f.Folders[folderID]
	if !ok {
		return api.AssetFolder{}, api.ErrNotFound
	}
	return folder, nil
}

// ------------------------------------------------------------ api.RefChecker

// Referenced reports whether a resource is still referenced elsewhere.
func (f *Fake) Referenced(_ context.Context, resourceID string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.RefErr != nil {
		return false, f.RefErr
	}
	return f.RefSet[resourceID], nil
}

// ------------------------------------------------------------------ api.Clock

// Now is the injected clock.
func (f *Fake) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.NowTime
}

// ------------------------------------------------------------------ api.IDGen

// NewID mints a deterministic identity.
func (f *Fake) NewID() (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seq++
	return "id-" + itoa(f.seq), nil
}

// ------------------------------------------------------------------- api.Local

// FreeBytes reports the simulated free space.
func (f *Fake) FreeBytes(_ context.Context, _ string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.DiskFree, nil
}

// Read reads one simulated local file.
func (f *Fake) Read(_ context.Context, path string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	data, ok := f.LocalFiles[path]
	if !ok {
		return nil, api.ErrNotFound
	}
	return data, nil
}

// Remove drops one simulated local file.
func (f *Fake) Remove(_ context.Context, path string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.LocalFiles, path)
	return nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [12]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

// Run exercises every contract method with one positive and one decisive
// negative case. newDomain is the implementation under test.
func Run(t *testing.T, newDomain func(Deps) (Domain, error)) {
	t.Helper()
	ctx := context.Background()

	t.Run("reserve_upload_records_one_reservation", func(t *testing.T) {
		fake, deps := NewFake()
		fake.States["u1"] = State{Granted: 1 << 40}
		domain, err := newDomain(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		reservation, err := domain.ReserveUpload(ctx, api.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 1024, Mode: "direct"})
		if err != nil {
			t.Fatalf("reserve: %v", err)
		}
		if reservation.ID == "" || reservation.Size != 1024 || reservation.Day == "" {
			t.Fatalf("reservation = %+v", reservation)
		}
		if len(fake.Reservations) != 1 {
			t.Fatalf("reservations = %d", len(fake.Reservations))
		}
		status, err := domain.Status(ctx, "u1")
		if err != nil {
			t.Fatalf("status: %v", err)
		}
		if status.ReservedBytes != 1024 {
			t.Fatalf("status reserved = %d", status.ReservedBytes)
		}
	})

	t.Run("can_write_refuses_after_the_grace_window", func(t *testing.T) {
		fake, deps := NewFake()
		fake.States["u1"] = State{Used: 1000, Granted: 1000, OverSince: fake.NowTime.Add(-8 * 24 * time.Hour)}
		domain, err := newDomain(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		if err := domain.CanWrite(ctx, "u1", 10); !errors.Is(err, api.ErrOverLimit) {
			t.Fatalf("want ErrOverLimit, got %v", err)
		}
		fake.States["u1"] = State{Used: 1000, Granted: 1000, OverSince: fake.NowTime.Add(-api.StorageOverLimitGracePeriod + time.Second)}
		if err := domain.CanWrite(ctx, "u1", 10); err != nil {
			t.Fatalf("write refused one second before the grace ended: %v", err)
		}
	})

	t.Run("chunked_upload_completes_once", func(t *testing.T) {
		fake, deps := NewFake()
		fake.States["u1"] = State{Granted: 1 << 40}
		domain, err := newDomain(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		total := int64(8 << 20)
		state, err := domain.UploadChunk(ctx, api.ChunkRequest{UserID: "u1", UploadKey: "k1", TotalSize: total, Data: make([]byte, total)})
		if err != nil {
			t.Fatalf("chunk: %v", err)
		}
		if len(state.Parts) != 1 || state.SessionID == "" {
			t.Fatalf("state = %+v", state)
		}
		resource, err := domain.CompleteChunk(ctx, api.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: total})
		if err != nil {
			t.Fatalf("complete: %v", err)
		}
		if resource.StoredBytes != total || resource.IngestMode != "chunk" {
			t.Fatalf("resource = %+v", resource)
		}
		if _, err := domain.CompleteChunk(ctx, api.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: total}); err != nil {
			t.Fatalf("second complete: %v", err)
		}
		if len(fake.Resources) != 1 {
			t.Fatalf("resources = %d, want 1", len(fake.Resources))
		}
	})

	t.Run("register_direct_is_idempotent", func(t *testing.T) {
		fake, deps := NewFake()
		domain, err := newDomain(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		req := api.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 10, Mode: "direct"}
		first, err := domain.RegisterDirect(ctx, req)
		if err != nil {
			t.Fatalf("register: %v", err)
		}
		second, err := domain.RegisterDirect(ctx, req)
		if err != nil {
			t.Fatalf("second register: %v", err)
		}
		if first.ID != second.ID {
			t.Fatalf("duplicate resources: %q %q", first.ID, second.ID)
		}
		if len(fake.Resources) != 1 {
			t.Fatalf("resources = %d", len(fake.Resources))
		}
	})

	t.Run("resolve_url_is_stable_and_owner_scoped", func(t *testing.T) {
		fake, deps := NewFake()
		fake.Resources[key("u1", "k1")] = api.Resource{ID: "r1", UserID: "u1", ObjectKey: "objects/u1/k1", UploadKey: "k1"}
		domain, err := newDomain(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		first, err := domain.ResolveURL(ctx, "u1", "r1", "file")
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		second, err := domain.ResolveURL(ctx, "u1", "r1", "file")
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if first.URL == "" || first.URL != second.URL {
			t.Fatalf("urls differ inside one window:\n%s\n%s", first.URL, second.URL)
		}
		if _, err := domain.ResolveURL(ctx, "intruder", "r1", "file"); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("foreign resource resolved: %v", err)
		}
	})

	t.Run("delete_refuses_a_referenced_resource", func(t *testing.T) {
		fake, deps := NewFake()
		fake.Resources[key("u1", "k1")] = api.Resource{ID: "r1", UserID: "u1", ObjectKey: "objects/u1/k1", UploadKey: "k1"}
		fake.Objects["objects/u1/k1"] = []byte("x")
		fake.RefSet["r1"] = true
		domain, err := newDomain(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		if _, err := domain.DeleteResources(ctx, "u1", []string{"r1"}); !errors.Is(err, api.ErrReferenced) {
			t.Fatalf("want ErrReferenced, got %v", err)
		}
		if _, ok := fake.Objects["objects/u1/k1"]; !ok {
			t.Fatal("physical object deleted although the resource is referenced")
		}
	})

	t.Run("delete_keeps_the_row_when_the_object_delete_fails", func(t *testing.T) {
		fake, deps := NewFake()
		fake.Resources[key("u1", "k1")] = api.Resource{ID: "r1", UserID: "u1", ObjectKey: "objects/u1/k1", UploadKey: "k1"}
		fake.DeleteErr = errors.New("oss down")
		domain, err := newDomain(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		result, err := domain.DeleteResources(ctx, "u1", []string{"r1"})
		if err != nil {
			t.Fatalf("delete: %v", err)
		}
		if len(result.Failed) != 1 {
			t.Fatalf("result = %+v", result)
		}
		if len(fake.Resources) != 1 {
			t.Fatal("resource row removed although the physical delete failed")
		}
		job := fake.DeletionJobs["r1"]
		if job.Status != "failed" || job.Attempts != 1 {
			t.Fatalf("job = %+v", job)
		}
	})

	t.Run("pin_rejects_a_version_that_does_not_exist", func(t *testing.T) {
		fake, deps := NewFake()
		fake.Assets["a1"] = api.Asset{ID: "a1", OwnerUserID: "u1", Kind: "image", Status: "active"}
		fake.Versions["v1"] = api.AssetVersion{ID: "v1", AssetID: "a1", Version: 1, ResourceID: "r1"}
		domain, err := newDomain(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		if _, err := domain.Pin(ctx, "a1", 2); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("want ErrNotFound, got %v", err)
		}
		pinned, err := domain.Pin(ctx, "a1", 1)
		if err != nil {
			t.Fatalf("pin: %v", err)
		}
		if pinned.ResourceID != "r1" {
			t.Fatalf("pinned = %+v", pinned)
		}
	})

	t.Run("catalog_create_and_get", func(t *testing.T) {
		_, deps := NewFake()
		domain, err := newDomain(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		created, err := domain.Create(ctx, "u1", "", "hero", "image")
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		got, err := domain.Get(ctx, created.ID)
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		if got.ID != created.ID || got.Kind != "image" {
			t.Fatalf("asset = %+v", got)
		}
	})

	t.Run("probe_accepts_a_minimal_mp4_and_rejects_garbage", func(t *testing.T) {
		_, deps := NewFake()
		domain, err := newDomain(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		info, err := domain.Probe(minimalMP4("avc1"))
		if err != nil {
			t.Fatalf("probe: %v", err)
		}
		if info.VideoCodec != "avc1" || info.NeedsTranscode {
			t.Fatalf("info = %+v", info)
		}
		if _, err := domain.Probe([]byte("not media")); !errors.Is(err, api.ErrInvalidInput) {
			t.Fatalf("garbage accepted: %v", err)
		}
	})
}

// minimalMP4 builds the smallest structurally valid ftyp+moov+mdat with one
// video track. The contract test carries its own bytes so it never depends on a
// fixture file.
func minimalMP4(videoCodec string) []byte {
	u16 := func(v uint16) []byte { b := make([]byte, 2); binary.BigEndian.PutUint16(b, v); return b }
	u32 := func(v uint32) []byte { b := make([]byte, 4); binary.BigEndian.PutUint32(b, v); return b }
	box := func(typ string, parts ...[]byte) []byte {
		var body []byte
		for _, p := range parts {
			body = append(body, p...)
		}
		out := make([]byte, 8, 8+len(body))
		binary.BigEndian.PutUint32(out[:4], uint32(8+len(body)))
		copy(out[4:8], typ)
		return append(out, body...)
	}
	mvhd := make([]byte, 100)
	binary.BigEndian.PutUint32(mvhd[12:16], 1000)
	binary.BigEndian.PutUint32(mvhd[16:20], 5000)
	tkhd := make([]byte, 84)
	binary.BigEndian.PutUint32(tkhd[76:80], uint32(640)<<16)
	binary.BigEndian.PutUint32(tkhd[80:84], uint32(480)<<16)
	hdlr := make([]byte, 12)
	copy(hdlr[8:12], "vide")
	entry := make([]byte, 78)
	copy(entry[24:26], u16(640))
	copy(entry[26:28], u16(480))
	stsd := append([]byte{0, 0, 0, 0}, u32(1)...)
	stsd = append(stsd, box(videoCodec, entry)...)
	moov := box("moov",
		box("mvhd", mvhd),
		box("trak", box("tkhd", tkhd), box("mdia", box("hdlr", hdlr), box("minf", box("stbl", box("stsd", stsd))))),
	)
	out := box("ftyp", []byte("isom"), u32(0), []byte("isom"))
	out = append(out, moov...)
	return append(out, box("mdat", make([]byte, 32))...)
}
