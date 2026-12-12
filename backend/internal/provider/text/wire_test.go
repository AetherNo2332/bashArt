package text

import (
	"encoding/json"
	"testing"

	"yingce/backend/internal/generation"
)

func TestNormalizeConfigExpandsPresetAndRejectsInvalid(t *testing.T) {
	config, err := NormalizeConfig(&Config{Preset: "deepseek"}, "chat-completion", 16384)
	if err != nil {
		t.Fatal(err)
	}
	if config.Mode != ModeLevels || len(config.Levels) != 4 || config.Switch.Kind != SwitchThinkingType {
		t.Fatalf("preset not expanded: %#v", config)
	}
	if _, err := NormalizeConfig(&Config{Preset: "deepseek"}, WireGemini, 16384); err == nil {
		t.Fatal("chat switch must be rejected on gemini wire")
	}
	if _, err := NormalizeConfig(&Config{Mode: ModeToggle, Levels: []string{"low", "high"}}, "", 16384); err == nil {
		t.Fatal("toggle mode without off must be rejected")
	}
	if config, err := NormalizeConfig(&Config{Mode: ModeNone}, "", 0); err != nil || config.Mode != ModeNone {
		t.Fatalf("none mode = %#v, %v", config, err)
	}
}

func TestResolveLevel(t *testing.T) {
	config := &Config{Mode: ModeLevels, Levels: []string{"off", "low", "medium", "high"}, Default: "medium"}
	cases := map[string]string{"": "medium", "auto": "medium", "deep": "high", "high": "high", "max": "high", "off": "off"}
	for requested, want := range cases {
		got, err := ResolveLevel(config, requested)
		if err != nil || got != want {
			t.Fatalf("ResolveLevel(%q) = %q, %v; want %q", requested, got, err, want)
		}
	}
	if _, err := ResolveLevel(config, "ultra"); err == nil {
		t.Fatal("unknown level must be rejected")
	}
	if got, err := ResolveLevel(&Config{Mode: ModeNone}, "high"); err != nil || got != "" {
		t.Fatalf("disabled thinking = %q, %v", got, err)
	}
}

func TestApplyThinkingWritesProtocolFields(t *testing.T) {
	input := generation.Input{
		TextOptions:     generation.TextOptions{ThinkingLevel: "medium"},
		MaxOutputTokens: 8192,
		Config: generation.Config{CapabilityConfig: &generation.ModelCapabilityConfig{Text: &generation.TextCapabilityConfig{
			Thinking: &generation.TextThinkingConfig{Mode: ModeLevels, Levels: []string{"off", "medium"},
				Switch:    generation.ThinkingSwitchConfig{Kind: SwitchOmit},
				Intensity: generation.ThinkingIntensityConfig{Kind: IntensityBudget, Field: "thinking_budget"}},
		}}},
	}
	body := map[string]any{"model": "m"}
	if !ApplyThinking(body, input, "chat-completion") || body["thinking_budget"] != 3276 {
		t.Fatalf("chat thinking = %#v", body)
	}

	claudeInput := generation.Input{
		TextOptions:     generation.TextOptions{ThinkingLevel: "medium"},
		MaxOutputTokens: 2048,
		Config: generation.Config{CapabilityConfig: &generation.ModelCapabilityConfig{Text: &generation.TextCapabilityConfig{
			Thinking: &generation.TextThinkingConfig{Mode: ModeLevels, Levels: []string{"off", "medium"},
				Switch:    generation.ThinkingSwitchConfig{Kind: SwitchThinkingType},
				Intensity: generation.ThinkingIntensityConfig{Kind: IntensityBudget, Field: "thinking.budget_tokens"}},
		}}},
	}
	claudeBody := map[string]any{"model": "m", "temperature": 0.2, "max_tokens": 8192}
	if !ApplyThinking(claudeBody, claudeInput, "claude-api") {
		t.Fatal("claude thinking was not applied")
	}
	thinking, _ := claudeBody["thinking"].(map[string]any)
	if thinking["type"] != "enabled" || thinking["budget_tokens"] != 3276 {
		t.Fatalf("claude thinking = %#v", thinking)
	}
	if claudeBody["max_tokens"] != 8192 {
		t.Fatalf("max_tokens must stay above the budget: %#v", claudeBody["max_tokens"])
	}
	if _, exists := claudeBody["temperature"]; exists {
		t.Fatal("sampling controls must be removed on the Claude wire")
	}
}

func TestApplyThinkingLeavesUnsupportedWireUntouched(t *testing.T) {
	body := map[string]any{"model": "m"}
	if ApplyThinking(body, generation.Input{}, WireGemini) {
		t.Fatal("legacy gemini config must not enable thinking")
	}
	if len(body) != 1 {
		t.Fatalf("unsupported wire was mutated: %#v", body)
	}
}

func TestProjectPiUsageKeepsMissingMetricsUnknown(t *testing.T) {
	if usage := ProjectPiUsage([]map[string]any{{"choices": []any{}}}, "chat-completion"); usage != nil {
		t.Fatalf("missing usage must stay unknown: %#v", usage)
	}
	usage := ProjectPiUsage([]map[string]any{{"usage": map[string]any{"prompt_tokens": float64(12)}}}, "chat-completion")
	if usage["input"] != int64(12) {
		t.Fatalf("usage input = %#v", usage)
	}
	if _, exists := usage["output"]; exists {
		t.Fatalf("missing output must stay unknown: %#v", usage)
	}
	if ProjectManifestUsage(map[string]any{"input": float64(3)})["output"] != nil {
		t.Fatal("manifest usage must not synthesize missing fields")
	}
}

func TestWireForProtocolMapsInterfaceTypes(t *testing.T) {
	cases := map[string]string{
		"chat-completion": "chat-completion",
		"openai-response": "responses",
		"claude-api":      "claude-api",
		"vendor-native":   "",
	}
	for protocol, want := range cases {
		if got := WireForProtocol(protocol, nil); got != want {
			t.Fatalf("WireForProtocol(%q) = %q, want %q", protocol, got, want)
		}
	}
}

func TestEnsureChatCompletionStreamUsageRequest(t *testing.T) {
	data, err := EnsureChatCompletionStreamUsageRequest([]byte(`{"model":"m","stream":true,"stream_options":{"custom":true}}`))
	if err != nil {
		t.Fatal(err)
	}
	var payload map[string]any
	if json.Unmarshal(data, &payload) != nil {
		t.Fatal("invalid JSON")
	}
	options := payload["stream_options"].(map[string]any)
	if options["include_usage"] != true || options["custom"] != true {
		t.Fatalf("stream options = %#v", options)
	}
	plain, err := EnsureChatCompletionStreamUsageRequest([]byte(`{"model":"m"}`))
	if err != nil || string(plain) != `{"model":"m"}` {
		t.Fatalf("non-stream request changed: %s, %v", plain, err)
	}
	if _, err := EnsureChatCompletionStreamUsageRequest([]byte(`not json`)); err == nil {
		t.Fatal("invalid JSON must fail")
	}
}

func TestStreamUsageOptionRejectedOnlyMatchesSchemaRejections(t *testing.T) {
	cases := []struct {
		status int
		body   string
		want   bool
	}{
		{422, `{"detail":[{"loc":["body","stream_options"]}]}`, true},
		{400, `{"error":{"message":"Unrecognized request argument supplied: stream_options"}}`, true},
		{400, `{"error":{"message":"invalid model"}}`, false},
		{500, `stream_options`, false},
	}
	for _, tc := range cases {
		if got := StreamUsageOptionRejectedResponse(tc.status, []byte(tc.body)); got != tc.want {
			t.Fatalf("StreamUsageOptionRejectedResponse(%d) = %v, want %v", tc.status, got, tc.want)
		}
	}
}
