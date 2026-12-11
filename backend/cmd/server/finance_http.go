package main

import (
	"bytes"
	"encoding/json"
	"yingce/backend/cmd/server/bootstrap"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/channeladmin/health"
	"yingce/backend/internal/handler"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

type financeModelRead interface {
	AdminAllChannelModels(*model.User) ([]json.RawMessage, error)
	AdminChannelModelHealth(*model.User, string) (*health.AdminChannelModelHealthReport, error)
}

type financeModelMutation interface {
	RepriceAdminChannelModels(*model.User, string, []channeladmin.ChannelModelRepriceRequest) (int, error)
	RepriceAdminAllChannelModels(*model.User, []channeladmin.ChannelModelRepriceRequest) (int, error)
}

type financeHTTP struct {
	read     financeModelRead
	mutation financeModelMutation
}

func newFinancePorts(svc *bootstrap.Host) handler.FinancePorts {
	models := &financeHTTP{read: svc.AdminModelHealth, mutation: svc.ChannelRuntime}
	return handler.FinancePorts{
		Identity: svc, Wallet: svc.BillingApplication, CreditPolicy: svc.BillingApplication,
		Redemption: svc.BillingApplication, Orders: svc.BillingApplication,
		IdentitySettings: svc.Auth(), EmailSettings: svc.Auth(),
		ModelRead: models, ModelImport: models, ModelMutation: models, ModelBatch: models,
	}
}

func (h *financeHTTP) AdminAllChannelModels(actor *model.User) ([]handler.FinanceModelListItem, error) {
	if h == nil || h.read == nil {
		return nil, channeladmin.ErrRuntimeUnavailable
	}
	rows, err := h.read.AdminAllChannelModels(actor)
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
	if h == nil || h.read == nil {
		return nil, channeladmin.ErrRuntimeUnavailable
	}
	report, err := h.read.AdminChannelModelHealth(actor, channelID)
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
	if h == nil || h.mutation == nil {
		return 0, channeladmin.ErrRuntimeUnavailable
	}
	return h.mutation.RepriceAdminChannelModels(actor, channelID, items)
}

func (h *financeHTTP) RepriceAdminAllChannelModels(actor *model.User, rows []handler.FinanceModelReprice) (int, error) {
	items, err := financeRepriceRequests(rows)
	if err != nil {
		return 0, err
	}
	if h == nil || h.mutation == nil {
		return 0, channeladmin.ErrRuntimeUnavailable
	}
	return h.mutation.RepriceAdminAllChannelModels(actor, items)
}
