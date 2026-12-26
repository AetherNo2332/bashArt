package internal

import (
	"errors"
	"testing"

	"bashart/backend/capability/channeladmin/api"
)

func TestValidateBaseURL_AllowsPublicHTTPAndHTTPS(t *testing.T) {
	cases := []struct {
		name          string
		raw           string
		allowInsecure bool
	}{
		{"public hostname", "https://api.example.com/v1", false},
		{"public IPv4", "https://93.184.216.34/v1", false},
		{"public IPv6", "https://[2606:4700:4700::1111]/v1", false},
		{"http hostname with explicit opt-in", "http://api.example.com/v1", true},
		{"http public IPv4 with explicit opt-in", "http://93.184.216.34/v1", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateBaseURL(tc.raw, tc.allowInsecure, false); err != nil {
				t.Fatalf("validateBaseURL(%q, %v, false) = %v, want nil", tc.raw, tc.allowInsecure, err)
			}
		})
	}
}

func TestValidateBaseURL_RejectsUnsafeDestinationsAndShapes(t *testing.T) {
	cases := []struct {
		name          string
		raw           string
		allowInsecure bool
	}{
		{"empty", "", false},
		{"whitespace", "   ", false},
		{"http without opt-in", "http://api.example.com/v1", false},
		{"unsupported scheme", "ftp://api.example.com/v1", true},
		{"userinfo", "https://user:pass@api.example.com/v1", false},
		{"query", "https://api.example.com/v1?key=x", false},
		{"empty query marker", "https://api.example.com/v1?", false},
		{"fragment", "https://api.example.com/v1#frag", false},
		{"missing host", "https:///v1", false},
		{"missing hostname with port", "https://:443/v1", false},
		{"loopback IPv4", "https://127.0.0.1/v1", false},
		{"loopback IPv4 with insecure opt-in", "http://127.0.0.1:8080/v1", true},
		{"loopback IPv6", "https://[::1]/v1", false},
		{"private 10/8", "https://10.0.0.1/v1", false},
		{"private 172.16/12", "https://172.16.0.1/v1", false},
		{"private 192.168/16", "https://192.168.1.10/v1", true},
		{"link local metadata", "https://169.254.169.254/latest/meta-data", false},
		{"link local IPv6", "https://[fe80::1]/v1", false},
		{"unspecified", "https://0.0.0.0/v1", false},
		{"cgnat reserved", "https://100.64.0.1/v1", false},
		{"documentation reserved", "https://192.0.2.10/v1", false},
		{"benchmarking reserved", "https://198.18.0.1/v1", false},
		{"documentation IPv6 reserved", "https://[2001:db8::1]/v1", false},
		{"multicast", "https://224.0.0.1/v1", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateBaseURL(tc.raw, tc.allowInsecure, false)
			if !errors.Is(err, api.ErrUnsafeURL) {
				t.Fatalf("validateBaseURL(%q, %v, false) = %v, want ErrUnsafeURL", tc.raw, tc.allowInsecure, err)
			}
		})
	}
}

func TestValidateBaseURL_AllowsPrivateOnlyWhenOptedIn(t *testing.T) {
	if err := validateBaseURL("http://127.0.0.1:3425", true, true); err != nil {
		t.Fatalf("expected loopback HTTP allowed with allowInsecure+allowPrivate, got %v", err)
	}
	if err := validateBaseURL("http://127.0.0.1:3425", false, true); !errors.Is(err, api.ErrUnsafeURL) {
		t.Fatalf("expected loopback HTTP rejected without allowInsecure, got %v", err)
	}
	if err := validateBaseURL("https://127.0.0.1:3425", false, false); !errors.Is(err, api.ErrUnsafeURL) {
		t.Fatalf("expected loopback HTTPS rejected without allowPrivate, got %v", err)
	}
}

func TestValidate_RejectsPrivateBaseURLAndProxy(t *testing.T) {
	g, err := New(Deps{AllowInsecure: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, baseURL := range []string{
		"http://127.0.0.1:8080",
		"http://10.0.0.5",
		"http://169.254.169.254/latest/meta-data",
	} {
		err := g.Validate(api.ChannelWrite{Scope: api.ScopeSystem, Name: "Main", BaseURL: baseURL})
		if !errors.Is(err, api.ErrUnsafeURL) {
			t.Fatalf("Validate base %q = %v, want ErrUnsafeURL", baseURL, err)
		}
	}
	err = g.Validate(api.ChannelWrite{
		Scope: api.ScopeSystem, Name: "Main", BaseURL: "https://api.example.com",
		ProxyURL: "http://127.0.0.1:8080",
	})
	if !errors.Is(err, api.ErrUnsafeProxy) {
		t.Fatalf("Validate loopback proxy = %v, want ErrUnsafeProxy", err)
	}
}

func TestValidateProxy_AllowsPublicProxyAndRejectsUnsafeHosts(t *testing.T) {
	g, err := New(Deps{
		AllowInsecure: true,
		AllowedProxyHosts: []string{
			"proxy.example.com", "other.example.com", "127.0.0.1", "10.0.0.1",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"", "http://proxy.example.com:8080", "https://proxy.example.com:8443"} {
		if err := g.ValidateProxy(raw); err != nil {
			t.Fatalf("ValidateProxy(%q) = %v, want nil", raw, err)
		}
	}
	cases := []struct {
		name string
		raw  string
	}{
		{"loopback", "http://127.0.0.1:8080"},
		{"private", "http://10.0.0.1:8080"},
		{"metadata", "http://169.254.169.254:80"},
		{"IPv6 loopback", "http://[::1]:8080"},
		{"userinfo", "http://user:pass@proxy.example.com:8080"},
		{"missing port", "http://proxy.example.com"},
		{"unsupported scheme", "socks5://proxy.example.com:1080"},
		{"path", "http://proxy.example.com:8080/path"},
		{"query", "http://proxy.example.com:8080?x=1"},
		{"fragment", "http://proxy.example.com:8080#frag"},
		{"not whitelisted", "http://unlisted.example.com:8080"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := g.ValidateProxy(tc.raw); !errors.Is(err, api.ErrUnsafeProxy) {
				t.Fatalf("ValidateProxy(%q) = %v, want ErrUnsafeProxy", tc.raw, err)
			}
		})
	}
}
