package internal

import (
	"errors"
	"math"
	"math/big"

	"bashart/backend/capability/providercatalog/api"
)

// YuanToMicrocredits converts CNY to microcredits (1 CNY = 1e6 microcredits),
// rounding to the nearest microcredit.
func YuanToMicrocredits(yuan float64) int64 {
	return int64(math.Round(yuan * api.MicrocreditsPerYuan))
}

// MarkupBasisPoints validates a markup percentage (0..1000%, at most two
// decimal places) and converts it to basis points.
func MarkupBasisPoints(percent float64) (int64, error) {
	if math.IsNaN(percent) || math.IsInf(percent, 0) || percent < 0 || percent > api.MaxMarkupPercent {
		return 0, errors.New("markup_percent must be within 0..1000")
	}
	bp := math.Round(percent * 100)
	if math.Abs(percent*100-bp) > 1e-6 {
		return 0, errors.New("markup_percent may carry at most two decimal places")
	}
	return int64(bp), nil
}

// ApplyMarkup computes sale = cost * (1 + bp/10000), rounding up to the next
// microcredit so the realized markup is never below the requested percentage.
func ApplyMarkup(cost api.CostMicrocredits, basisPoints int64) api.CostMicrocredits {
	return api.CostMicrocredits{
		Unit:       markupOne(cost.Unit, basisPoints),
		Input:      markupOne(cost.Input, basisPoints),
		Output:     markupOne(cost.Output, basisPoints),
		Cached:     markupOne(cost.Cached, basisPoints),
		CacheWrite: markupOne(cost.CacheWrite, basisPoints),
	}
}

func markupOne(cost, basisPoints int64) int64 {
	if cost <= 0 {
		return 0
	}
	numerator := new(big.Int).Mul(big.NewInt(cost), big.NewInt(10_000+basisPoints))
	quotient, remainder := new(big.Int).QuoRem(numerator, big.NewInt(10_000), new(big.Int))
	if remainder.Sign() > 0 {
		quotient.Add(quotient, big.NewInt(1))
	}
	return quotient.Int64()
}

// costFor converts one raw price tier to cost microcredits. Token tiers price
// per million tokens; video token tiers bill only the output leg.
func costFor(capability, billingMode string, tier rawPriceTier) api.CostMicrocredits {
	if billingMode == "token" {
		cost := api.CostMicrocredits{
			Output: YuanToMicrocredits(tier.OutputPerMillion),
		}
		if capability != "video" {
			cost.Input = YuanToMicrocredits(tier.InputPerMillion)
			cost.Cached = YuanToMicrocredits(tier.CachedPerMillion)
			cost.CacheWrite = YuanToMicrocredits(tier.CacheWritePerMillion)
		}
		return cost
	}
	return api.CostMicrocredits{Unit: YuanToMicrocredits(tier.Cost)}
}
