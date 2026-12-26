package store

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
)

// TestLocations_SQLiteUpsertIdempotentAndSiblingDeactivation pins the snapshot
// lifecycle: same digest reuses the row (credential rotation never opens a
// second location), a new digest activates and deactivates the previous sibling
// without deleting it, and a referenced row cannot be deactivated.
func TestLocations_SQLiteUpsertIdempotentAndSiblingDeactivation(t *testing.T) {
	ctx := context.Background()
	s := openSQLiteStore(t)
	at := sqliteBaseTime()

	first, err := s.UpsertLocation(ctx, api.UpsertLocationRequest{
		Scope:          api.LocationScopePlatform,
		Provider:       "oss-cn",
		LocationDigest: "digest-1",
		Bucket:         "media",
		Endpoint:       "https://oss.cn",
		PublicBaseURL:  "https://cdn.cn",
	})
	if err != nil {
		t.Fatalf("upsert first: %v", err)
	}
	if !first.Active {
		t.Fatalf("first snapshot = %+v, want active", first)
	}

	// Credential rotation / snapshot refresh: the same digest updates the stored
	// snapshot in place on the same row ID.
	rotated, err := s.UpsertLocation(ctx, api.UpsertLocationRequest{
		Scope:          api.LocationScopePlatform,
		Provider:       "oss-cn",
		LocationDigest: "digest-1",
		Bucket:         "media-v2",
		Endpoint:       "https://oss.cn",
		PublicBaseURL:  "https://cdn.cn",
	})
	if err != nil {
		t.Fatalf("rotate same digest: %v", err)
	}
	if rotated.ID != first.ID {
		t.Fatalf("rotation opened a second location: %s vs %s", rotated.ID, first.ID)
	}
	if got := rawText(t, s, `SELECT value_json FROM storage_locations WHERE id = ?`, first.ID); got == "" {
		t.Fatal("rotated snapshot left value_json empty")
	}

	// A new digest activates and deactivates the previous sibling; the old row
	// stays in place, inactive.
	second, err := s.UpsertLocation(ctx, api.UpsertLocationRequest{
		Scope:          api.LocationScopePlatform,
		Provider:       "oss-cn",
		LocationDigest: "digest-2",
		Bucket:         "media",
		Endpoint:       "https://oss.cn",
		PublicBaseURL:  "https://cdn.cn",
	})
	if err != nil {
		t.Fatalf("upsert second: %v", err)
	}
	if !second.Active {
		t.Fatalf("second snapshot = %+v, want active", second)
	}
	reloadedFirst, err := s.ResolveLocationByID(ctx, first.ID)
	if err != nil {
		t.Fatalf("reload first: %v", err)
	}
	if reloadedFirst.Active {
		t.Fatalf("old sibling still active: %+v", reloadedFirst)
	}
	if count := rawInt(t, s, `SELECT COUNT(*) FROM storage_locations`); count != 2 {
		t.Fatalf("location rows = %d, want 2 (old snapshot retained)", count)
	}
	if active := rawInt(t, s, `SELECT COUNT(*) FROM storage_locations WHERE scope = ? AND owner_id = ? AND provider = ? AND active = 1`,
		api.LocationScopePlatform, "", "oss-cn"); active != 1 {
		t.Fatalf("active rows in group = %d, want 1", active)
	}

	// Record a connectivity test on the active snapshot.
	testAt := at.Add(time.Minute)
	if err := s.RecordLocationTest(ctx, api.RecordLocationTestRequest{
		LocationID:   second.ID,
		TestedDigest: "digest-2",
		TestedAt:     testAt,
	}); err != nil {
		t.Fatalf("record test: %v", err)
	}
	reloadedSecond, err := s.ResolveLocationByID(ctx, second.ID)
	if err != nil {
		t.Fatalf("reload second: %v", err)
	}
	if reloadedSecond.TestedDigest != "digest-2" || !reloadedSecond.TestedAt.Equal(testAt) {
		t.Fatalf("test record = %+v", reloadedSecond)
	}
	if _, err := s.ResolveLocationByID(ctx, "loc-404"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing location = %v, want ErrNotFound", err)
	}
	if err := s.RecordLocationTest(ctx, api.RecordLocationTestRequest{LocationID: "loc-404"}); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("record test on missing location = %v, want ErrNotFound", err)
	}

	// A referenced snapshot cannot be deactivated; the row is never deleted.
	resource := api.Resource{
		ID: "res-1", UserID: "usr-1", Kind: "video", ObjectKey: "objects/usr-1/res-1.mp4",
		StoredBytes: 42 << 20, IngestMode: "direct", PlaybackStatus: "ready",
		PlaybackObjectKey: "objects/usr-1/res-1.play", UploadKey: "upload-1",
		Provider: "oss-cn", Bucket: "media", PublicURL: "https://cdn.cn/res-1",
		StorageLocID: second.ID, CreatedAt: at,
	}
	if err := s.InsertResource(ctx, resource); err != nil {
		t.Fatalf("insert bound resource: %v", err)
	}
	referenced, err := s.ReferencedResourceCount(ctx, second.ID)
	if err != nil {
		t.Fatalf("referenced count: %v", err)
	}
	if referenced != 1 {
		t.Fatalf("referenced count = %d, want 1", referenced)
	}
	if err := s.DeactivateLocation(ctx, second.ID); !errors.Is(err, api.ErrLocationInUse) {
		t.Fatalf("deactivate referenced = %v, want ErrLocationInUse", err)
	}

	// Once the binding moves off it, deactivation succeeds and the row survives.
	if err := s.DeleteResourceRow(ctx, "res-1"); err != nil {
		t.Fatalf("unbind resource: %v", err)
	}
	if err := s.DeactivateLocation(ctx, second.ID); err != nil {
		t.Fatalf("deactivate unreferenced: %v", err)
	}
	if active := rawInt(t, s, `SELECT active FROM storage_locations WHERE id = ?`, second.ID); active != 0 {
		t.Fatalf("deactivated row active = %d, want 0", active)
	}
	if count := rawInt(t, s, `SELECT COUNT(*) FROM storage_locations`); count != 2 {
		t.Fatalf("location rows after deactivate = %d, want 2 (row retained)", count)
	}

	// Activating the old sibling clears the active flag of its group again.
	if err := s.ActivateLocation(ctx, first.ID); err != nil {
		t.Fatalf("activate old sibling: %v", err)
	}
	active := rawInt(t, s, `SELECT COUNT(*) FROM storage_locations WHERE scope = ? AND owner_id = ? AND provider = ? AND active = 1`,
		api.LocationScopePlatform, "", "oss-cn")
	if active != 1 {
		t.Fatalf("active rows after reactivate = %d, want 1", active)
	}
	if reloaded, err := s.ResolveLocationByID(ctx, first.ID); err != nil || !reloaded.Active {
		t.Fatalf("old sibling not active: %+v, %v", reloaded, err)
	}
}

// TestLocations_SQLiteLegacyPlacementFallback resolves an unbound legacy
// resource by its recorded provider/endpoint/bucket facts; a non-empty fact
// must agree, and a miss returns ErrNotFound instead of fabricating a location.
func TestLocations_SQLiteLegacyPlacementFallback(t *testing.T) {
	ctx := context.Background()
	s := openSQLiteStore(t)

	if _, err := s.UpsertLocation(ctx, api.UpsertLocationRequest{
		Scope:          api.LocationScopePlatform,
		Provider:       "oss-cn",
		LocationDigest: "legacy-digest",
		Bucket:         "legacy-bucket",
		Endpoint:       "https://old.oss.cn",
		PublicBaseURL:  "https://old.cdn",
	}); err != nil {
		t.Fatalf("upsert legacy: %v", err)
	}

	hit, err := s.FindLegacyLocationByPlacement(ctx, "oss-cn", "https://old.oss.cn", "legacy-bucket")
	if err != nil {
		t.Fatalf("legacy lookup hit: %v", err)
	}
	if hit.Provider != "oss-cn" || hit.LocationDigest != "legacy-digest" {
		t.Fatalf("legacy hit = %+v", hit)
	}

	// Bucket disagreement is not a match; unknown facts are never filled in.
	if _, err := s.FindLegacyLocationByPlacement(ctx, "oss-cn", "https://old.oss.cn", "other-bucket"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("bucket mismatch = %v, want ErrNotFound", err)
	}
	if _, err := s.FindLegacyLocationByPlacement(ctx, "oss-us", "https://old.oss.cn", "legacy-bucket"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("provider mismatch = %v, want ErrNotFound", err)
	}
}

// TestLocations_SQLiteActivePlatformPlacement resolves the single active platform
// snapshot for a new resource binding. A missing active location returns
// ok=false; a user-scope snapshot must not be returned as the platform one.
func TestLocations_SQLiteActivePlatformPlacement(t *testing.T) {
	ctx := context.Background()
	s := openSQLiteStore(t)

	if placement, ok, err := s.ActivePlatformLocation(ctx); err != nil || ok {
		t.Fatalf("no active platform location = %+v, ok=%v, err=%v", placement, ok, err)
	}

	if _, err := s.UpsertLocation(ctx, api.UpsertLocationRequest{
		Scope:          api.LocationScopeUser,
		OwnerID:        "usr-1",
		Provider:       "oss-cn",
		LocationDigest: "user-digest",
		Bucket:         "user-bucket",
		Endpoint:       "https://oss.cn",
		PublicBaseURL:  "https://cdn.cn",
	}); err != nil {
		t.Fatalf("upsert user location: %v", err)
	}
	// The user-scope row must not be surfaced as the platform active location.
	if placement, ok, err := s.ActivePlatformLocation(ctx); err != nil || ok {
		t.Fatalf("user location leaked into platform resolver = %+v, ok=%v, err=%v", placement, ok, err)
	}

	platform, err := s.UpsertLocation(ctx, api.UpsertLocationRequest{
		Scope:          api.LocationScopePlatform,
		Provider:       "oss-cn",
		LocationDigest: "platform-digest",
		Bucket:         "platform-bucket",
		Endpoint:       "https://oss.cn",
		PublicBaseURL:  "https://cdn.cn",
		Region:         "cn-north-1",
		S3Preset:       "aws",
		PathStyle:      false,
		PathPrefix:     "media/",
	})
	if err != nil {
		t.Fatalf("upsert platform location: %v", err)
	}
	placement, ok, err := s.ActivePlatformLocation(ctx)
	if err != nil || !ok {
		t.Fatalf("active platform lookup = %+v, ok=%v, err=%v", placement, ok, err)
	}
	if placement.LocationID != platform.ID || placement.Provider != "oss-cn" ||
		placement.Bucket != "platform-bucket" || placement.Endpoint != "https://oss.cn" ||
		placement.PublicBaseURL != "https://cdn.cn" {
		t.Fatalf("placement = %+v", placement)
	}
	if placement.Region != "cn-north-1" || placement.S3Preset != "aws" || placement.PathStyle ||
		placement.PathPrefix != "media/" {
		t.Fatalf("placement facts = %+v", placement)
	}
}

// TestLocations_SQLiteListingCounts the reference and history numbers on the
// admin read model. History counts every snapshot sharing the group; reference
// counts only the resources bound to the snapshot.
func TestLocations_SQLiteListingCounts(t *testing.T) {
	ctx := context.Background()
	s := openSQLiteStore(t)
	at := sqliteBaseTime()

	first, err := s.UpsertLocation(ctx, api.UpsertLocationRequest{
		Scope: api.LocationScopePlatform, Provider: "oss-cn", LocationDigest: "digest-1",
		Bucket: "media", Endpoint: "https://oss.cn", PublicBaseURL: "https://cdn.cn",
	})
	if err != nil {
		t.Fatalf("upsert first: %v", err)
	}
	second, err := s.UpsertLocation(ctx, api.UpsertLocationRequest{
		Scope: api.LocationScopePlatform, Provider: "oss-cn", LocationDigest: "digest-2",
		Bucket: "media", Endpoint: "https://oss.cn", PublicBaseURL: "https://cdn.cn",
	})
	if err != nil {
		t.Fatalf("upsert second: %v", err)
	}

	for _, id := range []string{"res-1", "res-2"} {
		resource := api.Resource{
			ID: id, UserID: "usr-1", Kind: "video", ObjectKey: "objects/usr-1/" + id,
			StoredBytes: 42 << 20, IngestMode: "direct", PlaybackStatus: "ready",
			PlaybackObjectKey: "objects/usr-1/" + id + ".play", UploadKey: "upload-" + id,
			Provider: "oss-cn", Bucket: "media", PublicURL: "https://cdn.cn/" + id,
			StorageLocID: second.ID, CreatedAt: at,
		}
		if err := s.InsertResource(ctx, resource); err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
	}

	listed, err := s.ListLocations(ctx, api.LocationFilter{Provider: "oss-cn"})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(listed) != 2 {
		t.Fatalf("listed = %+v, want 2", listed)
	}
	byID := map[string]api.LocationPublicInfo{}
	for _, item := range listed {
		byID[item.ID] = item
	}
	if byID[first.ID].HistoryCount != 2 {
		t.Fatalf("first history count = %d, want 2", byID[first.ID].HistoryCount)
	}
	if byID[second.ID].ReferencedResourceCount != 2 {
		t.Fatalf("second referenced count = %d, want 2", byID[second.ID].ReferencedResourceCount)
	}
	if byID[first.ID].ReferencedResourceCount != 0 {
		t.Fatalf("first referenced count = %d, want 0", byID[first.ID].ReferencedResourceCount)
	}

	activeOnly, err := s.ListLocations(ctx, api.LocationFilter{Active: "active"})
	if err != nil {
		t.Fatalf("list active: %v", err)
	}
	if len(activeOnly) != 1 || activeOnly[0].ID != second.ID {
		t.Fatalf("active listing = %+v, want only second", activeOnly)
	}
}

// TestLocations_SQLiteSnapshotFacts exposes the decoded placement facts and sealed
// credential copy the location resolver consumes: facts read back verbatim, the
// credential token is preserved but never opened, and a missing snapshot is
// ErrNotFound.
func TestLocations_SQLiteSnapshotFacts(t *testing.T) {
	ctx := context.Background()
	s := openSQLiteStore(t)

	created, err := s.UpsertLocation(ctx, api.UpsertLocationRequest{
		Scope:             api.LocationScopePlatform,
		Provider:          "oss-cn",
		LocationDigest:    "snap-digest",
		Bucket:            "media",
		Endpoint:          "https://oss.cn",
		PublicBaseURL:     "https://cdn.cn",
		Region:            "cn-east-1",
		S3Preset:          "r2",
		PathStyle:         true,
		PathPrefix:        "assets/",
		CDNAuthMode:       "public",
		RequireCDN:        true,
		AllowPrivateProxy: true,
		ValueJSON:         json.RawMessage(`{"credentials":"enc:v1:abcdef","region":"cn-east-1","s3_preset":"r2","path_style":true,"path_prefix":"assets/","cdn_auth_mode":"public","require_cdn":true,"allow_private_proxy":true}`),
	})
	if err != nil {
		t.Fatalf("upsert snapshot: %v", err)
	}

	snap, err := s.ResolveSnapshotByID(ctx, created.ID)
	if err != nil {
		t.Fatalf("resolve snapshot: %v", err)
	}
	if snap.LocationID != created.ID || snap.Provider != "oss-cn" || !snap.Active ||
		snap.Bucket != "media" || snap.Endpoint != "https://oss.cn" || snap.PublicBaseURL != "https://cdn.cn" {
		t.Fatalf("snapshot facts = %+v", snap)
	}
	if snap.Region != "cn-east-1" || snap.S3Preset != "r2" || !snap.PathStyle || snap.PathPrefix != "assets/" {
		t.Fatalf("placement facts = %+v", snap)
	}
	if snap.CDNAuthMode != "public" || !snap.RequireCDN || !snap.AllowPrivateProxy {
		t.Fatalf("delivery policy = %+v", snap)
	}
	if snap.Credentials != "enc:v1:abcdef" {
		t.Fatalf("credential token = %q, want the sealed copy preserved", snap.Credentials)
	}

	legacy, err := s.FindLegacySnapshotByPlacement(ctx, "oss-cn", "https://oss.cn", "media")
	if err != nil {
		t.Fatalf("legacy snapshot lookup: %v", err)
	}
	if legacy.Credentials != "enc:v1:abcdef" || legacy.Bucket != "media" {
		t.Fatalf("legacy snapshot = %+v", legacy)
	}

	active, ok, err := s.ActivePlatformSnapshot(ctx)
	if err != nil || !ok {
		t.Fatalf("active snapshot = %+v, ok=%v, err=%v", active, ok, err)
	}
	if active.LocationID != created.ID {
		t.Fatalf("active snapshot = %+v", active)
	}

	if _, err := s.ResolveSnapshotByID(ctx, "loc-404"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing snapshot = %v, want ErrNotFound", err)
	}
}
