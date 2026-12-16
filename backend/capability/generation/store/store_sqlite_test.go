package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"bashart/backend/capability/generation/api"
	"bashart/backend/migrations"

	_ "modernc.org/sqlite"
)

func TestStore_ProfileCacheRoundTripAndUniqueVersion(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "generation.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Apply(ctx, db); err != nil {
		t.Fatalf("migrations: %v", err)
	}
	s, err := New(Deps{DB: WrapSQL(db), Dialect: SQLite})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	if err := s.Put(ctx, api.CachedProfile{ID: "p1", Capability: "video", CapabilityVersion: 1, SpecJSON: `{"operations":["text_to_video"]}`, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(ctx, api.CachedProfile{ID: "p2", Capability: "video", CapabilityVersion: 2, SpecJSON: `{"operations":["image_to_video"]}`, CreatedAt: now.Add(time.Second)}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(ctx, "video", 1)
	if err != nil || got.ID != "p1" || got.SpecJSON == "" {
		t.Fatalf("get = %+v err=%v", got, err)
	}
	latest, err := s.Latest(ctx, "video")
	if err != nil || latest.ID != "p2" || latest.CapabilityVersion != 2 {
		t.Fatalf("latest = %+v err=%v", latest, err)
	}
	if _, err := s.Get(ctx, "image", 1); !errors.Is(err, api.ErrCacheMiss) {
		t.Fatalf("missing profile = %v", err)
	}
	// A replay for the same (capability, version) updates the cached projection
	// instead of creating a second row.
	if err := s.Put(ctx, api.CachedProfile{ID: "p1-new", Capability: "video", CapabilityVersion: 1, SpecJSON: `{"operations":["reference_to_video"]}`, CreatedAt: now.Add(2 * time.Second)}); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM generation_capability_cache WHERE capability='video' AND capability_version=1`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("duplicate cache version: count=%d err=%v", count, err)
	}
	got, _ = s.Get(ctx, "video", 1)
	if got.SpecJSON != `{"operations":["reference_to_video"]}` {
		t.Fatalf("replay did not update projection: %+v", got)
	}
}

func TestStore_RebindsPostgresPlaceholders(t *testing.T) {
	s, _ := New(Deps{DB: WrapSQL(&sql.DB{}), Dialect: Postgres})
	if got := s.rebind("a=? b=?"); got != "a=$1 b=$2" {
		t.Fatalf("rebind = %q", got)
	}
}
