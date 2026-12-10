package channeladmin

import (
	"encoding/json"
	"yingce/backend/internal/model"
	"yingce/backend/internal/providercatalog"
)

type CatalogCount struct {
	ProviderID string
	Count      int64
}
type CatalogStore interface {
	CatalogProviderChannelCounts() ([]CatalogCount, error)
	NextPrefixedID(string) (string, error)
	CreateCatalogChannel(json.RawMessage) error
	ChannelModels(string, bool) (json.RawMessage, error)
}
type CatalogService struct {
	store   CatalogStore
	runtime *Runtime
	source  *providercatalog.Source
}

func NewCatalog(store CatalogStore, runtime *Runtime, source *providercatalog.Source) (*CatalogService, error) {
	if nilRuntimePort(store) || runtime == nil || runtime.Legacy == nil || source == nil {
		return nil, ErrRuntimeUnavailable
	}
	return &CatalogService{store: store, runtime: runtime, source: source}, nil
}
func (s *CatalogService) readyAdmin(actor *model.User) error {
	if err := RequireAdmin(actor); err != nil {
		return err
	}
	if s == nil || nilRuntimePort(s.store) || s.runtime == nil || s.runtime.Legacy == nil || s.source == nil {
		return ErrRuntimeUnavailable
	}
	return nil
}
func catalogInstalledCount(rows []CatalogCount, id string) int64 {
	for _, r := range rows {
		if r.ProviderID == id {
			return r.Count
		}
	}
	return 0
}

type catalogCreationWire struct {
	Channel channelSnapshot
	Models  []modelSnapshot
	Tiers   []tierSnapshot
}

func snapshotModels(rows []model.ChannelModel) []modelSnapshot {
	result := make([]modelSnapshot, 0, len(rows))
	for _, r := range rows {
		result = append(result, snapshotModel(r))
	}
	return result
}
func snapshotCatalogTiers(rows []model.ChannelModelPriceTier) []tierSnapshot {
	result := make([]tierSnapshot, 0, len(rows))
	for _, r := range rows {
		result = append(result, tierSnapshot{Record: r, SelectorJSON: r.SelectorJSON, Cost: r.CostPricing, DeletedAt: r.DeletedAt.Time, Deleted: r.DeletedAt.Valid})
	}
	return result
}

// DecodeCatalogCreation preserves the full internal transaction state, not public JSON.
func DecodeCatalogCreation(raw json.RawMessage) (model.ModelChannel, []model.ChannelModel, []model.ChannelModelPriceTier, error) {
	var w catalogCreationWire
	if err := decodeSnapshot(raw, &w); err != nil {
		return model.ModelChannel{}, nil, nil, err
	}
	models := make([]model.ChannelModel, 0, len(w.Models))
	for _, r := range w.Models {
		models = append(models, r.record())
	}
	tiers := make([]model.ChannelModelPriceTier, 0, len(w.Tiers))
	for _, r := range w.Tiers {
		item := r.Record
		item.SelectorJSON = r.SelectorJSON
		item.CostPricing = r.Cost
		item.DeletedAt.Time = r.DeletedAt
		item.DeletedAt.Valid = r.Deleted
		tiers = append(tiers, item)
	}
	return w.Channel.record(), models, tiers, nil
}
func EncodeCatalogModels(rows []model.ChannelModel) (json.RawMessage, error) {
	return encodeModels(rows)
}
