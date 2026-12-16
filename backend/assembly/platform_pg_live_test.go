//go:build pg_live

package assembly

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	assetsapi "bashart/backend/capability/assets/api"
	"bashart/backend/migrations"

	_ "github.com/jackc/pgx/v5/stdlib"
)

type pgPlatformCatalog struct{}

func (pgPlatformCatalog) Create(context.Context, string, string, string, string) (assetsapi.Asset, error) {
	return assetsapi.Asset{}, os.ErrInvalid
}
func (pgPlatformCatalog) AddVersion(context.Context, string, string, string) (assetsapi.AssetVersion, error) {
	return assetsapi.AssetVersion{}, os.ErrInvalid
}
func (pgPlatformCatalog) Resource(context.Context, string, string) (assetsapi.Resource, error) {
	return assetsapi.Resource{ID: "pg-res-1", DurationMillis: 321}, nil
}

// TestPG_Live_PlatformAdapterQueries exercises the three PostgreSQL queries
// added by the master adapters: task delivery routing identity, generated
// output asset linkage and renderer asset linkage.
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
	linked, duration, err := (&platformDramaTasks{db: db, dialect: "postgres", catalog: pgPlatformCatalog{}}).
		attachGeneratedAsset(ctx, "pg-owner", "pg-res-1", "video")
	if err != nil || linked.AssetID != "pg-asset-1" || linked.Version != 1 || linked.ResourceID != "pg-res-1" || duration != 321 {
		t.Fatalf("PostgreSQL generated asset lookup = %+v duration=%d err=%v", linked, duration, err)
	}
	renderer := &platformDramaRenderer{db: db, dialect: "postgres"}
	renderLinked, err := renderer.linkedAsset(ctx, "pg-owner", "pg-res-1", "PG render")
	if err != nil || renderLinked.AssetID != "pg-asset-1" || renderLinked.Version != 1 {
		t.Fatalf("PostgreSQL renderer asset lookup = %+v err=%v", renderLinked, err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO tasks
(id, owner_kind, user_id, target_kind, target_id, consumer_kind, grant_id, business_ref, type, status, created_at, updated_at)
VALUES ('pg-task-1', 'user', 'pg-owner', 'drama', 'pg-owner', 'drama', 'grant-1', 'pg-work-1', 'drama', 'queued', $1, $1)`, stamp); err != nil {
		t.Fatalf("insert task: %v", err)
	}
	owner, workID, err := platformTaskOwnerAndRef(ctx, db, "postgres", "pg-task-1")
	if err != nil || owner != "pg-owner" || workID != "pg-work-1" {
		t.Fatalf("PostgreSQL delivery routing lookup owner=%q ref=%q err=%v", owner, workID, err)
	}
}
