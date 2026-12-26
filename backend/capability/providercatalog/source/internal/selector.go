package internal

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"bashart/backend/foundation/pricing"
)

// normalizeSelector converts the external catalog's free-form flat selector
// object into the shared typed selector vocabulary. Known keys are matched
// case-insensitively with snake_case/camelCase aliases; explicit "attributes"
// entries and unknown top-level keys are preserved as raw JSON values under
// Attributes (unknown keys sorted for deterministic collision handling). A nil
// selector normalizes to the zero value (wire "{}").
func normalizeSelector(raw map[string]any) pricing.PriceTierSelector {
	selector := pricing.PriceTierSelector{}
	if len(raw) == 0 {
		return selector
	}
	unknown := make([]string, 0, len(raw))
	for key, value := range raw {
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "resolution":
			selector.Resolution = selectorString(value)
		case "video_seconds", "videoseconds":
			selector.VideoSeconds = selectorInt(value)
		case "provider_model_key", "providermodelkey":
			selector.ProviderModelKey = selectorString(value)
		case "billing_mode", "billingmode":
			selector.BillingMode = selectorString(value)
		case "reference_video", "referencevideo":
			selector.ReferenceVideo = selectorBool(value)
		case "reference_seconds", "referenceseconds":
			selector.ReferenceSeconds = selectorInt(value)
		case "attributes":
			if attributes, ok := value.(map[string]any); ok {
				for attrKey, attrValue := range attributes {
					setAttribute(&selector, attrKey, attrValue)
				}
			}
		default:
			unknown = append(unknown, key)
		}
	}
	sort.Strings(unknown)
	for _, key := range unknown {
		setAttribute(&selector, key, raw[key])
	}
	return selector
}

func setAttribute(selector *pricing.PriceTierSelector, key string, value any) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return
	}
	if selector.Attributes == nil {
		selector.Attributes = map[string]json.RawMessage{}
	}
	selector.Attributes[key] = json.RawMessage(encoded)
}

func selectorString(value any) string {
	if value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return strings.TrimSpace(text)
	}
	return strings.TrimSpace(fmt.Sprint(value))
}

func selectorInt(value any) int {
	switch typed := value.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	case json.Number:
		parsed, _ := typed.Int64()
		return int(parsed)
	default:
		return 0
	}
}

func selectorBool(value any) bool {
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		return strings.EqualFold(strings.TrimSpace(typed), "true")
	default:
		return false
	}
}