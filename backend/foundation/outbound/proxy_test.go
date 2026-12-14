package outbound

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bashart/backend/foundation/errclass"
)

func TestExplicitProxy_Validation(t *testing.T) {
	if _, err := explicitProxy(Policy{}); err != nil {
		t.Fatalf("empty proxy must be nil, nil: %v", err)
	}
	if _, err := explicitProxy(Policy{ProxyURL: "127.0.0.1:3128"}); err == nil {
		t.Fatal("relative proxy url accepted")
	}
	if _, err := explicitProxy(Policy{ProxyURL: "socks5://proxy.example.com:1080"}); err == nil {
		t.Fatal("non-http proxy scheme accepted")
	}
	if _, err := explicitProxy(Policy{ProxyURL: "http://user:pass@proxy.example.com:3128"}); !errors.Is(err, errclass.Wrap(errclass.ClassDenied, "x", "y", nil)) && errclass.ClassOf(err) != errclass.ClassDenied {
		t.Fatalf("credentialed proxy accepted: %v", err)
	}
	if u, err := explicitProxy(Policy{ProxyURL: "http://proxy.example.com:3128"}); err != nil || u.Host != "proxy.example.com:3128" {
		t.Fatalf("valid proxy rejected: %v %v", u, err)
	}
}

// TestEnvironmentProxyIsIgnoredByDefault is the SSRF hardening: a stray
// HTTP_PROXY in the environment must not silently route (and see) every request.
func TestEnvironmentProxyIsIgnoredByDefault(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("direct"))
	}))
	defer target.Close()

	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("http_proxy", "http://127.0.0.1:1")

	client, err := New(Deps{Policy: Policy{AllowPrivate: true, AllowInsecure: true}})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	resp, err := client.Get(context.Background(), target.URL)
	if err != nil {
		t.Fatalf("request went through the environment proxy: %v", err)
	}
	if string(resp.Body) != "direct" {
		t.Fatalf("body = %q", resp.Body)
	}
}

// TestExplicitProxyIsUsedAndTrusted proves the operator-configured proxy is
// dialled even though it lives on loopback, while the SSRF guard stays in place
// for every other address.
func TestExplicitProxyIsUsedAndTrusted(t *testing.T) {
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.String(), "http://") {
			t.Errorf("proxy saw a non-absolute target: %s", r.URL)
		}
		_, _ = w.Write([]byte("proxied"))
	}))
	defer proxy.Close()

	client, err := New(Deps{Policy: Policy{ProxyURL: proxy.URL, AllowInsecure: true}})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	resp, err := client.Get(context.Background(), "http://target.invalid/any")
	if err != nil {
		t.Fatalf("explicit proxy request failed: %v", err)
	}
	if string(resp.Body) != "proxied" {
		t.Fatalf("body = %q", resp.Body)
	}

	// The same client must still refuse a direct loopback destination: the proxy
	// exemption covers the proxy address only.
	if err := CheckAddr("127.0.0.1:8080", false); err == nil {
		t.Fatal("private address passed the guard")
	}
}

func TestAllowEnvironmentProxy_IsOptIn(t *testing.T) {
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("via-env"))
	}))
	defer proxy.Close()

	t.Setenv("HTTP_PROXY", proxy.URL)
	t.Setenv("http_proxy", proxy.URL)

	client, err := New(Deps{Policy: Policy{AllowInsecure: true, AllowEnvironmentProxy: true}})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	resp, err := client.Get(context.Background(), "http://target.invalid/any")
	if err != nil {
		t.Fatalf("opt-in env proxy request failed: %v", err)
	}
	if string(resp.Body) != "via-env" {
		t.Fatalf("body = %q", resp.Body)
	}
}
