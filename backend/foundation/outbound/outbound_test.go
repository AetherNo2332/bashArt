package outbound

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"bashart/backend/foundation/errclass"
)

func TestCheckAddr_RejectsPrivateAndReserved(t *testing.T) {
	banned := []string{
		"127.0.0.1:443", "10.1.2.3:80", "172.16.0.1:80", "192.168.1.1:80",
		"[::1]:443", "169.254.169.254:80", "[fe80::1]:80", "0.0.0.0:80", "[::]:80",
		"224.0.0.1:80", "[ff02::1]:80", "100.64.0.1:80",
	}
	for _, addr := range banned {
		if err := CheckAddr(addr, false); err == nil {
			t.Errorf("CheckAddr(%q) allowed", addr)
		} else if errclass.ClassOf(err) != errclass.ClassDenied {
			t.Errorf("CheckAddr(%q) class = %s, want denied", addr, errclass.ClassOf(err))
		}
	}
	if err := CheckAddr("93.184.216.34:443", false); err != nil {
		t.Fatalf("public address refused: %v", err)
	}
	if err := CheckAddr("127.0.0.1:8080", true); err != nil {
		t.Fatalf("AllowPrivate must permit loopback: %v", err)
	}
	if err := CheckAddr("not-an-address", false); err == nil {
		t.Fatal("garbage accepted")
	}
}

func TestCheckURL_SchemeAndCredentials(t *testing.T) {
	strict := Policy{}
	if _, err := CheckURL("http://example.com/x", strict); err == nil {
		t.Fatal("http accepted without AllowInsecure")
	}
	if _, err := CheckURL("http://example.com/x", Policy{AllowInsecure: true}); err != nil {
		t.Fatalf("http refused with AllowInsecure: %v", err)
	}
	if _, err := CheckURL("ftp://example.com/x", Policy{AllowInsecure: true}); err == nil {
		t.Fatal("ftp accepted")
	}
	if _, err := CheckURL("https://user:pass@example.com/x", strict); err == nil {
		t.Fatal("embedded credentials accepted")
	}
	if _, err := CheckURL("https://127.0.0.1/x", strict); err == nil {
		t.Fatal("literal loopback accepted")
	}
	if _, err := CheckURL("", strict); err == nil {
		t.Fatal("empty url accepted")
	}
	if _, err := CheckURL("https://cdn.example.com/a.png", strict); err != nil {
		t.Fatalf("public https refused: %v", err)
	}
}

func TestNew_DefaultsAndBadPolicy(t *testing.T) {
	c, err := New(Deps{})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if c.policy.MaxBodyBytes != defaultMaxBody {
		t.Fatalf("default body cap = %d", c.policy.MaxBodyBytes)
	}
	if _, err := New(Deps{Policy: Policy{MaxRedirects: -1}}); err == nil {
		t.Fatal("negative redirects accepted")
	}
}

func TestGet_EnforcesBodyCapAndRefusesPrivateByDefault(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("A", 64)))
	}))
	defer srv.Close()

	strict, err := New(Deps{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := strict.Get(context.Background(), srv.URL); err == nil {
		t.Fatal("loopback reached without AllowPrivate")
	}

	limited, err := New(Deps{Policy: Policy{AllowPrivate: true, AllowInsecure: true, MaxBodyBytes: 16}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = limited.Get(context.Background(), srv.URL)
	if err == nil {
		t.Fatal("oversized body accepted")
	}
	if errclass.Code(err) != "outbound.body_too_large" {
		t.Fatalf("code = %q", errclass.Code(err))
	}

	okClient, err := New(Deps{Policy: Policy{AllowPrivate: true, AllowInsecure: true, MaxBodyBytes: 1024}})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := okClient.Get(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if resp.Status != 200 || len(resp.Body) != 64 {
		t.Fatalf("resp = %d/%d bytes", resp.Status, len(resp.Body))
	}
}

func TestGet_DoesNotFollowRedirectsByDefault(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()
	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer redirector.Close()

	c, err := New(Deps{Policy: Policy{AllowPrivate: true, AllowInsecure: true}})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.Get(context.Background(), redirector.URL)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if resp.Status != http.StatusFound {
		t.Fatalf("status = %d, want 302 (no follow)", resp.Status)
	}
	if loc := resp.Header.Get("Location"); loc != target.URL {
		t.Fatalf("location = %q", loc)
	}
}

func TestNew_DisallowsNilBodyRequest(t *testing.T) {
	c, _ := New(Deps{})
	if _, err := c.Do(context.Background(), nil); err == nil {
		t.Fatal("nil request accepted")
	}
}

func TestRedactURL(t *testing.T) {
	if got := RedactURL("https://u:p@h.example/a?token=x#f"); strings.Contains(got, "token") || strings.Contains(got, "u:p") {
		t.Fatalf("RedactURL leaked: %q", got)
	}
	if RedactURL("::::") != "[REDACTED]" {
		t.Fatalf("bad url = %q", RedactURL("::::"))
	}
}

func TestGuardDialContext_RejectsHostnameResolvingToPrivate(t *testing.T) {
	// "localhost" resolves to loopback: validation happens after DNS, so the
	// request is refused before any connection is made.
	client, err := New(Deps{Policy: Policy{AllowInsecure: true, Timeout: 2 * time.Second}})
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodGet, "http://localhost:1/", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Do(context.Background(), req); err == nil {
		t.Fatal("localhost reached without AllowPrivate")
	}

}

func TestCheckAddr_LoopbackPermissionIsExplicit(t *testing.T) {
	if err := CheckAddr("[::1]:80", false); err == nil {
		t.Fatal("ipv6 loopback allowed")
	}
	if err := CheckAddr("[::1]:80", true); err != nil {
		t.Fatalf("ipv6 loopback refused with AllowPrivate: %v", err)
	}
}
