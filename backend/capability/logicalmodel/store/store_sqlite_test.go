package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"bashart/backend/capability/logicalmodel/api"
	"bashart/backend/foundation/sqldb"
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

func newStore(t *testing.T, db *sql.DB) *S {
	t.Helper()
	handle, err := sqldb.Open(db, "sqlite")
	if err != nil {
		t.Fatalf("sqldb open: %v", err)
	}
	s, err := New(Deps{DB: handle})
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	return s
}

// TestStore_ModelByLegacyIDPropagatesMalformedJSON plants a row whose
// legacy_model_ids_json column holds invalid JSON directly (bypassing the typed
// write path), proving the read path fails closed instead of silently dropping it.
func TestStore_ModelByLegacyIDPropagatesMalformedJSON(t *testing.T) {
	ctx := context.Background()
	db := openSQLite(t)
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	s := newStore(t, db)
	if _, err := db.ExecContext(ctx, `INSERT INTO logical_models
		(id, code, name, capability, enabled, legacy_model_ids_json, created_at, updated_at)
		VALUES ('m-bad','a-bad','Bad','video',1,?, ?, ?)`, `["legacy-bad",`, ts(now), ts(now)); err != nil {
		t.Fatalf("plant bad row: %v", err)
	}
	if _, err := s.ModelByLegacyID(ctx, "legacy-bad"); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("malformed legacy JSON = %v, want ErrInvalid", err)
	}
}

func TestStore_RevisionPublishRouteJoinAndGroup(t *testing.T) {
	ctx := context.Background()
	db := openSQLite(t)
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	s := newStore(t, db)
	model, err := s.SaveModel(ctx, api.LogicalModel{ID: "m1", Code: "video-x", Name: "Video X", Capability: "video",
		Enabled: true, LegacyModelIDs: []string{"legacy-video"}, CreatedAt: now, UpdatedAt: now})
	if err != nil {
		t.Fatalf("save model: %v", err)
	}
	if model.ID != "m1" || model.CreatedAt.IsZero() {
		t.Fatalf("model = %+v", model)
	}
	rev1, err := s.PublishRevision(ctx, "m1", json.RawMessage(`{"capability":"video","operations":["text_to_video"]}`), json.RawMessage(`{}`), "admin", now)
	if err != nil {
		t.Fatalf("publish 1: %v", err)
	}
	rev2, err := s.PublishRevision(ctx, "m1", json.RawMessage(`{"capability":"video","operations":["reference_to_video"]}`), json.RawMessage(`{}`), "admin", now.Add(time.Second))
	if err != nil || rev2.Version != 2 || rev1.ID == rev2.ID {
		t.Fatalf("publish 2 = %+v err=%v", rev2, err)
	}
	old, _ := s.Revision(ctx, rev1.ID)
	if !bytes.Equal(old.CapabilitySpec, rev1.CapabilitySpec) {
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
	if err != nil || len(cands) != 1 || cands[0].ChannelModelID != "cm1" || cands[0].Route.ID != "rt1" ||
		cands[0].Revision.ID != rev2.ID || cands[0].ChannelID != "" || cands[0].ChannelEnabled || cands[0].ChannelModelEnabled {
		t.Fatalf("raw candidates = %+v err=%v", cands, err)
	}
	group, err := s.SaveGroup(ctx, api.UserGroup{ID: "g1", Code: "vip", Name: "VIP", RatioBasisPoints: 15000,
		PointsPerUSD: 7_000_000, PointsPerCNY: 1_000_000, AllChannels: false, ModelOverrides: []api.GroupOverride{}, CreatedAt: now, UpdatedAt: now})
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
	s := newStore(t, db)
	model := api.LogicalModel{ID: "m1", Code: "same", Name: "M", Capability: "image", Enabled: true, LegacyModelIDs: []string{}, CreatedAt: now, UpdatedAt: now}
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
	rev, _ := s.PublishRevision(ctx, "m2", json.RawMessage(`{}`), json.RawMessage(`{}`), "admin", now)
	sku := api.PriceSKU{ID: "s1", LogicalModelRevisionID: rev.ID, Code: "base", Name: "Base", Selector: json.RawMessage(`{}`), CreatedAt: now, UpdatedAt: now}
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

func TestStore_PublishRevisionRollsBackOnUpdateFailure(t *testing.T) {
	ctx := context.Background()
	db := openSQLite(t)
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	s := newStore(t, db)
	model := api.LogicalModel{ID: "m1", Code: "video-x", Name: "Video X", Capability: "video",
		Enabled: true, LegacyModelIDs: []string{}, CreatedAt: now, UpdatedAt: now}
	if _, err := s.SaveModel(ctx, model); err != nil {
		t.Fatal(err)
	}
	rev, err := s.PublishRevision(ctx, "m1", json.RawMessage(`{}`), json.RawMessage(`{}`), "admin", now)
	if err != nil {
		t.Fatalf("seed publish: %v", err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER fail_logical_model_update BEFORE UPDATE ON logical_models
		BEGIN SELECT RAISE(ABORT, 'injected update failure'); END`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}
	if _, err := s.PublishRevision(ctx, "m1", json.RawMessage(`{}`), json.RawMessage(`{}`), "admin", now.Add(time.Second)); err == nil {
		t.Fatal("publish succeeded despite injected update failure")
	}
	active, err := s.Model(ctx, "m1")
	if err != nil {
		t.Fatal(err)
	}
	if active.RevisionSequence != rev.Version || active.ActiveRevisionID != rev.ID {
		t.Fatalf("pointer advanced after rollback: %+v", active)
	}
	rows, err := s.query(ctx, `SELECT id FROM logical_model_revisions WHERE logical_model_id=?`, "m1")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		count++
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("revision rows = %d after rollback, want 1", count)
	}
	if _, err := s.PublishRevision(ctx, "missing", json.RawMessage(`{}`), json.RawMessage(`{}`), "admin", now); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing model publish = %v, want ErrNotFound", err)
	}
}

func TestStore_GroupTransactionsRollBackOnFailure(t *testing.T) {
	ctx := context.Background()
	db := openSQLite(t)
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	s := newStore(t, db)
	group, err := s.SaveGroup(ctx, api.UserGroup{ID: "g1", Code: "vip", Name: "VIP", RatioBasisPoints: 15000,
		PointsPerUSD: 7_000_000, PointsPerCNY: 1_000_000, ModelOverrides: []api.GroupOverride{}, CreatedAt: now, UpdatedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ReplaceGroupChannels(ctx, group.ID, []string{"ch1"}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO user_group_channels (group_id, channel_id, created_at) VALUES ('ghost','ch1',?)`, ts(now)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER fail_group_channel_insert BEFORE INSERT ON user_group_channels
		BEGIN SELECT RAISE(ABORT, 'injected insert failure'); END`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}
	if err := s.ReplaceGroupChannels(ctx, group.ID, []string{"ch2"}, now); err == nil {
		t.Fatal("replace succeeded despite injected insert failure")
	}
	grants, err := s.GroupChannels(ctx, group.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(grants) != 1 || grants[0] != "ch1" {
		t.Fatalf("grants after rolled-back replace = %v, want [ch1]", grants)
	}
	if err := s.DeleteGroup(ctx, "ghost"); !errors.Is(err, api.ErrGroupNotFound) {
		t.Fatalf("delete missing group = %v, want ErrGroupNotFound", err)
	}
	remaining, err := s.GroupChannels(ctx, "ghost")
	if err != nil {
		t.Fatal(err)
	}
	if len(remaining) != 1 || remaining[0] != "ch1" {
		t.Fatalf("grants after rolled-back delete = %v, want [ch1]", remaining)
	}
}

func TestStore_RevisionsByIDsBatchRead(t *testing.T) {
	ctx := context.Background()
	db := openSQLite(t)
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	s := newStore(t, db)
	model := api.LogicalModel{ID: "m1", Code: "video-x", Name: "Video X", Capability: "video",
		Enabled: true, LegacyModelIDs: []string{}, CreatedAt: now, UpdatedAt: now}
	if _, err := s.SaveModel(ctx, model); err != nil {
		t.Fatal(err)
	}
	rev1, err := s.PublishRevision(ctx, "m1", json.RawMessage(`{"capability":"video"}`), json.RawMessage(`{}`), "admin", now)
	if err != nil {
		t.Fatal(err)
	}
	rev2, err := s.PublishRevision(ctx, "m1", json.RawMessage(`{"capability":"video","operations":["reference_to_video"]}`), json.RawMessage(`{}`), "admin", now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}

	byIDs, err := s.RevisionsByIDs(ctx, []string{rev1.ID, rev2.ID, "ghost"})
	if err != nil {
		t.Fatal(err)
	}
	if len(byIDs) != 2 {
		t.Fatalf("batch revisions = %d, want 2: %+v", len(byIDs), byIDs)
	}
	if !bytes.Equal(byIDs[rev1.ID].CapabilitySpec, rev1.CapabilitySpec) || byIDs[rev2.ID].Version != 2 {
		t.Fatalf("batch revisions = %+v", byIDs)
	}
	if _, ok := byIDs["ghost"]; ok {
		t.Fatal("missing id must stay absent from the batch map")
	}
	empty, err := s.RevisionsByIDs(ctx, nil)
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty batch = %+v err=%v", empty, err)
	}
}

func TestStore_ModelsByIDsBatchRead(t *testing.T) {
	ctx := context.Background()
	db := openSQLite(t)
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	s := newStore(t, db)
	first := api.LogicalModel{ID: "m1", Code: "video-x", Name: "Video X", Capability: "video",
		Enabled: true, LegacyModelIDs: []string{}, CreatedAt: now, UpdatedAt: now}
	second := api.LogicalModel{ID: "m2", Code: "image-y", Name: "Image Y", Capability: "image",
		Enabled: true, LegacyModelIDs: []string{}, CreatedAt: now, UpdatedAt: now}
	if _, err := s.SaveModel(ctx, first); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveModel(ctx, second); err != nil {
		t.Fatal(err)
	}
	if err := s.ArchiveModel(ctx, "m2", now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}

	byIDs, err := s.ModelsByIDs(ctx, []string{"m1", "m2", "ghost"})
	if err != nil {
		t.Fatal(err)
	}
	if len(byIDs) != 2 {
		t.Fatalf("batch models = %d, want 2: %+v", len(byIDs), byIDs)
	}
	seen := map[string]bool{}
	for _, model := range byIDs {
		seen[model.ID] = true
		if model.ID == "m2" && model.Name != "Image Y" {
			t.Fatalf("archived row projection lost name: %+v", model)
		}
	}
	if !seen["m1"] || !seen["m2"] || seen["ghost"] {
		t.Fatalf("batch ids = %v, want m1+m2 only", seen)
	}
	empty, err := s.ModelsByIDs(ctx, nil)
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty batch = %+v err=%v", empty, err)
	}
}
