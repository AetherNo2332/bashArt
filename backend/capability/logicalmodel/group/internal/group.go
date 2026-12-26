package internal

import (
	"fmt"
	"math"
	"strings"

	"bashart/backend/capability/logicalmodel/api"
)

const (
	maxPointsPerCurrency int64 = 1_000_000 * 1_000_000
	creditScale          int64 = 1_000_000
	scaleBasisPoints     int64 = 10_000
)

// Deps is the empty dependency statement.
type Deps struct{}

// T is stateless.
type T struct{}

// New builds the calculator.
func New(deps Deps) (*T, error) { return &T{}, nil }

// Validate checks the full numeric contract over the typed override list. The
// HTTP decode layer rejects unknown/camelCase keys fail-closed; this invariant
// keeps the range, duplicate and key-length checks on the decoded values.
func (t *T) Validate(group api.UserGroup) ([]api.GroupOverride, error) {
	if group.RatioBasisPoints <= 0 || group.RatioBasisPoints > api.MaxUserGroupRatioBPS {
		return nil, fmt.Errorf("%w: ratioBasisPoints=%d", api.ErrGroupRatioOutOfRange, group.RatioBasisPoints)
	}
	if group.PointsPerUSD < 0 || group.PointsPerUSD > maxPointsPerCurrency || group.PointsPerCNY < 0 || group.PointsPerCNY > maxPointsPerCurrency {
		return nil, fmt.Errorf("%w: currency points out of range", api.ErrInvalid)
	}
	overrides := group.ModelOverrides
	if overrides == nil {
		overrides = []api.GroupOverride{}
	}
	seen := map[string]bool{}
	for i := range overrides {
		item := &overrides[i]
		item.ModelKey = strings.TrimPrefix(strings.TrimSpace(item.ModelKey), "models/")
		if item.ModelKey == "" || len([]rune(item.ModelKey)) > 120 {
			return nil, fmt.Errorf("%w: override model key is invalid", api.ErrInvalid)
		}
		if seen[item.ModelKey] {
			return nil, fmt.Errorf("%w: duplicate override for %s", api.ErrInvalid, item.ModelKey)
		}
		seen[item.ModelKey] = true
		if item.RatioBasisPoints < 0 || item.RatioBasisPoints > api.MaxUserGroupRatioBPS {
			return nil, fmt.Errorf("%w: model override ratio=%d", api.ErrGroupRatioOutOfRange, item.RatioBasisPoints)
		}
		if item.PointsPerUSD < 0 || item.PointsPerUSD > maxPointsPerCurrency || item.PointsPerCNY < 0 || item.PointsPerCNY > maxPointsPerCurrency {
			return nil, fmt.Errorf("%w: model override currency points out of range", api.ErrInvalid)
		}
	}
	return overrides, nil
}

func findOverride(overrides []api.GroupOverride, modelKeys []string) (api.GroupOverride, bool) {
	for _, raw := range modelKeys {
		key := strings.TrimSpace(raw)
		if key == "" {
			continue
		}
		for _, item := range overrides {
			if item.ModelKey == key {
				return item, true
			}
		}
	}
	return api.GroupOverride{}, false
}

// Multiplier combines base and override ratios, rounding up and clamping.
func (t *T) Multiplier(group api.UserGroup, modelKeys ...string) (int64, error) {
	overrides, err := t.Validate(group)
	if err != nil {
		return 0, err
	}
	result := group.RatioBasisPoints
	if override, ok := findOverride(overrides, modelKeys); ok && override.RatioBasisPoints > 0 {
		result = combine(result, override.RatioBasisPoints)
	}
	if result < 1 {
		result = 1
	}
	if result > api.MaxMultiplierBPS {
		result = api.MaxMultiplierBPS
	}
	return result, nil
}

func combine(left, right int64) int64 {
	if left <= 0 || right <= 0 {
		return max(left, right)
	}
	if left > math.MaxInt64/right {
		return api.MaxMultiplierBPS
	}
	product := left * right
	if product > math.MaxInt64-(scaleBasisPoints-1) {
		return api.MaxMultiplierBPS
	}
	value := (product + scaleBasisPoints - 1) / scaleBasisPoints
	if value > api.MaxMultiplierBPS {
		return api.MaxMultiplierBPS
	}
	return max(value, 1)
}

// ConvertPrice computes ceil(price * rate * multiplier / 1e6 / 1e4).
func (t *T) ConvertPrice(group api.UserGroup, priceMicrocredits int64, currency string, modelKeys ...string) (int64, error) {
	overrides, err := t.Validate(group)
	if err != nil {
		return 0, err
	}
	if priceMicrocredits < 0 {
		return 0, fmt.Errorf("%w: price cannot be negative", api.ErrInvalid)
	}
	normalized := strings.ToUpper(strings.TrimSpace(currency))
	rate := int64(0)
	switch normalized {
	case "", "CREDITS":
		rate = creditScale
	case "USD":
		rate = group.PointsPerUSD
	case "CNY":
		rate = group.PointsPerCNY
	default:
		return 0, fmt.Errorf("%w: %q", api.ErrCurrencyUnsupported, currency)
	}
	override, hasOverride := findOverride(overrides, modelKeys)
	if hasOverride {
		if normalized == "USD" && override.PointsPerUSD > 0 {
			rate = override.PointsPerUSD
		}
		if normalized == "CNY" && override.PointsPerCNY > 0 {
			rate = override.PointsPerCNY
		}
	}
	if rate <= 0 {
		if normalized == "USD" || normalized == "CNY" {
			return 0, fmt.Errorf("%w: currency rate is not configured", api.ErrInvalid)
		}
	}
	multiplier := group.RatioBasisPoints
	if hasOverride && override.RatioBasisPoints > 0 {
		multiplier = combine(group.RatioBasisPoints, override.RatioBasisPoints)
	}
	if multiplier < 1 {
		multiplier = 1
	}
	if multiplier > api.MaxMultiplierBPS {
		multiplier = api.MaxMultiplierBPS
	}
	converted, err := convertCeil(priceMicrocredits, rate, multiplier)
	if err != nil {
		return 0, fmt.Errorf("%w: converted price overflows int64", api.ErrInvalid)
	}
	return converted, nil
}

// convertCeil computes ceil(price * rate * multiplier / 1e6 / 1e4) entirely in
// int64 and fails closed when any intermediate step overflows.
func convertCeil(price, rate, multiplier int64) (int64, error) {
	if price <= 0 {
		return 0, nil
	}
	if rate <= 0 || rate > math.MaxInt64/price {
		return 0, fmt.Errorf("overflow")
	}
	product := price * rate
	denominator := creditScale * scaleBasisPoints
	if multiplier <= 0 || multiplier > (math.MaxInt64-(denominator-1))/product {
		return 0, fmt.Errorf("overflow")
	}
	numerator := product*multiplier + (denominator - 1)
	return numerator / denominator, nil
}
