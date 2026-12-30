package store

// Fact-column wiring and admin outbox listing tests against a real SQLite
// database built by the real migration executor. The migration 00075 fact
// columns are written and read back here; a missing column, a portable-SQL
// mismatch or a wrong degradation fails here instead of in production.

import (
	"context"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
)

func TestAdminFacts_RoundTripAndLegacyDegradation(t *testing.T) {
	ctx := context.Background()
	s := openSQLiteStore(t)
	base := sqliteBaseTime()

	// r1 carries the placement and media facts the ingest path knew.
	if err := s.InsertResource(ctx, api.Resource{
		ID: "r1", UserID: "u1", Kind: "video", ObjectKey: "objects/u1/r1.mp4",
		StoredBytes: 100, SizeBytes: 120, MimeType: "video/mp4",
		Provider: "oss", Bucket: "bucket-a", PublicURL: "https://cdn.example/r1",
		Status: api.ResourceStatusReady, UploadKey: "k1",
		StorageLocation: "object_storage", CreatedAt: base,
	}); err != nil {
		t.Fatalf("insert r1: %v", err)
	}
	// r2 is the legacy shape: no fact columns were written, only the storage
	// location. The read model must degrade to empty/0 and derive the provider
	// group from the location, never fabricate a concrete provider.
	if err := s.InsertResource(ctx, api.Resource{
		ID: "r2", UserID: "u1", Kind: "image", ObjectKey: "objects/u1/r2.png",
		StoredBytes: 200, UploadKey: "k2", StorageLocation: "local", CreatedAt: base.Add(time.Minute),
	}); err != nil {
		t.Fatalf("insert r2: %v", err)
	}

	page, err := s.ListResourcesAdmin(ctx, api.AdminResourceFilter{Page: 1, PageSize: 100})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	byID := map[string]api.Resource{}
	for _, r := range page.Items {
		byID[r.ID] = r.Resource
	}
	got1, ok := byID["r1"]
	if !ok {
		t.Fatal("r1 missing from list")
	}
	if got1.MimeType != "video/mp4" || got1.SizeBytes != 120 || got1.Provider != "oss" ||
		got1.Bucket != "bucket-a" || got1.PublicURL != "https://cdn.example/r1" ||
		got1.Status != api.ResourceStatusReady {
		t.Fatalf("r1 facts not round-tripped: %+v", got1)
	}
	got2, ok := byID["r2"]
	if !ok {
		t.Fatal("r2 missing from list")
	}
	if got2.MimeType != "" || got2.SizeBytes != 0 || got2.Provider != "" || got2.Bucket != "" || got2.PublicURL != "" {
		t.Fatalf("legacy facts must stay empty: %+v", got2)
	}
	if got2.Status != api.ResourceStatusReady {
		t.Fatalf("legacy status default = %q, want ready", got2.Status)
	}

	stats, err := s.AdminStorageStats(ctx)
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	// Physical bytes are persisted bytes; logical bytes degrade to stored_bytes
	// when the declared size is 0.
	if stats.PhysicalBytes != 300 || stats.TotalStoredBytes != 300 {
		t.Fatalf("physical bytes = %d/%d, want 300", stats.PhysicalBytes, stats.TotalStoredBytes)
	}
	if stats.LogicalBytes != 120+200 {
		t.Fatalf("logical bytes = %d, want %d", stats.LogicalBytes, 120+200)
	}
	if stats.LocalBytes != 200 || stats.RemoteBytes != 100 {
		t.Fatalf("local/remote bytes = %d/%d, want 200/100", stats.LocalBytes, stats.RemoteBytes)
	}

	byProvider := map[string]api.AdminResourceStat{}
	for _, stat := range stats.ByProvider {
		byProvider[stat.Key] = stat
	}
	if byProvider["oss"].Resources != 1 {
		t.Fatalf("oss provider group = %+v", byProvider["oss"])
	}
	if byProvider["local"].Resources != 1 {
		t.Fatalf("legacy provider group = %+v", byProvider["local"])
	}
}

func TestAdminOutboxJobs_ListFilterAndPage(t *testing.T) {
	ctx := context.Background()
	s := openSQLiteStore(t)
	base := sqliteBaseTime()

	offload := []api.OffloadJob{
		{ID: "off-1", ResourceID: "r1", UserID: "u1", LocalPath: "/p1", Size: 100, Status: "pending", Attempts: 1, NextAttemptAt: base, LastError: ""},
		{ID: "off-2", ResourceID: "r2", UserID: "u1", LocalPath: "/p2", Size: 200, Status: "failed", Attempts: 3, NextAttemptAt: base, LastError: "boom"},
		{ID: "off-3", ResourceID: "r3", UserID: "u2", LocalPath: "/p3", Size: 300, Status: "pending", Attempts: 0, NextAttemptAt: base, LastError: ""},
	}
	for _, job := range offload {
		if err := s.EnqueueOffloadJob(ctx, job); err != nil {
			t.Fatalf("enqueue offload %s: %v", job.ID, err)
		}
	}
	deletion := []api.DeletionJob{
		{ID: "del-1", ResourceID: "r4", UserID: "u1", ObjectKey: "o4", Status: "pending", Attempts: 1, NextAttemptAt: base, LastError: ""},
		{ID: "del-2", ResourceID: "r5", UserID: "u2", ObjectKey: "o5", Status: "failed", Attempts: 2, NextAttemptAt: base, LastError: "delete boom"},
	}
	for _, job := range deletion {
		if err := s.FailDeletionJob(ctx, job); err != nil {
			t.Fatalf("seed deletion %s: %v", job.ID, err)
		}
	}
	if err := s.FailDeletionJob(ctx, api.DeletionJob{ID: "del-3", ResourceID: "r6", UserID: "u1", ObjectKey: "o6", Status: "pending", NextAttemptAt: base}); err != nil {
		t.Fatalf("seed deletion del-3: %v", err)
	}
	if err := s.DoneDeletionJob(ctx, "r6"); err != nil {
		t.Fatalf("done deletion del-3: %v", err)
	}

	allOffload, err := s.ListOffloadJobs(ctx, api.JobFilter{Page: 1, PageSize: 100})
	if err != nil {
		t.Fatalf("list offload: %v", err)
	}
	if allOffload.Total != 3 || len(allOffload.Items) != 3 {
		t.Fatalf("offload total = %d/%d, want 3/3", allOffload.Total, len(allOffload.Items))
	}
	for _, job := range allOffload.Items {
		if job.CreatedAt.IsZero() || job.UpdatedAt.IsZero() {
			t.Fatalf("job %s missing created/updated timestamps: %+v", job.ID, job)
		}
	}

	pendingOffload, err := s.ListOffloadJobs(ctx, api.JobFilter{Status: "pending", Page: 1, PageSize: 100})
	if err != nil {
		t.Fatalf("filter pending offload: %v", err)
	}
	if pendingOffload.Total != 2 {
		t.Fatalf("pending offload = %d, want 2", pendingOffload.Total)
	}
	failedOffload, err := s.ListOffloadJobs(ctx, api.JobFilter{Status: "failed", Page: 1, PageSize: 100})
	if err != nil {
		t.Fatalf("filter failed offload: %v", err)
	}
	if failedOffload.Total != 1 || failedOffload.Items[0].LastError != "boom" {
		t.Fatalf("failed offload = %+v", failedOffload.Items)
	}

	page1, err := s.ListOffloadJobs(ctx, api.JobFilter{Page: 1, PageSize: 2})
	if err != nil {
		t.Fatalf("offload page 1: %v", err)
	}
	page2, err := s.ListOffloadJobs(ctx, api.JobFilter{Page: 2, PageSize: 2})
	if err != nil {
		t.Fatalf("offload page 2: %v", err)
	}
	if page1.Total != 3 || len(page1.Items) != 2 || len(page2.Items) != 1 {
		t.Fatalf("offload pages = %d/%d/%d", page1.Total, len(page1.Items), len(page2.Items))
	}

	allDeletion, err := s.ListDeletionJobs(ctx, api.JobFilter{Page: 1, PageSize: 100})
	if err != nil {
		t.Fatalf("list deletion: %v", err)
	}
	if allDeletion.Total != 3 || len(allDeletion.Items) != 3 {
		t.Fatalf("deletion total = %d/%d, want 3/3", allDeletion.Total, len(allDeletion.Items))
	}
	doneDeletion, err := s.ListDeletionJobs(ctx, api.JobFilter{Status: "done", Page: 1, PageSize: 100})
	if err != nil {
		t.Fatalf("filter done deletion: %v", err)
	}
	if doneDeletion.Total != 1 || doneDeletion.Items[0].ResourceID != "r6" {
		t.Fatalf("done deletion = %+v", doneDeletion.Items)
	}
	failedDeletion, err := s.ListDeletionJobs(ctx, api.JobFilter{Status: "failed", Page: 1, PageSize: 100})
	if err != nil {
		t.Fatalf("filter failed deletion: %v", err)
	}
	if failedDeletion.Total != 1 || failedDeletion.Items[0].LastError != "delete boom" {
		t.Fatalf("failed deletion = %+v", failedDeletion.Items)
	}
}
