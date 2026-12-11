package health

import (
	"encoding/json"

	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// ChannelModelReader supplies the persisted model projection without exposing
// the repository to this capability.
type ChannelModelReader interface {
	ChannelModelJSON(string, string) (json.RawMessage, error)
}

type ChannelAdminAdapterOptions struct {
	Domain                 *channeladmin.Service
	Models                 ChannelModelReader
	SyncChannelModelNames  func(string) error
	InvalidateRouteCatalog func()
}

// ChannelAdminAdapter joins the channeladmin catalog with the repository model
// row and the catalog invalidation callbacks owned by the runtime.
type ChannelAdminAdapter struct {
	domain     *channeladmin.Service
	models     ChannelModelReader
	syncNames  func(string) error
	invalidate func()
}

var _ ChannelAdminPort = (*ChannelAdminAdapter)(nil)

func NewChannelAdminAdapter(options ChannelAdminAdapterOptions) (*ChannelAdminAdapter, error) {
	a := &ChannelAdminAdapter{domain: options.Domain, models: options.Models, syncNames: options.SyncChannelModelNames, invalidate: options.InvalidateRouteCatalog}
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a, nil
}

func (a *ChannelAdminAdapter) ready() error {
	if a == nil || a.domain == nil || nilPort(a.models) || a.syncNames == nil || a.invalidate == nil {
		return kernel.NewAppError(503, "模型健康服务未配置")
	}
	return nil
}

func (a *ChannelAdminAdapter) AdminChannelModelsRaw(actor *model.User, id string) ([]json.RawMessage, error) {
	items, err := a.domain.AdminChannelModels(actor, id)
	if err != nil {
		return nil, err
	}
	out := make([]json.RawMessage, len(items))
	for i, item := range items {
		raw, err := ChannelModelJSON(item)
		if err != nil {
			return nil, err
		}
		out[i] = raw
	}
	return out, nil
}

func (a *ChannelAdminAdapter) SyncChannelModelNames(id string) error { return a.syncNames(id) }

func (a *ChannelAdminAdapter) InvalidateRouteCatalog() { a.invalidate() }

func (a *ChannelAdminAdapter) ChannelModelRaw(channel, id string) (json.RawMessage, error) {
	return a.models.ChannelModelJSON(channel, id)
}

// ChannelModelJSON matches the authenticated handler projection, including
// JSON-hidden tier costs.
func ChannelModelJSON(item model.ChannelModel) (json.RawMessage, error) {
	tiers := make([]channelModelPriceTier, 0, len(item.PriceTiers))
	for _, tier := range item.PriceTiers {
		tiers = append(tiers, channelModelPriceTier{ChannelModelPriceTier: tier, CostPricing: tier.CostPricing})
	}
	return json.Marshal(struct {
		model.ChannelModel
		PriceTiers []channelModelPriceTier `json:"priceTiers"`
	}{ChannelModel: item, PriceTiers: tiers})
}

type channelModelPriceTier struct {
	model.ChannelModelPriceTier
	CostPricing model.CreditCostPricing `json:"costPricing"`
}
