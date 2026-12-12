package billing

import (
	"errors"
	"math/big"
	"time"
	"yingce/backend/internal/model"
)

type Pricing struct {
	GroupCode        string
	Currency         string
	RateMicrocredits int64
	MultiplierBPS    int64
}

func (p Pricing) ConvertPrice(price int64) (int64, error) {
	if price < 0 {
		return 0, errors.New("模型价格无效")
	}
	if p.RateMicrocredits == CreditScale || price == 0 {
		return price, nil
	}
	product := new(big.Int).Mul(big.NewInt(price), big.NewInt(p.RateMicrocredits))
	scale := big.NewInt(CreditScale)
	product.Add(product, new(big.Int).Sub(scale, big.NewInt(1)))
	product.Quo(product, scale)
	if !product.IsInt64() {
		return 0, errors.New("模型价格换算溢出")
	}
	return product.Int64(), nil
}

// CombineMultiplierBPS 连乘多个基点倍率并向上取整，结果至少为 1 个基点。
func CombineMultiplierBPS(values ...int64) int64 {
	result := big.NewInt(10_000)
	scale := big.NewInt(10_000)
	for _, value := range values {
		if value <= 0 {
			continue
		}
		result.Mul(result, big.NewInt(value))
		result.Add(result, big.NewInt(9_999))
		result.Quo(result, scale)
	}
	if !result.IsInt64() || result.Int64() > 1<<40 {
		return 1 << 40
	}
	if result.Int64() < 1 {
		return 1
	}
	return result.Int64()
}

func TokenPriceRuleSnapshot(pricing Pricing, capability string, tier *model.ChannelModelPriceTier, at time.Time) ([]model.BillingTokenPriceRule, error) {
	if tier == nil || capability != "text" || tier.BillingMode != "token" || !tier.TokenPriceRulesEnabled {
		return nil, nil
	}
	var result []model.BillingTokenPriceRule
	for index, rule := range tier.TokenPriceRules {
		if !rule.Enabled || !rule.MatchesTime(at) {
			continue
		}
		candidate := model.BillingTokenPriceRule{Rule: index + 1, MinInputTokens: rule.MinInputTokens, MaxInputTokens: rule.MaxInputTokens}
		for _, pair := range []struct {
			source int64
			target *int64
		}{
			{rule.InputTokenPriceMicrocredits, &candidate.Input},
			{rule.OutputTokenPriceMicrocredits, &candidate.Output},
			{rule.CachedTokenPriceMicrocredits, &candidate.Cached},
			{rule.CacheWriteTokenPriceMicrocredits, &candidate.CacheWrite},
		} {
			converted, err := pricing.ConvertPrice(pair.source)
			if err != nil {
				return nil, err
			}
			*pair.target = converted
		}
		result = append(result, candidate)
	}
	return result, nil
}

// TierCreditPrices 是换算为微积分后的价格档单价。
type TierCreditPrices struct {
	Unit, Input, Output, Cached, CacheWrite int64
}

func TierPricesWithPolicy(policy CreditPolicy, pricing Pricing, tier *model.ChannelModelPriceTier, modelKey string) (Pricing, TierCreditPrices, error) {
	policyBPS := policy.DefaultMultiplierBPS
	if configured := policy.ModelMultiplierBPS[modelKey]; configured > 0 {
		policyBPS = configured
	}
	pricing.MultiplierBPS = CombineMultiplierBPS(policyBPS, pricing.MultiplierBPS)
	var prices TierCreditPrices
	for _, pair := range []struct {
		source int64
		target *int64
	}{
		{tier.UnitPriceMicrocredits, &prices.Unit},
		{tier.InputTokenPriceMicrocredits, &prices.Input},
		{tier.OutputTokenPriceMicrocredits, &prices.Output},
		{tier.CachedTokenPriceMicrocredits, &prices.Cached},
		{tier.CacheWriteTokenPriceMicrocredits, &prices.CacheWrite},
	} {
		converted, convertErr := pricing.ConvertPrice(pair.source)
		if convertErr != nil {
			return Pricing{}, TierCreditPrices{}, convertErr
		}
		*pair.target = converted
	}
	return pricing, prices, nil
}

func QuoteBillingUsage(pricedAt time.Time, pricing Pricing, prices TierCreditPrices, item *model.ChannelModel, tier *model.ChannelModelPriceTier, tokenEstimate TokenEstimate, quantity int64) (int64, []model.BillingTokenPriceRule, error) {
	var amount int64
	var err error
	multiplierBPS := pricing.MultiplierBPS
	var tokenRules []model.BillingTokenPriceRule
	if tier.BillingMode == "token" {
		// 时段在此锁定：pricedAt 的东八区时间决定哪些规则可用，结算只再按真实输入 Token 选档。
		tokenRules, err = TokenPriceRuleSnapshot(pricing, item.Capability, tier, pricedAt)
		if err != nil {
			return 0, nil, err
		}
		holdPrices := prices
		if rule, ok := model.MatchBillingTokenPriceRule(tokenRules, tokenEstimate.InputTokens); ok {
			holdPrices = TierCreditPrices{Input: rule.Input, Output: rule.Output, Cached: rule.Cached, CacheWrite: rule.CacheWrite}
		}
		amount, err = TokenEstimateAmount(&model.ChannelModel{InputTokenPriceMicrocredits: holdPrices.Input, OutputTokenPriceMicrocredits: holdPrices.Output, CachedTokenPriceMicrocredits: holdPrices.Cached, CacheWriteTokenPriceMicrocredits: holdPrices.CacheWrite}, tokenEstimate, multiplierBPS)
	} else {
		amount, err = CreditAmount(prices.Unit, quantity, multiplierBPS)
	}
	if err != nil {
		return 0, nil, err
	}
	return amount, tokenRules, nil
}
