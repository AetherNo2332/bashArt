package logicalmodel

import (
	"encoding/json"
	"testing"
	"time"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
)

func TestRoutedStatePreservesHiddenPersistenceFields(t *testing.T) {
	at := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	tier := model.ChannelModelPriceTier{ID: "tier", SelectorJSON: `{"size":"large"}`, CostPricing: model.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 73}}
	tier.DeletedAt.Time = at
	tier.DeletedAt.Valid = true
	cm := model.ChannelModel{ID: "cm", CapabilityConfigJSON: `{"version":1}`, PriceTiers: []model.ChannelModelPriceTier{tier}}
	cm.DeletedAt.Time = at
	cm.DeletedAt.Valid = true
	original := &RoutedModel{LogicalModel: model.LogicalModel{ID: "lm", RevisionSequence: 8, LegacyModelIDsJSON: `["old"]`, ArchivedAt: &at}, Revision: model.LogicalModelRevision{CapabilitySpecJSON: `{"capability":"image"}`, DefaultOptionsJSON: `{"count":2}`}, ChannelModel: cm, PriceTier: &tier, Intent: Intent{Options: map[string]any{"integer": json.Number("9007199254740993")}}}
	raw, err := encodeRoutedState(original)
	if err != nil {
		t.Fatal(err)
	}
	got, err := decodeRoutedState(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got.LogicalModel.RevisionSequence != 8 || got.LogicalModel.LegacyModelIDsJSON != original.LogicalModel.LegacyModelIDsJSON || got.LogicalModel.ArchivedAt == nil || !got.LogicalModel.ArchivedAt.Equal(at) {
		t.Fatalf("logical hidden state lost: %#v", got.LogicalModel)
	}
	if got.Revision.CapabilitySpecJSON != original.Revision.CapabilitySpecJSON || got.Revision.DefaultOptionsJSON != original.Revision.DefaultOptionsJSON {
		t.Fatalf("revision hidden state lost: %#v", got.Revision)
	}
	if got.ChannelModel.CapabilityConfigJSON != cm.CapabilityConfigJSON || !got.ChannelModel.DeletedAt.Valid || !got.ChannelModel.DeletedAt.Time.Equal(at) {
		t.Fatalf("channel hidden state lost: %#v", got.ChannelModel)
	}
	for _, item := range []*model.ChannelModelPriceTier{got.PriceTier, &got.ChannelModel.PriceTiers[0]} {
		if item.SelectorJSON != tier.SelectorJSON || item.CostPricing != tier.CostPricing || !item.DeletedAt.Valid || !item.DeletedAt.Time.Equal(at) {
			t.Fatalf("tier hidden state lost: %#v", item)
		}
	}
	if got.Intent.Options["integer"] != json.Number("9007199254740993") {
		t.Fatalf("integer changed: %#v", got.Intent.Options["integer"])
	}
}

func TestInternalCatalogWireIncludesHiddenFactsOnlyInState(t *testing.T) {
	spec := &generation.CapabilitySpec{Capability: "image"}
	catalog := &ModelCatalogResponse{Channels: []PublicChannelCatalog{{Models: []PublicChannelModel{{ExplicitChannelLabel: "operator-label", CapabilitySpec: spec}}}}}
	raw, err := catalogState(catalog)
	if err != nil {
		t.Fatal(err)
	}
	var w catalogStateWire
	if err := decodeRuntimeJSON(raw, &w); err != nil {
		t.Fatal(err)
	}
	if w.Hidden[0][0].ExplicitChannelLabel != "operator-label" {
		t.Fatalf("label lost: %s", raw)
	}
	var got generation.CapabilitySpec
	if err := decodeRuntimeJSON(w.Hidden[0][0].CapabilitySpec, &got); err != nil {
		t.Fatal(err)
	}
	if got.Capability != "image" {
		t.Fatalf("spec lost: %#v", got)
	}
	var public map[string]any
	plain, err := json.Marshal(catalog)
	if err != nil {
		t.Fatal(err)
	}
	if err := decodeRuntimeJSON(plain, &public); err != nil {
		t.Fatal(err)
	}
	models := public["channels"].([]any)[0].(map[string]any)["models"].([]any)
	row := models[0].(map[string]any)
	if _, exists := row["ExplicitChannelLabel"]; exists {
		t.Fatalf("internal label exposed: %s", plain)
	}
	if _, exists := row["CapabilitySpec"]; exists {
		t.Fatalf("internal spec exposed: %s", plain)
	}
}
