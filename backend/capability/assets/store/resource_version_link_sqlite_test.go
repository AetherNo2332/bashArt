package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
	"bashart/backend/capability/assets/store/internal/query"
)

// TestSQLite_AssetVersionByResourceIsOwnerScoped proves the owner-scoped
// resource-to-version lookup used by task-result and renderer adapters: the
// earliest version of the owner wins, a foreign owner is not found and a
// missing resource is ErrNotFound rather than an empty version.
func TestSQLite_AssetVersionByResourceIsOwnerScoped(t *testing.T) {
	ctx := context.Background()
	s := openSQLiteStore(t, SQLite)
	at := sqliteBaseTime()
	rawExec(t, s, `INSERT INTO assets (id, owner_user_id, folder_id, name, kind, status, created_at, updated_at)
VALUES (?, ?, '', ?, 'video', 'active', ?, ?)`,
		"asset-a", "owner-a", "Owner A", query.Timestamp(at), query.Timestamp(at))
	rawExec(t, s, `INSERT INTO assets (id, owner_user_id, folder_id, name, kind, status, created_at, updated_at)
VALUES (?, ?, '', ?, 'video', 'active', ?, ?)`,
		"asset-b", "owner-b", "Owner B", query.Timestamp(at), query.Timestamp(at))
	rawExec(t, s, `INSERT INTO asset_versions (id, asset_id, version, resource_id, created_at) VALUES (?, ?, ?, ?, ?)`,
		"ver-late", "asset-a", int32(2), "res-shared", query.Timestamp(at.Add(time.Minute)))
	rawExec(t, s, `INSERT INTO asset_versions (id, asset_id, version, resource_id, created_at) VALUES (?, ?, ?, ?, ?)`,
		"ver-early", "asset-a", int32(1), "res-shared", query.Timestamp(at))
	rawExec(t, s, `INSERT INTO asset_versions (id, asset_id, version, resource_id, created_at) VALUES (?, ?, ?, ?, ?)`,
		"ver-other", "asset-b", int32(1), "res-other", query.Timestamp(at))

	got, err := s.AssetVersionByResource(ctx, "owner-a", "res-shared")
	if err != nil || got.ID != "ver-early" || got.AssetID != "asset-a" || got.Version != 1 || got.ResourceID != "res-shared" {
		t.Fatalf("owner version = %+v err=%v, want earliest ver-early", got, err)
	}
	if _, err := s.AssetVersionByResource(ctx, "owner-b", "res-shared"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign owner lookup error = %v, want ErrNotFound", err)
	}
	if _, err := s.AssetVersionByResource(ctx, "owner-a", "res-missing"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing resource lookup error = %v, want ErrNotFound", err)
	}
	other, err := s.AssetVersionByResource(ctx, "owner-b", "res-other")
	if err != nil || other.ID != "ver-other" {
		t.Fatalf("owner B version = %+v err=%v", other, err)
	}
}
