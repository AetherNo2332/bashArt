package channeladmin

import (
	"context"
	"errors"
	"testing"

	"bashart/backend/capability/channeladmin/api"
	"bashart/backend/capability/channeladmin/api/contracttest"
)

type actionAudit struct {
	actions []string
}

func (a *actionAudit) Record(_ context.Context, actor, action, targetType, targetID, summary string, metadata map[string]string) error {
	a.actions = append(a.actions, action)
	return nil
}

func newBatchTestModule(t *testing.T) (*Module, *contracttest.Memory, *actionAudit) {
	t.Helper()
	memory := contracttest.NewMemory()
	audit := &actionAudit{}
	deps := memory.Deps()
	deps.Audit = audit
	module, err := New(deps)
	if err != nil {
		t.Fatal(err)
	}
	return module, memory, audit
}

func seedChannelWithModelsAndTiers(t *testing.T, m *Module, memory *contracttest.Memory) (string, []string, []string) {
	t.Helper()
	ctx := context.Background()
	ch, err := m.CreateChannel(ctx, "admin-1", api.ChannelWrite{
		Scope: api.ScopeSystem, Name: "Primary", BaseURL: "https://api.example.com",
		APIKey: "super-secret-key", SecretKey: "super-secret-secret", Headers: map[string]string{"Authorization": "Bearer secret"},
		Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	var modelIDs, tierIDs []string
	for _, key := range []string{"m1", "m2"} {
		model, err := m.SaveChannelModel(ctx, "admin-1", api.ChannelModelWrite{
			ChannelID: ch.ID, ModelKey: key, Capability: "image", Protocol: "image.openai",
			Enabled: true, PriceConfigured: true, UnitPriceMicrocredits: 10,
		})
		if err != nil {
			t.Fatal(err)
		}
		modelIDs = append(modelIDs, model.ID)
		tier, err := m.SavePriceTier(ctx, "admin-1", api.PriceTier{
			ChannelModelID: model.ID, Selector: api.PriceTierSelector{Resolution: "720p"},
			Resolution: "720p", Enabled: true, UnitPriceMicrocredits: 25,
			CostConfigured: true, CostUnitPriceMicrocredits: 6, CostOutputTokenPriceMicrocredits: 9,
		})
		if err != nil {
			t.Fatal(err)
		}
		tierIDs = append(tierIDs, tier.ID)
	}
	return ch.ID, modelIDs, tierIDs
}

func TestDuplicateChannelCopiesConfigModelsAndTiersWithoutSecrets(t *testing.T) {
	m, memory, audit := newBatchTestModule(t)
	ctx := context.Background()
	sourceID, _, _ := seedChannelWithModelsAndTiers(t, m, memory)

	created, err := m.DuplicateChannel(ctx, "admin-1", sourceID)
	if err != nil {
		t.Fatal(err)
	}
	if created.ID == sourceID || created.Name == "Primary" || created.Scope != api.ScopeSystem {
		t.Fatalf("unexpected duplicate channel: %+v", created)
	}
	creds, err := memory.Credentials(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if creds.APIKey != "" || creds.SecretKey != "" || len(creds.Headers) != 0 || creds.BaseURL != "https://api.example.com" {
		t.Fatalf("duplicate leaked credentials or lost config: %+v", creds)
	}
	models, err := m.ChannelModels(ctx, created.ID, true)
	if err != nil || len(models) != 2 {
		t.Fatalf("duplicated models = %+v err=%v", models, err)
	}
	for _, model := range models {
		if model.ChannelID != created.ID || model.Protocol != "image.openai" || model.UnitPriceMicrocredits != 10 {
			t.Fatalf("unexpected copied model: %+v", model)
		}
		tiers, err := m.PriceTiers(ctx, model.ID, true)
		if err != nil || len(tiers) != 1 || tiers[0].UnitPriceMicrocredits != 25 || tiers[0].Resolution != "720p" {
			t.Fatalf("unexpected copied tiers: %+v err=%v", tiers, err)
		}
		if !tiers[0].CostConfigured || tiers[0].CostUnitPriceMicrocredits != 6 || tiers[0].CostOutputTokenPriceMicrocredits != 9 {
			t.Fatalf("copied tier lost cost: %+v", tiers[0])
		}
		if tiers[0].ID == "" {
			t.Fatal("copied tier has no fresh id")
		}
	}
	if audit.actions[len(audit.actions)-1] != "channel.duplicate" {
		t.Fatalf("audit actions = %v", audit.actions)
	}
	if _, err := m.DuplicateChannel(ctx, "admin-1", "missing"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("duplicate missing = %v", err)
	}
	if _, err := m.DuplicateChannel(ctx, "", sourceID); !errors.Is(err, api.ErrInvalidChannel) {
		t.Fatalf("duplicate empty actor = %v", err)
	}
}

func TestBatchValidationAndAtomicSemantics(t *testing.T) {
	m, memory, audit := newBatchTestModule(t)
	ctx := context.Background()
	sourceID, modelIDs, _ := seedChannelWithModelsAndTiers(t, m, memory)

	if _, err := m.BatchDeleteChannelModels(ctx, "admin-1", nil); !errors.Is(err, api.ErrInvalidModel) {
		t.Fatalf("empty ids = %v", err)
	}
	if _, err := m.BatchDeleteChannelModels(ctx, "admin-1", []string{" "}); !errors.Is(err, api.ErrInvalidModel) {
		t.Fatalf("blank id = %v", err)
	}
	if _, err := m.BatchDeleteChannelModels(ctx, "admin-1", []string{modelIDs[0], modelIDs[0]}); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("duplicate id = %v", err)
	}
	if _, err := m.BatchRepriceChannelModels(ctx, "admin-1", api.ChannelModelBatchRepriceRequest{IDs: modelIDs}); !errors.Is(err, api.ErrInvalidModel) {
		t.Fatalf("no price field = %v", err)
	}
	negative := int64(-1)
	if _, err := m.BatchRepriceChannelModels(ctx, "admin-1", api.ChannelModelBatchRepriceRequest{
		IDs: modelIDs, ChannelModelPricePatch: api.ChannelModelPricePatch{UnitPriceMicrocredits: &negative},
	}); !errors.Is(err, api.ErrInvalidModel) {
		t.Fatalf("negative price = %v", err)
	}
	if _, err := m.BatchUpdateChannelModelProtocol(ctx, "admin-1", api.ChannelModelBatchProtocolRequest{
		IDs: modelIDs, Protocol: "evil://protocol",
	}); !errors.Is(err, api.ErrInvalidModel) {
		t.Fatalf("arbitrary protocol = %v", err)
	}
	if _, err := m.BatchDeleteChannelModels(ctx, "admin-1", []string{modelIDs[0], "missing"}); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing id = %v", err)
	}
	models, err := m.ChannelModels(ctx, sourceID, true)
	if err != nil || len(models) != 2 {
		t.Fatalf("failed batch must not mutate any model: %+v err=%v", models, err)
	}

	// Explicit price fields only: unit price 0 is applied, input/output untouched.
	zero := int64(0)
	updated, err := m.BatchRepriceChannelModels(ctx, "admin-1", api.ChannelModelBatchRepriceRequest{
		IDs: modelIDs, ChannelModelPricePatch: api.ChannelModelPricePatch{UnitPriceMicrocredits: &zero},
	})
	if err != nil || updated != 2 {
		t.Fatalf("batch reprice = %d err=%v", updated, err)
	}
	for _, id := range modelIDs {
		model, err := m.ChannelModelByID(ctx, id)
		if err != nil || model.UnitPriceMicrocredits != 0 || model.InputTokenPriceMicrocredits != 0 || model.OutputTokenPriceMicrocredits != 0 || model.Protocol != "image.openai" {
			t.Fatalf("reprice model = %+v err=%v", model, err)
		}
	}

	updated, err = m.BatchUpdateChannelModelProtocol(ctx, "admin-1", api.ChannelModelBatchProtocolRequest{
		IDs: modelIDs, Protocol: "chat-completion",
	})
	if err != nil || updated != 2 {
		t.Fatalf("batch protocol = %d err=%v", updated, err)
	}
	for _, id := range modelIDs {
		model, _ := m.ChannelModelByID(ctx, id)
		if model.Protocol != "chat-completion" {
			t.Fatalf("protocol not updated: %+v", model)
		}
	}

	updated, err = m.BatchDeleteChannelModels(ctx, "admin-1", modelIDs)
	if err != nil || updated != 2 {
		t.Fatalf("batch delete = %d err=%v", updated, err)
	}
	if models, _ := m.ChannelModels(ctx, sourceID, true); len(models) != 0 {
		t.Fatalf("models still present after delete: %+v", models)
	}
	if tiers, _ := memory.PriceTiers(ctx, modelIDs[0], true); len(tiers) != 0 {
		t.Fatal("tiers still present after batch delete")
	}
	wantActions := []string{
		"channel.create", "channel_model.save", "price_tier.save", "channel_model.save", "price_tier.save",
		"channel_model.batch_reprice", "channel_model.batch_protocol", "channel_model.batch_delete",
	}
	if len(audit.actions) != len(wantActions) {
		t.Fatalf("audit actions = %v want %v", audit.actions, wantActions)
	}
	for i := range wantActions {
		if audit.actions[i] != wantActions[i] {
			t.Fatalf("audit[%d] = %q want %q", i, audit.actions[i], wantActions[i])
		}
	}
}
