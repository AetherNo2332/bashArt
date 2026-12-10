package logicalmodel

import (
	"yingce/backend/internal/billing"
	"yingce/backend/internal/model"
)

func (s *Runtime) applyGroupCatalogPricing(policy billing.CreditPolicy, access *Access, cm *model.ChannelModel, publicModel *PublicChannelModel) error {
	for index := range publicModel.PriceTiers {
		tier := &publicModel.PriceTiers[index]
		pricing, prices, err := groupTierPricesWithPolicy(policy, access, cm, &model.ChannelModelPriceTier{
			UnitPriceMicrocredits: tier.UnitPriceMicrocredits, InputTokenPriceMicrocredits: tier.InputTokenPriceMicrocredits,
			OutputTokenPriceMicrocredits: tier.OutputTokenPriceMicrocredits, CachedTokenPriceMicrocredits: tier.CachedTokenPriceMicrocredits,
			CacheWriteTokenPriceMicrocredits: tier.CacheWriteTokenPriceMicrocredits,
		}, cm.ModelKey)
		if err != nil {
			return err
		}
		// 带参考视频价格复用同一换算：按秒价换算 Unit，Token 价换算 Output。
		_, referencePrices, err := groupTierPricesWithPolicy(policy, access, cm, &model.ChannelModelPriceTier{
			UnitPriceMicrocredits: tier.ReferenceVideoUnitPriceMicrocredits, OutputTokenPriceMicrocredits: tier.ReferenceVideoOutputTokenPriceMicrocredits,
		}, cm.ModelKey)
		if err != nil {
			return err
		}
		tier.ReferenceVideoUnitPriceMicrocredits = effectiveCatalogPrice(referencePrices.Unit, pricing.MultiplierBPS)
		tier.ReferenceVideoOutputTokenPriceMicrocredits = effectiveCatalogPrice(referencePrices.Output, pricing.MultiplierBPS)
		tier.UnitPriceMicrocredits = effectiveCatalogPrice(prices.Unit, pricing.MultiplierBPS)
		tier.InputTokenPriceMicrocredits = effectiveCatalogPrice(prices.Input, pricing.MultiplierBPS)
		tier.OutputTokenPriceMicrocredits = effectiveCatalogPrice(prices.Output, pricing.MultiplierBPS)
		tier.CachedTokenPriceMicrocredits = effectiveCatalogPrice(prices.Cached, pricing.MultiplierBPS)
		tier.CacheWriteTokenPriceMicrocredits = effectiveCatalogPrice(prices.CacheWrite, pricing.MultiplierBPS)
		for ruleIndex := range tier.TokenPriceRules {
			rule := &tier.TokenPriceRules[ruleIndex]
			_, rulePrices, ruleErr := groupTierPricesWithPolicy(policy, access, cm, &model.ChannelModelPriceTier{
				InputTokenPriceMicrocredits: rule.InputTokenPriceMicrocredits, OutputTokenPriceMicrocredits: rule.OutputTokenPriceMicrocredits,
				CachedTokenPriceMicrocredits: rule.CachedTokenPriceMicrocredits, CacheWriteTokenPriceMicrocredits: rule.CacheWriteTokenPriceMicrocredits,
			}, cm.ModelKey)
			if ruleErr != nil {
				return ruleErr
			}
			rule.InputTokenPriceMicrocredits = effectiveCatalogPrice(rulePrices.Input, pricing.MultiplierBPS)
			rule.OutputTokenPriceMicrocredits = effectiveCatalogPrice(rulePrices.Output, pricing.MultiplierBPS)
			rule.CachedTokenPriceMicrocredits = effectiveCatalogPrice(rulePrices.Cached, pricing.MultiplierBPS)
			rule.CacheWriteTokenPriceMicrocredits = effectiveCatalogPrice(rulePrices.CacheWrite, pricing.MultiplierBPS)
		}
	}
	publicModel.PricingMode, publicModel.DisplayPrice, publicModel.PriceLabel = computeChannelModelPriceDisplay(cm, publicModel.PriceTiers)
	return nil
}

func publicTokenPriceRules(capability string, tier model.ChannelModelPriceTier) []model.TokenPriceRule {
	if capability != "text" || tier.BillingMode != "token" || !tier.TokenPriceRulesEnabled {
		return nil
	}
	rules := make([]model.TokenPriceRule, 0, len(tier.TokenPriceRules))
	for _, rule := range tier.TokenPriceRules {
		if rule.Enabled {
			rule.Weekdays = append([]int(nil), rule.Weekdays...)
			rules = append(rules, rule)
		}
	}
	if len(rules) == 0 {
		return nil
	}
	return rules
}

func effectiveCatalogPrice(price int64, multiplierBPS int64) int64 {
	if price <= 0 {
		return price
	}
	amount, err := billing.CreditAmount(price, 1, multiplierBPS)
	if err != nil {
		return price
	}
	return amount
}

func computeChannelModelPriceDisplay(cm *model.ChannelModel, priceTiers []PublicChannelModelPriceTier) (string, *int64, string) {
	if len(priceTiers) == 0 {
		return "provider", nil, "未配置"
	}
	if len(priceTiers) == 1 {
		tier := priceTiers[0]
		price := getChannelTierDisplayPrice(tier)
		if price > 0 {
			return "provider", &price, ""
		}
	}
	// 多个价格档，显示"按渠道规格计费"
	return "provider", nil, "按渠道规格计费"
}

func getChannelTierDisplayPrice(tier PublicChannelModelPriceTier) int64 {
	if tier.BillingMode == "fixed_request" || tier.BillingMode == "per_second" {
		return tier.UnitPriceMicrocredits
	}
	if tier.OutputTokenPriceMicrocredits > 0 {
		return tier.OutputTokenPriceMicrocredits
	}
	if tier.InputTokenPriceMicrocredits > 0 {
		return tier.InputTokenPriceMicrocredits
	}
	return 0
}
