package modelaccess

import "strings"

// Override is a per-model price/ratio adjustment declared on a user group.
type Override struct {
	ModelKey         string
	RatioBasisPoints int64
	PointsPerUSD     int64
	PointsPerCNY     int64
}

// Policy is the storage-free projection of a user group that model access
// decisions need. It deliberately omits identity, timestamps, and display
// fields so callers cannot branch on anything but access facts.
type Policy struct {
	GroupCode        string
	AllChannels      bool
	ChannelIDs       []string
	RatioBasisPoints int64
	PointsPerUSD     int64
	PointsPerCNY     int64
	Overrides        []Override
}

// View is one request's access view: a policy plus whether visibility is
// bypassed. Bypass opens channel visibility only; pricing still uses the
// policy's own ratio and currency.
type View struct {
	Policy
	BypassVisibility bool
}

// AllowsChannel reports whether the view may use a channel. A nil or
// unconfigured view denies by default.
func (v View) AllowsChannel(channelID string) bool {
	if v.BypassVisibility || v.AllChannels {
		return true
	}
	channelID = strings.TrimSpace(channelID)
	if channelID == "" {
		return false
	}
	for _, allowed := range v.ChannelIDs {
		if strings.TrimSpace(allowed) == channelID {
			return true
		}
	}
	return false
}

// OverrideFor returns the first override matching the given model keys in
// priority order. Blank keys never match.
func (v View) OverrideFor(modelKeys ...string) (Override, bool) {
	for _, key := range modelKeys {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		for _, item := range v.Overrides {
			if strings.TrimSpace(item.ModelKey) == key {
				return item, true
			}
		}
	}
	return Override{}, false
}

// EffectiveMultiplierBPS multiplies the group ratio by the matching override
// ratio, rounding up, with the same clamp as the legacy implementation.
func (v View) EffectiveMultiplierBPS(modelKeys ...string) int64 {
	result := v.RatioBasisPoints
	if override, ok := v.OverrideFor(modelKeys...); ok && override.RatioBasisPoints > 0 {
		result = combineMultiplierBPS(v.RatioBasisPoints, override.RatioBasisPoints)
	}
	if result < 1 {
		return 1
	}
	if result > maxMultiplierBPS {
		return maxMultiplierBPS
	}
	return result
}

const (
	scaleBasisPoints = 10_000
	maxMultiplierBPS = 1 << 40
)

// combineMultiplierBPS multiplies basis-point ratios, rounding up per step and
// clamping to a positive result.
func combineMultiplierBPS(values ...int64) int64 {
	result := int64(scaleBasisPoints)
	for _, value := range values {
		if value <= 0 {
			continue
		}
		if result > maxMultiplierBPS/value {
			return maxMultiplierBPS
		}
		result = (result*value + scaleBasisPoints - 1) / scaleBasisPoints
	}
	if result < 1 {
		return 1
	}
	if result > maxMultiplierBPS {
		return maxMultiplierBPS
	}
	return result
}

// PointsRate returns the microcredit rate for a currency, applying the
// override when it is positive. An empty currency is treated as credits.
func (v View) PointsRate(currency string) (int64, bool) {
	override, _ := v.OverrideFor()
	switch strings.ToUpper(strings.TrimSpace(currency)) {
	case "", "CREDITS":
		return scaleBasisPoints, true
	case "USD":
		if override.PointsPerUSD > 0 {
			return override.PointsPerUSD, true
		}
		return v.PointsPerUSD, v.PointsPerUSD > 0
	case "CNY":
		if override.PointsPerCNY > 0 {
			return override.PointsPerCNY, true
		}
		return v.PointsPerCNY, v.PointsPerCNY > 0
	default:
		return 0, false
	}
}
