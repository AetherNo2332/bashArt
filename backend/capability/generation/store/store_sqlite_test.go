package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"bashart/backend/capability/generation/api"
	"bashart/backend/foundation/sqldb"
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
	wrapped, err := sqldb.Open(db, "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(Deps{DB: wrapped})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	spec := func(operations ...string) api.CapabilitySpec {
		return api.CapabilitySpec{Capability: "video", Operations: operations}
	}
	if err := s.Put(ctx, api.CachedProfile{ID: "p1", Capability: "video", CapabilityVersion: 1, Spec: spec("text_to_video"), CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(ctx, api.CachedProfile{ID: "p2", Capability: "video", CapabilityVersion: 2, Spec: spec("image_to_video"), CreatedAt: now.Add(time.Second)}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(ctx, "video", 1)
	if err != nil || got.ID != "p1" || len(got.Spec.Operations) == 0 {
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
	if err := s.Put(ctx, api.CachedProfile{ID: "p1-new", Capability: "video", CapabilityVersion: 1, Spec: spec("reference_to_video"), CreatedAt: now.Add(2 * time.Second)}); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM generation_capability_cache WHERE capability='video' AND capability_version=1`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("duplicate cache version: count=%d err=%v", count, err)
	}
	got, _ = s.Get(ctx, "video", 1)
	if !reflect.DeepEqual(got.Spec.Operations, []string{"reference_to_video"}) {
		t.Fatalf("replay did not update projection: %+v", got)
	}
}
