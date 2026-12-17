package internal

import (
	"context"
	"errors"
	"strings"
	"testing"

	api "bashart/backend/capability/provider/api"
)

func testAssetPart() canonicalPart {
	return canonicalPart{Type: "asset", Ref: "asset_01", Version: "2", Kind: "image"}
}

func TestResolveAssetPart_AllowsPublicHTTPS(t *testing.T) {
	for _, raw := range []string{
		"https://cdn.example.test/assets/agent/pic.png?d=sealed-token",
		"https://cdn.example.test:8443/assets/agent/pic.png",
		"https://93.184.216.34/assets/agent/pic.png",
		"https://[2606:4700:4700::1111]/assets/agent/pic.png",
	} {
		raw := raw
		t.Run(raw, func(t *testing.T) {
			resolve := func(context.Context, string, string, string) (ResolvedAsset, error) {
				return ResolvedAsset{URL: raw}, nil
			}
			got, err := resolveAssetPart(context.Background(), resolve, testAssetPart())
			if err != nil {
				t.Fatalf("resolveAssetPart(%q) = %v, want nil", raw, err)
			}
			if got != raw {
				t.Fatalf("resolveAssetPart(%q) = %q", raw, got)
			}
		})
	}
}

func TestResolveAssetPart_RejectsUnsafeLocations(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{"empty", ""},
		{"whitespace", "   "},
		{"CRLF", "https://cdn.example.test/a.png\r\nX-Injected: 1"},
		{"NUL", "https://cdn.example.test/a.png\x00"},
		{"insecure http", "http://cdn.example.test/a.png"},
		{"unsupported scheme", "file:///etc/passwd"},
		{"ftp", "ftp://cdn.example.test/a.png"},
		{"userinfo", "https://user:pass@cdn.example.test/a.png"},
		{"fragment", "https://cdn.example.test/a.png#frag"},
		{"missing host", "https:///a.png"},
		{"loopback IPv4", "https://127.0.0.1/a.png"},
		{"loopback IPv4-mapped IPv6", "https://[::ffff:127.0.0.1]/a.png"},
		{"loopback IPv6", "https://[::1]/a.png"},
		{"private 10/8", "https://10.1.2.3/a.png"},
		{"private 172.16/12", "https://172.16.0.1/a.png"},
		{"private 192.168/16", "https://192.168.1.1/a.png"},
		{"link local metadata", "https://169.254.169.254/latest/meta-data"},
		{"link local IPv6", "https://[fe80::1]/a.png"},
		{"unspecified", "https://0.0.0.0/a.png"},
		{"documentation reserved", "https://192.0.2.1/a.png"},
		{"cgnat reserved", "https://100.64.0.1/a.png"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resolvedURL := tc.raw
			resolve := func(context.Context, string, string, string) (ResolvedAsset, error) {
				return ResolvedAsset{URL: resolvedURL}, nil
			}
			_, err := resolveAssetPart(context.Background(), resolve, testAssetPart())
			if !errors.Is(err, api.ErrInvalidRequest) {
				t.Fatalf("resolveAssetPart(%q) = %v, want ErrInvalidRequest", tc.raw, err)
			}
			for _, banned := range []string{"user:pass", "127.0.0.1", "10.1.2.3", "192.168.1.1", "169.254.169.254", "cdn.example.test"} {
				if strings.Contains(err.Error(), banned) {
					t.Fatalf("resolveAssetPart(%q) leaked %q into error: %v", tc.raw, banned, err)
				}
			}
		})
	}
}

func TestResolveAssetPart_RejectsMissingResolverAndKeepsResolverErrorOpaque(t *testing.T) {
	if _, err := resolveAssetPart(context.Background(), nil, testAssetPart()); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("nil resolver = %v, want ErrInvalidRequest", err)
	}
	secret := "https://cdn.example.test/secret.png?d=super-secret"
	resolve := func(context.Context, string, string, string) (ResolvedAsset, error) {
		return ResolvedAsset{}, errors.New("denied for " + secret)
	}
	_, err := resolveAssetPart(context.Background(), resolve, testAssetPart())
	if !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("resolver error = %v, want ErrInvalidRequest", err)
	}
	for _, banned := range []string{"super-secret", "cdn.example.test", "denied for"} {
		if strings.Contains(err.Error(), banned) {
			t.Fatalf("resolver error leaked %q: %v", banned, err)
		}
	}
}
