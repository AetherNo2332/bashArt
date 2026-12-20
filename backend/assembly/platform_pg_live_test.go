//go:build pg_live

package assembly

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"

	assetsapi "bashart/backend/capability/assets/api"
	assetsstore "bashart/backend/capability/assets/store"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"

	_ "github.com/jackc/pgx/v5/stdlib"
)

type pgPlatformCatalog struct{ store *assetsstore.S }

func (pgPlatformCatalog) Create(context.Context, string, string, string, string) (assetsapi.Asset, error) {
	return assetsapi.Asset{}, os.ErrInvalid
}
func (pgPlatformCatalog) AddVersion(context.Context, string, string, string) (assetsapi.AssetVersion, error) {
	return assetsapi.AssetVersion{}, os.ErrInvalid
}
func (pgPlatformCatalog) Resource(context.Context, string, string) (assetsapi.Resource, error) {
	return assetsapi.Resource{ID: "pg-res-1", DurationMillis: 321}, nil
}
func (pgPlatformCatalog) PutBytes(context.Context, assetsapi.UploadRequest, []byte) (assetsapi.Resource, error) {
	return assetsapi.Resource{}, os.ErrInvalid
}
func (c pgPlatformCatalog) AssetVersionByResource(ctx context.Context, ownerUserID, resourceID string) (assetsapi.AssetVersion, error) {
	return c.store.AssetVersionByResource(ctx, ownerUserID, resourceID)
}

// TestPG_Live_PlatformAdapterQueries exercises the PostgreSQL owner-scoped
// assets lookup that replaced the master adapters' cross-table reads for task
// outputs and rendered cuts.
func TestPG_Live_PlatformAdapterQueries(t *testing.T) {
	ctx := context.Background()
	dsn := os.Getenv("BASHART_TEST_PG_DSN")
	if dsn == "" {
		t.Fatal("BASHART_TEST_PG_DSN is required for the pg_live tag")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(4)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.ApplyDialect(ctx, db, "postgres"); err != nil {
		t.Fatalf("ApplyDialect postgres: %v", err)
	}
	stamp := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC).Format(time.RFC3339)
	if _, err := db.ExecContext(ctx, `INSERT INTO assets (id, owner_user_id, folder_id, name, kind, status, created_at, updated_at)
VALUES ('pg-asset-1', 'pg-owner', '', 'PG asset', 'video', 'active', $1, $1)`, stamp); err != nil {
		t.Fatalf("insert asset: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO asset_versions (id, asset_id, version, resource_id, created_at)
VALUES ('pg-assetv-1', 'pg-asset-1', 1, 'pg-res-1', $1)`, stamp); err != nil {
		t.Fatalf("insert asset version: %v", err)
	}
	handle, err := sqldb.Open(db, "postgres")
	if err != nil {
		t.Fatalf("sqldb handle: %v", err)
	}
	catalogStore, err := assetsstore.New(assetsstore.Deps{
		DB: handle, Now: time.Now,
	})
	if err != nil {
		t.Fatalf("assets store: %v", err)
	}
	catalog := pgPlatformCatalog{store: catalogStore}
	linker := &dramaAssetLinker{assets: catalog}
	linked, duration, err := linker.Link(ctx, "pg-owner", "pg-res-1", "Task output pg-res-1", "video")
	if err != nil || linked.AssetID != "pg-asset-1" || linked.Version != 1 || linked.ResourceID != "pg-res-1" || duration != 321 {
		t.Fatalf("PostgreSQL generated asset lookup = %+v duration=%d err=%v", linked, duration, err)
	}
	renderLinked, _, err := linker.Link(ctx, "pg-owner", "pg-res-1", "PG render", "video")
	if err != nil || renderLinked.AssetID != "pg-asset-1" || renderLinked.Version != 1 {
		t.Fatalf("PostgreSQL renderer asset lookup = %+v err=%v", renderLinked, err)
	}
	if _, err := catalogStore.AssetVersionByResource(ctx, "pg-other-owner", "pg-res-1"); !errors.Is(err, assetsapi.ErrNotFound) {
		t.Fatalf("PostgreSQL foreign-owner version lookup error = %v, want ErrNotFound", err)
	}
}
