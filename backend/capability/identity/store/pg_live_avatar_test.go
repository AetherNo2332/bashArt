//go:build pg_live

package store

// PostgreSQL live proof for the avatar metadata columns: the preset selection
// and the upload switch persist mode / preset / version round-trip on the
// real dialect. Run against a dedicated test database (the test resets the
// public schema):
//
//	BASHART_TEST_PG_DSN=postgres://postgres:postgres@127.0.0.1:5432/bashart_slice1_test?sslmode=disable \
//	  go test -tags pg_live ./capability/identity/store -run '^TestPG_Live_AvatarMetadataRoundTrip$' -count=1 -v

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"bashart/backend/capability/identity/api"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
)

func TestPG_Live_AvatarMetadataRoundTrip(t *testing.T) {
	ctx := context.Background()
	dsn := os.Getenv("BASHART_TEST_PG_DSN")
	if dsn == "" {
		t.Fatal("BASHART_TEST_PG_DSN is required for the pg_live tag")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open pgx: %v", err)
	}
	db.SetMaxOpenConns(4)
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.ExecContext(ctx, `DROP SCHEMA IF EXISTS public CASCADE; CREATE SCHEMA public;`); err != nil {
		t.Fatalf("reset schema: %v", err)
	}
	if err := migrations.ApplyDialect(ctx, db, "postgres"); err != nil {
		t.Fatalf("apply migrations on postgres: %v", err)
	}
	handle, err := sqldb.Open(db, "postgres")
	if err != nil {
		t.Fatalf("open sqldb: %v", err)
	}
	store, err := New(Deps{DB: handle})
	if err != nil {
		t.Fatalf("identity store: %v", err)
	}

	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	first := identityPGUser("00000000-0000-7000-8000-000000000011", "diana", "diana@example.com", now)
	if err := store.Create(ctx, first); err != nil {
		t.Fatalf("create account on postgres: %v", err)
	}

	// Preset selection: mode preset, preset id "cat", version 1.
	snapshot, err := store.UserByID(ctx, first.ID)
	if err != nil {
		t.Fatalf("read seed: %v", err)
	}
	preset := snapshot
	preset.AvatarMode = api.AvatarModePreset
	preset.AvatarPreset = "cat"
	preset.AvatarVersion = 1
	if _, err := store.Update(ctx, preset, snapshot, false); err != nil {
		t.Fatalf("update preset avatar: %v", err)
	}
	after, err := store.UserByID(ctx, first.ID)
	if err != nil {
		t.Fatalf("read after preset: %v", err)
	}
	if after.AvatarMode != api.AvatarModePreset || after.AvatarPreset != "cat" || after.AvatarVersion != 1 {
		t.Fatalf("preset row = mode %q preset %q version %d", after.AvatarMode, after.AvatarPreset, after.AvatarVersion)
	}

	// Upload switch: mode upload, preset cleared, version 2.
	snapshot2 := after
	upload := snapshot2
	upload.AvatarMode = api.AvatarModeUpload
	upload.AvatarPreset = ""
	upload.AvatarVersion = 2
	if _, err := store.Update(ctx, upload, snapshot2, false); err != nil {
		t.Fatalf("update upload avatar: %v", err)
	}
	after2, err := store.UserByID(ctx, first.ID)
	if err != nil {
		t.Fatalf("read after upload: %v", err)
	}
	if after2.AvatarMode != api.AvatarModeUpload || after2.AvatarPreset != "" || after2.AvatarVersion != 2 {
		t.Fatalf("upload row = mode %q preset %q version %d", after2.AvatarMode, after2.AvatarPreset, after2.AvatarVersion)
	}
}
