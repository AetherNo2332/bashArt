package main

import (
	"bytes"
	"context"
	"encoding/json"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/channeladmin/health"
	"yingce/backend/internal/handler"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

type financeHTTP struct {
	channels *channeladmin.Runtime
	health   *health.Service
}

func newFinancePorts(identity *auth.Service, wallet *billing.Application, channels *channeladmin.Runtime, status *health.Service) handler.FinancePorts {
	models := &financeHTTP{channels: channels, health: status}
	return handler.FinancePorts{
		Identity: identity, Wallet: wallet, CreditPolicy: wallet,
		Redemption: wallet, Orders: wallet,
		IdentitySettings: identity, EmailSettings: identity,
		ModelRead: models, ModelImport: models, ModelMutation: models, ModelBatch: models,
	}
}

func (h *financeHTTP) AdminAllChannelModels(actor *model.User) ([]handler.FinanceModelListItem, error) {
	if h == nil || h.health == nil {
		return nil, channeladmin.ErrRuntimeUnavailable
	}
	rows, err := h.health.AdminAllChannelModels(actor)
	if err != nil {
		return nil, err
	}
	var result []handler.FinanceModelListItem
	if rows != nil {
		result = make([]handler.FinanceModelListItem, 0, len(rows))
	}
	for _, row := range rows {
		var item handler.FinanceModelListItem
		decoder := json.NewDecoder(bytes.NewReader(row))
		decoder.UseNumber()
		if err := decoder.Decode(&item); err != nil {
			return nil, err
		}
		// CostPricing is json-hidden on the persistence model. Restore it from
		// the authenticated admin projection before the handler projects again.
		var costs struct {
			PriceTiers []struct {
				CostPricing model.CreditCostPricing `json:"costPricing"`
			} `json:"priceTiers"`
		}
		if err := json.Unmarshal(row, &costs); err != nil {
			return nil, err
		}
		for i := range item.PriceTiers {
			item.PriceTiers[i].CostPricing = costs.PriceTiers[i].CostPricing
		}
		result = append(result, item)
	}
	return result, nil
}

func (h *financeHTTP) AdminChannelModelHealth(actor *model.User, channelID string) (*handler.FinanceModelHealthReport, error) {
	if h == nil || h.health == nil {
		return nil, channeladmin.ErrRuntimeUnavailable
	}
	report, err := h.health.AdminChannelModelHealth(actor, channelID)
	if err != nil || report == nil {
		return nil, err
	}
	result := &handler.FinanceModelHealthReport{ComputedAt: report.ComputedAt, Truncated: report.Truncated}
	if report.Items != nil {
		result.Items = make([]handler.FinanceModelHealth, 0, len(report.Items))
	}
	for _, item := range report.Items {
		result.Items = append(result.Items, handler.FinanceModelHealth(item))
	}
	return result, nil
}

func (h *financeHTTP) AdminChannelModels(actor *model.User, channelID string) ([]model.ChannelModel, error) {
	if h == nil || h.channels == nil {
		return nil, channeladmin.ErrRuntimeUnavailable
	}
	return h.channels.AdminChannelModels(actor, channelID)
}

func (h *financeHTTP) SetAdminChannelModelEnabled(actor *model.User, channelID, id string, enabled bool) (json.RawMessage, error) {
	if h == nil || h.health == nil {
		return nil, channeladmin.ErrRuntimeUnavailable
	}
	return h.health.SetAdminChannelModelEnabled(actor, channelID, id, enabled)
}

func (h *financeHTTP) PreviewAdminChannelModels(ctx context.Context, actor *model.User, channelID string) ([]string, error) {
	if h == nil || h.channels == nil {
		return nil, channeladmin.ErrRuntimeUnavailable
	}
	return h.channels.PreviewAdminChannelModels(ctx, actor, channelID)
}

func (h *financeHTTP) ImportAdminChannelModels(ctx context.Context, actor *model.User, channelID string, selected []string) (*channeladmin.AdminChannelModelFetchResult, error) {
	if h == nil || h.channels == nil {
		return nil, channeladmin.ErrRuntimeUnavailable
	}
	return h.channels.ImportAdminChannelModels(ctx, actor, channelID, selected)
}

func (h *financeHTTP) TestAdminChannelModel(ctx context.Context, actor *model.User, channelID string, req channeladmin.ChannelModelRequest) (*channeladmin.AdminChannelModelTestResult, error) {
	if h == nil || h.channels == nil {
		return nil, channeladmin.ErrRuntimeUnavailable
	}
	return h.channels.TestAdminChannelModel(ctx, actor, channelID, req)
}

func (h *financeHTTP) DeleteAdminChannelModels(actor *model.User, channelID string, ids []string) (int64, error) {
	if h == nil || h.channels == nil {
		return 0, channeladmin.ErrRuntimeUnavailable
	}
	return h.channels.DeleteAdminChannelModels(actor, channelID, ids)
}

func (h *financeHTTP) SaveAdminChannelModel(actor *model.User, channelID, id string, req channeladmin.ChannelModelRequest) (*model.ChannelModel, error) {
	if h == nil || h.channels == nil {
		return nil, channeladmin.ErrRuntimeUnavailable
	}
	return h.channels.SaveAdminChannelModel(actor, channelID, id, req)
}

func (h *financeHTTP) UpdateAdminChannelModelSort(actor *model.User, channelID, modelID string, req channeladmin.ChannelModelSortRequest) error {
	if h == nil || h.channels == nil {
		return channeladmin.ErrRuntimeUnavailable
	}
	return h.channels.UpdateAdminChannelModelSort(actor, channelID, modelID, req)
}

func (h *financeHTTP) DeleteAdminChannelModel(actor *model.User, channelID, id string) error {
	if h == nil || h.channels == nil {
		return channeladmin.ErrRuntimeUnavailable
	}
	return h.channels.DeleteAdminChannelModel(actor, channelID, id)
}

func (h *financeHTTP) UpdateAdminChannelModelsProtocol(actor *model.User, channelID string, ids []string, protocolID string) (int, error) {
	if h == nil || h.channels == nil {
		return 0, channeladmin.ErrRuntimeUnavailable
	}
	return h.channels.UpdateAdminChannelModelsProtocol(actor, channelID, ids, protocolID)
}

func (h *financeHTTP) UpdateAdminAllChannelModelsProtocol(actor *model.User, ids []string, protocolID string) (int, error) {
	if h == nil || h.channels == nil {
		return 0, channeladmin.ErrRuntimeUnavailable
	}
	return h.channels.UpdateAdminAllChannelModelsProtocol(actor, ids, protocolID)
}

func financeRepriceRequests(rows []handler.FinanceModelReprice) ([]service.ChannelModelRepriceRequest, error) {
	var result []service.ChannelModelRepriceRequest
	if rows != nil {
		result = make([]service.ChannelModelRepriceRequest, 0, len(rows))
	}
	for _, row := range rows {
		item := service.ChannelModelRepriceRequest{ModelID: row.ModelID, PriceVersion: row.PriceVersion}
		if row.PriceTiers != nil {
			item.PriceTiers = make([]service.ChannelModelTierRepriceRequest, 0, len(row.PriceTiers))
		}
		for _, tier := range row.PriceTiers {
			var prices map[string]*int64
			if len(tier.Prices) != 0 {
				if err := json.Unmarshal(tier.Prices, &prices); err != nil {
					return nil, kernel.WrapAppError(400, "规格价格必须是整数或 null", err)
				}
			}
			item.PriceTiers = append(item.PriceTiers, service.ChannelModelTierRepriceRequest{ID: tier.ID, PriceVersion: tier.PriceVersion, Prices: prices})
		}
		result = append(result, item)
	}
	return result, nil
}

func (h *financeHTTP) RepriceAdminChannelModels(actor *model.User, channelID string, rows []handler.FinanceModelReprice) (int, error) {
	items, err := financeRepriceRequests(rows)
	if err != nil {
		return 0, err
	}
	if h == nil || h.channels == nil {
		return 0, channeladmin.ErrRuntimeUnavailable
	}
	return h.channels.RepriceAdminChannelModels(actor, channelID, items)
}

func (h *financeHTTP) RepriceAdminAllChannelModels(actor *model.User, rows []handler.FinanceModelReprice) (int, error) {
	items, err := financeRepriceRequests(rows)
	if err != nil {
		return 0, err
	}
	if h == nil || h.channels == nil {
		return 0, channeladmin.ErrRuntimeUnavailable
	}
	return h.channels.RepriceAdminAllChannelModels(actor, items)
}
