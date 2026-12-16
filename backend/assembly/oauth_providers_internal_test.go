package assembly

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// TestOAuthProviderConfig_RedactsClientSecret pins the config DTO's secret
// hygiene: it must decode client_secret (json:"client_secret") but never emit it
// through JSON encoding or fmt's %v / %+v / %#v, and the runtime api.Provider
// must keep hiding it (json:"-").
func TestOAuthProviderConfig_RedactsClientSecret(t *testing.T) {
	const secret = "super-secret-client-value"
	config := oauthProviderConfig{
		Name:         "oidc",
		AuthorizeURL: "https://idp.example.com/authorize",
		TokenURL:     "https://idp.example.com/token",
		RedirectURL:  "https://app.example.com/cb",
		ClientID:     "client-1",
		ClientSecret: secret,
		Issuer:       "https://idp.example.com",
		JWKSURL:      "https://idp.example.com/jwks",
	}
	for name, rendered := range map[string]string{
		"String":   fmt.Sprintf("%v", config),
		"PlusV":    fmt.Sprintf("%+v", config),
		"GoString": fmt.Sprintf("%#v", config),
	} {
		if strings.Contains(rendered, secret) {
			t.Fatalf("%s leaked client_secret: %s", name, rendered)
		}
		if !strings.Contains(rendered, "<redacted>") {
			t.Fatalf("%s did not mark the secret as redacted: %s", name, rendered)
		}
	}

	encoded, err := json.Marshal(config)
	if err != nil {
		t.Fatalf("marshal config: %v", err)
	}
	if strings.Contains(string(encoded), secret) || strings.Contains(string(encoded), "client_secret") {
		t.Fatalf("json.Marshal(config) leaked client_secret: %s", encoded)
	}

	// Decoding still reads client_secret (that is the whole point of the DTO).
	var decoded oauthProviderConfig
	if err := json.Unmarshal([]byte(`{"name":"oidc","client_secret":"decoded-secret"}`), &decoded); err != nil {
		t.Fatalf("unmarshal config: %v", err)
	}
	if decoded.ClientSecret != "decoded-secret" {
		t.Fatalf("decoded client_secret = %q, want decoded-secret", decoded.ClientSecret)
	}

	// The mapped runtime DTO carries the secret but never serializes it.
	provider := config.provider()
	if provider.ClientSecret != secret {
		t.Fatalf("provider.ClientSecret = %q, want the configured secret", provider.ClientSecret)
	}
	providerJSON, err := json.Marshal(provider)
	if err != nil {
		t.Fatalf("marshal provider: %v", err)
	}
	if strings.Contains(string(providerJSON), secret) {
		t.Fatalf("json.Marshal(provider) leaked client_secret: %s", providerJSON)
	}
}
