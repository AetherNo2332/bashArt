package pricing_test

import (
	"encoding/json"
	"testing"

	"bashart/backend/foundation/pricing"
)

func TestPriceTierSelector_WireShape(t *testing.T) {
	raw := []byte(`{
		"resolution": "1080p",
		"video_seconds": 8,
		"provider_model_key": "veo",
		"billing_mode": "token",
		"reference_video": true,
		"reference_seconds": 5,
		"attributes": {"voice": "nova", "steps": 2, "nested": {"b": 1, "a": 2}}
	}`)
	var selector pricing.PriceTierSelector
	if err := json.Unmarshal(raw, &selector); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if selector.Resolution != "1080p" || selector.VideoSeconds != 8 || selector.ProviderModelKey != "veo" ||
		selector.BillingMode != "token" || !selector.ReferenceVideo || selector.ReferenceSeconds != 5 {
		t.Fatalf("selector = %+v", selector)
	}
	if string(selector.Attributes["voice"]) != `"nova"` || string(selector.Attributes["steps"]) != "2" {
		t.Fatalf("attributes = %+v", selector.Attributes)
	}

	empty, err := json.Marshal(pricing.PriceTierSelector{})
	if err != nil {
		t.Fatalf("marshal empty: %v", err)
	}
	if string(empty) != "{}" {
		t.Fatalf("empty selector wire = %s, want {}", empty)
	}

	full, err := json.Marshal(selector)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var wire map[string]json.RawMessage
	if err := json.Unmarshal(full, &wire); err != nil {
		t.Fatalf("unmarshal wire: %v", err)
	}
	for _, key := range []string{"resolution", "video_seconds", "provider_model_key", "billing_mode", "reference_video", "reference_seconds", "attributes"} {
		if _, ok := wire[key]; !ok {
			t.Errorf("wire missing key %q: %s", key, full)
		}
	}
}