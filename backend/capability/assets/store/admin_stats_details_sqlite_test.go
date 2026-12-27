package store

// Admin stats read-model and reference-detail tests against a real SQLite
// database built by the real migration executor: the provider/ready/uploading/
// blocked counters and the offload/deletion summaries are exercised against real
// rows, so a missing column or a portable-SQL mismatch fails here instead of
// in production.

import (
	"context"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
)

func TestAdminStats_ProviderStatusAndOutboxSummaries(t *testing.T) {
	ctx := context.Background()
	s := openSQLiteStore(t)
	base := sqliteBaseTime()

	rows := []api.Resource{
		{ID: "r1", UserID: "u1", Kind: "video", ObjectKey: "objects/u1/r1.mp4", StoredBytes: 100, UploadKey: "k1", StorageLocation: "local", CreatedAt: base},
		{ID: "r2", UserID: "u1", Kind: "image", ObjectKey: "objects/u1/r2.png", StoredBytes: 200, UploadKey: "k2", StorageLocation: "object_storage", CreatedAt: base.Add(time.Minute)},
		// Blocked: a probe failure on the row.
		{ID: "r3", UserID: "u2", Kind: "image", ObjectKey: "objects/u2/r3.png", StoredBytes: 300, UploadKey: "k3", StorageLocation: "local", ProbeError: "probe failed", CreatedAt: base.Add(2 * time.Minute)},
		// Blocked: sealed for deletion.
		{ID: "r4", UserID: "u2", Kind: "audio", ObjectKey: "objects/u2/r4.mp3", StoredBytes: 400, UploadKey: "k4", StorageLocation: "object_storage", CreatedAt: base.Add(3 * time.Minute)},
	}
	for _, row := range rows {
		if err := s.InsertResource(ctx, row); err != nil {
			t.Fatalf("insert %s: %v", row.ID, err)
		}
	}
	// Seal r4 directly through its row's seal column via the deletion seal path:
	// simulate the seal by inserting a pending deletion job that owns the row.
	if err := s.FailDeletionJob(ctx, api.DeletionJob{
		ID: "del-r4", ResourceID: "r4", UserID: "u2", ObjectKey: "objects/u2/r4.mp3",
		Status: "pending", NextAttemptAt: base,
	}); err != nil {
		t.Fatalf("seed deletion job: %v", err)
	}
	// An open, non-expired chunk session counts as uploading; an expired one
	// does not. The reservation ledger belongs to the storagequota capability.
	// Expiry is evaluated against the store's injected fixed clock (base).
	if err := s.InsertSession(ctx, api.ChunkState{
		SessionID: "sess-open", UserID: "u1", UploadKey: "k-open",
		TotalSize: 50, ChunkSize: 1 << 20, Status: "open",
		ExpiresAt: base.Add(time.Hour),
	}); err != nil {
		t.Fatalf("insert open session: %v", err)
	}
	if err := s.InsertSession(ctx, api.ChunkState{
		SessionID: "sess-expired", UserID: "u1", UploadKey: "k-expired",
		TotalSize: 70, ChunkSize: 1 << 20, Status: "open",
		ExpiresAt: base.Add(-time.Hour),
	}); err != nil {
		t.Fatalf("insert expired session: %v", err)
	}

	offloadJobs := []api.OffloadJob{
		{ID: "off-1", ResourceID: "r1", UserID: "u1", Size: 100, Status: "pending", NextAttemptAt: base},
		{ID: "off-2", ResourceID: "r2", UserID: "u1", Size: 200, Status: "failed", LastError: "boom", NextAttemptAt: base},
	}
	for _, job := range offloadJobs {
		if err := s.EnqueueOffloadJob(ctx, job); err != nil {
			t.Fatalf("enqueue %s: %v", job.ID, err)
		}
	}
	if err := s.FailDeletionJob(ctx, api.DeletionJob{
		ID: "del-1", ResourceID: "r3", UserID: "u2", ObjectKey: "objects/u2/r3.png",
		Status: "failed", LastError: "delete boom", NextAttemptAt: base,
	}); err != nil {
		t.Fatalf("seed failed deletion: %v", err)
	}

	stats, err := s.AdminStorageStats(ctx)
	if err != nil {
		t.Fatalf("stats: %v", err)
	}

	byProvider := map[string]api.AdminResourceStat{}
	for _, stat := range stats.ByProvider {
		byProvider[stat.Key] = stat
	}
	if byProvider["local"].Resources != 2 || byProvider["remote"].Resources != 2 {
		t.Fatalf("provider breakdown = %+v", byProvider)
	}
	if stats.ReadyResources != 2 {
		t.Fatalf("ready = %d, want 2 (r1, r2)", stats.ReadyResources)
	}
	if stats.BlockedResources != 2 {
		t.Fatalf("blocked = %d, want 2 (r3 probe error, r4 deletion pending)", stats.BlockedResources)
	}
	if stats.UploadingResources != 1 {
		t.Fatalf("uploading = %d, want 1", stats.UploadingResources)
	}

	if stats.Offload.Pending != 1 || stats.Offload.Failed != 1 || stats.Offload.PendingBytes != 100 {
		t.Fatalf("offload summary = %+v", stats.Offload)
	}
	if stats.Offload.LastErrorCode != "boom" {
		t.Fatalf("offload last error = %q, want boom", stats.Offload.LastErrorCode)
	}
	if stats.Deletion.Pending != 1 || stats.Deletion.Failed != 1 {
		t.Fatalf("deletion summary = %+v", stats.Deletion)
	}
	if stats.Deletion.LastErrorCode != "delete boom" {
		t.Fatalf("deletion last error = %q", stats.Deletion.LastErrorCode)
	}
	// Legacy aliases.
	if stats.PendingOffload != 2 || stats.FailedDeletion != 1 {
		t.Fatalf("legacy aliases = %d/%d, want 2/1", stats.PendingOffload, stats.FailedDeletion)
	}
}

func TestAdminStats_ReferenceDetailsLedgerVersionAndRepresentation(t *testing.T) {
	ctx := context.Background()
	s := openSQLiteStore(t)
	base := sqliteBaseTime()

	seedAdminResource(t, s, ctx, api.Resource{
		ID: "r1", UserID: "u1", Kind: "image", ObjectKey: "objects/u1/r1.png",
		StoredBytes: 100, UploadKey: "k1", StorageLocation: "object_storage", CreatedAt: base,
	})
	seedAdminResource(t, s, ctx, api.Resource{
		ID: "r2", UserID: "u1", Kind: "video", ObjectKey: "objects/u1/r2.mp4",
		StoredBytes: 200, UploadKey: "k2", StorageLocation: "object_storage", CreatedAt: base,
	})

	if err := s.InsertAsset(ctx, api.Asset{ID: "a1", OwnerUserID: "u1", Name: "Cover", Kind: "image", CreatedAt: base}); err != nil {
		t.Fatalf("insert asset: %v", err)
	}
	if err := s.AcquireAssetReference(ctx, "u1", "ref-ledger", "r1", "asset:version", "a1", "v1"); err != nil {
		t.Fatalf("acquire ledger ref: %v", err)
	}
	// A scope: index row must be excluded from content reference details.
	if err := s.AcquireAssetReference(ctx, "u1", "scope-ref", "r1", "scope:project:p1", "", ""); err != nil {
		t.Fatalf("acquire scope ref: %v", err)
	}
	if err := s.InsertAssetVersion(ctx, api.AssetVersion{
		ID: "v1", AssetID: "a1", Version: 1, ResourceID: "r1", CreatedAt: base,
	}); err != nil {
		t.Fatalf("insert version: %v", err)
	}
	if err := s.InsertAssetRepresentation(ctx, api.AssetRepresentation{
		ID: "rep-1", AssetVersionID: "v1", Kind: "thumbnail", ResourceID: "r2", CreatedAt: base,
	}); err != nil {
		t.Fatalf("insert representation: %v", err)
	}

	details, err := s.ReferenceDetails(ctx, "r1")
	if err != nil {
		t.Fatalf("reference details: %v", err)
	}
	byID := map[string]api.ResourceReference{}
	for _, d := range details {
		byID[d.ID] = d
	}
	// Ledger binding with the asset title joined; the scope: row is absent.
	ledger, ok := byID["ref-ledger"]
	if !ok || ledger.Title != "Cover" || ledger.Kind != "asset:version" {
		t.Fatalf("ledger detail = %+v, want ref-ledger/Cover/asset:version", byID)
	}
	if _, ok := byID["scope-ref"]; ok {
		t.Fatalf("scope: index row leaked into details: %+v", byID)
	}
	version, ok := byID["v1"]
	if !ok || version.Kind != "version" || version.Title != "Cover" {
		t.Fatalf("version detail = %+v", byID)
	}

	// The representation points at r2, not r1.
	r2Details, err := s.ReferenceDetails(ctx, "r2")
	if err != nil {
		t.Fatalf("reference details r2: %v", err)
	}
	if len(r2Details) != 1 || r2Details[0].ID != "rep-1" || r2Details[0].Kind != "representation" {
		t.Fatalf("r2 details = %+v", r2Details)
	}

	// A resource with no references returns a non-nil empty slice.
	empty, err := s.ReferenceDetails(ctx, "r-unknown")
	if err != nil {
		t.Fatalf("reference details unknown: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("unknown details = %+v, want empty", empty)
	}
}
