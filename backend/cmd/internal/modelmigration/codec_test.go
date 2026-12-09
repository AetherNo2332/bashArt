package modelmigration

import (
	"encoding/json"
	"gorm.io/gorm"
	"reflect"
	"testing"
	"time"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func TestMigrationStoreCodecPreservesOwnerState(t *testing.T) {
	deleted := gorm.DeletedAt{Valid: true, Time: time.Date(2026, 12, 1, 2, 3, 4, 0, time.UTC)}
	cm := model.ChannelModel{ID: "MODEL_codec", CapabilityConfigJSON: `{"version":1,"video":{"resolutions":["720p"]}}`, DeletedAt: deleted,
		PriceTiers: []model.ChannelModelPriceTier{{ID: "PTIER_codec", SelectorJSON: `{"vquality":"720p"}`, CostPricing: model.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 999}, DeletedAt: deleted}}}
	raw, err := marshalChannelModel(&cm)
	if err != nil {
		t.Fatal(err)
	}
	var wire logicalmodel.StateChannelWire
	if err := logicalmodel.DecodeStateJSON(raw, &wire); err != nil {
		t.Fatal(err)
	}
	actual := logicalmodel.ChannelModelFromState(wire)
	if !reflect.DeepEqual(actual, cm) {
		t.Fatalf("channel/tier hidden state lost: %#v", actual)
	}
	revision := &model.LogicalModelRevision{ID: "REVISION_codec", CapabilitySpecJSON: `{"version":1,"capability":"video"}`, DefaultOptionsJSON: `{"videoSeconds":9007199254740993}`}
	graphs := map[string]*repository.LogicalModelGraph{"LMODEL_codec": {Revision: revision, ChannelModels: []model.ChannelModel{cm}}}
	raw, err = marshalGraphs(graphs)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]struct {
		RevisionState *logicalmodel.StateRevisionWire
		Models        []logicalmodel.StateChannelWire
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	graph := decoded["LMODEL_codec"]
	if graph.RevisionState == nil || graph.RevisionState.CapabilitySpecJSON != revision.CapabilitySpecJSON || graph.RevisionState.DefaultOptionsJSON != revision.DefaultOptionsJSON {
		t.Fatalf("revision hidden state lost: %s", raw)
	}
	if len(graph.Models) != 1 || !reflect.DeepEqual(logicalmodel.ChannelModelFromState(graph.Models[0]), cm) {
		t.Fatal("graph channel/tier hidden state lost")
	}
}
