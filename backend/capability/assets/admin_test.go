package assets

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
	"bashart/backend/capability/assets/api/contracttest"
)

// TestAdmin_ListAndStats exercises the module's read-side management surface over
// the contract fake: the filter and the aggregation mirror the store contract.
func TestAdmin_ListAndStats(t *testing.T) {
	ctx := context.Background()
	fake, deps := contracttest.NewFake()
	module, err := New(deps)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	fake.Resources["u1|k1"] = api.Resource{
		ID: "r1", UserID: "u1", Kind: "image", ObjectKey: "objects/u1/r1.png",
		StoredBytes: 100, IngestMode: "direct", UploadKey: "k1",
		StorageLocation: StorageLocationObjectStorage, CreatedAt: now,
	}
	fake.Resources["u2|k2"] = api.Resource{
		ID: "r2", UserID: "u2", Kind: "video", ObjectKey: "objects/u2/r2.mp4",
		StoredBytes: 200, IngestMode: "direct", UploadKey: "k2",
		StorageLocation: StorageLocationLocal, CreatedAt: now,
	}

	byUser, err := module.ListResources(ctx, api.AdminResourceFilter{UserID: "u1"})
	if err != nil {
		t.Fatalf("list by user: %v", err)
	}
	if byUser.Total != 1 || len(byUser.Items) != 1 || byUser.Items[0].ID != "r1" {
		t.Fatalf("list u1 = %+v", byUser.Items)
	}
	byKeyword, err := module.ListResources(ctx, api.AdminResourceFilter{Keyword: "r2"})
	if err != nil {
		t.Fatalf("list by keyword: %v", err)
	}
	if byKeyword.Total != 1 || byKeyword.Items[0].ID != "r2" {
		t.Fatalf("list keyword r2 = %+v", byKeyword.Items)
	}

	stats, err := module.StorageStats(ctx)
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if stats.TotalResources != 2 || stats.TotalStoredBytes != 300 {
		t.Fatalf("totals = %d/%d, want 2/300", stats.TotalResources, stats.TotalStoredBytes)
	}
	kind := map[string]api.AdminResourceStat{}
	for _, s := range stats.ByKind {
		kind[s.Key] = s
	}
	if kind["video"].Resources != 1 || kind["video"].StoredBytes != 200 {
		t.Fatalf("video breakdown = %+v", kind["video"])
	}
	location := map[string]api.AdminResourceStat{}
	for _, s := range stats.ByLocation {
		location[s.Key] = s
	}
	if location["local"].Resources != 1 || location["local"].StoredBytes != 200 {
		t.Fatalf("local breakdown = %+v", location["local"])
	}
}

// TestAdmin_DeleteArbitratesAcrossOwners: an unreferenced resource is deleted, a
// referenced resource stays in Referenced, a missing id lands in Failed, and
// duplicate ids are deduped. An empty or blank-only input is ErrInvalidInput.
func TestAdmin_DeleteArbitratesAcrossOwners(t *testing.T) {
	ctx := context.Background()
	fake, deps := contracttest.NewFake()
	module, err := New(deps)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	fake.Resources["u1|k1"] = api.Resource{
		ID: "r1", UserID: "u1", Kind: "image", ObjectKey: "objects/u1/r1.png",
		StoredBytes: 100, IngestMode: "direct", UploadKey: "k1", CreatedAt: time.Now(),
	}
	fake.Resources["u2|k2"] = api.Resource{
		ID: "r2", UserID: "u2", Kind: "image", ObjectKey: "objects/u2/r2.png",
		StoredBytes: 200, IngestMode: "direct", UploadKey: "k2", CreatedAt: time.Now(),
	}
	fake.Objects["objects/u1/r1.png"] = []byte("r1")
	fake.Objects["objects/u2/r2.png"] = []byte("r2")
	// r2 is still referenced by a catalog binding.
	fake.RefSet["r2"] = true

	result, err := module.DeleteResourcesAsAdmin(ctx, []string{"r1", "r2", "r3", "r1"})
	if err != nil {
		t.Fatalf("admin delete: %v", err)
	}
	if len(result.Deleted) != 1 || result.Deleted[0] != "r1" {
		t.Fatalf("deleted = %v, want [r1]", result.Deleted)
	}
	if len(result.Referenced) != 1 || result.Referenced[0] != "r2" {
		t.Fatalf("referenced = %v, want [r2]", result.Referenced)
	}
	if len(result.Failed) != 1 || result.Failed[0] != "r3" {
		t.Fatalf("failed = %v, want [r3]", result.Failed)
	}
	if _, ok := fake.Resources["u1|k1"]; ok {
		t.Fatal("unreferenced row survived the admin delete")
	}
	if _, ok := fake.Resources["u2|k2"]; !ok {
		t.Fatal("referenced row was deleted")
	}

	for _, ids := range [][]string{nil, {}, {"", "  "}} {
		if _, err := module.DeleteResourcesAsAdmin(ctx, ids); !errors.Is(err, api.ErrInvalidInput) {
			t.Fatalf("input %v: want ErrInvalidInput, got %v", ids, err)
		}
	}
}

// TestAdmin_ListResolvesUserQueryAndDisplayName: a free-text query resolves to a
// bounded id list through the directory, the store filters on those ids, and the
// page resolves all owners in one batch. A directory with no matching search
// result returns an empty page.
func TestAdmin_ListResolvesUserQueryAndDisplayName(t *testing.T) {
	ctx := context.Background()
	fake, deps := contracttest.NewFake()
	fake.DirectorySearchIDs = []string{"u1"}
	fake.AddDirectorySummary("u1", "Alice", "", "")
	fake.AddDirectorySummary("u2", "", "bob", "")
	module, err := New(deps)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	fake.Resources["u1|k1"] = api.Resource{ID: "r1", UserID: "u1", Kind: "image", ObjectKey: "objects/u1/r1.png", CreatedAt: time.Now()}
	fake.Resources["u2|k2"] = api.Resource{ID: "r2", UserID: "u2", Kind: "video", ObjectKey: "objects/u2/r2.mp4", CreatedAt: time.Now()}

	page, err := module.ListResources(ctx, api.AdminResourceFilter{UserQuery: "alice"})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != "r1" {
		t.Fatalf("query list = %+v", page.Items)
	}
	if page.Items[0].UserName != "Alice" {
		t.Fatalf("display name = %q, want Alice", page.Items[0].UserName)
	}
	if fake.DirectorySearchCalls() != 1 || fake.DirectoryBatchCalls() != 1 {
		t.Fatalf("calls: search=%d batch=%d, want 1/1", fake.DirectorySearchCalls(), fake.DirectoryBatchCalls())
	}

	// Empty search result: the query resolves to no owner, the listing is empty.
	fake.DirectorySearchIDs = nil
	page2, err := module.ListResources(ctx, api.AdminResourceFilter{UserQuery: "nobody"})
	if err != nil {
		t.Fatalf("list empty result: %v", err)
	}
	if page2.Total != 0 {
		t.Fatalf("empty query result = %+v", page2.Items)
	}
}

// TestAdmin_DeleteBatchCapped: an admin delete batch over the limit fails closed
// with ErrInvalidInput instead of being silently truncated.
func TestAdmin_DeleteBatchCapped(t *testing.T) {
	ctx := context.Background()
	_, deps := contracttest.NewFake()
	module, err := New(deps)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	ids := make([]string, api.AdminMaxDeleteBatch+1)
	for i := range ids {
		ids[i] = "r" + strconv.Itoa(i)
	}
	if _, err := module.DeleteResourcesAsAdmin(ctx, ids); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("oversized batch = %v, want ErrInvalidInput", err)
	}
}

// TestAdmin_ReadRejectsNotReady: an admin preview/download against an uploading or
// blocked row (or one with no object key) returns ErrResourceNotReady before any
// backing read.
func TestAdmin_ReadRejectsNotReady(t *testing.T) {
	ctx := context.Background()
	fake, deps := contracttest.NewFake()
	module, err := New(deps)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	cases := []api.Resource{
		{ID: "up", UserID: "u1", Kind: "image", ObjectKey: "objects/u1/up.png", Status: api.ResourceStatusUploading},
		{ID: "blocked", UserID: "u1", Kind: "image", ObjectKey: "objects/u1/blocked.png", Status: api.ResourceStatusBlocked},
		{ID: "nokey", UserID: "u1", Kind: "image", Status: api.ResourceStatusReady},
	}
	for _, r := range cases {
		fake.Resources[r.ID+"|k"] = r
		if _, _, err := module.ReadResourceAsAdmin(ctx, r.ID); !errors.Is(err, api.ErrResourceNotReady) {
			t.Fatalf("read %s = %v, want ErrResourceNotReady", r.ID, err)
		}
		if _, _, _, err := module.ReadResourceStreamAsAdmin(ctx, r.ID, "", 0, 0); !errors.Is(err, api.ErrResourceNotReady) {
			t.Fatalf("stream %s = %v, want ErrResourceNotReady", r.ID, err)
		}
	}
}

// TestReclaimUnreferencedSweep: an active, reference-free row older than the
// orphan grace is purged through the deletion arbitration; a row still referenced
// survives.
func TestReclaimUnreferencedSweep(t *testing.T) {
	ctx := context.Background()
	fake, deps := contracttest.NewFake()
	module, err := New(deps)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	old := fake.NowTime.Add(-8 * 24 * time.Hour)
	fake.Resources["u1|orphan"] = api.Resource{
		ID: "orphan", UserID: "u1", Kind: "image", ObjectKey: "objects/u1/orphan.png",
		StoredBytes: 100, IngestMode: "store", UploadKey: "orphan", Status: api.ResourceStatusReady, CreatedAt: old,
	}
	fake.Objects["objects/u1/orphan.png"] = []byte("orphan")
	fake.Resources["u1|bound"] = api.Resource{
		ID: "bound", UserID: "u1", Kind: "image", ObjectKey: "objects/u1/bound.png",
		StoredBytes: 200, IngestMode: "store", UploadKey: "bound", Status: api.ResourceStatusReady, CreatedAt: old,
	}
	fake.RefSet["bound"] = true

	reclaimed, err := module.ReclaimUnreferenced(ctx, 100)
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if reclaimed != 1 {
		t.Fatalf("reclaimed = %d, want 1", reclaimed)
	}
	if _, ok := fake.Resources["u1|orphan"]; ok {
		t.Fatal("orphan survived the unreferenced sweep")
	}
	if _, ok := fake.Resources["u1|bound"]; !ok {
		t.Fatal("referenced row was swept")
	}
}

// fakeFetcher returns its configured bytes/error for one upstream fetch.
type fakeFetcher struct {
	data  []byte
	err   error
	calls int
}

func (f *fakeFetcher) Fetch(_ context.Context, _ string, _ int64) ([]byte, error) {
	f.calls++
	return f.data, f.err
}

// TestAdminSalvage: the bytes path registers a ready resource and writes one audit
// entry; a repeat under the same reference key replays the existing row; public
// http and https source URLs both pass the shared pre-check; validation rejects a
// non-http(s) scheme, a missing host, embedded credentials, a literal private or
// loopback IP host, an oversized object, an unknown kind, an empty owner and an
// empty source.
func TestAdminSalvage(t *testing.T) {
	ctx := context.Background()
	fake, deps := contracttest.NewFake()
	fetcher := &fakeFetcher{data: []byte("upstream bytes")}
	deps.Fetcher = fetcher
	module, err := New(deps)
	if err != nil {
		t.Fatalf("new: %v", err)
	}

	req := api.SalvageRequest{OwnerUserID: "u1", Kind: "image", ReferenceKey: "salvage-1", Bytes: []byte("hello")}
	result, err := module.AdminSalvage(ctx, "admin-1", req)
	if err != nil {
		t.Fatalf("salvage: %v", err)
	}
	if result.Existing {
		t.Fatal("first salvage reported Existing")
	}
	if result.Resource.UserID != "u1" || result.Resource.Kind != "image" || result.Resource.Status != api.ResourceStatusReady {
		t.Fatalf("salvaged resource = %+v", result.Resource)
	}
	audit := fake.Audits()
	if len(audit) != 1 || audit[0].Action != api.ActionAdminSalvage || audit[0].ActorUserID != "admin-1" {
		t.Fatalf("audit entries = %+v", audit)
	}

	// Replay: same (owner, reference_key) returns the existing row, no second write.
	replay, err := module.AdminSalvage(ctx, "admin-1", req)
	if err != nil {
		t.Fatalf("salvage replay: %v", err)
	}
	if !replay.Existing || replay.Resource.ID != result.Resource.ID {
		t.Fatalf("replay = %+v", replay)
	}
	if len(fake.Audits()) != 1 {
		t.Fatal("replay wrote a second audit entry")
	}

	// SourceURL path: a public https and a public http URL both pass the shared
	// pre-check; the fetcher is called and the bytes are sealed.
	httpsReq := api.SalvageRequest{OwnerUserID: "u1", Kind: "video", ReferenceKey: "salvage-2", SourceURL: "https://cdn.example.com/clip.mp4"}
	httpsResult, err := module.AdminSalvage(ctx, "admin-1", httpsReq)
	if err != nil {
		t.Fatalf("salvage https url: %v", err)
	}
	if httpsResult.Existing || fetcher.calls != 1 {
		t.Fatalf("https salvage = %+v fetcher calls=%d", httpsResult, fetcher.calls)
	}

	httpReq := api.SalvageRequest{OwnerUserID: "u1", Kind: "video", ReferenceKey: "salvage-3", SourceURL: "http://cdn.example.com/clip.mp4"}
	httpResult, err := module.AdminSalvage(ctx, "admin-1", httpReq)
	if err != nil {
		t.Fatalf("salvage http url: %v", err)
	}
	if httpResult.Existing || fetcher.calls != 2 {
		t.Fatalf("http salvage = %+v fetcher calls=%d", httpResult, fetcher.calls)
	}

	invalid := []api.SalvageRequest{
		{OwnerUserID: "", Kind: "image", ReferenceKey: "k", Bytes: []byte("x")},
		{OwnerUserID: "u1", Kind: "unknown", ReferenceKey: "k", Bytes: []byte("x")},
		{OwnerUserID: "u1", Kind: "image", ReferenceKey: "k"},
		// Non-http(s) scheme, missing host, embedded credentials and literal
		// private/loopback IP hosts are still refused.
		{OwnerUserID: "u1", Kind: "image", ReferenceKey: "k", SourceURL: "ftp://cdn.example.com/x.png"},
		{OwnerUserID: "u1", Kind: "image", ReferenceKey: "k", SourceURL: "http:///x.png"},
		{OwnerUserID: "u1", Kind: "image", ReferenceKey: "k", SourceURL: "http://user:pass@example.com/x.png"},
		{OwnerUserID: "u1", Kind: "image", ReferenceKey: "k", SourceURL: "http://127.0.0.1/x"},
		{OwnerUserID: "u1", Kind: "image", ReferenceKey: "k", SourceURL: "http://10.0.0.1/x"},
		{OwnerUserID: "u1", Kind: "image", ReferenceKey: "k", SourceURL: "http://[::1]/x"},
	}
	for _, bad := range invalid {
		if _, err := module.AdminSalvage(ctx, "admin-1", bad); !errors.Is(err, api.ErrInvalidInput) {
			t.Fatalf("salvage %+v = %v, want ErrInvalidInput", bad, err)
		}
	}

	// Oversized payload is rejected before any fetch.
	big := api.SalvageRequest{OwnerUserID: "u1", Kind: "image", ReferenceKey: "k", Bytes: make([]byte, api.SalvageMaxBytes+1)}
	if _, err := module.AdminSalvage(ctx, "admin-1", big); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("oversized = %v, want ErrInvalidInput", err)
	}
}
