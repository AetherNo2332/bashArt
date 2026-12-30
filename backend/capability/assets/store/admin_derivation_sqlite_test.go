package store

// W1-4 (H-CHANNEL-23) admin read-model derivation tests. The bound
// storage_locations snapshot is the source of physical placement facts; the
// frozen legacy facts columns are the fallback only for unbound old resources.
// These tests run against a real SQLite database built by the real migration
// executor.

import (
	"context"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
)

// TestAdminResources_DerivePlacementFromBoundSnapshot pins the admin list read
// model: a bound resource shows the snapshot's provider/bucket, an unbound legacy
// resource keeps its recorded facts, and neither path fabricates a fact.
func TestAdminResources_DerivePlacementFromBoundSnapshot(t *testing.T) {
	ctx := context.Background()
	s := openSQLiteStore(t)
	at := sqliteBaseTime()

	location, err := s.UpsertLocation(ctx, api.UpsertLocationRequest{
		Scope:          api.LocationScopePlatform,
		Provider:       "s3",
		LocationDigest: "derivation-digest",
		Bucket:         "s3-bucket",
		Endpoint:       "https://s3.example.com",
		PublicBaseURL:  "https://cdn.example.com",
	})
	if err != nil {
		t.Fatalf("upsert location: %v", err)
	}

	// Bound resource: its facts row still records the old provider/bucket, but
	// the admin read model must surface the bound snapshot's facts.
	if err := s.InsertResource(ctx, api.Resource{
		ID: "r-bound", UserID: "u1", Kind: "video", ObjectKey: "objects/u1/bound.mp4",
		StoredBytes: 120, UploadKey: "k1", CreatedAt: at,
		Provider: "oss", Bucket: "old-bucket", PublicURL: "https://cdn.example.com/bound",
		StorageLocID: location.ID,
	}); err != nil {
		t.Fatalf("insert bound resource: %v", err)
	}
	// Unbound legacy resource: no snapshot, so the recorded facts stay visible.
	if err := s.InsertResource(ctx, api.Resource{
		ID: "r-legacy", UserID: "u1", Kind: "image", ObjectKey: "objects/u1/legacy.png",
		StoredBytes: 80, UploadKey: "k2", CreatedAt: at.Add(time.Minute),
		Provider: "oss2", Bucket: "legacy-bucket", PublicURL: "https://cdn.example.com/legacy",
	}); err != nil {
		t.Fatalf("insert legacy resource: %v", err)
	}

	page, err := s.ListResourcesAdmin(ctx, api.AdminResourceFilter{Page: 1, PageSize: 100})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	byID := map[string]api.Resource{}
	for _, item := range page.Items {
		byID[item.ID] = item.Resource
	}

	bound, ok := byID["r-bound"]
	if !ok {
		t.Fatal("bound resource missing from list")
	}
	if bound.Provider != "s3" || bound.Bucket != "s3-bucket" {
		t.Fatalf("bound provider/bucket = %q/%q, want snapshot s3/s3-bucket", bound.Provider, bound.Bucket)
	}
	if bound.PublicURL != "https://cdn.example.com/bound" {
		t.Fatalf("bound public URL = %q, want the frozen facts value unchanged", bound.PublicURL)
	}

	legacy, ok := byID["r-legacy"]
	if !ok {
		t.Fatal("legacy resource missing from list")
	}
	if legacy.Provider != "oss2" || legacy.Bucket != "legacy-bucket" {
		t.Fatalf("legacy provider/bucket = %q/%q, want recorded facts", legacy.Provider, legacy.Bucket)
	}

	// Provider/bucket filters match the derived snapshot facts for the bound row.
	byProvider, err := s.ListResourcesAdmin(ctx, api.AdminResourceFilter{Provider: "s3", Page: 1, PageSize: 100})
	if err != nil {
		t.Fatalf("filter provider s3: %v", err)
	}
	if byProvider.Total != 1 || byProvider.Items[0].ID != "r-bound" {
		t.Fatalf("provider=s3 filter = %+v, want only r-bound", byProvider.Items)
	}
	byBucket, err := s.ListResourcesAdmin(ctx, api.AdminResourceFilter{Bucket: "s3-bucket", Page: 1, PageSize: 100})
	if err != nil {
		t.Fatalf("filter bucket s3-bucket: %v", err)
	}
	if byBucket.Total != 1 || byBucket.Items[0].ID != "r-bound" {
		t.Fatalf("bucket=s3-bucket filter = %+v, want only r-bound", byBucket.Items)
	}

	// ByProvider grouping follows the derived provider: s3 for the bound row, and
	// the legacy fact provider for the unbound row.
	stats, err := s.AdminStorageStats(ctx)
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	groups := map[string]api.AdminResourceStat{}
	for _, stat := range stats.ByProvider {
		groups[stat.Key] = stat
	}
	if groups["s3"].Resources != 1 {
		t.Fatalf("s3 provider group = %+v", groups["s3"])
	}
	if groups["oss2"].Resources != 1 {
		t.Fatalf("legacy provider group = %+v", groups["oss2"])
	}
}

// TestLocations_BucketTypedColumnFallsBackToDocument pins migration 00096: a
// rewritten snapshot reads its typed bucket column; a legacy row with an empty
// column degrades to the bucket decoded from value_json rather than fabricating
// one.
func TestLocations_BucketTypedColumnFallsBackToDocument(t *testing.T) {
	ctx := context.Background()
	s := openSQLiteStore(t)

	// Rewritten snapshot: the typed column round-trips the bucket.
	typed, err := s.UpsertLocation(ctx, api.UpsertLocationRequest{
		Scope:          api.LocationScopePlatform,
		Provider:       "s3",
		LocationDigest: "typed-digest",
		Bucket:         "typed-bucket",
		Endpoint:       "https://s3.example.com",
	})
	if err != nil {
		t.Fatalf("upsert typed location: %v", err)
	}
	snap, err := s.ResolveSnapshotByID(ctx, typed.ID)
	if err != nil {
		t.Fatalf("resolve typed snapshot: %v", err)
	}
	if snap.Bucket != "typed-bucket" {
		t.Fatalf("typed snapshot bucket = %q, want %q", snap.Bucket, "typed-bucket")
	}

	// Legacy row seeded before the typed column: bucket column is empty, the
	// value_json document still carries the fact, and the read path uses it.
	at := sqliteBaseTime()
	rawExec(t, s, `INSERT INTO storage_locations
		(id, scope, owner_id, provider, bucket, location_digest, value_json, active, created_at, updated_at)
		VALUES ('loc-legacy-bucket', 'platform', '', 'oss-cn', '', 'doc-digest', ?, 1, ?, ?)`,
		`{"bucket":"doc-bucket","endpoint":"https://old.oss.cn"}`,
		at.Format("2006-01-02T15:04:05.000Z"), at.Format("2006-01-02T15:04:05.000Z"))

	legacy, err := s.ResolveSnapshotByID(ctx, "loc-legacy-bucket")
	if err != nil {
		t.Fatalf("resolve legacy snapshot: %v", err)
	}
	if legacy.Bucket != "doc-bucket" {
		t.Fatalf("legacy snapshot bucket = %q, want document fallback %q", legacy.Bucket, "doc-bucket")
	}
}
