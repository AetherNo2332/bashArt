package catalog

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
)

type fakeStore struct {
	mu        sync.Mutex
	assets    map[string]api.Asset
	versions  map[string]api.AssetVersion
	reps      map[string][]api.AssetRepresentation
	folders   map[string]api.AssetFolder
	insertErr error

	folderFilter *api.AssetFolderFilter
	folderPage   api.AssetFolderPage
	folderErr    error
}

func (f *fakeStore) InsertAsset(_ context.Context, a api.Asset) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.insertErr != nil {
		return f.insertErr
	}
	if f.assets == nil {
		f.assets = map[string]api.Asset{}
	}
	f.assets[a.ID] = a
	return nil
}

func (f *fakeStore) Asset(_ context.Context, assetID string) (api.Asset, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	a, ok := f.assets[assetID]
	if !ok {
		return api.Asset{}, api.ErrNotFound
	}
	return a, nil
}

func (f *fakeStore) AssetVersion(_ context.Context, assetID string, version int32) (api.AssetVersion, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, v := range f.versions {
		if v.AssetID == assetID && v.Version == version {
			return v, nil
		}
	}
	return api.AssetVersion{}, api.ErrNotFound
}

func (f *fakeStore) Representations(_ context.Context, versionID string) ([]api.AssetRepresentation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reps[versionID], nil
}

func (f *fakeStore) AssetFolder(_ context.Context, folderID string) (api.AssetFolder, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	folder, ok := f.folders[folderID]
	if !ok {
		return api.AssetFolder{}, api.ErrNotFound
	}
	return folder, nil
}

func (f *fakeStore) ListAssetFolders(_ context.Context, filter api.AssetFolderFilter) (api.AssetFolderPage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.folderFilter = &filter
	if f.folderErr != nil {
		return api.AssetFolderPage{}, f.folderErr
	}
	return f.folderPage, nil
}

func newCatalog(t *testing.T, store *fakeStore, now time.Time) *T {
	t.Helper()
	var seq int
	var mu sync.Mutex
	inner, err := New(Deps{
		Assets:   store,
		Versions: store,
		Folders:  store,
		Now:      func() time.Time { return now },
		NewID: func() (string, error) {
			mu.Lock()
			defer mu.Unlock()
			seq++
			return "asset-" + string(rune('0'+seq)), nil
		},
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
}

func TestCreate_DefaultsKindAndRejectsForeignFolder(t *testing.T) {
	store := &fakeStore{folders: map[string]api.AssetFolder{
		"f1": {ID: "f1", OwnerUserID: "u1", Name: "shots"},
		"f2": {ID: "f2", OwnerUserID: "other", Name: "theirs"},
	}}
	inner := newCatalog(t, store, time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC))
	ctx := context.Background()

	asset, err := inner.Create(ctx, "u1", "f1", "  hero shot  ", "")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if asset.Kind != "image" || asset.Name != "hero shot" || asset.Status != "active" || asset.ID == "" {
		t.Fatalf("asset = %+v", asset)
	}
	if _, err := inner.Create(ctx, "u1", "f2", "x", "image"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign folder accepted: %v", err)
	}
	if _, err := inner.Create(ctx, "u1", "missing", "x", "image"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing folder accepted: %v", err)
	}
	if _, err := inner.Create(ctx, "u1", "", "x", "magic"); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("unknown kind accepted: %v", err)
	}
}

// Pin is the reference-side invariant: no version, no pin.
func TestPin_RejectsVersionThatDoesNotExist(t *testing.T) {
	store := &fakeStore{
		assets: map[string]api.Asset{"a1": {ID: "a1", OwnerUserID: "u1"}},
		versions: map[string]api.AssetVersion{
			"v1": {ID: "v1", AssetID: "a1", Version: 1, ResourceID: "r1"},
		},
	}
	inner := newCatalog(t, store, time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC))
	_, err := inner.Pin(context.Background(), "u1", "a1", 2)
	if !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	if _, err := inner.Pin(context.Background(), "u1", "missing", 1); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing asset accepted: %v", err)
	}
	if _, err := inner.Pin(context.Background(), "u1", "a1", 0); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("zero version accepted: %v", err)
	}
}

func TestPin_ReturnsTheVersionWithItsRepresentations(t *testing.T) {
	store := &fakeStore{
		assets: map[string]api.Asset{"a1": {ID: "a1", OwnerUserID: "u1"}},
		versions: map[string]api.AssetVersion{
			"v1": {ID: "v1", AssetID: "a1", Version: 1, ResourceID: "r1"},
		},
		reps: map[string][]api.AssetRepresentation{
			"v1": {{ID: "rep1", AssetVersionID: "v1", Kind: "thumbnail", ResourceID: "r2"}},
		},
	}
	inner := newCatalog(t, store, time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC))
	got, err := inner.Pin(context.Background(), "u1", "a1", 1)
	if err != nil {
		t.Fatalf("pin: %v", err)
	}
	if got.ID != "v1" || got.ResourceID != "r1" {
		t.Fatalf("version = %+v", got)
	}
	if len(got.Representations) != 1 || got.Representations[0].Kind != "thumbnail" {
		t.Fatalf("representations = %+v", got.Representations)
	}
}

func TestGet_WrapsMissingAsset(t *testing.T) {
	inner := newCatalog(t, &fakeStore{}, time.Now())
	if _, err := inner.Get(context.Background(), "u1", "nope"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	if _, err := inner.Get(context.Background(), "", "a1"); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

// Owner scoping is part of the catalog invariant: a foreign asset is reported
// exactly like a missing one on both Get and Pin, never confirmed to exist.
func TestCatalog_OwnerScoped(t *testing.T) {
	store := &fakeStore{
		assets: map[string]api.Asset{"a1": {ID: "a1", OwnerUserID: "u1"}},
		versions: map[string]api.AssetVersion{
			"v1": {ID: "v1", AssetID: "a1", Version: 1, ResourceID: "r1"},
		},
	}
	inner := newCatalog(t, store, time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC))
	ctx := context.Background()

	if _, err := inner.Get(ctx, "u2", "a1"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign Get = %v, want ErrNotFound", err)
	}
	if _, err := inner.Pin(ctx, "u2", "a1", 1); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign Pin = %v, want ErrNotFound", err)
	}
	if asset, err := inner.Get(ctx, "u1", "a1"); err != nil || asset.ID != "a1" {
		t.Fatalf("owned Get = %+v, %v", asset, err)
	}
	if version, err := inner.Pin(ctx, "u1", "a1", 1); err != nil || version.ResourceID != "r1" {
		t.Fatalf("owned Pin = %+v, %v", version, err)
	}
}

func TestCreate_WrapsStoreFailure(t *testing.T) {
	store := &fakeStore{insertErr: errors.New("disk gone")}
	inner := newCatalog(t, store, time.Now())
	if _, err := inner.Create(context.Background(), "u1", "", "n", "image"); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("want ErrStoreUnavailable, got %v", err)
	}
}

// ListFolders always binds the owner passed to the facade (a caller-supplied
// filter owner cannot widen the scope), validates owner/filter conflicts and
// maps persistence errors without losing the classified input error.
func TestListFolders_OwnerScopedAndValidates(t *testing.T) {
	store := &fakeStore{folderPage: api.AssetFolderPage{
		Items:    []api.AssetFolder{{ID: "f2", OwnerUserID: "u1", Name: "Shots"}},
		Total:    2,
		Page:     2,
		PageSize: 1,
	}}
	inner := newCatalog(t, store, time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC))
	ctx := context.Background()

	page, err := inner.ListFolders(ctx, " u1 ", api.AssetFolderFilter{
		OwnerUserID: "someone-else",
		ParentID:    "f1",
		Keyword:     "Shot",
		Sort:        api.SortNameAsc,
		Page:        2,
		PageSize:    1,
	})
	if err != nil {
		t.Fatalf("list folders: %v", err)
	}
	if page.Total != 2 || len(page.Items) != 1 || page.Items[0].ID != "f2" {
		t.Fatalf("page = %+v", page)
	}
	if store.folderFilter == nil {
		t.Fatal("folder port was not called")
	}
	if store.folderFilter.OwnerUserID != "u1" || store.folderFilter.ParentID != "f1" ||
		store.folderFilter.Keyword != "Shot" || store.folderFilter.Sort != api.SortNameAsc {
		t.Fatalf("forwarded filter = %+v", store.folderFilter)
	}

	if _, err := inner.ListFolders(ctx, "  ", api.AssetFolderFilter{}); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("empty owner err=%v, want ErrInvalidInput", err)
	}
	if _, err := inner.ListFolders(ctx, "u1", api.AssetFolderFilter{ParentID: "f1", RootOnly: true}); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("parent_id+root err=%v, want ErrInvalidInput", err)
	}
	store.folderErr = api.ErrInvalidInput
	if _, err := inner.ListFolders(ctx, "u1", api.AssetFolderFilter{Sort: "nope"}); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("invalid sort from store err=%v, want ErrInvalidInput (not swallowed as unavailable)", err)
	}
	store.folderErr = errors.New("db down")
	if _, err := inner.ListFolders(ctx, "u1", api.AssetFolderFilter{}); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("store failure err=%v, want ErrStoreUnavailable", err)
	}
}
