package modelstore

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func TestMarshalChannelModelsKeepsHiddenState(t *testing.T) {
	deletedAt := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	tierDeletedAt := deletedAt.Add(time.Minute)
	rows := []model.ChannelModel{{
		ID: "model-1", ChannelID: "channel-1", CapabilityConfigJSON: `{"kind":"video"}`,
		DeletedAt: gorm.DeletedAt{Time: deletedAt, Valid: true},
		PriceTiers: []model.ChannelModelPriceTier{{
			ID: "tier-1", SelectorJSON: `{"duration":"5"}`,
			CostPricing: model.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 9},
			DeletedAt:   gorm.DeletedAt{Time: tierDeletedAt, Valid: true},
		}},
	}}
	raw, err := marshalChannelModels(rows)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"Tiers":[`) {
		t.Fatalf("tier state missing, got %s", raw)
	}
	var wire []logicalmodel.StateChannelWire
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	restored := logicalmodel.ChannelModelFromState(wire[0])
	if restored.CapabilityConfigJSON != rows[0].CapabilityConfigJSON || !restored.DeletedAt.Valid || !restored.DeletedAt.Time.Equal(deletedAt) {
		t.Fatalf("hidden model state lost: %+v", restored)
	}
	if len(restored.PriceTiers) != 1 || restored.PriceTiers[0].SelectorJSON != `{"duration":"5"}` || restored.PriceTiers[0].CostPricing.UnitPriceMicrocredits != 9 || !restored.PriceTiers[0].DeletedAt.Valid {
		t.Fatalf("hidden tier state lost: %+v", restored.PriceTiers)
	}
}

func TestMarshalChannelModelsKeepsNullTiers(t *testing.T) {
	raw, err := marshalChannelModels([]model.ChannelModel{{ID: "model-1"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"Tiers":null`) {
		t.Fatalf("missing tiers must serialize as null, got %s", raw)
	}
}

func TestMarshalGraphsKeepsRevisionState(t *testing.T) {
	graphs := map[string]*repository.LogicalModelGraph{"logical": {
		Revision:      &model.LogicalModelRevision{ID: "revision-1", CapabilitySpecJSON: `{"kind":"image"}`, DefaultOptionsJSON: `{"size":"1024"}`},
		Routes:        []model.LogicalModelRoute{{ID: "route-1"}},
		ChannelModels: []model.ChannelModel{{ID: "model-1", CapabilityConfigJSON: `{"kind":"image"}`}},
	}}
	raw, err := marshalGraphs(graphs)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]logicalmodel.StateGraphWire
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	graph := wire["logical"]
	if graph == nil || graph.RevisionState == nil || graph.RevisionState.CapabilitySpecJSON != `{"kind":"image"}` || graph.RevisionState.DefaultOptionsJSON != `{"size":"1024"}` {
		t.Fatalf("revision state lost: %+v", graph)
	}
	if len(graph.Models) != 1 || graph.Models[0].CapabilityJSON != `{"kind":"image"}` {
		t.Fatalf("graph models lost: %+v", graph.Models)
	}
}

func TestMapStoreErrorKeepsDomainSentinels(t *testing.T) {
	cases := []struct {
		cause  error
		target error
	}{
		{gorm.ErrRecordNotFound, logicalmodel.ErrNotFound},
		{repository.ErrInsufficientCredits, logicalmodel.ErrInsufficientCredits},
		{repository.ErrBillingChargeLimit, logicalmodel.ErrBillingChargeLimit},
		{repository.ErrLogicalModelInUse, logicalmodel.ErrLogicalModelInUse},
	}
	for _, item := range cases {
		mapped := mapStoreError(item.cause)
		if !errors.Is(mapped, item.target) || !errors.Is(mapped, item.cause) {
			t.Fatalf("mapStoreError(%v) = %v, want both %v and cause", item.cause, mapped, item.target)
		}
	}
	plain := errors.New("plain")
	if mapped := mapStoreError(plain); mapped != plain {
		t.Fatalf("plain error changed: %v", mapped)
	}
}
