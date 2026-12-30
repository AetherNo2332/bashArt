package channels

import (
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/channeladmin/api"
)

func TestValidate_EnforcesSystemScopeAndSafeURLs(t *testing.T) {
	g, err := New(Deps{})
	if err != nil {
		t.Fatal(err)
	}
	good := api.ChannelWrite{Scope: api.ScopeSystem, Name: "Main", BaseURL: "https://api.example.com/v1"}
	if err := g.Validate(good); err != nil {
		t.Fatalf("valid channel rejected: %v", err)
	}
	cases := []struct {
		name string
		mut  func(*api.ChannelWrite)
		want error
	}{
		{"custom scope", func(c *api.ChannelWrite) { c.Scope = "custom" }, api.ErrScopeForbidden},
		{"empty scope", func(c *api.ChannelWrite) { c.Scope = "" }, api.ErrScopeForbidden},
		{"http base url", func(c *api.ChannelWrite) { c.BaseURL = "http://api.example.com" }, api.ErrUnsafeURL},
		{"userinfo", func(c *api.ChannelWrite) { c.BaseURL = "https://user:pass@api.example.com" }, api.ErrUnsafeURL},
		{"query", func(c *api.ChannelWrite) { c.BaseURL = "https://api.example.com/?key=x" }, api.ErrUnsafeURL},
		{"missing host", func(c *api.ChannelWrite) { c.BaseURL = "https:///v1" }, api.ErrUnsafeURL},
		{"empty name", func(c *api.ChannelWrite) { c.Name = " " }, api.ErrInvalidChannel},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			channel := good
			tc.mut(&channel)
			if err := g.Validate(channel); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestValidateProxy_Whitelist(t *testing.T) {
	g, _ := New(Deps{AllowedProxyHosts: []string{"proxy.example.com"}})
	if err := g.ValidateProxy("http://proxy.example.com:8080"); err != nil {
		t.Fatalf("whitelisted proxy rejected: %v", err)
	}
	if err := g.ValidateProxy("http://other.example.com:8080"); !errors.Is(err, api.ErrUnsafeProxy) {
		t.Fatalf("non-whitelisted proxy = %v", err)
	}
	if err := g.ValidateProxy("http://user:pass@proxy.example.com:8080"); !errors.Is(err, api.ErrUnsafeProxy) {
		t.Fatalf("proxy with userinfo = %v", err)
	}
	if err := g.ValidateProxy(""); err != nil {
		t.Fatalf("empty proxy rejected: %v", err)
	}
}

func TestDisplay_NeverCarriesCredentialsOrHeaders(t *testing.T) {
	g, _ := New(Deps{})
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	dst := g.Display(api.ChannelWrite{
		ID: "c1", Scope: api.ScopeSystem, Name: "Main", BaseURL: "https://api.example.com",
		APIKey: "sk-live-secret", SecretKey: "signing-secret", Headers: map[string]string{"Authorization": "Bearer x"},
		CreatedAt: now, UpdatedAt: now,
	})
	if dst.ID != "c1" || dst.Scope != api.ScopeSystem || dst.Name != "Main" {
		t.Fatalf("display lost safe fields: %+v", dst)
	}
	// Compile-time field absence is the real proof; this reflection check also
	// fails loudly if a future struct embeds ChannelWrite.
	raw := structJSON(t, dst)
	for _, secret := range []string{"sk-live-secret", "signing-secret", "Authorization", "api_key", "secret_key"} {
		if contains(raw, secret) {
			t.Fatalf("display JSON leaked %q: %s", secret, raw)
		}
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
