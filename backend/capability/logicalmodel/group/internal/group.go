package internal

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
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

// Validate parses overrides and checks the full numeric contract. The decoder
// refuses unknown fields: a stale camelCase key fails closed as ErrInvalid
// instead of being silently dropped onto a zero/default override.
func (t *T) Validate(group api.UserGroup) ([]api.GroupOverride, error) {
	if group.RatioBasisPoints <= 0 || group.RatioBasisPoints > api.MaxUserGroupRatioBPS {
		return nil, fmt.Errorf("%w: ratioBasisPoints=%d", api.ErrGroupRatioOutOfRange, group.RatioBasisPoints)
	}
	if group.PointsPerUSD < 0 || group.PointsPerUSD > maxPointsPerCurrency || group.PointsPerCNY < 0 || group.PointsPerCNY > maxPointsPerCurrency {
		return nil, fmt.Errorf("%w: currency points out of range", api.ErrInvalid)
	}
	raw := strings.TrimSpace(group.ModelOverridesJSON)
	if raw == "" {
		raw = "[]"
	}
	var overrides []api.GroupOverride
	dec := json.NewDecoder(bytes.NewReader([]byte(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&overrides); err != nil {
		return nil, fmt.Errorf("%w: model overrides: %v", api.ErrInvalid, err)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return nil, fmt.Errorf("%w: model overrides: trailing data after override list", api.ErrInvalid)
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
	product := new(big.Int).Mul(big.NewInt(left), big.NewInt(right))
	product.Add(product, big.NewInt(scaleBasisPoints-1))
	product.Quo(product, big.NewInt(scaleBasisPoints))
	if !product.IsInt64() {
		return api.MaxMultiplierBPS
	}
	value := product.Int64()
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
	numerator := new(big.Int).Mul(big.NewInt(priceMicrocredits), big.NewInt(rate))
	numerator.Mul(numerator, big.NewInt(multiplier))
	denominator := big.NewInt(creditScale * scaleBasisPoints)
	numerator.Add(numerator, new(big.Int).Sub(denominator, big.NewInt(1)))
	numerator.Quo(numerator, denominator)
	if !numerator.IsInt64() {
		return 0, fmt.Errorf("%w: converted price overflows int64", api.ErrInvalid)
	}
	return numerator.Int64(), nil
}
