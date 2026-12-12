package application

import (
	"encoding/json"
	"testing"

	"yingce/backend/internal/logicalmodel"
)

func TestNewModelCatalogRequiresEveryOwner(t *testing.T) {
	access := func(string) (*logicalmodel.Access, error) { return nil, nil }
	state := func(*logicalmodel.Access, json.RawMessage) (json.RawMessage, error) { return nil, nil }
	feature := func(string) (bool, error) { return false, nil }
	valid := ModelCatalogSource{
		UserAccess: access, SystemChannelCatalogStateRaw: state,
		LogicalModelsStateRaw: state, FeatureEnabled: feature,
	}
	if _, err := NewModelCatalog(valid); err != nil {
		t.Fatal(err)
	}
	for name, source := range map[string]ModelCatalogSource{
		"user access":      {SystemChannelCatalogStateRaw: state, LogicalModelsStateRaw: state, FeatureEnabled: feature},
		"system channels":  {UserAccess: access, LogicalModelsStateRaw: state, FeatureEnabled: feature},
		"logical models":   {UserAccess: access, SystemChannelCatalogStateRaw: state, FeatureEnabled: feature},
		"feature disabled": {UserAccess: access, SystemChannelCatalogStateRaw: state, LogicalModelsStateRaw: state},
	} {
		if _, err := NewModelCatalog(source); err == nil {
			t.Fatalf("%s owner accepted as missing", name)
		}
	}
}
