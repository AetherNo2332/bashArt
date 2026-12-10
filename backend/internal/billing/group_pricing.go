package billing

import (
	"strings"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type GroupPricingFacts struct {
	Code                                         string
	RatioBasisPoints, PointsPerUSD, PointsPerCNY int64
}

func NormalizePriceCurrency(value string) (string, error) {
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case "", "CREDITS":
		return model.PriceCurrencyCredits, nil
	case model.PriceCurrencyUSD:
		return model.PriceCurrencyUSD, nil
	case model.PriceCurrencyCNY:
		return model.PriceCurrencyCNY, nil
	default:
		return "", kernel.BadAuthRequest("计价货币只支持积分、USD 或 CNY")
	}
}

func GroupPricing(group GroupPricingFacts, currency string, override *model.UserGroupModelOverride) (Pricing, error) {
	normalizedCurrency, err := NormalizePriceCurrency(currency)
	if err != nil {
		return Pricing{}, err
	}
	result := Pricing{GroupCode: group.Code, Currency: normalizedCurrency, MultiplierBPS: group.RatioBasisPoints}
	if override != nil && override.RatioBasisPoints > 0 {
		result.MultiplierBPS = CombineMultiplierBPS(group.RatioBasisPoints, override.RatioBasisPoints)
	}
	switch normalizedCurrency {
	case model.PriceCurrencyCredits:
		result.RateMicrocredits = CreditScale
	case model.PriceCurrencyUSD:
		result.RateMicrocredits = group.PointsPerUSD
		if override != nil && override.PointsPerUSD > 0 {
			result.RateMicrocredits = override.PointsPerUSD
		}
	case model.PriceCurrencyCNY:
		result.RateMicrocredits = group.PointsPerCNY
		if override != nil && override.PointsPerCNY > 0 {
			result.RateMicrocredits = override.PointsPerCNY
		}
	}
	if result.RateMicrocredits <= 0 {
		return Pricing{}, kernel.ModelPriceNotConfigured("当前账号分组尚未配置 " + normalizedCurrency + " 兑换积分比例")
	}
	if result.MultiplierBPS <= 0 {
		return Pricing{}, kernel.ModelPriceNotConfigured("当前账号分组倍率无效")
	}
	return result, nil
}
