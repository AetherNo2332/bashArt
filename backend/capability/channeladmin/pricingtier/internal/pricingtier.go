package internal

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"bashart/backend/capability/channeladmin/api"
)

// Deps is the empty dependency statement.
type Deps struct{}

// T holds no mutable state.
type T struct{}

// New builds the pure matcher.
func New(deps Deps) (*T, error) { return &T{}, nil }

// Normalize builds the canonical, key-sorted selector JSON.
func (t *T) Normalize(selector api.PriceTierSelector) (string, error) {
	if selector.VideoSeconds < 0 || selector.ReferenceSeconds < 0 {
		return "", fmt.Errorf("%w: seconds cannot be negative", api.ErrInvalidPriceTier)
	}
	payload := map[string]any{}
	if value := strings.ToLower(strings.TrimSpace(selector.Resolution)); value != "" {
		payload["resolution"] = value
	}
	if selector.VideoSeconds > 0 {
		payload["video_seconds"] = selector.VideoSeconds
	}
	if value := strings.TrimSpace(selector.ProviderModelKey); value != "" {
		payload["provider_model_key"] = value
	}
	if value := strings.ToLower(strings.TrimSpace(selector.BillingMode)); value != "" {
		payload["billing_mode"] = value
	}
	if selector.ReferenceVideo {
		payload["reference_video"] = true
	}
	if selector.ReferenceSeconds > 0 {
		payload["reference_seconds"] = selector.ReferenceSeconds
	}
	if len(selector.Attributes) > 0 {
		payload["attributes"] = canonicalMap(selector.Attributes)
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("%w: selector: %v", api.ErrInvalidPriceTier, err)
	}
	return string(encoded), nil
}

func canonicalMap(input map[string]any) any {
	keys := make([]string, 0, len(input))
	for key := range input {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	// encoding/json sorts map keys already; sorting here documents the
	// invariant and keeps the contract explicit for future non-JSON encoders.
	out := make(map[string]any, len(keys))
	for _, key := range keys {
		out[key] = input[key]
	}
	return out
}

// Validate checks every price is a non-negative integer and identity is present.
func (t *T) Validate(tier api.PriceTier) error {
	if strings.TrimSpace(tier.ChannelModelID) == "" {
		return fmt.Errorf("%w: channel_model_id is required", api.ErrInvalidPriceTier)
	}
	if tier.VideoSeconds < 0 || tier.PriceVersion < 0 {
		return fmt.Errorf("%w: negative seconds or version", api.ErrInvalidPriceTier)
	}
	for _, price := range []int64{
		tier.UnitPriceMicrocredits, tier.InputTokenPriceMicrocredits, tier.OutputTokenPriceMicrocredits,
		tier.CachedTokenPriceMicrocredits, tier.CacheWriteTokenPriceMicrocredits,
		tier.ReferenceVideoUnitPriceMicrocredits, tier.ReferenceVideoOutputTokenPriceMicrocredits,
	} {
		if price < 0 {
			return fmt.Errorf("%w: prices must be non-negative", api.ErrInvalidPriceTier)
		}
	}
	return nil
}

// Select picks the highest-version active exact match, then the explicit
// wildcard selector ("{}"), never guessing.
func (t *T) Select(tiers []api.PriceTier, selector api.PriceTierSelector) (api.PriceTier, error) {
	key, err := t.Normalize(selector)
	if err != nil {
		return api.PriceTier{}, err
	}
	var exact, wildcard []api.PriceTier
	for _, tier := range tiers {
		if !tier.Enabled {
			continue
		}
		switch strings.TrimSpace(tier.SelectorKey) {
		case key:
			exact = append(exact, tier)
		case "{}", "":
			wildcard = append(wildcard, tier)
		}
	}
	candidates := exact
	if len(candidates) == 0 {
		candidates = wildcard
	}
	if len(candidates) == 0 {
		return api.PriceTier{}, fmt.Errorf("%w: selector %s", api.ErrPriceTierNotFound, key)
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].PriceVersion != candidates[j].PriceVersion {
			return candidates[i].PriceVersion > candidates[j].PriceVersion
		}
		return candidates[i].ID < candidates[j].ID
	})
	return candidates[0], nil
}
