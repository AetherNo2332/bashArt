package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
)

// TestChannelAccessJSONCarriesCapabilityFactSnapshot proves the read-only
// channel capability fact reaches the wire and that no credential field rides
// along with it.
func TestChannelAccessJSONCarriesCapabilityFactSnapshot(t *testing.T) {
	capability := `{"aspect_ratio":{"values":["16:9"]}}`
	in := ChannelAccess{
		ChannelID:            "ch-1",
		ChannelEnabled:       true,
		ChannelModelEnabled:  true,
		CapabilityConfigJSON: capability,
	}
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]json.RawMessage
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	want := []string{"channel_id", "channel_enabled", "channel_model_enabled", "capability_config_json"}
	if len(decoded) != len(want) {
		t.Fatalf("ChannelAccess JSON keys = %s, want exactly %v", raw, want)
	}
	for _, key := range want {
		if _, ok := decoded[key]; !ok {
			t.Fatalf("ChannelAccess JSON missing %q: %s", key, raw)
		}
	}
	var got string
	if err := json.Unmarshal(decoded["capability_config_json"], &got); err != nil {
		t.Fatal(err)
	}
	if got != capability {
		t.Fatalf("capability_config_json = %q, want %q", got, capability)
	}
	for _, forbidden := range []string{"api_key", "secret_key", "credentials", "headers", "token", "apiKey", "secretKey"} {
		if _, ok := decoded[forbidden]; ok {
			t.Fatalf("ChannelAccess JSON leaked credential field %q: %s", forbidden, raw)
		}
	}
}

// TestChannelAccessJSONOmitsEmptyCapabilityFact proves omitempty keeps the
// snapshot off the wire when the channel model exposes no capability data.
func TestChannelAccessJSONOmitsEmptyCapabilityFact(t *testing.T) {
	raw, err := json.Marshal(ChannelAccess{ChannelID: "ch-1"})
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]json.RawMessage
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if _, ok := decoded["capability_config_json"]; ok {
		t.Fatalf("empty capability fact should be omitted: %s", raw)
	}
}

// TestErrCapabilityMismatchIsRecognized proves the sentinel survives wrapping
// so module.go can classify a coverage failure and surface can map it.
func TestErrCapabilityMismatchIsRecognized(t *testing.T) {
	if !errors.Is(ErrCapabilityMismatch, ErrCapabilityMismatch) {
		t.Fatal("ErrCapabilityMismatch must match itself")
	}
	if !errors.Is(fmt.Errorf("save route: %w", ErrCapabilityMismatch), ErrCapabilityMismatch) {
		t.Fatal("wrapped ErrCapabilityMismatch must be recognized")
	}
	if errors.Is(fmt.Errorf("save route: %w", ErrInvalid), ErrCapabilityMismatch) {
		t.Fatal("unrelated error must not be mistaken for ErrCapabilityMismatch")
	}
}
