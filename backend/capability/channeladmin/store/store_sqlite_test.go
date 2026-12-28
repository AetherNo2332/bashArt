package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"bashart/backend/capability/channeladmin/api"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"

	_ "modernc.org/sqlite"
)

func openSQLite(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "channeladmin.db"))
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

func TestStore_ChannelModelHealthAggregate(t *testing.T) {
	ctx := context.Background()
	db := openSQLite(t)
	s := newStore(t, db)
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	if _, err := s.CreateChannel(ctx, api.ChannelWrite{ID: "c1", Scope: api.ScopeSystem, Enabled: true, Name: "Primary", BaseURL: "https://a.example.com", APIKey: "k", Models: []string{}, RetiredModels: []string{}, Headers: map[string]string{}, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateChannel(ctx, api.ChannelWrite{ID: "c2", Scope: api.ScopeSystem, Enabled: true, Name: "Backup", BaseURL: "https://b.example.com", APIKey: "k", Models: []string{}, RetiredModels: []string{}, Headers: map[string]string{}, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	logs := []api.ApiCallLog{
		{ID: "m1", ChannelID: "c1", Model: "gpt-4o", Status: "succeeded", HTTPStatus: 200, LatencyMS: 100, CreatedAt: now},
		{ID: "m2", ChannelID: "c1", Model: "gpt-4o", Status: "succeeded", HTTPStatus: 200, LatencyMS: 200, CreatedAt: now.Add(-time.Hour)},
		{ID: "m3", ChannelID: "c1", Model: "gpt-4o", Status: "failed", HTTPStatus: 500, LatencyMS: 900, ErrorSummary: "boom", CreatedAt: now.Add(-2 * time.Hour)},
		{ID: "m4", ChannelID: "c1", Model: "gpt-4o", Status: "succeeded", HTTPStatus: 200, LatencyMS: 300, CreatedAt: now.Add(-3 * 24 * time.Hour)},
		{ID: "m5", ChannelID: "c2", Model: "gpt-4o", Status: "failed", HTTPStatus: 503, LatencyMS: 50, ErrorSummary: "down", CreatedAt: now.Add(-time.Hour)},
	}
	for _, log := range logs {
		if err := s.InsertCallLog(ctx, log); err != nil {
			t.Fatal(err)
		}
	}
	since24h := now.Add(-24 * time.Hour)
	since7d := now.Add(-7 * 24 * time.Hour)

	all, err := s.ChannelModelHealth(ctx, since24h, since7d, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 {
		t.Fatalf("all groups = %+v", all)
	}
	var primary *api.ChannelModelHealthSnapshot
	for i := range all {
		if all[i].ChannelID == "c1" && all[i].ModelKey == "gpt-4o" {
			primary = &all[i]
		}
	}
	if primary == nil || primary.ChannelName != "Primary" {
		t.Fatalf("primary group = %+v", primary)
	}
	if primary.Requests24h != 3 || primary.Succeeded24h != 2 || primary.Failed24h != 1 || primary.Requests7d != 4 {
		t.Fatalf("counts = %+v", primary)
	}
	if primary.SuccessRate24h == nil || *primary.SuccessRate24h != 2.0/3.0 {
		t.Fatalf("success rate 24h = %v", primary.SuccessRate24h)
	}
	if primary.SuccessRate7d == nil || *primary.SuccessRate7d != 0.75 {
		t.Fatalf("success rate 7d = %v", primary.SuccessRate7d)
	}
	// 24h latencies sorted [100,200,900]; ceil(0.95*3)-1 = 2 -> 900.
	if primary.P95LatencyMs24h != 900 {
		t.Fatalf("p95 = %d", primary.P95LatencyMs24h)
	}
	if len(primary.RecentResults) != 4 || !primary.RecentResults[0] || !primary.RecentResults[1] || primary.RecentResults[2] || !primary.RecentResults[3] {
		t.Fatalf("recent results = %v", primary.RecentResults)
	}
	if primary.LastErrorCode != "failed" || primary.LastFailedAt.IsZero() || primary.LastCalledAt.IsZero() {
		t.Fatalf("last error/failure/call = %q %v %v", primary.LastErrorCode, primary.LastFailedAt, primary.LastCalledAt)
	}

	filtered, err := s.ChannelModelHealth(ctx, since24h, since7d, "c2")
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered) != 1 || filtered[0].ChannelID != "c2" || filtered[0].Requests7d != 1 || filtered[0].Succeeded7d != 0 {
		t.Fatalf("filtered = %+v", filtered)
	}

	empty, err := s.ChannelModelHealth(ctx, since24h, since7d, "missing")
	if err != nil {
		t.Fatal(err)
	}
	if empty == nil || len(empty) != 0 {
		t.Fatalf("empty = %+v", empty)
	}
}

func TestStore_ChannelCRUDAndSecretIsolation(t *testing.T) {
	ctx := context.Background()
	db := openSQLite(t)
	s := newStore(t, db)
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	created, err := s.CreateChannel(ctx, api.ChannelWrite{
		ID: "c1", Scope: api.ScopeSystem, Enabled: true, Name: "Primary", BaseURL: "https://api.example.com",
		APIKey: "sk-live", SecretKey: "sign-secret", Headers: map[string]string{"Authorization": "Bearer x"},
		Models: []string{}, RetiredModels: []string{}, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.ID != "c1" || created.Name != "Primary" {
		t.Fatalf("display = %+v", created)
	}
	if created.Scope != api.ScopeSystem || !created.Enabled {
		t.Fatalf("scope/enabled lost: %+v", created)
	}
	creds, err := s.Credentials(ctx, "c1")
	if err != nil || creds.APIKey != "sk-live" || creds.SecretKey != "sign-secret" {
		t.Fatalf("credentials = %+v err=%v", creds, err)
	}
	// An admin update without secrets keeps the old protected values.
	updated, err := s.UpdateChannel(ctx, api.ChannelWrite{
		ID: "c1", Scope: api.ScopeSystem, Enabled: true, Name: "Renamed", BaseURL: "https://api.example.com",
		Models: []string{}, RetiredModels: []string{}, UpdatedAt: now.Add(time.Hour),
	})
	if err != nil || updated.Name != "Renamed" {
		t.Fatalf("update = %+v err=%v", updated, err)
	}
	creds, _ = s.Credentials(ctx, "c1")
	if creds.APIKey != "sk-live" || creds.SecretKey != "sign-secret" {
		t.Fatalf("update erased credentials: %+v", creds)
	}
	if _, err := s.UpdateConcurrencyLimit(ctx, "c1", 4, now); err != nil {
		t.Fatal(err)
	}
	got, err := s.Channel(ctx, "c1")
	if err != nil || got.ConcurrencyLimit != 4 {
		t.Fatalf("concurrency = %+v err=%v", got, err)
	}
	if _, err := s.CreateChannel(ctx, api.ChannelWrite{ID: "c2", Scope: "custom"}); !errors.Is(err, api.ErrScopeForbidden) {
		t.Fatalf("custom scope in store = %v", err)
	}
	if err := s.DeleteChannel(ctx, "c1", now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Channel(ctx, "c1"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("deleted channel = %v", err)
	}
}

func TestStore_ActivePartialUniqueIndexesAllowRecreateAfterSoftDelete(t *testing.T) {
	ctx := context.Background()
	db := openSQLite(t)
	s := newStore(t, db)
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	if _, err := s.CreateChannel(ctx, api.ChannelWrite{ID: "c1", Scope: api.ScopeSystem, Enabled: true, Name: "P", BaseURL: "https://api.example.com", APIKey: "k", Models: []string{}, RetiredModels: []string{}, Headers: map[string]string{}, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	model := api.ChannelModel{ID: "m1", ChannelID: "c1", ModelKey: "video-1", Capability: "video", Protocol: "acme", Enabled: true, CreatedAt: now, UpdatedAt: now}
	saved, err := s.SaveChannelModel(ctx, model)
	if err != nil {
		t.Fatal(err)
	}
	// Saving the same active business key updates instead of inserting.
	model.ID = "m-new"
	model.DisplayName = "Updated"
	again, err := s.SaveChannelModel(ctx, model)
	if err != nil || again.DisplayName != "Updated" {
		t.Fatalf("upsert = %+v err=%v", again, err)
	}
	if again.ID != saved.ID {
		t.Fatalf("upsert changed identity: %s -> %s", saved.ID, again.ID)
	}
	models, _ := s.ChannelModels(ctx, "c1", true)
	if len(models) != 1 {
		t.Fatalf("active models = %d", len(models))
	}
	// Direct duplicate active insert must hit the partial unique index.
	if _, err := db.ExecContext(ctx, `INSERT INTO channel_models (id, channel_id, model_key, created_at, updated_at) VALUES ('dup','c1','video-1',?,?)`, ts(now), ts(now)); err == nil {
		t.Fatal("duplicate active (channel_id, model_key) was accepted")
	}
	// Soft delete then recreate the same key succeeds.
	if err := s.DeleteChannelModel(ctx, saved.ID, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	model.ID = "m2"
	model.CreatedAt, model.UpdatedAt = now.Add(2*time.Hour), now.Add(2*time.Hour)
	if _, err := s.SaveChannelModel(ctx, model); err != nil {
		t.Fatalf("recreate after soft-delete: %v", err)
	}
	tier := api.PriceTier{ID: "t1", ChannelModelID: saved.ID, SelectorKey: `{"resolution":"1080p"}`, Selector: api.PriceTierSelector{}, Enabled: true, PriceVersion: 1, CreatedAt: now, UpdatedAt: now}
	savedTier, err := s.SavePriceTier(ctx, tier)
	if err != nil {
		t.Fatal(err)
	}
	tier.ID = "t-new"
	tier.UnitPriceMicrocredits = 99
	againTier, err := s.SavePriceTier(ctx, tier)
	if err != nil || againTier.ID != savedTier.ID || againTier.UnitPriceMicrocredits != 99 {
		t.Fatalf("tier upsert = %+v err=%v", againTier, err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO channel_model_price_tiers (id, channel_model_id, selector_key, created_at, updated_at) VALUES ('dupt',?,'{"resolution":"1080p"}',?,?)`, savedTier.ChannelModelID, ts(now), ts(now)); err == nil {
		t.Fatal("duplicate active (channel_model_id, selector_key) was accepted")
	}
}

// TestStore_PriceTierCostColumnsRoundTrip pins the five upstream-cost legs and
// cost_configured flag persisted by SavePriceTier. This locks the data fact that
// the cost columns are real persisted columns (not a projection): a tier saved
// with known cost reads the legs back, and a tier saved without cost defaults to
// unknown (false / zero) rather than free.
func TestStore_PriceTierCostColumnsRoundTrip(t *testing.T) {
	ctx := context.Background()
	db := openSQLite(t)
	s := newStore(t, db)
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	if _, err := s.CreateChannel(ctx, api.ChannelWrite{ID: "c1", Scope: api.ScopeSystem, Enabled: true, Name: "P", BaseURL: "https://api.example.com", APIKey: "k", Models: []string{}, RetiredModels: []string{}, Headers: map[string]string{}, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	model, err := s.SaveChannelModel(ctx, api.ChannelModel{ID: "m1", ChannelID: "c1", ModelKey: "video-1", Capability: "video", Protocol: "acme", Enabled: true, CreatedAt: now, UpdatedAt: now})
	if err != nil {
		t.Fatal(err)
	}

	known, err := s.SavePriceTier(ctx, api.PriceTier{
		ID: "t-cost", ChannelModelID: model.ID, SelectorKey: `{"resolution":"1080p"}`,
		Selector: api.PriceTierSelector{Resolution: "1080p"}, Enabled: true, PriceVersion: 1,
		CostConfigured:            true,
		CostUnitPriceMicrocredits: 500, CostInputTokenPriceMicrocredits: 11,
		CostOutputTokenPriceMicrocredits: 22, CostCachedTokenPriceMicrocredits: 33,
		CostCacheWriteTokenPriceMicrocredits: 44, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("save known-cost tier: %v", err)
	}
	got, err := s.PriceTier(ctx, known.ID)
	if err != nil {
		t.Fatalf("read known-cost tier: %v", err)
	}
	if !got.CostConfigured || got.CostUnitPriceMicrocredits != 500 || got.CostInputTokenPriceMicrocredits != 11 ||
		got.CostOutputTokenPriceMicrocredits != 22 || got.CostCachedTokenPriceMicrocredits != 33 ||
		got.CostCacheWriteTokenPriceMicrocredits != 44 {
		t.Fatalf("known cost roundtrip = %+v", got)
	}

	unknown, err := s.SavePriceTier(ctx, api.PriceTier{
		ID: "t-zero", ChannelModelID: model.ID, SelectorKey: `{"resolution":"720p"}`,
		Selector: api.PriceTierSelector{Resolution: "720p"}, Enabled: true, PriceVersion: 1,
		CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("save unknown-cost tier: %v", err)
	}
	got, err = s.PriceTier(ctx, unknown.ID)
	if err != nil {
		t.Fatalf("read unknown-cost tier: %v", err)
	}
	if got.CostConfigured || got.CostUnitPriceMicrocredits != 0 || got.CostInputTokenPriceMicrocredits != 0 ||
		got.CostOutputTokenPriceMicrocredits != 0 || got.CostCachedTokenPriceMicrocredits != 0 ||
		got.CostCacheWriteTokenPriceMicrocredits != 0 {
		t.Fatalf("unknown cost defaults = %+v", got)
	}
}

func TestStore_SnapshotHealthToggleAndReorder(t *testing.T) {
	ctx := context.Background()
	db := openSQLite(t)
	s := newStore(t, db)
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	if _, err := s.CreateChannel(ctx, api.ChannelWrite{ID: "c1", Scope: api.ScopeSystem, Enabled: true, Name: "Primary", BaseURL: "https://api.example.com", APIKey: "k", Models: []string{}, RetiredModels: []string{}, Headers: map[string]string{}, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateChannel(ctx, api.ChannelWrite{ID: "c2", Scope: api.ScopeSystem, Enabled: false, Name: "Backup", BaseURL: "https://backup.example.com", APIKey: "k", Models: []string{}, RetiredModels: []string{}, Headers: map[string]string{}, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	m1, err := s.SaveChannelModel(ctx, api.ChannelModel{ID: "m1", ChannelID: "c1", ModelKey: "video-1", Capability: "video", Protocol: "acme.video.v1", Enabled: true, CreatedAt: now, UpdatedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	m2, err := s.SaveChannelModel(ctx, api.ChannelModel{ID: "m2", ChannelID: "c1", ModelKey: "image-1", Capability: "image", Protocol: "acme.image.v1", Enabled: true, CreatedAt: now, UpdatedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.InsertCallLog(ctx, api.ApiCallLog{ID: "l1", ChannelID: "c1", Model: "video-1", Status: "ok", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := s.InsertCallLog(ctx, api.ApiCallLog{ID: "l2", ChannelID: "c1", Model: "image-1", Status: "failed", ErrorSummary: "boom", CreatedAt: now.Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}

	snapshot, err := s.ChannelModelSnapshot(ctx, true)
	if err != nil || len(snapshot) != 2 {
		t.Fatalf("snapshot = %+v err=%v", snapshot, err)
	}

	health, err := s.ChannelHealth(ctx, now.Add(-24*time.Hour), now.Add(-7*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	var primary, backup *api.ChannelHealthSnapshot
	for i := range health {
		switch health[i].ChannelID {
		case "c1":
			primary = &health[i]
		case "c2":
			backup = &health[i]
		}
	}
	if primary == nil || backup == nil {
		t.Fatalf("health = %+v", health)
	}
	if primary.Calls7d != 2 || primary.Success7d != 1 || primary.Failure7d != 1 || primary.LastFailureAt.IsZero() {
		t.Fatalf("primary health = %+v", primary)
	}
	if backup.Calls7d != 0 || backup.Failure7d != 0 {
		t.Fatalf("backup health = %+v", backup)
	}
	if len(primary.RecentFailures) != 1 || primary.RecentFailures[0].Summary != "boom" {
		t.Fatalf("recent failures = %+v", primary.RecentFailures)
	}

	// Disabled models are hidden from the enabled-only snapshot.
	disabled, err := s.ToggleChannelModelEnabled(ctx, m1.ID, false, now.Add(time.Hour))
	if err != nil || disabled.Enabled {
		t.Fatalf("toggle = %+v err=%v", disabled, err)
	}
	enabledOnly, err := s.ChannelModelSnapshot(ctx, false)
	if err != nil || len(enabledOnly) != 1 || enabledOnly[0].ChannelModelID != m2.ID {
		t.Fatalf("enabled-only snapshot = %+v err=%v", enabledOnly, err)
	}

	// A reordered id set must match the active model set exactly.
	if err := s.ReorderChannelModels(ctx, "c1", []string{m2.ID}, now.Add(2*time.Hour)); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("partial model reorder = %v", err)
	}
	if err := s.ReorderChannelModels(ctx, "c1", []string{m2.ID, m1.ID}, now.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	models, _ := s.ChannelModels(ctx, "c1", true)
	if models[0].ID != m2.ID || models[1].ID != m1.ID {
		t.Fatalf("reordered models = %+v", models)
	}
	if err := s.ReorderChannels(ctx, []string{"c2", "c1"}, now.Add(3*time.Hour)); err != nil {
		t.Fatal(err)
	}
	channels, _ := s.Channels(ctx, api.ScopeSystem, true)
	if channels[0].ID != "c2" || channels[1].ID != "c1" {
		t.Fatalf("reordered channels = %+v", channels)
	}
}

func TestStore_ChannelAndModelRevisionProgression(t *testing.T) {
	ctx := context.Background()
	db := openSQLite(t)
	s := newStore(t, db)
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)

	// 渠道：创建 revision=1，更新 / 启停 / 改并发各递增一次。
	created, err := s.CreateChannel(ctx, api.ChannelWrite{
		ID: "c1", Scope: api.ScopeSystem, Enabled: true, Name: "Primary", BaseURL: "https://api.example.com",
		APIKey: "sk-live", Models: []string{}, RetiredModels: []string{}, Headers: map[string]string{}, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.Revision != 1 {
		t.Fatalf("create revision = %d, want 1", created.Revision)
	}
	updated, err := s.UpdateChannel(ctx, api.ChannelWrite{
		ID: "c1", Scope: api.ScopeSystem, Enabled: true, Name: "Renamed", BaseURL: "https://api.example.com",
		Models: []string{}, RetiredModels: []string{}, UpdatedAt: now.Add(time.Hour),
	})
	if err != nil || updated.Revision != 2 {
		t.Fatalf("update = %+v err=%v", updated, err)
	}
	toggled, err := s.UpdateChannelEnabled(ctx, "c1", false, now.Add(2*time.Hour))
	if err != nil || toggled.Revision != 3 {
		t.Fatalf("enabled = %+v err=%v", toggled, err)
	}
	limited, err := s.UpdateConcurrencyLimit(ctx, "c1", 4, now.Add(3*time.Hour))
	if err != nil || limited.Revision != 4 {
		t.Fatalf("concurrency = %+v err=%v", limited, err)
	}

	// 模型：插入 revision=1，同业务键 upsert 递增，启停再递增。
	m1, err := s.SaveChannelModel(ctx, api.ChannelModel{ID: "m1", ChannelID: "c1", ModelKey: "video-1",
		Capability: "video", Protocol: "acme.video.v1", Enabled: true, CreatedAt: now, UpdatedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	if m1.Revision != 1 {
		t.Fatalf("model create revision = %d, want 1", m1.Revision)
	}
	again, err := s.SaveChannelModel(ctx, api.ChannelModel{ID: "m1", ChannelID: "c1", ModelKey: "video-1",
		DisplayName: "Updated", Capability: "video", Protocol: "acme.video.v1", Enabled: true})
	if err != nil || again.Revision != 2 {
		t.Fatalf("model upsert = %+v err=%v", again, err)
	}
	mt, err := s.ToggleChannelModelEnabled(ctx, m1.ID, false, now.Add(time.Hour))
	if err != nil || mt.Revision != 3 {
		t.Fatalf("model toggle = %+v err=%v", mt, err)
	}

	// 排序对受影响行递增 revision。
	m2, err := s.SaveChannelModel(ctx, api.ChannelModel{ID: "m2", ChannelID: "c1", ModelKey: "image-1",
		Capability: "image", Protocol: "acme.image.v1", Enabled: true, CreatedAt: now, UpdatedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ReorderChannelModels(ctx, "c1", []string{m2.ID, m1.ID}, now.Add(4*time.Hour)); err != nil {
		t.Fatal(err)
	}
	models, _ := s.ChannelModels(ctx, "c1", true)
	for _, model := range models {
		if model.ID == m1.ID && model.Revision != 4 {
			t.Fatalf("reordered model %s revision = %d, want 4", model.ID, model.Revision)
		}
		if model.ID == m2.ID && model.Revision != 2 {
			t.Fatalf("reordered model %s revision = %d, want 2", model.ID, model.Revision)
		}
	}
	if err := s.ReorderChannels(ctx, []string{"c1"}, now.Add(5*time.Hour)); err != nil {
		t.Fatal(err)
	}
	channel, err := s.Channel(ctx, "c1")
	if err != nil || channel.Revision != 5 {
		t.Fatalf("reordered channel = %+v err=%v", channel, err)
	}

	// 迁移前已存在的旧行：revision 列由 DEFAULT 1 回填，不读取成 0。
	if _, err := db.ExecContext(ctx, `INSERT INTO model_channels
		(id, scope, name, base_url, created_at, updated_at) VALUES ('legacy','system','Legacy','https://legacy.example.com',?,?)`,
		ts(now), ts(now)); err != nil {
		t.Fatal(err)
	}
	legacy, err := s.Channel(ctx, "legacy")
	if err != nil {
		t.Fatalf("legacy read: %v", err)
	}
	if legacy.Revision != 1 {
		t.Fatalf("legacy row revision = %d, want default 1", legacy.Revision)
	}
}

func TestStore_CallLogInsert(t *testing.T) {
	s := newStore(t, openSQLite(t))
	ctx := context.Background()
	if err := s.InsertCallLog(ctx, api.ApiCallLog{ID: "l1", Status: "ok", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
}

func TestStore_CallLogReadAxis(t *testing.T) {
	ctx := context.Background()
	db := openSQLite(t)
	s := newStore(t, db)
	base := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	seed := []api.ApiCallLog{
		{ID: "cl1", UserID: "u1", ChannelID: "c1", Model: "model-a", Capability: "image", Operation: "create",
			Status: "succeeded", HTTPStatus: 200, LatencyMS: 120, CreatedAt: base},
		{ID: "cl2", UserID: "u1", ChannelID: "c1", Model: "model-b", Capability: "video", Operation: "poll",
			Status: "failed", HTTPStatus: 500, LatencyMS: 300, ErrorSummary: "upstream 500", CreatedAt: base.Add(time.Hour)},
		{ID: "cl3", UserID: "u2", ChannelID: "c2", Model: "model-a", Capability: "image", Operation: "agent",
			Status: "succeeded", HTTPStatus: 200, LatencyMS: 80, CreatedAt: base.Add(2 * time.Hour)},
	}
	for _, entry := range seed {
		if err := s.InsertCallLog(ctx, entry); err != nil {
			t.Fatal(err)
		}
	}

	// Default list: newest-first, total counts all rows.
	items, total, err := s.CallLogs(ctx, api.CallLogQuery{Page: 1, PageSize: 20})
	if err != nil || total != 3 || len(items) != 3 {
		t.Fatalf("list = %d items total=%d err=%v", len(items), total, err)
	}
	if items[0].ID != "cl3" {
		t.Fatalf("newest-first order = %q", items[0].ID)
	}

	// Equality filters narrow the set.
	items, total, err = s.CallLogs(ctx, api.CallLogQuery{Status: "succeeded", Page: 1, PageSize: 20})
	if err != nil || total != 2 || len(items) != 2 {
		t.Fatalf("status filter = %d total=%d err=%v", len(items), total, err)
	}
	items, total, err = s.CallLogs(ctx, api.CallLogQuery{Model: "model-a", Page: 1, PageSize: 20})
	if err != nil || total != 2 {
		t.Fatalf("model filter total=%d err=%v", total, err)
	}
	items, total, err = s.CallLogs(ctx, api.CallLogQuery{Keyword: "500", Page: 1, PageSize: 20})
	if err != nil || total != 1 || items[0].ID != "cl2" {
		t.Fatalf("keyword filter = %+v total=%d err=%v", items, total, err)
	}

	// Detail by id; missing id surfaces ErrNotFound.
	detail, err := s.CallLogByID(ctx, "cl2")
	if err != nil || detail.Operation != "poll" || detail.ErrorSummary != "upstream 500" {
		t.Fatalf("detail = %+v err=%v", detail, err)
	}
	if _, err := s.CallLogByID(ctx, "missing"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing detail = %v", err)
	}

	// Stats aggregate the filtered set.
	stats, err := s.CallLogStats(ctx, api.CallLogQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if stats.Total != 3 || stats.Succeeded != 2 || stats.Failed != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	if stats.AvgLatencyMS == 0 {
		t.Fatalf("avg latency not aggregated: %+v", stats)
	}
	statsSucceeded, err := s.CallLogStats(ctx, api.CallLogQuery{Status: "succeeded"})
	if err != nil || statsSucceeded.Total != 2 || statsSucceeded.Failed != 0 {
		t.Fatalf("filtered stats = %+v err=%v", statsSucceeded, err)
	}

	// LIKE wildcards in the keyword are escaped and match literally rather than
	// acting as wildcards; an unescaped `%` here would match every row.
	if err := s.InsertCallLog(ctx, api.ApiCallLog{ID: "cl4", UserID: "u1", ChannelID: "c1",
		Model: "model_x%", Status: "succeeded", HTTPStatus: 200, LatencyMS: 90,
		CreatedAt: base.Add(3 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	items, total, err = s.CallLogs(ctx, api.CallLogQuery{Keyword: "model_x%", Page: 1, PageSize: 20})
	if err != nil || total != 1 || items[0].ID != "cl4" {
		t.Fatalf("escaped wildcard keyword = %+v total=%d err=%v", items, total, err)
	}
}

func TestStore_CallLogBillingOrderIDPersisted(t *testing.T) {
	ctx := context.Background()
	s := newStore(t, openSQLite(t))
	base := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	if err := s.InsertCallLog(ctx, api.ApiCallLog{
		ID: "bo1", ChannelID: "c1", Model: "model-a", Status: "succeeded",
		BillingOrderID: "order-1", CreatedAt: base,
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.InsertCallLog(ctx, api.ApiCallLog{
		ID: "bo2", ChannelID: "c1", Model: "model-a", Status: "succeeded", CreatedAt: base.Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}

	detail, err := s.CallLogByID(ctx, "bo1")
	if err != nil || detail.BillingOrderID != "order-1" {
		t.Fatalf("detail = %+v err=%v", detail, err)
	}
	listed, total, err := s.CallLogs(ctx, api.CallLogQuery{Page: 1, PageSize: 20})
	if err != nil || total != 2 {
		t.Fatalf("list total=%d err=%v", total, err)
	}
	byID := map[string]string{}
	for _, entry := range listed {
		byID[entry.ID] = entry.BillingOrderID
	}
	if byID["bo1"] != "order-1" || byID["bo2"] != "" {
		t.Fatalf("billing order ids = %+v", byID)
	}
}

func TestStore_CallLogOperationFilter(t *testing.T) {
	ctx := context.Background()
	s := newStore(t, openSQLite(t))
	base := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	seed := []api.ApiCallLog{
		{ID: "op1", ChannelID: "c1", Model: "model-a", Operation: "create", Status: "succeeded", CreatedAt: base},
		{ID: "op2", ChannelID: "c1", Model: "model-b", Operation: "poll", Status: "failed", CreatedAt: base.Add(time.Hour)},
		{ID: "op3", ChannelID: "c1", Model: "model-a", Operation: "agent", Status: "succeeded", CreatedAt: base.Add(2 * time.Hour)},
	}
	for _, entry := range seed {
		if err := s.InsertCallLog(ctx, entry); err != nil {
			t.Fatal(err)
		}
	}

	items, total, err := s.CallLogs(ctx, api.CallLogQuery{Operation: "create", Page: 1, PageSize: 20})
	if err != nil || total != 1 || len(items) != 1 || items[0].ID != "op1" {
		t.Fatalf("operation=create = %+v total=%d err=%v", items, total, err)
	}
	items, total, err = s.CallLogs(ctx, api.CallLogQuery{Operation: "poll", Page: 1, PageSize: 20})
	if err != nil || total != 1 || items[0].ID != "op2" {
		t.Fatalf("operation=poll = %+v total=%d err=%v", items, total, err)
	}
	items, total, err = s.CallLogs(ctx, api.CallLogQuery{Operation: "missing", Page: 1, PageSize: 20})
	if err != nil || total != 0 {
		t.Fatalf("operation=missing total=%d err=%v", total, err)
	}

	stats, err := s.CallLogStats(ctx, api.CallLogQuery{Operation: "agent"})
	if err != nil || stats.Total != 1 || stats.Succeeded != 1 {
		t.Fatalf("operation stats = %+v err=%v", stats, err)
	}
}

func TestStore_ChannelNamesByIDsBatch(t *testing.T) {
	ctx := context.Background()
	s := newStore(t, openSQLite(t))
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	if _, err := s.CreateChannel(ctx, api.ChannelWrite{ID: "c1", Scope: api.ScopeSystem, Enabled: true, Name: "Primary", BaseURL: "https://a.example.com", APIKey: "k", Models: []string{}, RetiredModels: []string{}, Headers: map[string]string{}, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateChannel(ctx, api.ChannelWrite{ID: "c2", Scope: api.ScopeSystem, Enabled: true, Name: "Backup", BaseURL: "https://b.example.com", APIKey: "k", Models: []string{}, RetiredModels: []string{}, Headers: map[string]string{}, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateChannel(ctx, api.ChannelWrite{ID: "c3", Scope: api.ScopeSystem, Enabled: true, Name: "Deleted", BaseURL: "https://d.example.com", APIKey: "k", Models: []string{}, RetiredModels: []string{}, Headers: map[string]string{}, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteChannel(ctx, "c3", now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}

	names, err := s.ChannelNamesByIDs(ctx, []string{"c1", "c2", "missing", "c1", "  "})
	if err != nil {
		t.Fatal(err)
	}
	if names["c1"] != "Primary" || names["c2"] != "Backup" {
		t.Fatalf("names = %+v", names)
	}
	if _, ok := names["c3"]; ok {
		t.Fatalf("soft-deleted channel must be omitted: %+v", names)
	}
	if _, ok := names["missing"]; ok {
		t.Fatalf("unknown channel must be omitted: %+v", names)
	}

	empty, err := s.ChannelNamesByIDs(ctx, nil)
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty ids = %+v err=%v", empty, err)
	}
}

// Empty list endpoints must serialize as JSON [] rather than null: the admin
// adapter maps the response directly and a null array crashes the channel
// workspace with "Cannot read properties of null (reading 'map')".
func TestStore_EmptyListsSerializeAsJSONArrays(t *testing.T) {
	ctx := context.Background()
	s := newStore(t, openSQLite(t))
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

	lists := []struct {
		name string
		load func() (any, error)
	}{
		{"channels", func() (any, error) { return s.Channels(ctx, api.ScopeSystem, true) }},
		{"channel models", func() (any, error) { return s.ChannelModels(ctx, "missing", true) }},
		{"price tiers", func() (any, error) { return s.PriceTiers(ctx, "missing", true) }},
		{"model snapshot", func() (any, error) { return s.ChannelModelSnapshot(ctx, true) }},
		{"channel health", func() (any, error) { return s.ChannelHealth(ctx, now.Add(-24*time.Hour), now.Add(-7*24*time.Hour)) }},
		{"model health", func() (any, error) { return s.ChannelModelHealth(ctx, now.Add(-24*time.Hour), now.Add(-7*24*time.Hour), "") }},
		{"call logs", func() (any, error) {
			logs, _, err := s.CallLogs(ctx, api.CallLogQuery{})
			return logs, err
		}},
	}
	for _, item := range lists {
		t.Run(item.name, func(t *testing.T) {
			value, err := item.load()
			if err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(value)
			if err != nil {
				t.Fatal(err)
			}
			if string(raw) != "[]" {
				t.Fatalf("empty list serialized as %s, want []", raw)
			}
		})
	}
}
