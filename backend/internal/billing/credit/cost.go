package credit

import (
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

const maxCostPriceMicrocredits int64 = 1_000_000_000_000

// ValidateCostPricing validates administrator cost fields.
func ValidateCostPricing(capability string, billingMode string, cost model.CreditCostPricing) error {
	for _, price := range []int64{
		cost.UnitPriceMicrocredits,
		cost.InputTokenPriceMicrocredits,
		cost.OutputTokenPriceMicrocredits,
		cost.CachedTokenPriceMicrocredits,
		cost.CacheWriteTokenPriceMicrocredits,
		cost.ReferenceVideoUnitPriceMicrocredits,
		cost.ReferenceVideoOutputTokenPriceMicrocredits,
	} {
		if price < 0 || price > maxCostPriceMicrocredits {
			return kernel.BadAuthRequest("积分成本价必须在 0 到 1000000 积分之间")
		}
	}
	if !cost.Configured {
		return nil
	}
	if billingMode != "token" {
		capability = ""
	}
	if cost.InputTokenPriceMicrocredits < 0 || cost.OutputTokenPriceMicrocredits < 0 || cost.CachedTokenPriceMicrocredits < 0 || cost.CacheWriteTokenPriceMicrocredits < 0 {
		return kernel.BadAuthRequest("模型积分价格不能小于 0")
	}
	if capability == "video" && (cost.InputTokenPriceMicrocredits != 0 || cost.CachedTokenPriceMicrocredits != 0 || cost.CacheWriteTokenPriceMicrocredits != 0) {
		return kernel.BadAuthRequest("视频 Token 仅按视频用量计费，输入和缓存 Token 价格必须为 0")
	}
	const maxTokenPrice = 1_000_000 * CreditScale
	if cost.InputTokenPriceMicrocredits > maxTokenPrice || cost.OutputTokenPriceMicrocredits > maxTokenPrice ||
		cost.CachedTokenPriceMicrocredits > maxTokenPrice || cost.CacheWriteTokenPriceMicrocredits > maxTokenPrice {
		return kernel.BadAuthRequest("Token 每百万用量价格不能超过 1,000,000 积分")
	}
	return nil
}

// SnapshotCost copies the active cost price into an order draft.
func SnapshotCost(order *model.BillingOrder, tier *model.ChannelModelPriceTier, quantity int64, videoFormulaTokens int64) {
	if tier == nil {
		return
	}
	order.CostPricing = tier.CostPricing
	order.CostBillingMode = tier.BillingMode
	order.CostQuantity = 1
	if tier.BillingMode == "per_second" {
		order.CostQuantity = quantity
	}
	if tier.BillingMode == "token" && videoFormulaTokens > 0 {
		order.CostVideoFormulaTokens = videoFormulaTokens
	}
	if order.ReferenceVideoBilled {
		switch tier.BillingMode {
		case "per_second":
			order.CostPricing.UnitPriceMicrocredits = order.CostPricing.ReferenceVideoUnitPriceMicrocredits
			order.CostQuantity = order.Quantity
		case "token":
			order.CostPricing.OutputTokenPriceMicrocredits = order.CostPricing.ReferenceVideoOutputTokenPriceMicrocredits
		}
	}
}

// BillingCost computes the settled cost from the immutable order snapshot.
func BillingCost(order model.BillingOrder) (*int64, error) {
	if !order.CostPricing.Configured || order.Status != model.BillingStatusSettled {
		return nil, nil
	}
	cost := order.CostPricing
	var amount int64
	var err error
	switch order.CostBillingMode {
	case "fixed_request", "per_second":
		amount, err = Amount(cost.UnitPriceMicrocredits, order.CostQuantity, 10_000)
	case "token":
		input, output, cached, cacheWrite := order.InputTokens, order.OutputTokens, order.CachedTokens, order.CacheWriteTokens
		if !order.UsageAvailable {
			if order.Capability != "video" || order.CostVideoFormulaTokens <= 0 {
				return nil, nil
			}
			input, cached, cacheWrite, output = 0, 0, 0, order.CostVideoFormulaTokens
		}
		amount, err = kernel.TokenBillingAmount(10_000,
			kernel.TokenBillingTerm{Tokens: max(0, input-cached-cacheWrite), PriceMicrocredits: cost.InputTokenPriceMicrocredits},
			kernel.TokenBillingTerm{Tokens: output, PriceMicrocredits: cost.OutputTokenPriceMicrocredits},
			kernel.TokenBillingTerm{Tokens: cached, PriceMicrocredits: cost.CachedTokenPriceMicrocredits},
			kernel.TokenBillingTerm{Tokens: cacheWrite, PriceMicrocredits: cost.CacheWriteTokenPriceMicrocredits},
		)
	default:
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &amount, nil
}
