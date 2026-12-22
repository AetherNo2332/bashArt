package location

import (
	"context"
	"errors"
	"testing"

	"bashart/backend/capability/assets/api"
)

// fakeObjects is a minimal full Objects handle; tests compare pointer identity
// to prove the resolved backend is the snapshot's own driver, not the default.
type fakeObjects struct {
	label string
}

func (f *fakeObjects) Put(context.Context, string, []byte) error          { return nil }
func (f *fakeObjects) Read(context.Context, string) ([]byte, error)       { return nil, nil }
func (f *fakeObjects) Delete(context.Context, string) error               { return nil }
func (f *fakeObjects) Join(context.Context, string, []string) error       { return nil }
func (f *fakeObjects) ReadHead(context.Context, string, int64) ([]byte, error) {
	return nil, nil
}
func (f *fakeObjects) Verify(context.Context, string, []byte) (bool, string, int64, error) {
	return false, "", 0, nil
}

type fakeSnapshots struct {
	byID   map[string]api.LocationSnapshot
	legacy []api.LocationSnapshot
	active *api.LocationSnapshot
}

func (f *fakeSnapshots) ResolveSnapshotByID(_ context.Context, locationID string) (api.LocationSnapshot, error) {
	snap, ok := f.byID[locationID]
	if !ok {
		return api.LocationSnapshot{}, api.ErrNotFound
	}
	return snap, nil
}

func (f *fakeSnapshots) FindLegacySnapshotByPlacement(_ context.Context, provider, _, bucket string) (api.LocationSnapshot, error) {
	for _, snap := range f.legacy {
		if snap.Provider == provider && snap.Bucket == bucket {
			return snap, nil
		}
	}
	return api.LocationSnapshot{}, api.ErrNotFound
}

func (f *fakeSnapshots) ActivePlatformSnapshot(_ context.Context) (api.LocationSnapshot, bool, error) {
	if f.active == nil {
		return api.LocationSnapshot{}, false, nil
	}
	return *f.active, true, nil
}

type fakeBackends struct {
	backends map[string]api.LocationBackend
	err      error
	called   []string
}

func (f *fakeBackends) Backend(_ context.Context, snap api.LocationSnapshot) (api.LocationBackend, error) {
	if f.err != nil {
		return api.LocationBackend{}, f.err
	}
	f.called = append(f.called, snap.LocationID)
	return f.backends[snap.LocationID], nil
}

func newResolver(t *testing.T, snaps *fakeSnapshots, backends *fakeBackends) *T {
	t.Helper()
	inner, err := New(Deps{Snapshots: snaps, Backends: backends})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return inner
}

func TestResolve_BoundSnapshotUsesItsBackendAndKeepsCDN(t *testing.T) {
	ctx := context.Background()
	active := api.LocationSnapshot{
		LocationID: "loc-a", Provider: "oss-cn", Bucket: "media",
		Endpoint: "https://oss.cn", PublicBaseURL: "https://cdn.cn", Active: true,
	}
	objA := &fakeObjects{label: "A"}
	snaps := &fakeSnapshots{byID: map[string]api.LocationSnapshot{"loc-a": active}, active: &active}
	backends := &fakeBackends{backends: map[string]api.LocationBackend{
		"loc-a": {Objects: objA, Bucket: "media", Endpoint: "https://oss.cn", CDNBaseURL: "https://cdn.cn"},
	}}
	inner := newResolver(t, snaps, backends)

	resource := api.Resource{ID: "r1", StorageLocation: "object_storage", StorageLocID: "loc-a"}
	backend, err := inner.Resolve(ctx, resource)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if backend.Objects != objA {
		t.Fatalf("resolved backend Objects = %v, want driver A", backend.Objects)
	}
	if backend.CDNBaseURL != "https://cdn.cn" {
		t.Fatalf("cdn = %q, want the matching active CDN", backend.CDNBaseURL)
	}
	if backend.Legacy {
		t.Fatal("bound snapshot reported as legacy")
	}
}

// The platform switched to a second placement: a resource still bound to the old
// snapshot keeps the old driver, but its CDN is cleared (read falls back to the
// origin); it must never be silently moved to the current provider.
func TestResolve_BoundSnapshotClearsCDNWhenPlatformMoved(t *testing.T) {
	ctx := context.Background()
	old := api.LocationSnapshot{
		LocationID: "loc-a", Provider: "oss-cn", Bucket: "media",
		Endpoint: "https://oss.cn", PublicBaseURL: "https://cdn.cn",
	}
	active := api.LocationSnapshot{
		LocationID: "loc-b", Provider: "oss-us", Bucket: "media-v2",
		Endpoint: "https://oss.us", PublicBaseURL: "https://cdn.us", Active: true,
	}
	objA := &fakeObjects{label: "A"}
	snaps := &fakeSnapshots{byID: map[string]api.LocationSnapshot{"loc-a": old}, active: &active}
	backends := &fakeBackends{backends: map[string]api.LocationBackend{
		"loc-a": {Objects: objA, Bucket: "media", Endpoint: "https://oss.cn", CDNBaseURL: "https://cdn.cn"},
	}}
	inner := newResolver(t, snaps, backends)

	resource := api.Resource{ID: "r1", StorageLocation: "object_storage", StorageLocID: "loc-a"}
	backend, err := inner.Resolve(ctx, resource)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if backend.Objects != objA {
		t.Fatalf("resolved backend Objects = %v, want driver A", backend.Objects)
	}
	if backend.CDNBaseURL != "" {
		t.Fatalf("cdn = %q, want cleared (origin fallback) after the platform moved", backend.CDNBaseURL)
	}
}

func TestResolve_MissingBoundLocationFailsClosed(t *testing.T) {
	ctx := context.Background()
	snaps := &fakeSnapshots{byID: map[string]api.LocationSnapshot{}}
	backends := &fakeBackends{}
	inner := newResolver(t, snaps, backends)

	resource := api.Resource{ID: "r1", StorageLocation: "object_storage", StorageLocID: "loc-missing"}
	_, err := inner.Resolve(ctx, resource)
	if !errors.Is(err, api.ErrLocationUnavailable) {
		t.Fatalf("resolve = %v, want ErrLocationUnavailable", err)
	}
	if len(backends.called) != 0 {
		t.Fatalf("missing location reached the backend resolver: %v", backends.called)
	}
}

func TestResolve_LegacyPlacementHitUsesMatchedSnapshot(t *testing.T) {
	ctx := context.Background()
	legacy := api.LocationSnapshot{
		LocationID: "loc-legacy", Provider: "oss-cn", Bucket: "legacy-bucket",
		Endpoint: "https://old.oss.cn", PublicBaseURL: "https://old.cdn",
	}
	objLegacy := &fakeObjects{label: "legacy"}
	snaps := &fakeSnapshots{legacy: []api.LocationSnapshot{legacy}}
	backends := &fakeBackends{backends: map[string]api.LocationBackend{
		"loc-legacy": {Objects: objLegacy, Bucket: "legacy-bucket", Endpoint: "https://old.oss.cn", CDNBaseURL: "https://old.cdn"},
	}}
	inner := newResolver(t, snaps, backends)

	resource := api.Resource{ID: "r1", StorageLocation: "object_storage", Provider: "oss-cn", Bucket: "legacy-bucket"}
	backend, err := inner.Resolve(ctx, resource)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if backend.Objects != objLegacy {
		t.Fatalf("resolved backend Objects = %v, want the legacy-matched driver", backend.Objects)
	}
	if backend.Legacy {
		t.Fatal("legacy placement hit reported as legacy default")
	}
}

func TestResolve_LegacyPlacementMissFailsClosed(t *testing.T) {
	ctx := context.Background()
	snaps := &fakeSnapshots{legacy: []api.LocationSnapshot{}}
	backends := &fakeBackends{}
	inner := newResolver(t, snaps, backends)

	resource := api.Resource{ID: "r1", StorageLocation: "object_storage", Provider: "oss-cn", Bucket: "other-bucket"}
	_, err := inner.Resolve(ctx, resource)
	if !errors.Is(err, api.ErrLocationUnavailable) {
		t.Fatalf("resolve = %v, want ErrLocationUnavailable", err)
	}
	if len(backends.called) != 0 {
		t.Fatalf("legacy miss reached the backend resolver: %v", backends.called)
	}
}

func TestResolve_UnboundWithoutFactsKeepsLegacyDefault(t *testing.T) {
	ctx := context.Background()
	snaps := &fakeSnapshots{}
	backends := &fakeBackends{}
	inner := newResolver(t, snaps, backends)

	resource := api.Resource{ID: "r1", StorageLocation: "object_storage"}
	backend, err := inner.Resolve(ctx, resource)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if !backend.Legacy || backend.Objects != nil {
		t.Fatalf("backend = %+v, want legacy default with no object handle", backend)
	}
	if len(backends.called) != 0 {
		t.Fatalf("factless legacy reached the backend resolver: %v", backends.called)
	}
}

func TestResolve_LocalResourceHasNoObjectBackend(t *testing.T) {
	ctx := context.Background()
	snaps := &fakeSnapshots{}
	backends := &fakeBackends{}
	inner := newResolver(t, snaps, backends)

	for _, location := range []string{"", "local"} {
		resource := api.Resource{ID: "r1", StorageLocation: location}
		backend, err := inner.Resolve(ctx, resource)
		if err != nil {
			t.Fatalf("resolve %q: %v", location, err)
		}
		if !backend.Legacy || backend.Objects != nil {
			t.Fatalf("backend = %+v, want local with no object handle", backend)
		}
	}
}
