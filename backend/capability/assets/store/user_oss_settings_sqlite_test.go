package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
)

// TestUserOSS_SQLiteAppendOnlyVersions proves the settings rows are append-only:
// each save adds a new version, the previous row is never rewritten, and the
// version counter restarts per user.
func TestUserOSS_SQLiteAppendOnlyVersionsAndPreservation(t *testing.T) {
	ctx := context.Background()
	s := openSQLiteStore(t)
	at := sqliteBaseTime()

	first, err := s.InsertUserOSSSetting(ctx, api.UserOSSSetting{
		UserID:         "usr-1",
		Provider:       api.UserOSSProviderAliyun,
		Enabled:        true,
		LocationID:     "loc-a",
		CredentialsEnc: "enc:v1:first",
		CreatedAt:      at,
	})
	if err != nil {
		t.Fatalf("insert first: %v", err)
	}
	if first.Version != 1 {
		t.Fatalf("first version = %d, want 1", first.Version)
	}

	second, err := s.InsertUserOSSSetting(ctx, api.UserOSSSetting{
		UserID:         "usr-1",
		Provider:       api.UserOSSProviderTencent,
		Enabled:        false,
		LocationID:     "loc-b",
		CredentialsEnc: "enc:v1:second",
		CreatedAt:      at.Add(time.Minute),
	})
	if err != nil {
		t.Fatalf("insert second: %v", err)
	}
	if second.Version != 2 {
		t.Fatalf("second version = %d, want 2", second.Version)
	}

	latest, err := s.LatestUserOSSSetting(ctx, "usr-1")
	if err != nil {
		t.Fatalf("latest: %v", err)
	}
	if latest.Version != 2 || latest.Provider != api.UserOSSProviderTencent {
		t.Fatalf("latest = %+v", latest)
	}
	history, err := s.ListUserOSSSettings(ctx, "usr-1")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(history) != 2 || history[0].Version != 2 || history[1].Version != 1 {
		t.Fatalf("history = %+v", history)
	}
	// The old row was not mutated by the second save.
	if history[1].CredentialsEnc != "enc:v1:first" || history[1].LocationID != "loc-a" {
		t.Fatalf("old row mutated: %+v", history[1])
	}

	// A second user starts at version 1 independently.
	other, err := s.InsertUserOSSSetting(ctx, api.UserOSSSetting{
		UserID:         "usr-2",
		Provider:       api.UserOSSProviderQiniu,
		Enabled:        true,
		CredentialsEnc: "enc:v1:other",
	})
	if err != nil {
		t.Fatalf("insert other: %v", err)
	}
	if other.Version != 1 {
		t.Fatalf("other version = %d, want 1", other.Version)
	}

	if _, err := s.LatestUserOSSSetting(ctx, "usr-404"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing setting = %v, want ErrNotFound", err)
	}
}

// TestQuota_SQLiteExcludesUserScopeResourcesFromUsed pins the 2026-12-22 quota
// ruling: ready resources bound to a scope='user' location (the user's own OSS)
// do not count against the account quota, while the admin totals still include
// both placements.
func TestQuota_SQLiteExcludesUserScopeResourcesFromUsed(t *testing.T) {
	ctx := context.Background()
	s := openSQLiteStore(t)
	at := sqliteBaseTime()

	platformLoc, err := s.UpsertLocation(ctx, api.UpsertLocationRequest{
		Scope:          api.LocationScopePlatform,
		Provider:       "aliyun",
		LocationDigest: "plat-digest",
		Bucket:         "plat",
		Endpoint:       "https://plat.example.com",
	})
	if err != nil {
		t.Fatalf("upsert platform location: %v", err)
	}
	userLoc, err := s.UpsertLocation(ctx, api.UpsertLocationRequest{
		Scope:          api.LocationScopeUser,
		OwnerID:        "usr-1",
		Provider:       "aliyun",
		LocationDigest: "user-digest",
		Bucket:         "user",
		Endpoint:       "https://user.example.com",
	})
	if err != nil {
		t.Fatalf("upsert user location: %v", err)
	}

	// 1000 bytes on the platform location, 2000 on the user's own OSS location.
	platformRes := api.Resource{
		ID: "res-plat", UserID: "usr-1", Kind: "image", ObjectKey: "objects/usr-1/res-plat",
		StoredBytes: 1000, SizeBytes: 1000, Status: "ready", Provider: "aliyun", Bucket: "plat",
		StorageLocID: platformLoc.ID, CreatedAt: at,
	}
	userRes := api.Resource{
		ID: "res-user", UserID: "usr-1", Kind: "image", ObjectKey: "objects/usr-1/res-user",
		StoredBytes: 2000, SizeBytes: 2000, Status: "ready", Provider: "aliyun", Bucket: "user",
		StorageLocID: userLoc.ID, CreatedAt: at,
	}
	if err := s.InsertResource(ctx, platformRes); err != nil {
		t.Fatalf("insert platform resource: %v", err)
	}
	if err := s.InsertResource(ctx, userRes); err != nil {
		t.Fatalf("insert user resource: %v", err)
	}

	// The asset-owned exclusion read sums the ready resources bound to the
	// user-scope location; the net quota used figure is computed by the injected
	// storagequota capability, not this store.
	bound, err := s.UserScopeBoundBytes(ctx, "usr-1")
	if err != nil {
		t.Fatalf("bound bytes: %v", err)
	}
	if bound != 2000 {
		t.Fatalf("user-scope bound = %d, want 2000 (user OSS share)", bound)
	}

	// Admin totals keep both resources: the management view must not filter user OSS.
	stats, err := s.AdminStorageStats(ctx)
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if stats.PhysicalBytes != 3000 {
		t.Fatalf("physical bytes = %d, want 3000 (platform + user OSS)", stats.PhysicalBytes)
	}
	if stats.LogicalBytes != 3000 {
		t.Fatalf("logical bytes = %d, want 3000", stats.LogicalBytes)
	}
	if stats.ReadyCount != 2 {
		t.Fatalf("ready count = %d, want 2", stats.ReadyCount)
	}
}
