package bootstrap

import (
	"encoding/json"
	"errors"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/service"

	"gorm.io/gorm"
	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// The composition root supplies the same catalog, provider and task authorities
// used elsewhere; this adapter owns persistence translation only.
func newEcommerceCreativeRuntime(repo *repository.Repository, deps ecommerceagent.CreativeDeps) (*ecommerceagent.CreativeApplication, error) {
	if repo == nil {
		return nil, errors.New("ecommerce creative repository is required")
	}
	return ecommerceagent.NewCreativeApplication(ecommerceCreativeStore{repo: repo}, deps)
}

type ecommerceCreativeStore struct{ repo *repository.Repository }

var _ ecommerceagent.CreativeStore = ecommerceCreativeStore{}

type ecommerceCreativeStoreError struct{ cause error }

func (e ecommerceCreativeStoreError) Error() string { return e.cause.Error() }
func (e ecommerceCreativeStoreError) Unwrap() error { return e.cause }
func (e ecommerceCreativeStoreError) Is(target error) bool {
	return target == ecommerceagent.ErrCreativeNotFound
}
func mapEcommerceCreativeError(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ecommerceCreativeStoreError{cause: err}
	}
	return err
}
func (s ecommerceCreativeStore) SystemSetting(key string) (*model.SystemSetting, error) {
	row, err := s.repo.SystemSetting(key)
	return row, mapEcommerceCreativeError(err)
}
func (s ecommerceCreativeStore) SaveSystemSetting(row *model.SystemSetting) error {
	return mapEcommerceCreativeError(s.repo.SaveSystemSetting(row))
}
func (s ecommerceCreativeStore) LogicalModel(id string) (*ecommerceagent.CreativeLogicalModel, error) {
	row, err := s.repo.LogicalModel(id)
	if err != nil {
		return nil, mapEcommerceCreativeError(err)
	}
	return &ecommerceagent.CreativeLogicalModel{ID: row.ID, Enabled: row.Enabled, Archived: row.ArchivedAt != nil}, nil
}
func (s ecommerceCreativeStore) ChannelModel(id string) (*ecommerceagent.CreativeChannelModel, error) {
	row, err := s.repo.ChannelModel(id)
	if err != nil {
		return nil, mapEcommerceCreativeError(err)
	}
	return &ecommerceagent.CreativeChannelModel{ID: row.ID, ChannelID: row.ChannelID, ModelKey: row.ModelKey, Capability: row.Capability, Enabled: row.Enabled, Deleted: row.DeletedAt.Valid, PriceConfigured: row.PriceConfigured}, nil
}
func (s ecommerceCreativeStore) SystemChannelsByIDs(ids []string, disabled bool) ([]ecommerceagent.CreativeChannel, error) {
	rows, err := s.repo.SystemChannelsByIDs(ids, disabled)
	if err != nil {
		return nil, mapEcommerceCreativeError(err)
	}
	result := make([]ecommerceagent.CreativeChannel, 0, len(rows))
	for _, row := range rows {
		result = append(result, ecommerceagent.CreativeChannel{Enabled: row.Enabled})
	}
	return result, nil
}
func (s ecommerceCreativeStore) SearchEcommerceKnowledgeEntries(category, query string) ([]model.EcommerceKnowledgeEntry, error) {
	return s.repo.SearchEcommerceKnowledgeEntries(category, query)
}
func (s ecommerceCreativeStore) EcommerceKnowledgeByIDs(ids []string) ([]model.EcommerceKnowledgeEntry, error) {
	return s.repo.EcommerceKnowledgeByIDs(ids)
}
func (s ecommerceCreativeStore) EcommerceKnowledgeSources() ([]model.EcommerceKnowledgeSource, error) {
	return s.repo.EcommerceKnowledgeSources()
}
func (s ecommerceCreativeStore) EcommerceRecommendation(userID, id string) (*model.EcommerceCreativeRecommendation, error) {
	row, err := s.repo.EcommerceRecommendation(userID, id)
	return row, mapEcommerceCreativeError(err)
}
func (s ecommerceCreativeStore) CreateEcommerceRecommendation(row *model.EcommerceCreativeRecommendation) error {
	return mapEcommerceCreativeError(s.repo.CreateEcommerceRecommendation(row))
}
func (s ecommerceCreativeStore) SelectEcommerceRecommendationStyle(userID, id, directionID, raw string) error {
	return mapEcommerceCreativeError(s.repo.SelectEcommerceRecommendationStyle(userID, id, directionID, raw))
}
func (s ecommerceCreativeStore) EcommerceAgentAnalysis(userID, signature string) (*model.EcommerceAgentAnalysis, error) {
	row, err := s.repo.EcommerceAgentAnalysis(userID, signature)
	return row, mapEcommerceCreativeError(err)
}
func (s ecommerceCreativeStore) SaveEcommerceAgentAnalysis(row *model.EcommerceAgentAnalysis) error {
	return mapEcommerceCreativeError(s.repo.SaveEcommerceAgentAnalysis(row))
}

// Catalog facts remain projections of the existing group visibility, pricing,
// protocol registry and admission capability authorities.
type ecommerceCreativeModels struct{ svc *Host }

var _ ecommerceagent.CreativeModelPort = ecommerceCreativeModels{}

func (m ecommerceCreativeModels) CreativeModelCatalog(actor *model.User) ([]ecommerceagent.CreativeCatalogModel, error) {
	if m.svc == nil || m.svc.ModelRuntime == nil {
		return nil, kernel.NewAppError(503, "电商模型目录未配置")
	}
	if actor == nil {
		return nil, kernel.Unauthorized("请先登录")
	}
	access, err := m.svc.ModelUserAccess(actor.ID)
	if err != nil {
		return nil, err
	}
	raw, err := m.svc.ModelRuntime.ModelCatalogStateRaw(access, nil)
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
			result = append(result, ecommerceagent.CreativeCatalogModel{ID: item.ID, Capability: item.Capability, Available: item.Available, ImageMax: ecommerceCreativeImageMax(item.CapabilityConfig), Channel: true})
		}
	}
	for _, raw := range catalog.Models {
		var item service.PublicLogicalModel
		if err := json.Unmarshal(raw, &item); err != nil {
			return nil, err
		}
		result = append(result, ecommerceagent.CreativeCatalogModel{ID: item.ID, Capability: item.Capability, Available: item.Available, ImageMax: item.CapabilitySpec.Inputs["image"].Max})
	}
	return result, nil
}
func (m ecommerceCreativeModels) CreativeDefaultVisionModels() ([]ecommerceagent.CreativeCatalogModel, error) {
	if m.svc == nil || m.svc.ModelRuntime == nil {
		return nil, kernel.NewAppError(503, "电商模型目录未配置")
	}
	raw, err := m.svc.ModelRuntime.PublicSystemLogicalModelsRaw()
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
func (m ecommerceCreativeModels) CreativeChannelMatches(id string, vision bool) (bool, error) {
	if m.svc == nil {
		return false, kernel.NewAppError(503, "电商模型目录未配置")
	}
	return m.svc.ModelRuntime.EcommerceChannelModelMatchesIntent(id, vision)
}
func ecommerceCreativeImageMax(config map[string]any) int {
	text, _ := config["text"].(map[string]any)
	refs, _ := text["references"].(map[string]any)
	return assets.IntValue(refs["maxImages"])
}
