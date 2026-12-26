package internal

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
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
		// Billing-mode alias: the legacy "fixed" spelling normalizes to the
		// canonical "fixed_request". token, per_second and other values pass
		// through unchanged.
		if value == "fixed" {
			value = "fixed_request"
		}
		payload["billing_mode"] = value
	}
	if selector.ReferenceVideo {
		payload["reference_video"] = true
	}
	if selector.ReferenceSeconds > 0 {
		payload["reference_seconds"] = selector.ReferenceSeconds
	}
	if len(selector.Attributes) > 0 {
		attributes, err := canonicalAttributes(selector.Attributes)
		if err != nil {
			return "", fmt.Errorf("%w: selector %v", api.ErrInvalidPriceTier, err)
		}
		payload["attributes"] = attributes
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("%w: selector: %v", api.ErrInvalidPriceTier, err)
	}
	return string(encoded), nil
}

// canonicalAttributes validates raw JSON attribute values and returns them
// canonicalized (keys sorted, compact encoding, JSON number literals preserved).
func canonicalAttributes(input map[string]json.RawMessage) (map[string]json.RawMessage, error) {
	out := make(map[string]json.RawMessage, len(input))
	for key, raw := range input {
		if strings.TrimSpace(key) == "" {
			return nil, fmt.Errorf("attribute keys are required")
		}
		canonical, err := canonicalRawMessage(raw)
		if err != nil {
			return nil, fmt.Errorf("attribute %q: %v", key, err)
		}
		out[key] = canonical
	}
	return out, nil
}

func canonicalRawMessage(raw json.RawMessage) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, fmt.Errorf("attribute values are required")
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil {
		return nil, fmt.Errorf("invalid JSON value: %v", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("attribute value must be a single JSON value")
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("canonicalize JSON value: %v", err)
	}
	return json.RawMessage(encoded), nil
}

// costLegs are the five upstream-cost microcredit legs validated together.
func costLegs(tier api.PriceTier) []int64 {
	return []int64{
		tier.CostUnitPriceMicrocredits, tier.CostInputTokenPriceMicrocredits,
		tier.CostOutputTokenPriceMicrocredits, tier.CostCachedTokenPriceMicrocredits,
		tier.CostCacheWriteTokenPriceMicrocredits,
	}
}

// Validate checks every price is a non-negative integer, the cost-known flag
// is consistent with its legs, and identity is present.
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
	for _, cost := range costLegs(tier) {
		if cost < 0 {
			return fmt.Errorf("%w: cost prices must be non-negative", api.ErrInvalidPriceTier)
		}
	}
	if !tier.CostConfigured {
		// Unknown upstream cost: the legs must all read 0 and must not be read
		// as "free". A nonzero leg while the cost is unknown is a contradiction.
		for _, cost := range costLegs(tier) {
			if cost != 0 {
				return fmt.Errorf("%w: cost_configured is false but cost prices are set", api.ErrInvalidPriceTier)
			}
		}
	}
	return nil
}

// tierSelectorMap parses a stored selector key into its top-level selector map.
// A malformed tier key is skipped by the caller rather than failing the match.
func tierSelectorMap(key string) (map[string]any, error) {
	var parsed map[string]any
	if err := json.Unmarshal([]byte(key), &parsed); err != nil {
		return nil, err
	}
	return parsed, nil
}

// Select picks the active tier whose selector is a subset of the request
// selector: every top-level key declared by the tier is present in the request
// with a deep-equal value. Specificity (tier map key count) wins over price
// version, which wins over id; the empty wildcard selector ("{}") matches any
// request and only applies when no specific candidate exists. No match is an
// error, never a guess.
func (t *T) Select(tiers []api.PriceTier, selector api.PriceTierSelector) (api.PriceTier, error) {
	key, err := t.Normalize(selector)
	if err != nil {
		return api.PriceTier{}, err
	}
	requestMap, err := tierSelectorMap(key)
	if err != nil {
		return api.PriceTier{}, fmt.Errorf("%w: selector %s", api.ErrPriceTierNotFound, key)
	}

	type candidate struct {
		tier        api.PriceTier
		specificity int
	}
	var candidates []candidate
	for _, tier := range tiers {
		if !tier.Enabled {
			continue
		}
		raw := strings.TrimSpace(tier.SelectorKey)
		if raw == "" || raw == "{}" {
			candidates = append(candidates, candidate{tier: tier, specificity: 0})
			continue
		}
		tierMap, err := tierSelectorMap(raw)
		if err != nil {
			continue
		}
		matches := true
		for tierKey, tierValue := range tierMap {
			requestValue, ok := requestMap[tierKey]
			if !ok || !reflect.DeepEqual(requestValue, tierValue) {
				matches = false
				break
			}
		}
		if matches {
			candidates = append(candidates, candidate{tier: tier, specificity: len(tierMap)})
		}
	}
	if len(candidates) == 0 {
		return api.PriceTier{}, fmt.Errorf("%w: selector %s", api.ErrPriceTierNotFound, key)
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].specificity != candidates[j].specificity {
			return candidates[i].specificity > candidates[j].specificity
		}
		if candidates[i].tier.PriceVersion != candidates[j].tier.PriceVersion {
			return candidates[i].tier.PriceVersion > candidates[j].tier.PriceVersion
		}
		return candidates[i].tier.ID < candidates[j].tier.ID
	})
	return candidates[0].tier, nil
}
