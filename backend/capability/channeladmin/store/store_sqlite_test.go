package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"bashart/backend/capability/channeladmin/api"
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

func TestStore_ChannelCRUDAndSecretIsolation(t *testing.T) {
	ctx := context.Background()
	db := openSQLite(t)
	s, err := New(Deps{DB: WrapSQL(db), Dialect: SQLite})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	created, err := s.CreateChannel(ctx, api.ChannelWrite{
		ID: "c1", Scope: api.ScopeSystem, Enabled: true, Name: "Primary", BaseURL: "https://api.example.com",
		APIKey: "sk-live", SecretKey: "sign-secret", HeadersJSON: `{"Authorization":"Bearer x"}`,
		ModelsJSON: "[]", RetiredModelsJSON: "[]", CreatedAt: now, UpdatedAt: now,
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
		ModelsJSON: "[]", RetiredModelsJSON: "[]", UpdatedAt: now.Add(time.Hour),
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
	s, _ := New(Deps{DB: WrapSQL(db), Dialect: SQLite})
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	if _, err := s.CreateChannel(ctx, api.ChannelWrite{ID: "c1", Scope: api.ScopeSystem, Enabled: true, Name: "P", BaseURL: "https://api.example.com", APIKey: "k", ModelsJSON: "[]", RetiredModelsJSON: "[]", HeadersJSON: "{}", CreatedAt: now, UpdatedAt: now}); err != nil {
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
	tier := api.PriceTier{ID: "t1", ChannelModelID: saved.ID, SelectorKey: `{"resolution":"1080p"}`, SelectorJSON: `{}`, Enabled: true, PriceVersion: 1, CreatedAt: now, UpdatedAt: now}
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

func TestStore_SnapshotHealthToggleAndReorder(t *testing.T) {
	ctx := context.Background()
	db := openSQLite(t)
	s, err := New(Deps{DB: WrapSQL(db), Dialect: SQLite})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	if _, err := s.CreateChannel(ctx, api.ChannelWrite{ID: "c1", Scope: api.ScopeSystem, Enabled: true, Name: "Primary", BaseURL: "https://api.example.com", APIKey: "k", ModelsJSON: "[]", RetiredModelsJSON: "[]", HeadersJSON: "{}", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateChannel(ctx, api.ChannelWrite{ID: "c2", Scope: api.ScopeSystem, Enabled: false, Name: "Backup", BaseURL: "https://backup.example.com", APIKey: "k", ModelsJSON: "[]", RetiredModelsJSON: "[]", HeadersJSON: "{}", CreatedAt: now, UpdatedAt: now}); err != nil {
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

func TestStore_PlaceholderRebindAndCallLog(t *testing.T) {
	s, _ := New(Deps{DB: WrapSQL(openSQLite(t)), Dialect: Postgres})
	if got := s.rebind("SELECT * FROM x WHERE a=? AND b=?"); got != "SELECT * FROM x WHERE a=$1 AND b=$2" {
		t.Fatalf("rebind = %q", got)
	}
	ctx := context.Background()
	if err := s.InsertCallLog(ctx, api.ApiCallLog{ID: "l1", Status: "ok", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
}
