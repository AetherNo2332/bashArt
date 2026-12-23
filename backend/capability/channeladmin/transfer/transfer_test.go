package transfer

import (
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

func TestDecodeRejectsGarbage(t *testing.T) {
	g, _ := New(Deps{})
	if _, err := g.Decode([]byte("not json")); !errors.Is(err, api.ErrInvalidTransfer) {
		t.Fatalf("garbage = %v", err)
	}
}

func TestDecodeLegacyStructuredFields(t *testing.T) {
	g, _ := New(Deps{})
	raw := []byte(`{
		"format": "infinite-canvas.system-channels",
		"version": 1,
		"exportedAt": "2026-11-05T02:55:28Z",
		"channels": [{
			"name": "official",
			"baseUrl": "https://api.example.com",
			"enabled": true,
			"models": [{
				"modelKey": "deepseek-v4-pro",
				"capability": "text",
				"protocol": "chat-completion",
				"tags": ["hot", "text"],
				"capabilityConfig": {"version": 1, "text": {"streaming": true}},
				"priceTiers": [{
					"selector": {},
					"costPricing": {"configured": true},
					"resolution": "*",
					"billingMode": "token",
					"inputTokenPriceMicrocredits": 1080000,
					"enabled": true
				}]
			}]
		}]
	}`)
	got, err := g.Decode(raw)
	if err != nil {
		t.Fatalf("legacy structured decode: %v", err)
	}
	if got.Format != "infinite-canvas.system-channels" || len(got.Channels) != 1 {
		t.Fatalf("unexpected envelope: %+v", got)
	}
	m := got.Channels[0].Models[0]
	if m.TagsJSON != `["hot","text"]` {
		t.Fatalf("tags = %q", m.TagsJSON)
	}
	if m.CapabilityConfigJSON != `{"version":1,"text":{"streaming":true}}` {
		t.Fatalf("capabilityConfig = %q", m.CapabilityConfigJSON)
	}
	if len(m.Tiers) != 1 || m.Tiers[0].SelectorJSON != `{}` || m.Tiers[0].InputTokenPriceMicrocredits != 1080000 {
		t.Fatalf("tier = %+v", m.Tiers)
	}
}

func TestDecodeLegacyRejectsInvalidFieldKind(t *testing.T) {
	g, _ := New(Deps{})
	raw := []byte(`{"format":"infinite-canvas.system-channels","version":1,"channels":[{"name":"c","baseUrl":"https://api.example.com","models":[{"modelKey":"m","capability":"text","protocol":"chat-completion","tags":123}]}]}`)
	_, err := g.Decode(raw)
	if !errors.Is(err, api.ErrInvalidTransfer) {
		t.Fatalf("invalid field kind = %v", err)
	}
	if !strings.Contains(err.Error(), `channel "c" model "m": field "tags" must be object, array or string`) {
		t.Fatalf("error should locate the offending field: %v", err)
	}
}

func TestDecodeReportsActionableEnvelopeErrors(t *testing.T) {
	g, _ := New(Deps{})
	cases := []struct {
		name   string
		raw    string
		reason string
	}{
		{"invalid json", `{"version":1`, "invalid channel export file"},
		{"top level array", `[]`, "expected a JSON object with channels"},
		{"channels not array", `{"version":1,"channels":{}}`, "channels must be an array"},
		{"missing channels", `{"version":1}`, "missing channels array (not a channel export file)"},
		{"unsupported version", `{"version":9,"channels":[{"name":"c","baseUrl":"https://api.example.com"}]}`, "unsupported version 9"},
		{"invalid tier field", `{"version":1,"channels":[{"name":"c","baseUrl":"https://api.example.com","models":[{"modelKey":"m","capability":"text","protocol":"p","priceTiers":[{"selector":7}]}]}]}`, `channel "c" model "m" tier 0: field "selector" must be object, array or string`},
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
