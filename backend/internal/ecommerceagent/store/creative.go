package store

import (
	"errors"

	"gorm.io/gorm"

	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// Creative implements the ecommerce creative persistence port.
type Creative struct{ repo *repository.Repository }

var _ ecommerceagent.CreativeStore = Creative{}

// NewCreative binds the creative store to the owner-scoped repository.
func NewCreative(repo *repository.Repository) Creative { return Creative{repo: repo} }

type creativeNotFoundError struct{ cause error }

func (e creativeNotFoundError) Error() string { return e.cause.Error() }
func (e creativeNotFoundError) Unwrap() error { return e.cause }
func (e creativeNotFoundError) Is(target error) bool {
	return target == ecommerceagent.ErrCreativeNotFound
}

// MapCreativeError gives record-not-found both source and domain identities.
func MapCreativeError(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return creativeNotFoundError{cause: err}
	}
	return err
}

func (s Creative) SystemSetting(key string) (*model.SystemSetting, error) {
	row, err := s.repo.SystemSetting(key)
	return row, MapCreativeError(err)
}
func (s Creative) SaveSystemSetting(row *model.SystemSetting) error {
	return MapCreativeError(s.repo.SaveSystemSetting(row))
}
func (s Creative) LogicalModel(id string) (*ecommerceagent.CreativeLogicalModel, error) {
	row, err := s.repo.LogicalModel(id)
	if err != nil {
		return nil, MapCreativeError(err)
	}
	return &ecommerceagent.CreativeLogicalModel{ID: row.ID, Enabled: row.Enabled, Archived: row.ArchivedAt != nil}, nil
}
func (s Creative) ChannelModel(id string) (*ecommerceagent.CreativeChannelModel, error) {
	row, err := s.repo.ChannelModel(id)
	if err != nil {
		return nil, MapCreativeError(err)
	}
	return &ecommerceagent.CreativeChannelModel{ID: row.ID, ChannelID: row.ChannelID, ModelKey: row.ModelKey, Capability: row.Capability, Enabled: row.Enabled, Deleted: row.DeletedAt.Valid, PriceConfigured: row.PriceConfigured}, nil
}
func (s Creative) SystemChannelsByIDs(ids []string, disabled bool) ([]ecommerceagent.CreativeChannel, error) {
	rows, err := s.repo.SystemChannelsByIDs(ids, disabled)
	if err != nil {
		return nil, MapCreativeError(err)
	}
	result := make([]ecommerceagent.CreativeChannel, 0, len(rows))
	for _, row := range rows {
		result = append(result, ecommerceagent.CreativeChannel{Enabled: row.Enabled})
	}
	return result, nil
}
func (s Creative) SearchEcommerceKnowledgeEntries(category, query string) ([]model.EcommerceKnowledgeEntry, error) {
	return s.repo.SearchEcommerceKnowledgeEntries(category, query)
}
func (s Creative) EcommerceKnowledgeByIDs(ids []string) ([]model.EcommerceKnowledgeEntry, error) {
	return s.repo.EcommerceKnowledgeByIDs(ids)
}
func (s Creative) EcommerceKnowledgeSources() ([]model.EcommerceKnowledgeSource, error) {
	return s.repo.EcommerceKnowledgeSources()
}
func (s Creative) EcommerceRecommendation(userID, id string) (*model.EcommerceCreativeRecommendation, error) {
	row, err := s.repo.EcommerceRecommendation(userID, id)
	return row, MapCreativeError(err)
}
func (s Creative) CreateEcommerceRecommendation(row *model.EcommerceCreativeRecommendation) error {
	return MapCreativeError(s.repo.CreateEcommerceRecommendation(row))
}
func (s Creative) SelectEcommerceRecommendationStyle(userID, id, directionID, raw string) error {
	return MapCreativeError(s.repo.SelectEcommerceRecommendationStyle(userID, id, directionID, raw))
}
func (s Creative) EcommerceAgentAnalysis(userID, signature string) (*model.EcommerceAgentAnalysis, error) {
	row, err := s.repo.EcommerceAgentAnalysis(userID, signature)
	return row, MapCreativeError(err)
}
func (s Creative) SaveEcommerceAgentAnalysis(row *model.EcommerceAgentAnalysis) error {
	return MapCreativeError(s.repo.SaveEcommerceAgentAnalysis(row))
}
