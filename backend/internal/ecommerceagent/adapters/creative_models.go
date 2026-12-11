// Package adapters projects shared model catalog facts into ecommerce creative
// ports. It depends on the model catalog authority, never on the bootstrap Host
// or the service alias package.
package adapters

import (
	"encoding/json"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
)

// ModelSource is the narrow model authority required by the creative workbench.
// The composition root supplies it from the shared model runtime and user access
// port.
type ModelSource interface {
	ModelUserAccess(string) (*logicalmodel.Access, error)
	ModelCatalogStateRaw(*logicalmodel.Access, json.RawMessage) (json.RawMessage, error)
	PublicSystemLogicalModelsRaw() (json.RawMessage, error)
	EcommerceChannelModelMatchesIntent(string, bool) (bool, error)
}

// CreativeModels implements ecommerceagent.CreativeModelPort.
type CreativeModels struct{ source ModelSource }

var _ ecommerceagent.CreativeModelPort = CreativeModels{}

// NewCreativeModels binds the catalog projection to the shared model authority.
func NewCreativeModels(source ModelSource) CreativeModels {
	return CreativeModels{source: source}
}

func (m CreativeModels) CreativeModelCatalog(actor *model.User) ([]ecommerceagent.CreativeCatalogModel, error) {
	if m.source == nil {
		return nil, kernel.NewAppError(503, "电商模型目录未配置")
	}
	if actor == nil {
		return nil, kernel.Unauthorized("请先登录")
	}
	access, err := m.source.ModelUserAccess(actor.ID)
	if err != nil {
		return nil, err
	}
	raw, err := m.source.ModelCatalogStateRaw(access, nil)
	if err != nil {
		return nil, err
	}
	catalog, err := logicalmodel.DecodeCatalogState(raw)
	if err != nil {
		return nil, err
	}
	result := make([]ecommerceagent.CreativeCatalogModel, 0, len(catalog.Models))
	for _, channel := range catalog.Channels {
		for _, item := range channel.Models {
			result = append(result, ecommerceagent.CreativeCatalogModel{ID: item.ID, Capability: item.Capability, Available: item.Available, ImageMax: imageMax(item.CapabilityConfig), Channel: true})
		}
	}
	for _, raw := range catalog.Models {
		var item logicalmodel.PublicLogicalModel
		if err := json.Unmarshal(raw, &item); err != nil {
			return nil, err
		}
		result = append(result, ecommerceagent.CreativeCatalogModel{ID: item.ID, Capability: item.Capability, Available: item.Available, ImageMax: item.CapabilitySpec.Inputs["image"].Max})
	}
	return result, nil
}

func (m CreativeModels) CreativeDefaultVisionModels() ([]ecommerceagent.CreativeCatalogModel, error) {
	if m.source == nil {
		return nil, kernel.NewAppError(503, "电商模型目录未配置")
	}
	raw, err := m.source.PublicSystemLogicalModelsRaw()
	if err != nil {
		return nil, err
	}
	var models []logicalmodel.PublicLogicalModel
	if err := logicalmodel.DecodeStateJSON(raw, &models); err != nil {
		return nil, err
	}
	result := make([]ecommerceagent.CreativeCatalogModel, 0, len(models))
	for _, item := range models {
		result = append(result, ecommerceagent.CreativeCatalogModel{ID: item.ID, Capability: item.Capability, Available: item.Available, ImageMax: item.CapabilitySpec.Inputs["image"].Max})
	}
	return result, nil
}

func (m CreativeModels) CreativeChannelMatches(id string, vision bool) (bool, error) {
	if m.source == nil {
		return false, kernel.NewAppError(503, "电商模型目录未配置")
	}
	return m.source.EcommerceChannelModelMatchesIntent(id, vision)
}

func imageMax(config map[string]any) int {
	text, _ := config["text"].(map[string]any)
	refs, _ := text["references"].(map[string]any)
	return assets.IntValue(refs["maxImages"])
}
