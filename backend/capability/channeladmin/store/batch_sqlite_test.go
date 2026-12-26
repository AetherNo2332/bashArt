package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/channeladmin/api"
)

func seedBatchSQLite(t *testing.T, s *S, now time.Time) (map[string]api.ChannelModel, map[string]api.PriceTier) {
	t.Helper()
	ctx := context.Background()
	for _, id := range []string{"c1", "c2"} {
		_, err := s.CreateChannel(ctx, api.ChannelWrite{
			ID: id, Scope: api.ScopeSystem, Enabled: true, Name: "Channel " + id,
			BaseURL: "https://api.example.com", APIKey: "secret-" + id, SecretKey: "secret-key-" + id,
			Headers: map[string]string{"Authorization": "Bearer secret"}, CreatedAt: now, UpdatedAt: now,
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	models := map[string]api.ChannelModel{}
	tiers := map[string]api.PriceTier{}
	for _, spec := range []struct{ id, channelID, key string }{
		{"m1", "c1", "model-a"}, {"m2", "c1", "model-b"}, {"m3", "c2", "model-c"},
	} {
		model, err := s.SaveChannelModel(ctx, api.ChannelModel{
			ID: spec.id, ChannelID: spec.channelID, ModelKey: spec.key,
			Capability: "image", Protocol: "image.openai", Enabled: true, PriceConfigured: true,
			UnitPriceMicrocredits: 10, InputTokenPriceMicrocredits: 2, OutputTokenPriceMicrocredits: 3,
			CreatedAt: now, UpdatedAt: now,
		})
		if err != nil {
			t.Fatal(err)
		}
		models[spec.id] = model
		tier, err := s.SavePriceTier(ctx, api.PriceTier{
			ID: "tier-" + spec.id, ChannelModelID: spec.id, SelectorKey: "{}", Selector: api.PriceTierSelector{},
			Enabled: true, UnitPriceMicrocredits: 99,
			CostConfigured: true, CostUnitPriceMicrocredits: 7, CostInputTokenPriceMicrocredits: 8,
			CreatedAt: now, UpdatedAt: now,
		})
		if err != nil {
			t.Fatal(err)
		}
		tiers[spec.id] = tier
	}
	return models, tiers
}

func TestStoreDuplicateChannelIsCredentialFreeAndTransactional(t *testing.T) {
	ctx := context.Background()
	s := newStore(t, openSQLite(t))
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	seedBatchSQLite(t, s, now)

	var seq int
	nextID := func() (string, error) {
		seq++
		return "copy-" + string(rune('a'+seq)), nil
	}
	created, err := s.DuplicateChannel(ctx, "c1", "c-copy", "Channel c1 (copy)", now.Add(time.Minute), nextID)
	if err != nil {
		t.Fatal(err)
	}
	if created.ID != "c-copy" || created.Name != "Channel c1 (copy)" || created.Revision != 1 {
		t.Fatalf("created = %+v", created)
	}
	creds, err := s.Credentials(ctx, "c-copy")
	if err != nil {
		t.Fatal(err)
	}
	if creds.APIKey != "" || creds.SecretKey != "" || len(creds.Headers) != 0 || creds.BaseURL != "https://api.example.com" {
		t.Fatalf("duplicate exposed credentials: %+v", creds)
	}
	models, err := s.ChannelModels(ctx, "c-copy", true)
	if err != nil || len(models) != 2 {
		t.Fatalf("copied models = %+v err=%v", models, err)
	}
	for _, model := range models {
		tiers, err := s.PriceTiers(ctx, model.ID, true)
		if err != nil || len(tiers) != 1 || tiers[0].UnitPriceMicrocredits != 99 {
			t.Fatalf("copied tiers = %+v err=%v", tiers, err)
		}
		// The upstream-cost legs are copied with the tier, not reset to unknown.
		if !tiers[0].CostConfigured || tiers[0].CostUnitPriceMicrocredits != 7 || tiers[0].CostInputTokenPriceMicrocredits != 8 {
			t.Fatalf("copied tier lost cost: %+v", tiers[0])
		}
	}
	// Missing source or duplicate target id must fail without writing.
	if _, err := s.DuplicateChannel(ctx, "missing", "c-none", "None", now, nextID); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing source = %v", err)
	}
	if _, err := s.DuplicateChannel(ctx, "c1", "c-copy", "Again", now, nextID); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("duplicate target = %v", err)
	}
	if _, err := s.Channel(ctx, "c-none"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("failed duplicate wrote channel: %v", err)
	}
}

func TestStoreBatchOperationsRollBackOnMissingID(t *testing.T) {
	ctx := context.Background()
	s := newStore(t, openSQLite(t))
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	seedBatchSQLite(t, s, now)

	// Delete: m1 is valid, "missing" aborts the transaction.
	if _, err := s.BatchDeleteChannelModels(ctx, []string{"m1", "missing"}, now); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("batch delete = %v", err)
	}
	if _, err := s.ChannelModelByID(ctx, "m1"); err != nil {
		t.Fatalf("m1 was partially deleted: %v", err)
	}
	if tiers, _ := s.PriceTiers(ctx, "m1", true); len(tiers) != 1 {
		t.Fatalf("m1 tier was partially deleted: %d", len(tiers))
	}

	// Reprice: only explicit columns change; missing id aborts everything.
	zero := int64(0)
	patch := api.ChannelModelPricePatch{UnitPriceMicrocredits: &zero}
	if _, err := s.BatchRepriceChannelModels(ctx, []string{"m1", "m2", "missing"}, patch, now); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("batch reprice = %v", err)
	}
	for _, id := range []string{"m1", "m2"} {
		model, _ := s.ChannelModelByID(ctx, id)
		if model.UnitPriceMicrocredits != 10 || model.InputTokenPriceMicrocredits != 2 || model.OutputTokenPriceMicrocredits != 3 {
			t.Fatalf("partial reprice on %s: %+v", id, model)
		}
	}

	// Protocol: missing id aborts everything.
	if _, err := s.BatchUpdateChannelModelProtocol(ctx, []string{"m1", "missing"}, "chat-completion", now); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("batch protocol = %v", err)
	}
	if model, _ := s.ChannelModelByID(ctx, "m1"); model.Protocol != "image.openai" {
		t.Fatalf("partial protocol update: %+v", model)
	}

	// Successful batches span channels and mutate every selected row.
	count, err := s.BatchRepriceChannelModels(ctx, []string{"m1", "m3"}, patch, now)
	if err != nil || count != 2 {
		t.Fatalf("reprice success = %d err=%v", count, err)
	}
	if model, _ := s.ChannelModelByID(ctx, "m1"); model.UnitPriceMicrocredits != 0 || model.InputTokenPriceMicrocredits != 2 {
		t.Fatalf("explicit patch semantics: %+v", model)
	}
	count, err = s.BatchUpdateChannelModelProtocol(ctx, []string{"m1", "m3"}, "chat-completion", now)
	if err != nil || count != 2 {
		t.Fatalf("protocol success = %d err=%v", count, err)
	}
	count, err = s.BatchDeleteChannelModels(ctx, []string{"m1", "m3"}, now)
	if err != nil || count != 2 {
		t.Fatalf("delete success = %d err=%v", count, err)
	}
	for _, id := range []string{"m1", "m3"} {
		if _, err := s.ChannelModelByID(ctx, id); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("model %s not deleted: %v", id, err)
		}
		if tiers, _ := s.PriceTiers(ctx, id, true); len(tiers) != 0 {
			t.Fatalf("tiers of %s not deleted", id)
		}
	}
	if model, err := s.ChannelModelByID(ctx, "m2"); err != nil || model.Protocol != "image.openai" || model.UnitPriceMicrocredits != 10 {
		t.Fatalf("untargeted model changed: %+v err=%v", model, err)
	}
}
