package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"bashart/backend/capability/logicalmodel/api"
	"bashart/backend/migrations"

	_ "modernc.org/sqlite"
)

func openSQLite(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "logicalmodel.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Apply(context.Background(), db); err != nil {
		t.Fatalf("migrations: %v", err)
	}
	return db
}

func TestStore_RevisionPublishRouteJoinAndGroup(t *testing.T) {
	ctx := context.Background()
	db := openSQLite(t)
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	if _, err := db.ExecContext(ctx, `INSERT INTO model_channels (id, scope, enabled, name, base_url, created_at, updated_at) VALUES ('ch1','system',1,'Primary','https://api.example.com',?,?)`, ts(now), ts(now)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO channel_models (id, channel_id, model_key, capability, protocol, enabled, created_at, updated_at) VALUES ('cm1','ch1','video-1','video','acme',1,?,?)`, ts(now), ts(now)); err != nil {
		t.Fatal(err)
	}
	s, err := New(Deps{DB: db, Dialect: SQLite})
	if err != nil {
		t.Fatal(err)
	}
	model, err := s.SaveModel(ctx, api.LogicalModel{ID: "m1", Code: "video-x", Name: "Video X", Capability: "video",
		Enabled: true, LegacyModelIDsJSON: `["legacy-video"]`, CreatedAt: now, UpdatedAt: now})
	if err != nil {
		t.Fatalf("save model: %v", err)
	}
	if model.ID != "m1" || model.CreatedAt.IsZero() {
		t.Fatalf("model = %+v", model)
	}
	rev1, err := s.PublishRevision(ctx, "m1", `{"capability":"video","operations":["text_to_video"]}`, `{}`, "admin", now)
	if err != nil {
		t.Fatalf("publish 1: %v", err)
	}
	rev2, err := s.PublishRevision(ctx, "m1", `{"capability":"video","operations":["reference_to_video"]}`, `{}`, "admin", now.Add(time.Second))
	if err != nil || rev2.Version != 2 || rev1.ID == rev2.ID {
		t.Fatalf("publish 2 = %+v err=%v", rev2, err)
	}
	old, _ := s.Revision(ctx, rev1.ID)
	if old.CapabilitySpecJSON != rev1.CapabilitySpecJSON {
		t.Fatalf("old revision was rewritten: %+v", old)
	}
	active, _ := s.Model(ctx, "m1")
	if active.RevisionSequence != 2 || active.ActiveRevisionID != rev2.ID {
		t.Fatalf("active pointer not advanced: %+v", active)
	}
	if got, err := s.ModelByCode(ctx, "video-x"); err != nil || got.ID != "m1" {
		t.Fatalf("by code = %+v err=%v", got, err)
	}
	if got, err := s.ModelByLegacyID(ctx, "legacy-video"); err != nil || got.ID != "m1" {
		t.Fatalf("by legacy = %+v err=%v", got, err)
	}
	route, err := s.SaveRoute(ctx, api.Route{ID: "rt1", LogicalModelRevisionID: rev2.ID, ChannelModelID: "cm1", Enabled: true, Priority: 5, Weight: 100, CreatedAt: now, UpdatedAt: now})
	if err != nil {
		t.Fatalf("save route: %v", err)
	}
	if route.ID != "rt1" {
		t.Fatalf("route = %+v", route)
	}
	cands, err := s.Candidates(ctx, "m1")
	if err != nil || len(cands) != 1 || cands[0].ChannelID != "ch1" || !cands[0].ChannelEnabled || !cands[0].ChannelModelEnabled {
		t.Fatalf("candidates = %+v err=%v", cands, err)
	}
	group, err := s.SaveGroup(ctx, api.UserGroup{ID: "g1", Code: "vip", Name: "VIP", RatioBasisPoints: 15000,
		PointsPerUSD: 7_000_000, PointsPerCNY: 1_000_000, AllChannels: false, ModelOverridesJSON: "[]", CreatedAt: now, UpdatedAt: now})
	if err != nil {
		t.Fatalf("save group: %v", err)
	}
	if err := s.ReplaceGroupChannels(ctx, group.ID, []string{"ch1", "ch1", "ch2"}, now); err != nil {
		t.Fatal(err)
	}
	channels, err := s.GroupChannels(ctx, group.ID)
	if err != nil || len(channels) != 2 || channels[0] != "ch1" || channels[1] != "ch2" {
		t.Fatalf("group channels = %v err=%v", channels, err)
	}
	if err := s.DeleteGroup(ctx, group.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Group(ctx, "vip"); !errors.Is(err, api.ErrGroupNotFound) {
		t.Fatalf("deleted group = %v", err)
	}
}

func TestStore_PartialUniqueIndexesAndAttemptReplay(t *testing.T) {
	ctx := context.Background()
	db := openSQLite(t)
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	s, _ := New(Deps{DB: db, Dialect: SQLite})
	model := api.LogicalModel{ID: "m1", Code: "same", Name: "M", Capability: "image", Enabled: true, LegacyModelIDsJSON: "[]", CreatedAt: now, UpdatedAt: now}
	if _, err := s.SaveModel(ctx, model); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO logical_models (id, code, created_at, updated_at) VALUES ('dup','same',?,?)`, ts(now), ts(now)); err == nil {
		t.Fatal("duplicate active logical_models.code was accepted")
	}
	if err := s.ArchiveModel(ctx, "m1", now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	model.ID, model.CreatedAt, model.UpdatedAt = "m2", now.Add(2*time.Second), now.Add(2*time.Second)
	if _, err := s.SaveModel(ctx, model); err != nil {
		t.Fatalf("recreate archived code: %v", err)
	}
	rev, _ := s.PublishRevision(ctx, "m2", `{}`, `{}`, "admin", now)
	sku := api.PriceSKU{ID: "s1", LogicalModelRevisionID: rev.ID, Code: "base", Name: "Base", SelectorJSON: "{}", CreatedAt: now, UpdatedAt: now}
	saved, err := s.SavePriceSKU(ctx, sku)
	if err != nil {
		t.Fatal(err)
	}
	sku.ID, sku.UnitPriceMicrocredits = "s-new", 55
	again, err := s.SavePriceSKU(ctx, sku)
	if err != nil || again.ID != saved.ID || again.Version != 2 || again.UnitPriceMicrocredits != 55 {
		t.Fatalf("sku upsert = %+v err=%v", again, err)
	}
	if err := s.DeletePriceSKU(ctx, saved.ID, now); err != nil {
		t.Fatal(err)
	}
	sku.ID, sku.CreatedAt, sku.UpdatedAt = "s2", now, now
	if _, err := s.SavePriceSKU(ctx, sku); err != nil {
		t.Fatalf("recreate soft-deleted SKU: %v", err)
	}
	attempt := api.RouteAttempt{ID: "a1", TaskID: "t1", RouteRun: 0, AttemptNumber: 1, Status: "selected", DispatchState: api.DispatchNotSent, StartedAt: now}
	first, err := s.InsertAttempt(ctx, attempt)
	if err != nil {
		t.Fatal(err)
	}
	attempt.ID, attempt.ProviderRequestID = "a-other", "ignored"
	replayed, err := s.InsertAttempt(ctx, attempt)
	if err != nil || replayed.ID != first.ID || replayed.ProviderRequestID != "" {
		t.Fatalf("attempt replay = %+v err=%v", replayed, err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO route_attempts (id, task_id, route_run, attempt_number, started_at) VALUES ('dup','t1',0,1,?)`, ts(now)); err == nil {
		t.Fatal("duplicate (task_id, route_run, attempt_number) was accepted")
	}
	claimed := first
	claimed.DispatchState, claimed.Status = api.DispatchSubmissionUnknown, "dispatching"
	if err := s.UpdateAttempt(ctx, claimed, api.DispatchNotSent); err != nil {
		t.Fatalf("first dispatch claim: %v", err)
	}
	stale := first
	stale.DispatchState, stale.Status, stale.ProviderRequestID = api.DispatchAccepted, "accepted", "stale-provider-id"
	err = s.UpdateAttempt(ctx, stale, api.DispatchNotSent)
	if !errors.Is(err, api.ErrConflict) || !errors.Is(err, api.ErrRouteDispatchUncertain) {
		t.Fatalf("stale optimistic update = %v, want conflict + uncertain", err)
	}
	after, err := s.AttemptByID(ctx, first.ID)
	if err != nil || after.DispatchState != api.DispatchSubmissionUnknown || after.ProviderRequestID != "" {
		t.Fatalf("stale worker overwrote attempt: %+v err=%v", after, err)
	}
}

func TestStore_RebindsPostgresPlaceholders(t *testing.T) {
	s, _ := New(Deps{DB: openSQLite(t), Dialect: Postgres})
	if got := s.rebind("SELECT * FROM x WHERE a=? AND b=?"); got != "SELECT * FROM x WHERE a=$1 AND b=$2" {
		t.Fatalf("rebind = %q", got)
	}
}
