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

func TestFormatGatekeeper(t *testing.T) {
	g, _ := New(Deps{})
	for _, format := range []string{FormatBashart, FormatLegacyYingce} {
		if !g.IsAcceptedFormat(format) {
			t.Fatalf("format %q should be accepted", format)
		}
	}
	for _, format := range []string{"", "other.system-channels", "yingce.system-channels-v2"} {
		if g.IsAcceptedFormat(format) {
			t.Fatalf("format %q must be rejected", format)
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

	// unaccepted format
	bad := sampleEnvelope()
	bad.Format = "evil.system-channels"
	if err := g.ValidateEnvelope(bad); !errors.Is(err, api.ErrInvalidTransfer) {
		t.Fatalf("unaccepted format = %v", err)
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
