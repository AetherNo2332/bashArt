package application

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	textprovider "yingce/backend/internal/provider/text"
)

func TestEcommerceAgentLiveTextUsesAdminChannelWithoutEnvKey(t *testing.T) {
	t.Setenv("AI_MODE", "live")
	t.Setenv("TEXT_API_KEY", "")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer fixture-key" {
			t.Errorf("text channel request path=%q auth=%q", r.URL.Path, r.Header.Get("Authorization"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]string{"content": `{"category":"耳机"}`}}}})
	}))
	defer upstream.Close()
	setting := ecommerceagent.AgentSetting{ChannelModelID: "agent-text-model", ChannelID: "agent-text-channel", ModelKey: "gpt-4o-mini"}
	selected := &model.ChannelModel{ID: setting.ChannelModelID, ChannelID: setting.ChannelID, ModelKey: setting.ModelKey, ProviderModelKey: setting.ModelKey, Capability: "text", Protocol: model.ChannelInterfaceChatCompletion, Enabled: true, PriceConfigured: true}
	profile := generation.DefaultModelCapabilityConfigForModel(string(selected.Protocol), selected.ModelKey)
	profile.Text.References.MaxImages = 1
	raw, err := json.Marshal(profile)
	if err != nil {
		t.Fatal(err)
	}
	selected.CapabilityConfigJSON = string(raw)
	runtime := providerTestRuntime(&setting, upstream.URL+"/v1", "fixture-key", selected)
	cfg, err := runtime.ecommerceConfiguredText("owner", ecommerceConfig())
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.validate(); err != nil {
		t.Fatal(err)
	}
	if cfg.TextProvider == nil || cfg.TextProvider.Model != "gpt-4o-mini" || cfg.TextProvider.APIKey != "fixture-key" {
		t.Fatalf("admin text channel was not selected: %+v", cfg.TextProvider)
	}
	var result struct {
		Category string `json:"category"`
	}
	if err := runtime.ecommerceChatJSON(context.Background(), cfg, "text-test", "system", "describe", []string{"data:image/png;base64,aGVsbG8="}, &result); err != nil || result.Category != "耳机" {
		t.Fatalf("admin text channel response=%+v err=%v", result, err)
	}
}

func TestEcommerceAgentLiveImageUsesConfiguredChannelModel(t *testing.T) {
	t.Setenv("AI_MODE", "live")
	t.Setenv("ECOMMERCE_PROMOTION_CHANNEL_ID", "image-channel")
	selected := &model.ChannelModel{ID: "image-model", ChannelID: "image-channel", ModelKey: "gpt-image-2", ProviderModelKey: "gpt-image-2", Capability: "image", Protocol: model.ChannelInterfaceOpenAIImage, Enabled: true, PriceConfigured: true}
	profile := generation.DefaultModelCapabilityConfigForModel(string(selected.Protocol), selected.ModelKey)
	encodedProfile, err := json.Marshal(profile)
	if err != nil {
		t.Fatal(err)
	}
	selected.CapabilityConfigJSON = string(encodedProfile)
	runtime := providerTestRuntime(&ecommerceagent.AgentSetting{}, "https://example.com/v1", "fixture-key", selected)
	req := ecommerceagent.Request{ModelKey: selected.ModelKey, Channel: "promotion"}
	cfg, err := runtime.ecommerceLiveImageConfig(req, ecommerceConfig())
	if err != nil || cfg.ImageProvider == nil || cfg.ImageProvider.ChannelID != selected.ChannelID || cfg.ImageProvider.CapabilityConfig == nil {
		t.Fatalf("live image channel=%+v err=%v", cfg.ImageProvider, err)
	}
	req.ModelKey = "gpt-image-2-1K"
	if _, err := runtime.ecommerceLiveImageConfig(req, ecommerceConfig()); err == nil {
		t.Fatal("unconfigured model alias was accepted")
	}
}

func TestEcommerceWorkbenchProviderModelsAreFixedByAdministrator(t *testing.T) {
	t.Setenv("AI_MODE", "live")
	t.Setenv("TEXT_API_KEY", "")
	setting := ecommerceagent.AgentSetting{ChannelModelID: "cm-planner-test", ChannelID: "channel", ModelKey: "planner-test",
		Vision: &ecommerceagent.AgentModelRef{ChannelModelID: "cm-vision-test", ChannelID: "channel", ModelKey: "vision-test"}}
	var models []*model.ChannelModel
	for _, key := range []string{"planner-test", "vision-test"} {
		profile := generation.DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceChatCompletion), key)
		profile.Text.References.MaxImages = 4
		raw, err := json.Marshal(profile)
		if err != nil {
			t.Fatal(err)
		}
		models = append(models, &model.ChannelModel{ID: "cm-" + key, ChannelID: "channel", ModelKey: key, Capability: "text", Protocol: model.ChannelInterfaceChatCompletion, CapabilityConfigJSON: string(raw), PriceConfigured: true, Enabled: true})
	}
	runtime := providerTestRuntime(&setting, "https://example.com/v1", "server-owned", models...)
	vision, err := runtime.ecommerceVisionText("user", ecommerceConfig())
	if err != nil || vision.TextProvider == nil || vision.TextProvider.ChannelModelKey != "vision-test" || vision.TextProvider.APIKey != "server-owned" {
		t.Fatalf("recognition model = %+v, %v", vision.TextProvider, err)
	}
	planning, err := runtime.ecommerceConfiguredText("user", ecommerceConfig())
	if err != nil || planning.TextProvider == nil || planning.TextProvider.ChannelModelKey != "planner-test" {
		t.Fatalf("planning model = %+v, %v", planning.TextProvider, err)
	}
	setting.Vision = nil
	if fallback, err := runtime.ecommerceVisionText("user", ecommerceConfig()); err != nil || fallback.TextProvider == nil || fallback.TextProvider.ChannelModelKey != "planner-test" {
		t.Fatalf("recognition did not fall back to the planning model: %+v, %v", fallback.TextProvider, err)
	}
}

func TestEcommerceChatJSONUsesConfiguredStageThinkingLevel(t *testing.T) {
	var received map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{}"}}]}`))
	}))
	defer server.Close()
	profile := &generation.ModelCapabilityConfig{Text: &generation.TextCapabilityConfig{Thinking: &generation.TextThinkingConfig{
		Mode: textprovider.ModeLevels, Levels: []string{"off", "low", "high"}, Default: textprovider.LevelLow,
		Switch:    generation.ThinkingSwitchConfig{Kind: textprovider.SwitchOmit},
		Intensity: generation.ThinkingIntensityConfig{Kind: textprovider.IntensityEffort},
	}}}
	cfg := ecommerceProviderConfig{TextTimeout: time.Second, TextThinkingLevel: "deep",
		TextProvider: &generation.Config{BaseURL: server.URL, APIKey: "test-key", Model: "vision-model", InterfaceType: "chat-completion", CapabilityConfig: profile}}
	runtime := &Runtime{deps: Dependencies{RunTextJSON: providerTestRunText}}
	var result map[string]any
	if err := runtime.ecommerceChatJSON(context.Background(), cfg, "task", "system", "prompt", nil, &result); err != nil {
		t.Fatal(err)
	}
	if received["reasoning_effort"] != "high" {
		t.Fatalf("stage deep intent was not resolved against the selected model: %#v", received)
	}
}
