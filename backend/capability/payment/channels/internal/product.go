package internal

import (
	"strings"

	"bashart/backend/capability/payment/api"
)

// ValidateProduct checks the required fields of a top-up product write. The
// same gate runs for create and update; an update additionally needs an id.
// Kind is empty (=credits) or "credits"/"storage"; a storage product carries the
// entitlement bytes and the duration mode: "days" requires positive bytes and
// positive days, "permanent" requires positive bytes and zero days. Prices,
// stock and limits may be zero but never negative.
func ValidateProduct(p api.Product, creating bool) error {
	if !creating && strings.TrimSpace(p.ID) == "" {
		return ConfigInvalid("product id is required for an update")
	}
	if strings.TrimSpace(p.Name) == "" {
		return ConfigInvalid("product name is required")
	}
	if p.PriceCents < 0 || p.Stock < 0 || p.PerUserLimit < 0 {
		return ConfigInvalid("product price_cents, stock and per_user_limit must not be negative")
	}
	if p.Microcredits.Sign() < 0 {
		return ConfigInvalid("product microcredits must not be negative")
	}
	durationMode := strings.TrimSpace(p.DurationMode)
	if durationMode == "" {
		durationMode = api.DurationModeDays
	}
	switch durationMode {
	case api.DurationModeDays, api.DurationModePermanent:
	default:
		return ConfigInvalid("unknown product duration_mode %q", p.DurationMode)
	}
	switch p.Kind {
	case "", "credits":
	case "storage":
		if p.StorageBytes <= 0 {
			return ConfigInvalid("a storage product requires positive storage_bytes")
		}
		switch durationMode {
		case api.DurationModePermanent:
			if p.StorageDays != 0 {
				return ConfigInvalid("a permanent storage product sets storage_days = 0")
			}
		case api.DurationModeDays:
			if p.StorageDays <= 0 {
				return ConfigInvalid("a days storage product requires positive storage_days")
			}
		}
	default:
		return ConfigInvalid("unknown product kind %q", p.Kind)
	}
	return nil
}
