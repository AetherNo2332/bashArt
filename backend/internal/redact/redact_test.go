package redact

import (
	"bytes"
	"encoding/json"
	"net/url"
	"strings"
	"testing"
)

func TestIsSensitiveKey(t *testing.T) {
	sensitive := []string{"Authorization", "X-Api-Key", "api_key", "SecretKey", "access_token", "Cookie", "x-goog-api-key", "password"}
	for _, key := range sensitive {
		if !IsSensitiveKey(key) {
			t.Fatalf("%q should be sensitive", key)
		}
	}
	for _, key := range []string{"model", "channelId", "status", "taskId", "provider"} {
		if IsSensitiveKey(key) {
			t.Fatalf("%q should not be sensitive", key)
		}
	}
}

func TestHeadersCaseInsensitive(t *testing.T) {
	out := Headers(map[string][]string{
		"authorization": {"Bearer secret"},
		"Content-Type":  {"application/json"},
	})
	if out["authorization"][0] != Placeholder {
		t.Fatalf("authorization = %v", out["authorization"])
	}
	if out["Content-Type"][0] != "application/json" {
		t.Fatalf("content-type = %v", out["Content-Type"])
	}
	if HeaderValue("X-Api-Key", "abc") != Placeholder {
		t.Fatal("HeaderValue should redact")
	}
}

func TestQueryKeepsNamesRedactsValues(t *testing.T) {
	values := url.Values{"token": {"a", "b"}, "model": {"m1"}}
	out := Query(values)
	if len(out["token"]) != 1 || out["token"][0] != Placeholder {
		t.Fatalf("token = %v", out["token"])
	}
	if out["model"][0] != "m1" {
		t.Fatalf("model = %v", out["model"])
	}
	if values["token"][0] == Placeholder {
		t.Fatal("Query mutated input")
	}
}

func TestURLRedactsUserinfoAndQuery(t *testing.T) {
	out := URL("https://user:pass@example.com/path?api_key=abc&model=m#frag")
	if strings.Contains(out, "pass") || strings.Contains(out, "abc") || strings.Contains(out, "frag") {
		t.Fatalf("URL leaked: %s", out)
	}
	if !strings.Contains(out, "example.com") || !strings.Contains(out, "model=m") {
		t.Fatalf("URL lost safe parts: %s", out)
	}
}

func TestDSNRedactsCredentials(t *testing.T) {
	out := DSN("postgres://app:hunter2@db.local:5432/canvas?sslmode=require")
	if strings.Contains(out, "hunter2") || strings.Contains(out, "app:") {
		t.Fatalf("DSN leaked: %s", out)
	}
	if !strings.Contains(out, "db.local") || !strings.Contains(out, "canvas") {
		t.Fatalf("DSN lost host/db: %s", out)
	}
}

func TestTextRedactsInlineSecretsAndHosts(t *testing.T) {
	out := Text("failed token=abc123 at https://x.local/v1 dial tcp 10.0.0.8:443")
	for _, leaked := range []string{"abc123", "https://x.local/v1", "10.0.0.8"} {
		if strings.Contains(out, leaked) {
			t.Fatalf("Text leaked %q: %s", leaked, out)
		}
	}
}

func TestTextReplacesWholeURLWithInternalPlaceholder(t *testing.T) {
	out := Text("request failed https://user:credential@example.org/path?q=query-secret#fragment-secret")
	for _, leaked := range []string{"user", "credential", "example.org", "query-secret", "fragment-secret"} {
		if strings.Contains(out, leaked) {
			t.Fatalf("Text leaked %q: %s", leaked, out)
		}
	}
	if out != "request failed "+Placeholder {
		t.Fatalf("Text = %q, want whole URL replaced", out)
	}
}

func TestUserTextUsesDisplayAliasesOnly(t *testing.T) {
	out := UserText("request failed https://user:credential@example.org/path dial tcp 10.0.0.8:443 token=abc123")
	for _, leaked := range []string{"credential", "example.org", "10.0.0.8", "abc123"} {
		if strings.Contains(out, leaked) {
			t.Fatalf("UserText leaked %q: %s", leaked, out)
		}
	}
	if !strings.Contains(out, UserLinkPlaceholder) || !strings.Contains(out, UserHostPlaceholder) {
		t.Fatalf("UserText lost display aliases: %s", out)
	}
	if !strings.Contains(out, "token="+Placeholder) {
		t.Fatalf("UserText should keep inline secrets on the internal placeholder: %s", out)
	}
}

func TestBodyJSONNested(t *testing.T) {
	raw := []byte(`{"model":"m","auth":{"api_key":"secret"},"items":[{"token":"t"}]}`)
	out := Body("application/json", raw)
	var decoded map[string]any
	if err := json.Unmarshal(out, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["model"] != "m" {
		t.Fatalf("model = %v", decoded["model"])
	}
	auth := decoded["auth"].(map[string]any)
	if auth["api_key"] != Placeholder {
		t.Fatalf("api_key = %v", auth["api_key"])
	}
	item := decoded["items"].([]any)[0].(map[string]any)
	if item["token"] != Placeholder {
		t.Fatalf("token = %v", item["token"])
	}
}

func TestBodyFormURLEncoded(t *testing.T) {
	out := string(Body("application/x-www-form-urlencoded", []byte("token=abc&model=m")))
	if strings.Contains(out, "abc") || !strings.Contains(out, "model=m") {
		t.Fatalf("form body = %s", out)
	}
}

func TestBodyMultipart(t *testing.T) {
	var buf bytes.Buffer
	buf.WriteString("--BOUND\r\nContent-Disposition: form-data; name=\"api_key\"\r\n\r\nsecret\r\n")
	buf.WriteString("--BOUND\r\nContent-Disposition: form-data; name=\"file\"; filename=\"a.png\"\r\nContent-Type: image/png\r\n\r\nrawbytes\r\n")
	buf.WriteString("--BOUND--\r\n")
	out := string(Body("multipart/form-data; boundary=BOUND", buf.Bytes()))
	if strings.Contains(out, "secret") || strings.Contains(out, "rawbytes") {
		t.Fatalf("multipart leaked: %s", out)
	}
	if !strings.Contains(out, "a.png") {
		t.Fatalf("multipart lost metadata: %s", out)
	}
}

func TestStreamCrossChunkSecret(t *testing.T) {
	stream := NewStream("super-secret")
	var out []byte
	for _, chunk := range []string{"before super-", "secret after"} {
		out = append(out, stream.Push([]byte(chunk), false)...)
	}
	out = append(out, stream.Push(nil, true)...)
	if strings.Contains(string(out), "super-secret") {
		t.Fatalf("stream leaked: %s", out)
	}
	if !strings.Contains(string(out), "before") || !strings.Contains(string(out), "after") {
		t.Fatalf("stream lost content: %s", out)
	}
}

func TestStreamNoSecretsPassthrough(t *testing.T) {
	stream := NewStream()
	if got := string(stream.Push([]byte("plain"), false)); got != "plain" {
		t.Fatalf("got %q", got)
	}
	if got := string(stream.Push(nil, true)); got != "" {
		t.Fatalf("tail = %q", got)
	}
}
