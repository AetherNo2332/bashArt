package store

// Resource library and recycle-bin persistence against a real SQLite database
// built by the real migration executor: the listing filter clauses (owner,
// state, opaque scopes, keyword, kind, location), the sort whitelist,
// pagination, folder pages, scope binding/unbinding and the trash seal/restore
// transaction are exercised on real rows.

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
)

func TestResourceLibrary_StateScopesSortAndPagination(t *testing.T) {
	ctx := context.Background()
	s := openSQLiteStore(t)
	base := sqliteBaseTime()

	rows := []api.Resource{
		{ID: "r1", UserID: "u1", Kind: "image", ObjectKey: "objects/u1/cover.png", StoredBytes: 100, IngestMode: "direct", UploadKey: "k1", StorageLocation: "local", CreatedAt: base},
		{ID: "r2", UserID: "u1", Kind: "video", ObjectKey: "objects/u1/clip.mp4", StoredBytes: 300, IngestMode: "direct", UploadKey: "k2", StorageLocation: "object_storage", CreatedAt: base.Add(time.Minute)},
		{ID: "r3", UserID: "u2", Kind: "audio", ObjectKey: "objects/u2/song.mp3", StoredBytes: 200, IngestMode: "direct", UploadKey: "k3", StorageLocation: "local", CreatedAt: base.Add(2 * time.Minute)},
		{ID: "r4", UserID: "u1", Kind: "image", ObjectKey: "objects/u1/cover-final.png", StoredBytes: 400, IngestMode: "direct", UploadKey: "k4", StorageLocation: "local", CreatedAt: base.Add(3 * time.Minute)},
		{ID: "r5", UserID: "u2", Kind: "video", ObjectKey: "objects/u2/teaser.mp4", StoredBytes: 50, IngestMode: "direct", UploadKey: "k5", StorageLocation: "object_storage", CreatedAt: base.Add(4 * time.Minute)},
	}
	for _, row := range rows {
		seedAdminResource(t, s, ctx, row)
	}

	// Opaque ownership scopes: r1 in project p1; r2 in project p1, project p2
	// and canvas c1. A scope binding is an ownership index, never a content
	// reference: binding a resource must not mark it referenced or block trash.
	if err := s.BindResourceScope(ctx, "u1", "r1", "project", "p1", base); err != nil {
		t.Fatalf("bind r1 scope: %v", err)
	}
	if err := s.BindResourceScope(ctx, "u1", "r2", "project", "p1", base); err != nil {
		t.Fatalf("bind r2 project p1: %v", err)
	}
	if err := s.BindResourceScope(ctx, "u1", "r2", "project", "p2", base); err != nil {
		t.Fatalf("bind r2 project p2: %v", err)
	}
	if err := s.BindResourceScope(ctx, "u1", "r2", "canvas", "c1", base); err != nil {
		t.Fatalf("bind r2 canvas c1: %v", err)
	}
	if referenced, err := s.CatalogReferenced(ctx, "r2"); err != nil || referenced {
		t.Fatalf("scope binding counted as a reference: referenced=%v err=%v", referenced, err)
	}

	// Scope filter ANDs its entries; ordering stays created_at DESC, id DESC.
	p1, err := s.ListResourcesAdmin(ctx, api.AdminResourceFilter{
		UserID: "u1", Scopes: []api.ResourceScope{{Type: "project", ID: "p1"}},
	})
	if err != nil {
		t.Fatalf("list project p1: %v", err)
	}
	if p1.Total != 2 || len(p1.Items) != 2 || p1.Items[0].ID != "r2" || p1.Items[1].ID != "r1" {
		t.Fatalf("project p1 = %+v, want [r2 r1]", p1.Items)
	}
	both, err := s.ListResourcesAdmin(ctx, api.AdminResourceFilter{
		UserID: "u1",
		Scopes: []api.ResourceScope{{Type: "project", ID: "p1"}, {Type: "canvas", ID: "c1"}},
	})
	if err != nil {
		t.Fatalf("list p1+c1: %v", err)
	}
	if both.Total != 1 || both.Items[0].ID != "r2" {
		t.Fatalf("p1+c1 = %+v, want [r2]", both.Items)
	}
	p2, err := s.ListResourcesAdmin(ctx, api.AdminResourceFilter{
		UserID: "u1", Scopes: []api.ResourceScope{{Type: "project", ID: "p2"}, {Type: "project", ID: "p1"}},
	})
	if err != nil {
		t.Fatalf("list p2+p1: %v", err)
	}
	if p2.Total != 1 || p2.Items[0].ID != "r2" {
		t.Fatalf("p2+p1 = %+v, want [r2]", p2.Items)
	}
	// Scope filter never crosses owners: u2 has no row in project p1.
	foreignScope, err := s.ListResourcesAdmin(ctx, api.AdminResourceFilter{
		UserID: "u2", Scopes: []api.ResourceScope{{Type: "project", ID: "p1"}},
	})
	if err != nil {
		t.Fatalf("list u2 p1: %v", err)
	}
	if foreignScope.Total != 0 || len(foreignScope.Items) != 0 || foreignScope.Items == nil {
		t.Fatalf("u2 p1 = %+v, want empty non-nil page", foreignScope)
	}

	// Keyword matches id OR object key; kind/location narrow further.
	cover, err := s.ListResourcesAdmin(ctx, api.AdminResourceFilter{UserID: "u1", Keyword: "cover"})
	if err != nil {
		t.Fatalf("list keyword: %v", err)
	}
	if cover.Total != 2 || cover.Items[0].ID != "r4" || cover.Items[1].ID != "r1" {
		t.Fatalf("keyword cover = %+v, want [r4 r1]", cover.Items)
	}
	images, err := s.ListResourcesAdmin(ctx, api.AdminResourceFilter{Kind: "image"})
	if err != nil || images.Total != 2 {
		t.Fatalf("kind image = %+v err=%v, want 2", images.Items, err)
	}
	remote, err := s.ListResourcesAdmin(ctx, api.AdminResourceFilter{UserID: "u1", Location: "object_storage"})
	if err != nil || remote.Total != 1 || remote.Items[0].ID != "r2" {
		t.Fatalf("u1 object_storage = %+v err=%v, want [r2]", remote.Items, err)
	}

	// Sort whitelist: stored_bytes asc/desc, created_at asc; ties broken by id.
	bySize, err := s.ListResourcesAdmin(ctx, api.AdminResourceFilter{UserID: "u1", Sort: api.SortStoredBytesAsc})
	if err != nil {
		t.Fatalf("sort bytes asc: %v", err)
	}
	if bySize.Total != 3 || bySize.Items[0].ID != "r1" || bySize.Items[1].ID != "r2" || bySize.Items[2].ID != "r4" {
		t.Fatalf("bytes asc = %+v, want [r1 r2 r4]", bySize.Items)
	}
	bySizeDesc, err := s.ListResourcesAdmin(ctx, api.AdminResourceFilter{UserID: "u1", Sort: api.SortStoredBytesDesc})
	if err != nil || bySizeDesc.Items[0].ID != "r4" || bySizeDesc.Items[2].ID != "r1" {
		t.Fatalf("bytes desc = %+v err=%v, want [r4 r2 r1]", bySizeDesc.Items, err)
	}
	oldest, err := s.ListResourcesAdmin(ctx, api.AdminResourceFilter{UserID: "u1", Sort: api.SortCreatedAtAsc})
	if err != nil || oldest.Items[0].ID != "r1" || oldest.Items[2].ID != "r4" {
		t.Fatalf("created asc = %+v err=%v, want [r1 r2 r4]", oldest.Items, err)
	}

	// Pagination: page 2 of u1 (created_at desc) is r1; out of range is empty non-nil.
	page2, err := s.ListResourcesAdmin(ctx, api.AdminResourceFilter{UserID: "u1", Page: 2, PageSize: 2})
	if err != nil {
		t.Fatalf("page 2: %v", err)
	}
	if page2.Total != 3 || len(page2.Items) != 1 || page2.Items[0].ID != "r1" {
		t.Fatalf("page 2 = %+v", page2)
	}
	outOfRange, err := s.ListResourcesAdmin(ctx, api.AdminResourceFilter{UserID: "u1", Page: 9, PageSize: 2})
	if err != nil || outOfRange.Items == nil || len(outOfRange.Items) != 0 || outOfRange.Total != 3 {
		t.Fatalf("out of range = %+v err=%v", outOfRange, err)
	}

	// Invalid state/sort/scope are classified input errors, never interpolated SQL.
	if _, err := s.ListResourcesAdmin(ctx, api.AdminResourceFilter{State: "deleted"}); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("invalid state err=%v, want ErrInvalidInput", err)
	}
	if _, err := s.ListResourcesAdmin(ctx, api.AdminResourceFilter{Sort: "name; DROP TABLE resources"}); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("invalid sort err=%v, want ErrInvalidInput", err)
	}
	if _, err := s.ListResourcesAdmin(ctx, api.AdminResourceFilter{Scopes: []api.ResourceScope{{Type: "project", ID: "bad id"}}}); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("invalid scope err=%v, want ErrInvalidInput", err)
	}

	// Trash r2: the row and bytes stay, usage stays counted, and the row is
	// sealed against new references even though it carries scope bindings.
	sealed, referenced, err := s.SealResourceForDelete(ctx, "u1", "r2", base.Add(5*time.Minute))
	if err != nil || !sealed || referenced {
		t.Fatalf("seal r2 = %v/%v err=%v, want sealed without reference", sealed, referenced, err)
	}
	active, err := s.ListResourcesAdmin(ctx, api.AdminResourceFilter{UserID: "u1", State: api.ResourceStateActive})
	if err != nil {
		t.Fatalf("list active: %v", err)
	}
	if active.Total != 2 || active.Items[0].ID != "r4" || active.Items[1].ID != "r1" {
		t.Fatalf("active u1 = %+v, want [r4 r1]", active.Items)
	}
	trashed, err := s.ListResourcesAdmin(ctx, api.AdminResourceFilter{UserID: "u1", State: api.ResourceStateTrashed})
	if err != nil {
		t.Fatalf("list trashed: %v", err)
	}
	if trashed.Total != 1 || trashed.Items[0].ID != "r2" || !trashed.Items[0].TrashedAt.Equal(base.Add(5*time.Minute)) {
		t.Fatalf("trashed u1 = %+v", trashed.Items)
	}
	if trashed.Items[0].DeletionPending || trashed.Items[0].DeletionError != "" {
		t.Fatalf("trashed row claims a pending deletion: %+v", trashed.Items[0])
	}
	// The admin default (state "") spans active and trashed rows.
	all, err := s.ListResourcesAdmin(ctx, api.AdminResourceFilter{UserID: "u1"})
	if err != nil || all.Total != 3 {
		t.Fatalf("all u1 = %+v err=%v, want 3", all.Items, err)
	}

	// A failed hard delete owns the row: the trash listing exposes the failure
	// reason and restore is refused with ErrDeletionPending.
	if err := s.FailDeletionJob(ctx, api.DeletionJob{
		ID: "job-r2", ResourceID: "r2", UserID: "u1", ObjectKey: "objects/u1/clip.mp4",
		Status: "failed", Attempts: 1, NextAttemptAt: base.Add(time.Minute), LastError: "oss down",
	}); err != nil {
		t.Fatalf("fail deletion job: %v", err)
	}
	trashed, err = s.ListResourcesAdmin(ctx, api.AdminResourceFilter{UserID: "u1", State: api.ResourceStateTrashed})
	if err != nil {
		t.Fatalf("list trashed after failure: %v", err)
	}
	if len(trashed.Items) != 1 || !trashed.Items[0].DeletionPending || trashed.Items[0].DeletionError != "oss down" {
		t.Fatalf("trashed after failure = %+v, want pending with reason", trashed.Items)
	}
	if err := s.RestoreResource(ctx, "u1", "r2"); !errors.Is(err, api.ErrDeletionPending) {
		t.Fatalf("restore pending row err=%v, want ErrDeletionPending", err)
	}
	if err := s.RestoreResource(ctx, "u2", "r2"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign restore err=%v, want ErrNotFound", err)
	}

	// Restoring an active row is an idempotent no-op; a trashed row becomes
	// active again and leaves the trash listing.
	if err := s.RestoreResource(ctx, "u1", "r1"); err != nil {
		t.Fatalf("restore active row: %v", err)
	}
	sealed, referenced, err = s.SealResourceForDelete(ctx, "u1", "r1", base.Add(6*time.Minute))
	if err != nil || !sealed || referenced {
		t.Fatalf("seal r1 = %v/%v err=%v", sealed, referenced, err)
	}
	if err := s.RestoreResource(ctx, "u1", "r1"); err != nil {
		t.Fatalf("restore r1: %v", err)
	}
	active, err = s.ListResourcesAdmin(ctx, api.AdminResourceFilter{UserID: "u1", State: api.ResourceStateActive})
	if err != nil || active.Total != 2 {
		t.Fatalf("active after restore = %+v err=%v, want 2", active.Items, err)
	}
	if err := s.RestoreResource(ctx, "u1", "missing"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("restore missing err=%v, want ErrNotFound", err)
	}

	// A real row delete removes the deleted resource's scope bindings and keeps
	// every other resource's bindings; reclaim only happens on that hard delete.
	if err := s.DeleteResourceRowThen(ctx, "r2", nil); err != nil {
		t.Fatalf("delete r2 row: %v", err)
	}
	if _, err := s.ResourceByID(ctx, "r2"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("r2 row survived hard delete: %v", err)
	}
	if got := rawScopeCount(t, s, "r2"); got != 0 {
		t.Fatalf("r2 scope bindings after delete = %d, want 0", got)
	}
	if got := rawScopeCount(t, s, "r1"); got != 1 {
		t.Fatalf("r1 scope bindings after r2 delete = %d, want 1", got)
	}
}

func TestResourceLibrary_BindUnbindScopeContract(t *testing.T) {
	ctx := context.Background()
	s := openSQLiteStore(t)
	base := sqliteBaseTime()
	seedAdminResource(t, s, ctx, api.Resource{ID: "r1", UserID: "u1", Kind: "image", ObjectKey: "objects/u1/r1.png", UploadKey: "k1", CreatedAt: base})
	seedAdminResource(t, s, ctx, api.Resource{ID: "r2", UserID: "u2", Kind: "image", ObjectKey: "objects/u2/r2.png", UploadKey: "k2", CreatedAt: base})

	for _, scope := range []struct{ typ, id string }{
		{"", "p1"}, {"project", ""}, {"Project", "p1"}, {"project", "bad id"},
		{"project", "p1/x"}, {"project!", "p1"},
	} {
		if err := s.BindResourceScope(ctx, "u1", "r1", scope.typ, scope.id, base); !errors.Is(err, api.ErrInvalidInput) {
			t.Fatalf("bind %q/%q err=%v, want ErrInvalidInput", scope.typ, scope.id, err)
		}
	}
	if err := s.BindResourceScope(ctx, "u1", "missing", "project", "p1", base); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("bind missing resource err=%v, want ErrNotFound", err)
	}
	if err := s.BindResourceScope(ctx, "u1", "r2", "project", "p1", base); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("bind foreign resource err=%v, want ErrNotFound", err)
	}

	// Binding is idempotent: one ledger row per (owner, scope, resource).
	for i := 0; i < 2; i++ {
		if err := s.BindResourceScope(ctx, "u1", "r1", "project", "p1", base); err != nil {
			t.Fatalf("bind #%d: %v", i+1, err)
		}
	}
	if got := rawScopeCount(t, s, "r1"); got != 1 {
		t.Fatalf("scope rows after repeated bind = %d, want 1", got)
	}
	// The same resource can belong to several scopes of different dimensions.
	if err := s.BindResourceScope(ctx, "u1", "r1", "canvas", "c1", base); err != nil {
		t.Fatalf("bind canvas: %v", err)
	}
	if got := rawScopeCount(t, s, "r1"); got != 2 {
		t.Fatalf("scope rows after second scope = %d, want 2", got)
	}

	if err := s.UnbindResourceScope(ctx, "u1", "missing", "project", "p1"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("unbind missing resource err=%v, want ErrNotFound", err)
	}
	if err := s.UnbindResourceScope(ctx, "u1", "r2", "project", "p1"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("unbind foreign resource err=%v, want ErrNotFound", err)
	}
	if err := s.UnbindResourceScope(ctx, "u1", "r1", "project", "p1"); err != nil {
		t.Fatalf("unbind p1: %v", err)
	}
	if got := rawScopeCount(t, s, "r1"); got != 1 {
		t.Fatalf("scope rows after unbind = %d, want 1", got)
	}
	// Unbinding an absent binding is a no-op.
	if err := s.UnbindResourceScope(ctx, "u1", "r1", "project", "p1"); err != nil {
		t.Fatalf("repeat unbind: %v", err)
	}

	// A trashed resource is sealed: a new scope binding is refused as referenced.
	if sealed, referenced, err := s.SealResourceForDelete(ctx, "u1", "r1", base.Add(time.Minute)); err != nil || !sealed || referenced {
		t.Fatalf("seal r1 = %v/%v err=%v", sealed, referenced, err)
	}
	if err := s.BindResourceScope(ctx, "u1", "r1", "project", "p2", base); !errors.Is(err, api.ErrReferenced) {
		t.Fatalf("bind on trashed row err=%v, want ErrReferenced", err)
	}
}

func TestAssetFolders_ListScopePaginationFilterSort(t *testing.T) {
	ctx := context.Background()
	s := openSQLiteStore(t)
	base := sqliteBaseTime()
	folders := []api.AssetFolder{
		{ID: "f1", OwnerUserID: "u1", Name: "Inbox", CreatedAt: base},
		{ID: "f2", OwnerUserID: "u1", Name: "100% covers", CreatedAt: base.Add(time.Minute)},
		{ID: "f3", OwnerUserID: "u1", ParentID: "f1", Name: "Shots", CreatedAt: base.Add(2 * time.Minute)},
		{ID: "f4", OwnerUserID: "u1", Name: "Archive", CreatedAt: base.Add(3 * time.Minute)},
		{ID: "fx", OwnerUserID: "u2", Name: "Inbox", CreatedAt: base.Add(4 * time.Minute)},
	}
	for _, folder := range folders {
		if err := s.InsertAssetFolder(ctx, folder); err != nil {
			t.Fatalf("insert folder %s: %v", folder.ID, err)
		}
	}

	all, err := s.ListAssetFolders(ctx, api.AssetFolderFilter{OwnerUserID: "u1"})
	if err != nil {
		t.Fatalf("list folders: %v", err)
	}
	if all.Total != 4 || len(all.Items) != 4 || all.Page != 1 || all.PageSize != 20 {
		t.Fatalf("u1 folders = %+v", all)
	}
	wantOrder := []string{"f4", "f3", "f2", "f1"}
	for i, want := range wantOrder {
		if all.Items[i].ID != want {
			t.Fatalf("item %d = %s, want %s (order %v)", i, all.Items[i].ID, want, all.Items)
		}
	}

	roots, err := s.ListAssetFolders(ctx, api.AssetFolderFilter{OwnerUserID: "u1", RootOnly: true})
	if err != nil || roots.Total != 3 || roots.Items[0].ID != "f4" || roots.Items[2].ID != "f1" {
		t.Fatalf("root folders = %+v err=%v, want [f4 f2 f1]", roots.Items, err)
	}
	children, err := s.ListAssetFolders(ctx, api.AssetFolderFilter{OwnerUserID: "u1", ParentID: "f1"})
	if err != nil || children.Total != 1 || children.Items[0].ID != "f3" {
		t.Fatalf("children of f1 = %+v err=%v, want [f3]", children.Items, err)
	}
	// A parent owned by somebody else yields no rows: the owner predicate is
	// always bound, so a foreign folder id cannot leak its children.
	foreignParent, err := s.ListAssetFolders(ctx, api.AssetFolderFilter{OwnerUserID: "u1", ParentID: "fx"})
	if err != nil || foreignParent.Total != 0 || foreignParent.Items == nil {
		t.Fatalf("foreign parent = %+v err=%v, want empty non-nil page", foreignParent, err)
	}

	// Keyword uses escaped LIKE: '%' matches the literal percent sign only and
	// the owner predicate keeps u2's identically named folder out.
	percent, err := s.ListAssetFolders(ctx, api.AssetFolderFilter{OwnerUserID: "u1", Keyword: "%"})
	if err != nil || percent.Total != 1 || percent.Items[0].ID != "f2" {
		t.Fatalf("keyword %% = %+v err=%v, want [f2]", percent.Items, err)
	}
	keyword, err := s.ListAssetFolders(ctx, api.AssetFolderFilter{OwnerUserID: "u1", Keyword: "Shot"})
	if err != nil || keyword.Total != 1 || keyword.Items[0].ID != "f3" {
		t.Fatalf("keyword Shot = %+v err=%v, want [f3]", keyword.Items, err)
	}

	nameAsc, err := s.ListAssetFolders(ctx, api.AssetFolderFilter{OwnerUserID: "u1", Sort: api.SortNameAsc})
	if err != nil {
		t.Fatalf("sort name asc: %v", err)
	}
	wantAsc := []string{"f2", "f4", "f1", "f3"}
	for i, want := range wantAsc {
		if nameAsc.Items[i].ID != want {
			t.Fatalf("name asc item %d = %s, want %s (items %+v)", i, nameAsc.Items[i].ID, want, nameAsc.Items)
		}
	}
	nameDesc, err := s.ListAssetFolders(ctx, api.AssetFolderFilter{OwnerUserID: "u1", Sort: api.SortNameDesc})
	if err != nil || nameDesc.Items[0].ID != "f3" || nameDesc.Items[3].ID != "f2" {
		t.Fatalf("name desc = %+v err=%v", nameDesc.Items, err)
	}
	oldest, err := s.ListAssetFolders(ctx, api.AssetFolderFilter{OwnerUserID: "u1", Sort: api.SortCreatedAtAsc})
	if err != nil || oldest.Items[0].ID != "f1" || oldest.Items[3].ID != "f4" {
		t.Fatalf("created asc = %+v err=%v", oldest.Items, err)
	}

	page2, err := s.ListAssetFolders(ctx, api.AssetFolderFilter{OwnerUserID: "u1", Page: 2, PageSize: 2})
	if err != nil || page2.Total != 4 || len(page2.Items) != 2 || page2.Items[0].ID != "f2" || page2.Items[1].ID != "f1" {
		t.Fatalf("page 2 = %+v err=%v, want [f2 f1]", page2, err)
	}
	empty, err := s.ListAssetFolders(ctx, api.AssetFolderFilter{OwnerUserID: "u1", Page: 5, PageSize: 2})
	if err != nil || empty.Items == nil || len(empty.Items) != 0 || empty.Total != 4 {
		t.Fatalf("out of range = %+v err=%v", empty, err)
	}

	if _, err := s.ListAssetFolders(ctx, api.AssetFolderFilter{}); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("missing owner err=%v, want ErrInvalidInput", err)
	}
	if _, err := s.ListAssetFolders(ctx, api.AssetFolderFilter{OwnerUserID: "u1", Sort: "name_sideways"}); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("invalid folder sort err=%v, want ErrInvalidInput", err)
	}
}

// rawScopeCount reads the real asset_references rows of the reserved scope
// namespace for one resource.
func rawScopeCount(t *testing.T, s *S, resourceID string) int {
	t.Helper()
	return int(rawInt(t, s, `SELECT COUNT(*) FROM asset_references WHERE resource_id = ? AND kind LIKE 'scope:%'`, resourceID))
}
