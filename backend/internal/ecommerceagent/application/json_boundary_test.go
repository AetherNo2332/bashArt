package application

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/generation"
)

func TestJSONBoundaryPreservesLargeIntegersAndTypedFields(t *testing.T) {
	raw := []byte(`{"width":800,"height":600,"meta":{"id":9007199254740993}}`)
	var canvas ecommerceagent.PosterCanvas
	if err := decodeJSONUseNumber(raw, &canvas); err != nil {
		t.Fatal(err)
	}
	if canvas.Width != 800 || canvas.Height != 600 || canvas.Meta["id"] != json.Number("9007199254740993") {
		t.Fatalf("canvas boundary changed numeric facts: %+v", canvas)
	}
	for _, suffix := range []string{` {}`, ` null`, ` trailing`} {
		if err := decodeJSONUseNumber(append(append([]byte{}, raw...), suffix...), &canvas); err == nil {
			t.Fatalf("accepted trailing JSON: %q", suffix)
		}
	}
	runtime := &Runtime{deps: Dependencies{RunTextJSON: func(context.Context, json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"id":9007199254740993,"text":"ok"}`), nil
	}}}
	result, err := runtime.runTextTask(context.Background(), generation.Input{})
	if err != nil {
		t.Fatal(err)
	}
	if result["id"] != json.Number("9007199254740993") {
		t.Fatalf("provider result rounded: %#v", result)
	}
}

func TestProviderJSONRetainsNumbersThroughTolerantResponseParsing(t *testing.T) {
	const object = `{"id":9007199254740993,"nested":{"amount":1.234567890123456789},"items":[9223372036854775807]}`
	for _, source := range []string{object, "```json\n" + object + "\n```", "answer: " + object, strings.TrimSuffix(object, "}") + ",}"} {
		var raw json.RawMessage
		if err := parseEcommerceProviderJSON(source, &raw); err != nil {
			t.Fatal(err)
		}
		var result map[string]any
		if err := parseEcommerceProviderJSON(source, &result); err != nil {
			t.Fatal(err)
		}
		if result["id"] != json.Number("9007199254740993") || result["nested"].(map[string]any)["amount"] != json.Number("1.234567890123456789") || result["items"].([]any)[0] != json.Number("9223372036854775807") {
			t.Fatalf("model numbers changed: %#v", result)
		}
		encoded, err := json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		for _, value := range []string{"9007199254740993", "1.234567890123456789", "9223372036854775807"} {
			if !strings.Contains(string(raw), value) || !strings.Contains(string(encoded), value) {
				t.Fatalf("number lost in raw/map result: %s / %s", raw, encoded)
			}
		}
	}
	var pages []ecommerceagent.Page
	if err := parseEcommerceProviderJSON(`[{"index":"2","needText":"true"}]`, &pages); err != nil || len(pages) != 1 || pages[0].Index != 2 || !pages[0].NeedText {
		t.Fatalf("typed planning coercion changed: %+v (%v)", pages, err)
	}
}

func TestProviderSnapshotsKeepDynamicConfigNumbers(t *testing.T) {
	const snapshot = `{"model":"fixture","imageParameters":{"seed":9007199254740993},"capabilityConfig":{"image":{"parameters":[{"name":"seed","default":9007199254740993,"values":[9223372036854775807]}]}}}`
	runtime := &Runtime{deps: Dependencies{
		ResolveProviderSnapshot: func(json.RawMessage) (json.RawMessage, error) { return json.RawMessage(snapshot), nil },
		NormalizedChannelModelCapabilityRaw: func(json.RawMessage) (json.RawMessage, error) {
			return json.RawMessage(`{"image":{"parameters":[{"default":9007199254740993}]}}`), nil
		},
	}}
	config, err := runtime.resolveProviderConfig(generation.Config{})
	if err != nil {
		t.Fatal(err)
	}
	parameter := config.CapabilityConfig.Image.Parameters[0]
	if config.ImageParameters["seed"] != json.Number("9007199254740993") || parameter.Default != json.Number("9007199254740993") || parameter.Values[0] != json.Number("9223372036854775807") {
		t.Fatalf("snapshot rounded dynamic config: %+v", config)
	}
	capability, err := runtime.normalizedCapability(&selectedModel{source: json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	if capability.Image.Parameters[0].Default != json.Number("9007199254740993") {
		t.Fatalf("capability number changed: %+v", capability)
	}
}
