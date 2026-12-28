package transfer

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"bashart/backend/capability/channeladmin/api"
)

func sampleEnvelope() api.ChannelTransferFile {
	return api.ChannelTransferFile{
		Format:  FormatBashart,
		Version: Version,
		Channels: []api.ChannelTransferChannel{
			{
				Name: "legacy-bridge", BaseURL: "https://api.example.com", APIFormat: "openai",
				Enabled: true, ConcurrencyLimit: 4,
				Models: []api.ChannelTransferModel{
					{ModelKey: "model-a", DisplayName: "A", Capability: "text", Protocol: "chat-completion", Enabled: true},
				},
			},
		},
	}
}

func TestFormatLabelIsNotAGate(t *testing.T) {
	g, _ := New(Deps{})
	for _, format := range []string{FormatBashart, FormatLegacyYingce, "infinite-canvas.system-channels", "other.system-channels", ""} {
		payload := sampleEnvelope()
		payload.Format = format
		if err := g.ValidateEnvelope(payload); err != nil {
			t.Fatalf("format label %q should not gate import: %v", format, err)
		}
	}
}

func TestValidateEnvelopeGatekeeping(t *testing.T) {
	g, _ := New(Deps{})

	// legacy format is admitted on import
	legacy := sampleEnvelope()
	legacy.Format = FormatLegacyYingce
	if err := g.ValidateEnvelope(legacy); err != nil {
		t.Fatalf("legacy format should be admitted: %v", err)
	}

	// no channels
	bad := sampleEnvelope()
	bad.Channels = nil
	if err := g.ValidateEnvelope(bad); !errors.Is(err, api.ErrInvalidTransfer) {
		t.Fatalf("no channels = %v", err)
	}

	// wrong version
	bad = sampleEnvelope()
	bad.Version = 2
	if err := g.ValidateEnvelope(bad); !errors.Is(err, api.ErrInvalidTransfer) {
		t.Fatalf("bad version = %v", err)
	}

	// duplicate channel names
	bad = sampleEnvelope()
	bad.Channels = append(bad.Channels, bad.Channels[0])
	if err := g.ValidateEnvelope(bad); !errors.Is(err, api.ErrInvalidTransfer) {
		t.Fatalf("duplicate name = %v", err)
	}

	// model without capability
	bad = sampleEnvelope()
	bad.Channels[0].Models[0].Capability = ""
	if err := g.ValidateEnvelope(bad); !errors.Is(err, api.ErrInvalidTransfer) {
		t.Fatalf("model without capability = %v", err)
	}
}

func TestEncodeDecodeRoundTrip(t *testing.T) {
	g, _ := New(Deps{})
	payload := sampleEnvelope()
	raw, err := g.Encode(payload)
	if err != nil {
		t.Fatal(err)
	}
	// no credential-looking keys in the wire bytes
	for _, leak := range []string{"apiKey", "secretKey", "headers"} {
		if strings.Contains(string(raw), leak) {
			t.Fatalf("wire leaked %q: %s", leak, raw)
		}
	}
	decoded, err := g.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Channels[0].Name != payload.Channels[0].Name || decoded.Channels[0].Models[0].ModelKey != "model-a" {
		t.Fatalf("round trip mismatch: %+v", decoded)
	}
}

func TestEncodeDecodeRoundTripPreservesCostLegs(t *testing.T) {
	g, _ := New(Deps{})
	payload := sampleEnvelope()
	payload.Channels[0].Models[0].Tiers = []api.ChannelTransferTier{{
		Selector: api.PriceTierSelector{}, Enabled: true,
		CostConfigured: true, CostUnitPriceMicrocredits: 500, CostInputTokenPriceMicrocredits: 11,
		CostOutputTokenPriceMicrocredits: 22, CostCachedTokenPriceMicrocredits: 33,
		CostCacheWriteTokenPriceMicrocredits: 44,
	}}
	raw, err := g.Encode(payload)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := g.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	tier := decoded.Channels[0].Models[0].Tiers[0]
	if !tier.CostConfigured || tier.CostUnitPriceMicrocredits != 500 || tier.CostInputTokenPriceMicrocredits != 11 ||
		tier.CostOutputTokenPriceMicrocredits != 22 || tier.CostCachedTokenPriceMicrocredits != 33 ||
		tier.CostCacheWriteTokenPriceMicrocredits != 44 {
		t.Fatalf("cost legs lost in envelope round trip: %+v", tier)
	}
}

func TestDecodeRejectsGarbage(t *testing.T) {
	g, _ := New(Deps{})
	if _, err := g.Decode([]byte("not json")); !errors.Is(err, api.ErrInvalidTransfer) {
		t.Fatalf("garbage = %v", err)
	}
}

func TestDecodeSnakeCaseStructuredFields(t *testing.T) {
	g, _ := New(Deps{})
	raw := []byte(`{
		"format": "infinite-canvas.system-channels",
		"version": 1,
		"exported_at": "2026-11-05T02:55:28Z",
		"channels": [{
			"name": "official",
			"base_url": "https://api.example.com",
			"enabled": true,
			"models": [{
				"model_key": "deepseek-v4-pro",
				"capability": "text",
				"protocol": "chat-completion",
				"tags": [{"text": "hot", "color": "red"}, {"text": "text", "color": "blue"}],
				"capability_config": {"version": 1, "text": {"streaming": true}},
				"price_tiers": [{
					"selector": {},
					"resolution": "*",
					"billing_mode": "token",
					"input_token_price_microcredits": 1080000,
					"enabled": true
				}]
			}]
		}]
	}`)
	got, err := g.Decode(raw)
	if err != nil {
		t.Fatalf("snake_case structured decode: %v", err)
	}
	if got.Format != "infinite-canvas.system-channels" || len(got.Channels) != 1 {
		t.Fatalf("unexpected envelope: %+v", got)
	}
	m := got.Channels[0].Models[0]
	if len(m.Tags) != 2 || m.Tags[0].Text != "hot" || m.Tags[0].Color != "red" {
		t.Fatalf("tags = %+v", m.Tags)
	}
	var caps map[string]any
	if err := json.Unmarshal(m.CapabilityConfig, &caps); err != nil {
		t.Fatalf("capability_config: %v", err)
	}
	if caps["version"].(float64) != 1 || caps["text"].(map[string]any)["streaming"] != true {
		t.Fatalf("capability_config = %+v", caps)
	}
	if len(m.Tiers) != 1 || m.Tiers[0].Resolution != "*" || m.Tiers[0].InputTokenPriceMicrocredits != 1080000 {
		t.Fatalf("tier = %+v", m.Tiers)
	}
}

func TestDecodeRejectsInvalidFieldKindAndUnknownKeys(t *testing.T) {
	g, _ := New(Deps{})
	tagsNumber := []byte(`{"format":"infinite-canvas.system-channels","version":1,"channels":[{"name":"c","base_url":"https://api.example.com","models":[{"model_key":"m","capability":"text","protocol":"chat-completion","tags":123}]}]}`)
	_, err := g.Decode(tagsNumber)
	if !errors.Is(err, api.ErrInvalidTransfer) {
		t.Fatalf("invalid tags field kind = %v", err)
	}
	if !strings.Contains(err.Error(), "tags") {
		t.Fatalf("error should locate the offending field: %v", err)
	}
	credential := []byte(`{"format":"infinite-canvas.system-channels","version":1,"channels":[{"name":"c","baseUrl":"https://api.example.com","apiKey":"secret","models":[]}]}`)
	_, err = g.Decode(credential)
	if !errors.Is(err, api.ErrInvalidTransfer) || !strings.Contains(err.Error(), "apiKey") {
		t.Fatalf("unknown credential key must be rejected: %v", err)
	}
}

func TestDecodeAcceptsLegacyCamelCaseEnvelope(t *testing.T) {
	g, _ := New(Deps{})
	raw := []byte(`{
		"format": "infinite-canvas.system-channels",
		"version": 1,
		"exportedAt": "2026-11-05T02:55:28Z",
		"channels": [{
			"name": "official",
			"baseUrl": "https://api.example.com",
			"sortOrder": 0,
			"enabled": true,
			"concurrencyLimit": 0,
			"models": [{
				"modelKey": "gpt-image-2",
				"providerModelKey": "gpt-image-2",
				"displayName": "GPT Image",
				"channelLabel": "GPT Image 2",
				"tags": [{"text": "hot", "color": "red"}],
				"description": "image model",
				"icon": "OpenAI",
				"capability": "image",
				"protocol": "openai-image",
				"billingMode": "fixed_request",
				"unitPriceMicrocredits": 5200,
				"priceConfigured": true,
				"priceCurrency": "credits",
				"enabled": true,
				"capabilityConfig": {"version": 1, "image": {"size": {"allowCustom": false}, "references": {"maskSupported": true}}},
				"priceTiers": [{
					"costPricing": {"configured": true, "unitPriceMicrocredits": 4000},
					"selector": {},
					"resolution": "*",
					"videoSeconds": 0,
					"providerModelKey": "gpt-image-2",
					"billingMode": "fixed_request",
					"unitPriceMicrocredits": 5200,
					"priceConfigured": true,
					"enabled": true
				}],
				"sortOrder": 0
			}]
		}]
	}`)
	got, err := g.Decode(raw)
	if err != nil {
		t.Fatalf("legacy camelCase decode: %v", err)
	}
	if got.Format != "infinite-canvas.system-channels" || got.ExportedAt.IsZero() || len(got.Channels) != 1 {
		t.Fatalf("envelope = %+v", got)
	}
	channel := got.Channels[0]
	if channel.BaseURL != "https://api.example.com" || len(channel.Models) != 1 {
		t.Fatalf("channel = %+v", channel)
	}
	m := channel.Models[0]
	if m.ModelKey != "gpt-image-2" || m.UnitPriceMicrocredits != 5200 || len(m.Tags) != 1 || m.Tags[0].Text != "hot" {
		t.Fatalf("model = %+v", m)
	}
	var caps map[string]any
	if err := json.Unmarshal(m.CapabilityConfig, &caps); err != nil {
		t.Fatalf("capabilityConfig: %v", err)
	}
	image := caps["image"].(map[string]any)
	if image["size"].(map[string]any)["allowCustom"] != false || image["references"].(map[string]any)["maskSupported"] != true {
		t.Fatalf("opaque capabilityConfig keys were rewritten: %+v", caps)
	}
	if len(m.Tiers) != 1 || !m.Tiers[0].CostConfigured || m.Tiers[0].CostUnitPriceMicrocredits != 4000 ||
		m.Tiers[0].UnitPriceMicrocredits != 5200 || m.Tiers[0].Resolution != "*" {
		t.Fatalf("tier = %+v", m.Tiers)
	}
}

func TestDecodeReportsActionableEnvelopeErrors(t *testing.T) {
	g, _ := New(Deps{})
	cases := []struct {
		name   string
		raw    string
		reason string
	}{
		{"invalid json", `{"version":1`, "expected a JSON object with channels"},
		{"top level array", `[]`, "expected a JSON object with channels"},
		{"channels not array", `{"version":1,"channels":{}}`, "channels must be an array"},
		{"missing channels", `{"version":1}`, "missing channels array (not a channel export file)"},
		{"unsupported version", `{"version":9,"channels":[{"name":"c","base_url":"https://api.example.com"}]}`, "unsupported version 9"},
		{"invalid tier field", `{"version":1,"channels":[{"name":"c","base_url":"https://api.example.com","models":[{"model_key":"m","capability":"text","protocol":"p","price_tiers":[{"selector":7}]}]}]}`, "invalid channel export file"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := g.Decode([]byte(tc.raw))
			if !errors.Is(err, api.ErrInvalidTransfer) || !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("got %v, want reason %q", err, tc.reason)
			}
		})
	}
}
