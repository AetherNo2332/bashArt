//go:build pg_live

package assembly_test

// PostgreSQL live proof for the S2 Batch 2A building blocks: the 00015..00017
// migrations applied twice through the real runner, the three real stores over
// their neutral tx.DB adapters (partial unique indexes, revision publishing,
// group/attempt journal, generation profile upsert) and two trigger-injected
// rollbacks inside channeladmin.DeleteChannel and
// logicalmodel.PublishRevision. Run with the dedicated test database; the test
// resets the public schema first.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	channeladminapi "bashart/backend/capability/channeladmin/api"
	channeladminstore "bashart/backend/capability/channeladmin/store"
	generationapi "bashart/backend/capability/generation/api"
	generationstore "bashart/backend/capability/generation/store"
	logicalmodelapi "bashart/backend/capability/logicalmodel/api"
	logicalmodelstore "bashart/backend/capability/logicalmodel/store"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
)

func s2aPGCount(t *testing.T, db *sql.DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatalf("count %q: %v", query, err)
	}
	return n
}

func s2aPGDropTrigger(t *testing.T, db *sql.DB, trigger, function string) {
	t.Helper()
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `DROP TRIGGER IF EXISTS `+trigger+` ON `+stateTableForTrigger(trigger)); err != nil {
		t.Fatalf("drop trigger %s: %v", trigger, err)
	}
	if _, err := db.ExecContext(ctx, `DROP FUNCTION IF EXISTS `+function+`()`); err != nil {
		t.Fatalf("drop function %s: %v", function, err)
	}
}

// stateTableForTrigger names the table a test trigger is attached to. Keeping
// the mapping explicit avoids interpolating arbitrary names from callers.
func stateTableForTrigger(trigger string) string {
	switch trigger {
	case "s2a_pg_channel_models_fail":
		return "channel_models"
	case "s2a_pg_logical_model_revisions_fail":
		return "logical_model_revisions"
	}
	return "model_channels"
}

func TestPG_Live_S2AStores(t *testing.T) {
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
		t.Fatalf("apply migrations (postgres): %v", err)
	}
	if err := migrations.ApplyDialect(ctx, db, "postgres"); err != nil {
		t.Fatalf("apply migrations second time: %v", err)
	}
	all, err := migrations.All()
	if err != nil {
		t.Fatalf("list migrations: %v", err)
	}
	if got := s2aPGCount(t, db, `SELECT COUNT(*) FROM schema_migrations`); got != len(all) {
		t.Fatalf("schema_migrations rows = %d, want %d", got, len(all))
	}
	if got := s2aPGCount(t, db, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='public' AND table_name IN
		('model_channels','channel_models','channel_model_price_tiers','api_call_logs',
		 'logical_models','logical_model_revisions','logical_model_routes','logical_model_price_skus',
		 'route_attempts','user_groups','user_group_channels','generation_capability_cache')`); got != 12 {
		t.Fatalf("S2A tables = %d, want 12", got)
	}

	handle, err := sqldb.Open(db, "postgres")
	if err != nil {
		t.Fatalf("sqldb handle: %v", err)
	}
	chStore, err := channeladminstore.New(channeladminstore.Deps{DB: handle})
	if err != nil {
		t.Fatalf("new channeladmin store: %v", err)
	}
	lgStore, err := logicalmodelstore.New(logicalmodelstore.Deps{DB: handle})
	if err != nil {
		t.Fatalf("new logicalmodel store: %v", err)
	}
	genStore, err := generationstore.New(generationstore.Deps{DB: handle})
	if err != nil {
		t.Fatalf("new generation store: %v", err)
	}
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

	// --- channeladmin: real CRUD, protected credentials, partial unique indexes ---
	channel, err := chStore.CreateChannel(ctx, channeladminapi.ChannelWrite{
		ID: "pg-ch1", Scope: channeladminapi.ScopeSystem, Enabled: true, Name: "PG Primary",
		BaseURL: "https://api.example.com", APIKey: "sk-pg", SecretKey: "secret-pg",
		Headers: map[string]string{"Authorization": "Bearer pg"}, Models: []string{}, RetiredModels: []string{},
		CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("create channel: %v", err)
	}
	if channel.ID != "pg-ch1" || channel.Name != "PG Primary" || channel.Scope != channeladminapi.ScopeSystem {
		t.Fatalf("channel = %+v", channel)
	}
	creds, err := chStore.Credentials(ctx, "pg-ch1")
	if err != nil || creds.APIKey != "sk-pg" || creds.SecretKey != "secret-pg" || len(creds.Headers) == 0 {
		t.Fatalf("credentials = %+v err=%v", creds, err)
	}
	model, err := chStore.SaveChannelModel(ctx, channeladminapi.ChannelModel{
		ID: "pg-cm1", ChannelID: "pg-ch1", ModelKey: "video-1", Capability: "video",
		Protocol: "acme", Enabled: true, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil || model.ID != "pg-cm1" {
		t.Fatalf("save channel model = %+v err=%v", model, err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO channel_models (id, channel_id, model_key, created_at, updated_at) VALUES ('pg-dup','pg-ch1','video-1',$1,$2)`,
		now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano)); err == nil {
		t.Fatal("duplicate active (channel_id, model_key) was accepted on PG")
	}
	tier, err := chStore.SavePriceTier(ctx, channeladminapi.PriceTier{
		ID: "pg-t1", ChannelModelID: "pg-cm1", SelectorKey: `{"resolution":"1080p"}`,
		Selector: channeladminapi.PriceTierSelector{Resolution: "1080p"}, Resolution: "1080p", Enabled: true,
		PriceConfigured: true, BillingMode: "per_second", UnitPriceMicrocredits: 120,
		PriceVersion: 1, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil || tier.ID != "pg-t1" {
		t.Fatalf("save price tier = %+v err=%v", tier, err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO channel_model_price_tiers (id, channel_model_id, selector_key, created_at, updated_at) VALUES ('pg-dupt','pg-cm1','{"resolution":"1080p"}',$1,$2)`,
		now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano)); err == nil {
		t.Fatal("duplicate active (channel_model_id, selector_key) was accepted on PG")
	}
	if err := chStore.InsertCallLog(ctx, channeladminapi.ApiCallLog{ID: "pg-log1", Status: "ok", CreatedAt: now}); err != nil {
		t.Fatalf("insert call log: %v", err)
	}

	// --- channeladmin.DeleteChannel rollback: a trigger aborts the second
	// statement, so the tier update from the first statement must roll back too.
	rbChannel, err := chStore.CreateChannel(ctx, channeladminapi.ChannelWrite{
		ID: "pg-ch-rb", Scope: channeladminapi.ScopeSystem, Enabled: true, Name: "PG Rollback",
		BaseURL: "https://api.example.com", Models: []string{}, RetiredModels: []string{},
		CreatedAt: now, UpdatedAt: now,
	})
	if err != nil || rbChannel.ID != "pg-ch-rb" {
		t.Fatalf("create rollback channel = %+v err=%v", rbChannel, err)
	}
	if _, err := chStore.SaveChannelModel(ctx, channeladminapi.ChannelModel{
		ID: "pg-cm-rb", ChannelID: "pg-ch-rb", ModelKey: "video-rb", Capability: "video",
		Protocol: "acme", Enabled: true, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("save rollback model: %v", err)
	}
	if _, err := chStore.SavePriceTier(ctx, channeladminapi.PriceTier{
		ID: "pg-t-rb", ChannelModelID: "pg-cm-rb", SelectorKey: `{"resolution":"720p"}`,
		Selector: channeladminapi.PriceTierSelector{Resolution: "720p"}, Resolution: "720p", Enabled: true,
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("save rollback tier: %v", err)
	}
	if _, err := db.ExecContext(ctx, `CREATE OR REPLACE FUNCTION s2a_pg_fail() RETURNS trigger AS $$
BEGIN RAISE EXCEPTION 's2a-pg-trigger-fail'; END; $$ LANGUAGE plpgsql`); err != nil {
		t.Fatalf("create fail function: %v", err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER s2a_pg_channel_models_fail BEFORE UPDATE ON channel_models
		FOR EACH ROW EXECUTE FUNCTION s2a_pg_fail()`); err != nil {
		t.Fatalf("create channel_models fail trigger: %v", err)
	}
	if err := chStore.DeleteChannel(ctx, "pg-ch-rb", now.Add(time.Second)); err == nil {
		t.Fatal("DeleteChannel succeeded although the channel_models UPDATE trigger raised")
	}
	s2aPGDropTrigger(t, db, "s2a_pg_channel_models_fail", "s2a_pg_fail")
	if _, err := chStore.Channel(ctx, "pg-ch-rb"); err != nil {
		t.Fatalf("channel rolled back into a missing state: %v", err)
	}
	if got, err := chStore.PriceTier(ctx, "pg-t-rb"); err != nil || got.ID != "pg-t-rb" {
		t.Fatalf("tier update was not rolled back: %+v err=%v", got, err)
	}
	if err := chStore.DeleteChannel(ctx, "pg-ch-rb", now.Add(2*time.Second)); err != nil {
		t.Fatalf("DeleteChannel after trigger removed: %v", err)
	}
	if _, err := chStore.Channel(ctx, "pg-ch-rb"); !errors.Is(err, channeladminapi.ErrNotFound) {
		t.Fatalf("deleted channel = %v, want ErrNotFound", err)
	}

	// --- logicalmodel: immutable revisions, routes/candidates, groups, attempts ---
	lm, err := lgStore.SaveModel(ctx, logicalmodelapi.LogicalModel{
		ID: "pg-lm1", Code: "pg-video", Name: "PG Video", Capability: "video", Enabled: true,
		LegacyModelIDs: []string{"legacy-pg"}, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil || lm.ID != "pg-lm1" {
		t.Fatalf("save logical model = %+v err=%v", lm, err)
	}
	rev1, err := lgStore.PublishRevision(ctx, "pg-lm1", json.RawMessage(`{"capability":"video","operations":["text_to_video"]}`), json.RawMessage(`{}`), "admin", now)
	if err != nil {
		t.Fatalf("publish revision 1: %v", err)
	}
	rev2, err := lgStore.PublishRevision(ctx, "pg-lm1", json.RawMessage(`{"capability":"video","operations":["reference_to_video"]}`), json.RawMessage(`{}`), "admin", now.Add(time.Second))
	if err != nil || rev2.Version != 2 || rev1.ID == rev2.ID {
		t.Fatalf("publish revision 2 = %+v err=%v", rev2, err)
	}
	old, err := lgStore.Revision(ctx, rev1.ID)
	if err != nil || string(old.CapabilitySpec) != string(rev1.CapabilitySpec) {
		t.Fatalf("old revision was rewritten: %+v err=%v", old, err)
	}
	active, err := lgStore.Model(ctx, "pg-lm1")
	if err != nil || active.RevisionSequence != 2 || active.ActiveRevisionID != rev2.ID {
		t.Fatalf("active pointer = %+v err=%v", active, err)
	}
	if got, err := lgStore.ModelByCode(ctx, "pg-video"); err != nil || got.ID != "pg-lm1" {
		t.Fatalf("by code = %+v err=%v", got, err)
	}
	if got, err := lgStore.ModelByLegacyID(ctx, "legacy-pg"); err != nil || got.ID != "pg-lm1" {
		t.Fatalf("by legacy = %+v err=%v", got, err)
	}
	if _, err := lgStore.SaveRoute(ctx, logicalmodelapi.Route{
		ID: "pg-rt1", LogicalModelRevisionID: rev2.ID, ChannelModelID: "pg-cm1",
		Enabled: true, Priority: 5, Weight: 100, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("save route: %v", err)
	}
	cands, err := lgStore.Candidates(ctx, "pg-lm1")
	// The store returns the logicalmodel-owned route rows only; channel facts
	// are attached by routing through the ChannelDirectory port.
	if err != nil || len(cands) != 1 || cands[0].ChannelModelID != "pg-cm1" || cands[0].Route.ID != "pg-rt1" ||
		cands[0].Revision.ID != rev2.ID || cands[0].ChannelID != "" {
		t.Fatalf("raw candidates = %+v err=%v", cands, err)
	}
	savedSKU, err := lgStore.SavePriceSKU(ctx, logicalmodelapi.PriceSKU{
		ID: "pg-s1", LogicalModelRevisionID: rev2.ID, Code: "base", Name: "Base",
		Selector: json.RawMessage(`{}`), CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("save price sku: %v", err)
	}
	sku := savedSKU
	sku.ID, sku.UnitPriceMicrocredits = "pg-s1-new", 55
	skuAgain, err := lgStore.SavePriceSKU(ctx, sku)
	if err != nil || skuAgain.ID != savedSKU.ID || skuAgain.Version != 2 || skuAgain.UnitPriceMicrocredits != 55 {
		t.Fatalf("sku upsert = %+v err=%v", skuAgain, err)
	}
	group, err := lgStore.SaveGroup(ctx, logicalmodelapi.UserGroup{
		ID: "pg-g1", Code: "vip", Name: "VIP", RatioBasisPoints: 15000,
		PointsPerUSD: 7_000_000, PointsPerCNY: 1_000_000, AllChannels: false,
		ModelOverrides: []logicalmodelapi.GroupOverride{}, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil || group.ID != "pg-g1" {
		t.Fatalf("save group = %+v err=%v", group, err)
	}
	if err := lgStore.ReplaceGroupChannels(ctx, group.ID, []string{"pg-ch1", "pg-ch1", "pg-ch2"}, now); err != nil {
		t.Fatalf("replace group channels: %v", err)
	}
	channels, err := lgStore.GroupChannels(ctx, group.ID)
	if err != nil || len(channels) != 2 || channels[0] != "pg-ch1" || channels[1] != "pg-ch2" {
		t.Fatalf("group channels = %v err=%v", channels, err)
	}
	attempt := logicalmodelapi.RouteAttempt{
		ID: "pg-a1", TaskID: "pg-task1", RouteRun: 0, AttemptNumber: 1,
		Status: "selected", DispatchState: logicalmodelapi.DispatchNotSent, StartedAt: now,
	}
	first, err := lgStore.InsertAttempt(ctx, attempt)
	if err != nil {
		t.Fatalf("insert attempt: %v", err)
	}
	attempt.ID, attempt.ProviderRequestID = "pg-a-other", "ignored"
	replayed, err := lgStore.InsertAttempt(ctx, attempt)
	if err != nil || replayed.ID != first.ID || replayed.ProviderRequestID != "" {
		t.Fatalf("attempt replay = %+v err=%v", replayed, err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO route_attempts (id, task_id, route_run, attempt_number, started_at) VALUES ('pg-dupa','pg-task1',0,1,$1)`, now.Format(time.RFC3339Nano)); err == nil {
		t.Fatal("duplicate (task_id, route_run, attempt_number) was accepted on PG")
	}
	claimed := first
	claimed.DispatchState, claimed.Status = logicalmodelapi.DispatchSubmissionUnknown, "dispatching"
	if err := lgStore.UpdateAttempt(ctx, claimed, logicalmodelapi.DispatchNotSent); err != nil {
		t.Fatalf("first dispatch claim: %v", err)
	}
	stale := first
	stale.DispatchState, stale.Status, stale.ProviderRequestID = logicalmodelapi.DispatchAccepted, "accepted", "stale-provider-id"
	if err := lgStore.UpdateAttempt(ctx, stale, logicalmodelapi.DispatchNotSent); !errors.Is(err, logicalmodelapi.ErrConflict) || !errors.Is(err, logicalmodelapi.ErrRouteDispatchUncertain) {
		t.Fatalf("stale update = %v, want ErrConflict + ErrRouteDispatchUncertain", err)
	}
	if after, err := lgStore.AttemptByID(ctx, first.ID); err != nil || after.DispatchState != logicalmodelapi.DispatchSubmissionUnknown || after.ProviderRequestID != "" {
		t.Fatalf("stale worker overwrote attempt: %+v err=%v", after, err)
	}

	// --- logicalmodel.PublishRevision rollback: a failed revision INSERT must
	// leave the active pointer and revision_sequence untouched.
	revisionCountBefore := s2aPGCount(t, db, `SELECT COUNT(*) FROM logical_model_revisions WHERE logical_model_id = 'pg-lm1'`)
	if _, err := db.ExecContext(ctx, `CREATE OR REPLACE FUNCTION s2a_pg_fail() RETURNS trigger AS $$
BEGIN RAISE EXCEPTION 's2a-pg-trigger-fail'; END; $$ LANGUAGE plpgsql`); err != nil {
		t.Fatalf("recreate fail function: %v", err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER s2a_pg_logical_model_revisions_fail BEFORE INSERT ON logical_model_revisions
		FOR EACH ROW EXECUTE FUNCTION s2a_pg_fail()`); err != nil {
		t.Fatalf("create logical revisions fail trigger: %v", err)
	}
	if _, err := lgStore.PublishRevision(ctx, "pg-lm1", json.RawMessage(`{"capability":"video"}`), json.RawMessage(`{}`), "admin", now.Add(2*time.Second)); err == nil {
		t.Fatal("PublishRevision succeeded although the revision INSERT trigger raised")
	}
	s2aPGDropTrigger(t, db, "s2a_pg_logical_model_revisions_fail", "s2a_pg_fail")
	if got := s2aPGCount(t, db, `SELECT COUNT(*) FROM logical_model_revisions WHERE logical_model_id = 'pg-lm1'`); got != revisionCountBefore {
		t.Fatalf("revision rows after rollback = %d, want %d", got, revisionCountBefore)
	}
	if after, err := lgStore.Model(ctx, "pg-lm1"); err != nil || after.RevisionSequence != 2 || after.ActiveRevisionID != rev2.ID {
		t.Fatalf("active pointer after failed publish = %+v err=%v", after, err)
	}

	if err := lgStore.DeleteGroup(ctx, group.ID); err != nil {
		t.Fatalf("delete group: %v", err)
	}
	if _, err := lgStore.Group(ctx, "vip"); !errors.Is(err, logicalmodelapi.ErrGroupNotFound) {
		t.Fatalf("deleted group = %v, want ErrGroupNotFound", err)
	}

	// --- generation: immutable cache projection upsert (ON CONFLICT) ---
	if err := genStore.Put(ctx, generationapi.CachedProfile{ID: "pg-p1", Capability: "video", CapabilityVersion: 1, Spec: generationapi.CapabilitySpec{Capability: "video", Operations: []string{"text_to_video"}}, CreatedAt: now}); err != nil {
		t.Fatalf("put profile 1: %v", err)
	}
	if err := genStore.Put(ctx, generationapi.CachedProfile{ID: "pg-p2", Capability: "video", CapabilityVersion: 2, Spec: generationapi.CapabilitySpec{Capability: "video", Operations: []string{"image_to_video"}}, CreatedAt: now.Add(time.Second)}); err != nil {
		t.Fatalf("put profile 2: %v", err)
	}
	if got, err := genStore.Get(ctx, "video", 1); err != nil || got.ID != "pg-p1" {
		t.Fatalf("get profile = %+v err=%v", got, err)
	}
	if latest, err := genStore.Latest(ctx, "video"); err != nil || latest.ID != "pg-p2" || latest.CapabilityVersion != 2 {
		t.Fatalf("latest profile = %+v err=%v", latest, err)
	}
	if _, err := genStore.Get(ctx, "image", 1); !errors.Is(err, generationapi.ErrCacheMiss) {
		t.Fatalf("missing profile = %v, want ErrCacheMiss", err)
	}
	if err := genStore.Put(ctx, generationapi.CachedProfile{ID: "pg-p1-new", Capability: "video", CapabilityVersion: 1, Spec: generationapi.CapabilitySpec{Capability: "video", Operations: []string{"reference_to_video"}}, CreatedAt: now.Add(2 * time.Second)}); err != nil {
		t.Fatalf("upsert profile: %v", err)
	}
	if got := s2aPGCount(t, db, `SELECT COUNT(*) FROM generation_capability_cache WHERE capability='video' AND capability_version=1`); got != 1 {
		t.Fatalf("cache rows for one version = %d, want 1", got)
	}
	if got, _ := genStore.Get(ctx, "video", 1); len(got.Spec.Operations) != 1 || got.Spec.Operations[0] != "reference_to_video" {
		t.Fatalf("profile upsert did not update projection: %+v", got)
	}

	t.Logf("PG_LIVE_S2A_OK migrations=%d tables=12 channeladmin/logicalmodel/generation stores + two trigger rollbacks + partial unique indexes", len(all))
}
