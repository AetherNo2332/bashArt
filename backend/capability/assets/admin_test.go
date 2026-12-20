package assets

import (
	"context"
	"errors"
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
