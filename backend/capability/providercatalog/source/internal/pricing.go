package internal

import (
	"errors"
	"math"

	"bashart/backend/capability/providercatalog/api"
)

// maxMarkupBasisPoints is the ceiling of a validated markup (1000%).
const maxMarkupBasisPoints = int64(100_000)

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
func ApplyMarkup(cost api.CostMicrocredits, basisPoints int64) (api.CostMicrocredits, error) {
	unit, err := markupOne(cost.Unit, basisPoints)
	if err != nil {
		return api.CostMicrocredits{}, err
	}
	input, err := markupOne(cost.Input, basisPoints)
	if err != nil {
		return api.CostMicrocredits{}, err
	}
	output, err := markupOne(cost.Output, basisPoints)
	if err != nil {
		return api.CostMicrocredits{}, err
	}
	cached, err := markupOne(cost.Cached, basisPoints)
	if err != nil {
		return api.CostMicrocredits{}, err
	}
	cacheWrite, err := markupOne(cost.CacheWrite, basisPoints)
	if err != nil {
		return api.CostMicrocredits{}, err
	}
	return api.CostMicrocredits{
		Unit:       unit,
		Input:      input,
		Output:     output,
		Cached:     cached,
		CacheWrite: cacheWrite,
	}, nil
}

// markupOne computes ceil(cost * (10000+bp) / 10000) in int64 and fails
// closed on overflow instead of truncating.
func markupOne(cost, basisPoints int64) (int64, error) {
	if cost <= 0 {
		return 0, nil
	}
	if basisPoints < 0 || basisPoints > maxMarkupBasisPoints {
		return 0, errors.New("markup basis points must be within 0..100000")
	}
	factor := 10_000 + basisPoints
	if cost > math.MaxInt64/factor {
		return 0, errors.New("markup overflows int64 microcredits")
	}
	product := cost * factor
	quotient := product / 10_000
	if product%10_000 != 0 {
		quotient++
	}
	return quotient, nil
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
