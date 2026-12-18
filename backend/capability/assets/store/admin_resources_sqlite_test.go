package store

// Admin management surface against a real SQLite database built by the real
// migration executor: the filter clauses, pagination, ordering and the stats
// aggregation are exercised against real rows, so a dialect-specific placeholder
// or a missing column fails here instead of in production.

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
)

// seedAdminResource inserts one minimal resource row for the admin listing.
func seedAdminResource(t *testing.T, s *S, ctx context.Context, row api.Resource) {
	t.Helper()
	if err := s.InsertResource(ctx, row); err != nil {
		t.Fatalf("insert %s: %v", row.ID, err)
	}
}

func TestAdminResources_ListFiltersPaginatesAndOrders(t *testing.T) {
	ctx := context.Background()
	s := openSQLiteStore(t, SQLite)
	base := sqliteBaseTime()

	rows := []api.Resource{
		{ID: "r1", UserID: "u1", Kind: "video", ObjectKey: "objects/u1/r1.mp4", StoredBytes: 100, IngestMode: "direct", UploadKey: "k1", StorageLocation: "local", CreatedAt: base},
		{ID: "r2", UserID: "u1", Kind: "image", ObjectKey: "objects/u1/r2.png", StoredBytes: 200, IngestMode: "direct", UploadKey: "k2", StorageLocation: "object_storage", CreatedAt: base.Add(time.Minute)},
		{ID: "r3", UserID: "u2", Kind: "video", ObjectKey: "objects/u2/r3.mp4", StoredBytes: 300, IngestMode: "direct", UploadKey: "k3", StorageLocation: "local", CreatedAt: base.Add(2 * time.Minute)},
		{ID: "r4", UserID: "u2", Kind: "audio", ObjectKey: "objects/u2/r4.mp3", StoredBytes: 400, IngestMode: "direct", UploadKey: "k4", StorageLocation: "object_storage", CreatedAt: base.Add(3 * time.Minute)},
		{ID: "r5", UserID: "u1", Kind: "image", ObjectKey: "objects/u1/cover-final.png", StoredBytes: 500, IngestMode: "direct", UploadKey: "k5", StorageLocation: "local", CreatedAt: base.Add(4 * time.Minute)},
	}
	for _, row := range rows {
		seedAdminResource(t, s, ctx, row)
	}

	// No filter: newest first, ties broken by id DESC.
	page, err := s.ListResourcesAdmin(ctx, api.AdminResourceFilter{Page: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if page.Total != 5 || len(page.Items) != 5 {
		t.Fatalf("total/items = %d/%d, want 5/5", page.Total, len(page.Items))
	}
	wantOrder := []string{"r5", "r4", "r3", "r2", "r1"}
	for i, want := range wantOrder {
		if page.Items[i].ID != want {
			t.Fatalf("item %d = %s, want %s (order = %v)", i, page.Items[i].ID, want, page.Items)
		}
	}

	// User filter.
	byUser, err := s.ListResourcesAdmin(ctx, api.AdminResourceFilter{UserID: "u1"})
	if err != nil {
		t.Fatalf("list by user: %v", err)
	}
	if byUser.Total != 3 || len(byUser.Items) != 3 {
		t.Fatalf("u1 total/items = %d/%d, want 3/3", byUser.Total, len(byUser.Items))
	}

	// Kind filter.
	byKind, err := s.ListResourcesAdmin(ctx, api.AdminResourceFilter{Kind: "image"})
	if err != nil {
		t.Fatalf("list by kind: %v", err)
	}
	if byKind.Total != 2 {
		t.Fatalf("image total = %d, want 2", byKind.Total)
	}

	// Location filter.
	byLocation, err := s.ListResourcesAdmin(ctx, api.AdminResourceFilter{Location: "object_storage"})
	if err != nil {
		t.Fatalf("list by location: %v", err)
	}
	if byLocation.Total != 2 {
		t.Fatalf("object_storage total = %d, want 2", byLocation.Total)
	}

	// Keyword matches either id or object key as a substring.
	byKeyword, err := s.ListResourcesAdmin(ctx, api.AdminResourceFilter{Keyword: "cover"})
	if err != nil {
		t.Fatalf("list by keyword: %v", err)
	}
	if byKeyword.Total != 1 || byKeyword.Items[0].ID != "r5" {
		t.Fatalf("keyword cover = %+v, want [r5]", byKeyword.Items)
	}
	byKeywordID, err := s.ListResourcesAdmin(ctx, api.AdminResourceFilter{Keyword: "r3"})
	if err != nil {
		t.Fatalf("list by keyword id: %v", err)
	}
	if byKeywordID.Total != 1 || byKeywordID.Items[0].ID != "r3" {
		t.Fatalf("keyword r3 = %+v, want [r3]", byKeywordID.Items)
	}

	// Pagination: page 1 size 2 returns the two newest; page 2 the rest.
	first, err := s.ListResourcesAdmin(ctx, api.AdminResourceFilter{Page: 1, PageSize: 2})
	if err != nil {
		t.Fatalf("page 1: %v", err)
	}
	if first.Total != 5 || len(first.Items) != 2 || first.Items[0].ID != "r5" || first.Items[1].ID != "r4" {
		t.Fatalf("page 1 = %+v", first.Items)
	}
	second, err := s.ListResourcesAdmin(ctx, api.AdminResourceFilter{Page: 2, PageSize: 2})
	if err != nil {
		t.Fatalf("page 2: %v", err)
	}
	if second.Total != 5 || len(second.Items) != 2 || second.Items[0].ID != "r3" || second.Items[1].ID != "r2" {
		t.Fatalf("page 2 = %+v", second.Items)
	}
	// An out-of-range page returns a non-nil empty slice, never null.
	last, err := s.ListResourcesAdmin(ctx, api.AdminResourceFilter{Page: 99, PageSize: 2})
	if err != nil {
		t.Fatalf("out-of-range page: %v", err)
	}
	if last.Items == nil || len(last.Items) != 0 || last.Total != 5 {
		t.Fatalf("out-of-range page = %+v, want non-nil empty slice", last)
	}

	// ResourceByID has no owner filter.
	got, err := s.ResourceByID(ctx, "r3")
	if err != nil {
		t.Fatalf("resource by id: %v", err)
	}
	if got.ID != "r3" || got.UserID != "u2" {
		t.Fatalf("resource = %+v", got)
	}
	if _, err := s.ResourceByID(ctx, "r-404"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing resource = %v, want ErrNotFound", err)
	}
}

func TestAdminResources_StatsAggregatesResourcesAndOutbox(t *testing.T) {
	ctx := context.Background()
	s := openSQLiteStore(t, SQLite)
	base := sqliteBaseTime()

	seedAdminResource(t, s, ctx, api.Resource{
		ID: "r1", UserID: "u1", Kind: "video", ObjectKey: "objects/u1/r1.mp4", StoredBytes: 100,
		IngestMode: "direct", UploadKey: "k1", StorageLocation: "local", CreatedAt: base,
	})
	seedAdminResource(t, s, ctx, api.Resource{
		ID: "r2", UserID: "u1", Kind: "video", ObjectKey: "objects/u1/r2.mp4", StoredBytes: 200,
		IngestMode: "direct", UploadKey: "k2", StorageLocation: "object_storage", CreatedAt: base,
	})
	seedAdminResource(t, s, ctx, api.Resource{
		ID: "r3", UserID: "u2", Kind: "image", ObjectKey: "objects/u2/r3.png", StoredBytes: 300,
		IngestMode: "direct", UploadKey: "k3", StorageLocation: "object_storage", CreatedAt: base,
	})

	// Offload outbox: pending + failed count toward PendingOffload; done/removed do
	// not. The outbox is unique on resource_id, so each job owns its own resource.
	offloadJobs := []api.OffloadJob{
		{ID: "off-1", ResourceID: "r1", UserID: "u1", Status: "pending", NextAttemptAt: base},
		{ID: "off-2", ResourceID: "r2", UserID: "u1", Status: "failed", NextAttemptAt: base},
		{ID: "off-3", ResourceID: "r3", UserID: "u2", Status: "done", NextAttemptAt: base},
	}
	for _, job := range offloadJobs {
		if err := s.EnqueueOffloadJob(ctx, job); err != nil {
			t.Fatalf("enqueue %s: %v", job.ID, err)
		}
	}

	// Deletion outbox: only failed counts toward FailedDeletion.
	if err := s.FailDeletionJob(ctx, api.DeletionJob{
		ID: "del-1", ResourceID: "r3", UserID: "u2", ObjectKey: "objects/u2/r3.png",
		Status: "failed", Attempts: 1, NextAttemptAt: base,
	}); err != nil {
		t.Fatalf("enqueue failed deletion: %v", err)
	}
	if err := s.DoneDeletionJob(ctx, "r3"); err != nil {
		t.Fatalf("done deletion: %v", err)
	}

	stats, err := s.AdminStorageStats(ctx)
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if stats.TotalResources != 3 || stats.TotalStoredBytes != 600 {
		t.Fatalf("totals = %d/%d, want 3/600", stats.TotalResources, stats.TotalStoredBytes)
	}
	if stats.PendingOffload != 2 {
		t.Fatalf("pending offload = %d, want 2", stats.PendingOffload)
	}
	if stats.FailedDeletion != 0 {
		t.Fatalf("failed deletion = %d, want 0 (the failed job closed as done)", stats.FailedDeletion)
	}

	byKind := map[string]api.AdminResourceStat{}
	for _, stat := range stats.ByKind {
		byKind[stat.Key] = stat
	}
	if byKind["video"].Resources != 2 || byKind["video"].StoredBytes != 300 {
		t.Fatalf("video breakdown = %+v, want 2/300", byKind["video"])
	}
	if byKind["image"].Resources != 1 || byKind["image"].StoredBytes != 300 {
		t.Fatalf("image breakdown = %+v, want 1/300", byKind["image"])
	}

	byLocation := map[string]api.AdminResourceStat{}
	for _, stat := range stats.ByLocation {
		byLocation[stat.Key] = stat
	}
	if byLocation["local"].Resources != 1 || byLocation["local"].StoredBytes != 100 {
		t.Fatalf("local breakdown = %+v, want 1/100", byLocation["local"])
	}
	if byLocation["object_storage"].Resources != 2 || byLocation["object_storage"].StoredBytes != 500 {
		t.Fatalf("object_storage breakdown = %+v, want 2/500", byLocation["object_storage"])
	}

	// A second failed deletion row does count until it closes.
	if err := s.FailDeletionJob(ctx, api.DeletionJob{
		ID: "del-2", ResourceID: "r1", UserID: "u1", ObjectKey: "objects/u1/r1.mp4",
		Status: "failed", Attempts: 1, NextAttemptAt: base,
	}); err != nil {
		t.Fatalf("enqueue second failed deletion: %v", err)
	}
	stats, err = s.AdminStorageStats(ctx)
	if err != nil {
		t.Fatalf("stats after second failed: %v", err)
	}
	if stats.FailedDeletion != 1 {
		t.Fatalf("failed deletion = %d, want 1", stats.FailedDeletion)
	}
}
