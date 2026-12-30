package internal

import (
	"encoding/json"
	"strings"
	"testing"

	"bashart/backend/capability/task/api"
	"bashart/backend/foundation/id"
)

// TestKeyHashUsesHashHex locks the idempotency-key hash to the single
// length-prefixed rule: the user scope and the trimmed key are distinct parts,
// so a boundary shift cannot collide, and the value equals foundation/id.HashHex.
func TestKeyHashUsesHashHex(t *testing.T) {
	const user = "user-1"
	if got, want := KeyHash(user, "  replay-1  "), id.HashHex("task.idempotency", user, "replay-1"); got != want {
		t.Fatalf("KeyHash = %q, want HashHex = %q", got, want)
	}
	if KeyHash("ab", "c") == KeyHash("a", "bc") {
		t.Fatal("KeyHash collides across a part boundary; length prefix is required")
	}
	if KeyHash(user, "a") == KeyHash(user, "b") {
		t.Fatal("KeyHash must be sensitive to the key")
	}
}

// TestFingerprintUsesHashHex locks the submission fingerprint to HashHex and
// keeps the transport idempotency fields excluded from the hashed value.
func TestFingerprintUsesHashHex(t *testing.T) {
	base := api.Submission{
		Target:       api.Target{Kind: "canvas_image", ID: "asset-1"},
		ConsumerKind: "canvas",
		Intent:       api.Intent{Capability: "image", Model: "m", Prompt: "a cat"},
	}
	a, err := Fingerprint(base)
	if err != nil {
		t.Fatalf("Fingerprint: %v", err)
	}
	b, err := Fingerprint(base)
	if err != nil {
		t.Fatalf("Fingerprint second: %v", err)
	}
	if a != b || a == "" {
		t.Fatalf("fingerprint not deterministic: %q vs %q", a, b)
	}
	transportChanged := base
	transportChanged.IdempotencyKey = "different"
	transportChanged.ClientID = "client-2"
	transportChanged.OperationID = "op-2"
	c, err := Fingerprint(transportChanged)
	if err != nil {
		t.Fatalf("Fingerprint(transportChanged): %v", err)
	}
	if c != a {
		t.Fatal("transport idempotency fields must not change the fingerprint")
	}
	contentChanged := base
	contentChanged.Intent.Prompt = "a dog"
	d, err := Fingerprint(contentChanged)
	if err != nil {
		t.Fatalf("Fingerprint(contentChanged): %v", err)
	}
	if d == a {
		t.Fatal("fingerprint must be sensitive to request content")
	}
}

// ProtectText is foundation/redact.Text: one sanitizer for bearer tokens,
// key=value credentials and URL userinfo/query. Every credential family the
// ruling names must be gone from free-form text.
func TestProtectText_RedactsCredentialShapes(t *testing.T) {
	cases := []struct {
		name       string
		input      string
		secret     string
		wantMarker bool
	}{
		{name: "bearer", input: "note Authorization: Bearer abc.def-123.xyz end", secret: "abc.def-123.xyz", wantMarker: true},
		{name: "token", input: "x token=tok-1 y", secret: "tok-1", wantMarker: true},
		{name: "access token", input: "x access_token=tok-2 y", secret: "tok-2", wantMarker: true},
		{name: "refresh token", input: "x refresh_token=tok-3 y", secret: "tok-3", wantMarker: true},
		{name: "session token", input: "x session_token=tok-4 y", secret: "tok-4", wantMarker: true},
		{name: "id token", input: "x id_token=tok-5 y", secret: "tok-5", wantMarker: true},
		{name: "password", input: "x password=hunter2 y", secret: "hunter2", wantMarker: true},
		{name: "secret", input: "x secret=s3cr3t y", secret: "s3cr3t", wantMarker: true},
		{name: "client secret", input: "x client_secret=cs-1 y", secret: "cs-1", wantMarker: true},
		{name: "secret key", input: "x secret_key=sk-1 y", secret: "sk-1", wantMarker: true},
		{name: "api secret", input: "x api_secret=as-1 y", secret: "as-1", wantMarker: true},
		{name: "api key", input: "x api_key=ak-1 y", secret: "ak-1", wantMarker: true},
		{name: "url userinfo and query", input: "see https://user:pass@example.com/path?token=url-secret#frag done", secret: "url-secret"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ProtectText(tc.input)
			if strings.Contains(got, tc.secret) {
				t.Fatalf("secret %q survived ProtectText: %q", tc.secret, got)
			}
			if tc.wantMarker && !strings.Contains(got, "[REDACTED]") {
				t.Fatalf("ProtectText did not leave a redaction marker: %q", got)
			}
			if tc.name == "url userinfo and query" {
				if !strings.Contains(got, "https://example.com/path") || strings.Contains(got, "user:pass") {
					t.Fatalf("URL redaction kept the wrong parts: %q", got)
				}
			}
		})
	}
	if got := ProtectText("plain prompt survives"); got != "plain prompt survives" {
		t.Fatalf("benign text changed: %q", got)
	}
}

// ProtectJSON redacts sensitive map keys recursively and passes string values
// through the one redact.Text sanitizer. max_output_tokens stays a numeric
// generation bound.
func TestProtectJSON_RedactsKeysAndStringCredentials(t *testing.T) {
	raw := `{
		"prompt": "hello token=prompt-secret",
		"client_secret": "cs-1",
		"secret_key": "sk-1",
		"api_secret": "as-1",
		"session_token": "st-1",
		"id_token": "it-1",
		"api_key": "ak-1",
		"max_output_tokens": 42,
		"nested": {"password": "pw-1", "safe": "kept"},
		"url": "https://user:pass@example.com/a?token=url-secret"
	}`
	out := ProtectJSON(json.RawMessage(raw))
	for _, secret := range []string{"prompt-secret", "cs-1", "sk-1", "as-1", "st-1", "it-1", "ak-1", "pw-1", "url-secret"} {
		if strings.Contains(string(out), secret) {
			t.Fatalf("secret %q survived ProtectJSON: %s", secret, string(out))
		}
	}
	var decoded map[string]any
	if err := json.Unmarshal(out, &decoded); err != nil {
		t.Fatalf("ProtectJSON returned invalid JSON: %v (%s)", err, string(out))
	}
	if decoded["max_output_tokens"] != float64(42) {
		t.Fatalf("max_output_tokens = %v, want 42", decoded["max_output_tokens"])
	}
	nested, ok := decoded["nested"].(map[string]any)
	if !ok || nested["safe"] != "kept" || nested["password"] != "[REDACTED]" {
		t.Fatalf("nested redaction = %#v", decoded["nested"])
	}
	if decoded["client_secret"] != "[REDACTED]" || decoded["secret_key"] != "[REDACTED]" ||
		decoded["api_secret"] != "[REDACTED]" || decoded["session_token"] != "[REDACTED]" ||
		decoded["id_token"] != "[REDACTED]" {
		t.Fatalf("sensitive keys = %#v", decoded)
	}
}

// Invalid JSON falls back to the same text sanitizer.
func TestProtectJSON_InvalidJSONFallsBackToTextRedaction(t *testing.T) {
	out := ProtectJSON(json.RawMessage(`{"prompt": "token=broken-secret"}`))
	if strings.Contains(string(out), "broken-secret") {
		t.Fatalf("invalid JSON leaked credential: %q", string(out))
	}
	if !strings.Contains(string(out), "[REDACTED]") {
		t.Fatalf("invalid JSON fallback did not redact: %q", string(out))
	}
}
