package handler

import (
	"bytes"
	"encoding/json"

	"yingce/backend/cmd/server/bootstrap"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

type financeTestHTTP struct{ *bootstrap.Host }

func newFinanceTestPorts(svc *bootstrap.Host) FinancePorts {
	models := &financeTestHTTP{Host: svc}
	return FinancePorts{
		Identity: svc, Wallet: svc.BillingApplication, CreditPolicy: svc.BillingApplication,
		Redemption: svc.BillingApplication, Orders: svc.BillingApplication,
		IdentitySettings: svc.AuthApplication, EmailSettings: svc.AuthApplication,
		ModelRead: models, ModelImport: models, ModelMutation: models, ModelBatch: models,
	}
}

func (h *financeTestHTTP) AdminAllChannelModels(actor *model.User) ([]FinanceModelListItem, error) {
	rows, err := h.Host.AdminAllChannelModels(actor)
	if err != nil {
		return nil, err
	}
	var result []FinanceModelListItem
	if rows != nil {
		result = make([]FinanceModelListItem, 0, len(rows))
	}
	for _, row := range rows {
		var item FinanceModelListItem
		decoder := json.NewDecoder(bytes.NewReader(row))
		decoder.UseNumber()
		if err := decoder.Decode(&item); err != nil {
			return nil, err
		}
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

func (h *financeTestHTTP) AdminChannelModelHealth(actor *model.User, channelID string) (*FinanceModelHealthReport, error) {
	report, err := h.Host.AdminChannelModelHealth(actor, channelID)
	if err != nil || report == nil {
		return nil, err
	}
	result := &FinanceModelHealthReport{ComputedAt: report.ComputedAt, Truncated: report.Truncated}
	if report.Items != nil {
		result.Items = make([]FinanceModelHealth, 0, len(report.Items))
	}
	for _, item := range report.Items {
		result.Items = append(result.Items, FinanceModelHealth(item))
	}
	return result, nil
}

func financeTestRepriceRequests(rows []FinanceModelReprice) ([]service.ChannelModelRepriceRequest, error) {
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

func (h *financeTestHTTP) RepriceAdminChannelModels(actor *model.User, channelID string, rows []FinanceModelReprice) (int, error) {
	items, err := financeTestRepriceRequests(rows)
	if err != nil {
		return 0, err
	}
	return h.Host.RepriceAdminChannelModels(actor, channelID, items)
}

func (h *financeTestHTTP) RepriceAdminAllChannelModels(actor *model.User, rows []FinanceModelReprice) (int, error) {
	items, err := financeTestRepriceRequests(rows)
	if err != nil {
		return 0, err
	}
	return h.Host.RepriceAdminAllChannelModels(actor, items)
}
