package config

import (
	"strings"
	"testing"
)

func TestCredentialsGetters(t *testing.T) {
	creds := New(map[string]string{
		"appId": "  app-1 ", "appSecret": " s3cret ", "mode": " qr_code ", "legacy": "yes",
	})
	if v, err := creds.Required("appId"); err != nil || v != "app-1" {
		t.Fatalf("Required = %q, %v", v, err)
	}
	if v, err := creds.Secret("appSecret"); err != nil || v != "s3cret" {
		t.Fatalf("Secret = %q, %v", v, err)
	}
	if _, err := creds.Required("missing"); err == nil {
		t.Fatal("missing required field must fail")
	}
	if v := creds.Optional("absent", "default"); v != "default" {
		t.Fatalf("Optional = %q", v)
	}
	if v, err := creds.Select("mode", "redirect", "qr_code", "redirect"); err != nil || v != "qr_code" {
		t.Fatalf("Select = %q, %v", v, err)
	}
	if v, err := creds.Select("absent", "redirect", "qr_code", "redirect"); err != nil || v != "redirect" {
		t.Fatalf("Select default = %q, %v", v, err)
	}
	if _, err := creds.Select("legacy", "qr_code", "qr_code", "redirect"); err == nil {
		t.Fatal("invalid select value must fail")
	}
	raw := creds.Raw()
	raw["appId"] = "mutated"
	if v, _ := creds.Required("appId"); v != "app-1" {
		t.Fatal("Raw must return a copy")
	}
}

func TestValidateGatewayURLAllowlist(t *testing.T) {
	cases := []struct {
		name    string
		raw     string
		allowed []string
		ok      bool
	}{
		{"alipay prod", "https://openapi.alipay.com/gateway.do", []string{"openapi.alipay.com"}, true},
		{"alipay sandbox", "https://openapi-sandbox.dl.alipaydev.com/gateway.do", []string{"openapi.alipay.com", "openapi-sandbox.dl.alipaydev.com"}, true},
		{"http rejected", "http://openapi.alipay.com/gateway.do", []string{"openapi.alipay.com"}, false},
		{"nonstandard port", "https://openapi.alipay.com:8443/gateway.do", []string{"openapi.alipay.com"}, false},
		{"userinfo", "https://user:pass@openapi.alipay.com/gateway.do", []string{"openapi.alipay.com"}, false},
		{"query", "https://openapi.alipay.com/gateway.do?x=1", []string{"openapi.alipay.com"}, false},
		{"fragment", "https://openapi.alipay.com/gateway.do#x", []string{"openapi.alipay.com"}, false},
		{"off allowlist", "https://evil.example/gateway.do", []string{"openapi.alipay.com"}, false},
		{"empty allowlist", "https://evil.example/gateway.do", nil, false},
		{"wildcard suffix", "https://bill.alipay.com/x", []string{"*.alipay.com"}, true},
		{"wildcard exact root", "https://alipay.com/x", []string{"*.alipay.com"}, true},
		{"private ip", "https://10.0.0.5/pay", nil, false},
		{"loopback ip", "https://127.0.0.1/pay", nil, false},
		{"metadata ip", "https://169.254.169.254/pay", nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ValidateGatewayURL(tc.raw, tc.allowed)
			if (err == nil) != tc.ok {
				t.Fatalf("ValidateGatewayURL(%q) err = %v, want ok=%v", tc.raw, err, tc.ok)
			}
		})
	}
	if _, err := ValidateGatewayURLWithSchemes("https://pay.example.com", []string{"https"}, nil); err != nil {
		t.Fatalf("custom public gateway must be allowed: %v", err)
	}
	if _, err := ValidateGatewayURLWithSchemes("http://127.0.0.1:8080", []string{"http"}, nil); err == nil {
		t.Fatal("loopback custom gateway must be rejected")
	}
	if _, err := ValidateGatewayURLWithSchemes("http://localhost:8080", []string{"http"}, nil); err == nil {
		t.Fatal("localhost custom gateway must be rejected")
	}
}

func TestNotificationAndReturnURL(t *testing.T) {
	got, err := NotificationURL("https://pay.example.com/", "order 1")
	if err != nil || got != "https://pay.example.com/api/payment/notify?provider_order_id=order+1" {
		t.Fatalf("NotificationURL = %q, %v", got, err)
	}
	if _, err := NotificationURL("https://pay.example.com/api", "o1"); err == nil || !strings.Contains(err.Error(), "/api") {
		t.Fatalf("expected /api suffix rejection, got %v", err)
	}
	if _, err := NotificationURL("https://user@pay.example.com", "o1"); err == nil {
		t.Fatal("userinfo base URL must be rejected")
	}
}
