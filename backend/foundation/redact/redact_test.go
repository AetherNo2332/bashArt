package redact

import (
	"errors"
	"strings"
	"testing"
)

func TestSecret_HidesEverything(t *testing.T) {
	if Secret("") != "" {
		t.Fatal("empty secret must stay empty")
	}
	for _, s := range []string{"x", "supersecret", "Bearer abc.def.ghi"} {
		got := Secret(s)
		if got != Placeholder {
			t.Fatalf("Secret(%q) = %q", s, got)
		}
		if strings.Contains(got, s) {
			t.Fatalf("secret leaked: %q", got)
		}
	}
}

func TestURL_StripsUserinfoQueryFragment(t *testing.T) {
	cases := []struct {
		in       string
		mustHave string
		banned   []string
	}{
		{"https://user:pass@cdn.example.com/a/b.png?token=abc#frag", "https://cdn.example.com/a/b.png", []string{"user", "pass", "token=abc", "#frag"}},
		{"http://example.com/path?X-Amz-Signature=deadbeef", "http://example.com/path", []string{"deadbeef", "Signature"}},
		{"", "", nil},
	}
	for _, tc := range cases {
		got := URL(tc.in)
		if tc.mustHave != "" && !strings.Contains(got, tc.mustHave) {
			t.Fatalf("URL(%q) = %q, want %q", tc.in, got, tc.mustHave)
		}
		for _, b := range tc.banned {
			if strings.Contains(got, b) {
				t.Fatalf("URL(%q) leaked %q: %q", tc.in, b, got)
			}
		}
	}
	if URL("not a url::") != Placeholder {
		t.Fatalf("unparsable url = %q", URL("not a url::"))
	}
}

func TestFieldSet_RequiresFixedKeySet(t *testing.T) {
	ok := map[string]string{
		"domain": "identity", "sub": "credentials", "op": "register",
		"owner_scope": "user:u1", "result": "ok", "dur_ms": "12",
	}
	got, err := FieldSet(ok)
	if err != nil {
		t.Fatalf("valid field set rejected: %v", err)
	}
	if got["op"] != "register" {
		t.Fatal("copy lost data")
	}

	missing := map[string]string{"domain": "identity"}
	if _, err := FieldSet(missing); !errors.Is(err, ErrMissingField) {
		t.Fatalf("missing key: %v", err)
	}
	extra := copyMap(ok)
	extra["user_email"] = "a@b.c"
	if _, err := FieldSet(extra); !errors.Is(err, ErrUnknownField) {
		t.Fatalf("free-text key accepted: %v", err)
	}
	badDur := copyMap(ok)
	badDur["dur_ms"] = "12ms"
	if _, err := FieldSet(badDur); !errors.Is(err, ErrBadDuration) {
		t.Fatalf("bad dur: %v", err)
	}
	badResult := copyMap(ok)
	badResult["result"] = "maybe"
	if _, err := FieldSet(badResult); !errors.Is(err, ErrBadResult) {
		t.Fatalf("bad result: %v", err)
	}
}

func TestScrub_RedactsSensitiveKeysOnly(t *testing.T) {
	got := Scrub(map[string]string{
		"authorization": "Bearer x",
		"password":      "hunter2",
		"session-token": "sess",
		"api_key":       "ak",
		"private_key":   "pk",
		"session_id":    "keep",
		"op":            "login",
	})
	if got["authorization"] != Placeholder || got["password"] != Placeholder {
		t.Fatalf("sensitive keys not redacted: %v", got)
	}
	for _, key := range []string{"session-token", "api_key", "private_key"} {
		if got[key] != Placeholder {
			t.Fatalf("sensitive key %q not redacted: %v", key, got)
		}
	}
	if got["op"] != "login" {
		t.Fatalf("benign key redacted: %v", got)
	}
	if got["session_id"] != "keep" {
		t.Fatalf("benign key containing 'session' redacted: %v", got)
	}
	line := String(map[string]string{"b": "2", "a": "1", "token": "t"})
	if !strings.HasPrefix(line, "{a=1,b=2") || strings.Contains(line, "t}") {
		t.Fatalf("String = %q", line)
	}
}

func TestText_RedactsInlineCredentials(t *testing.T) {
	cases := []struct {
		name   string
		in     string
		banned []string
		keep   string
	}{
		{"bearer token", "call failed with Bearer abc.def.ghi", []string{"abc.def.ghi"}, "call failed with Bearer [REDACTED]"},
		{"query key value", "GET /x?session_token=abc123&user_id=u1 failed", []string{"abc123"}, "session_token=[REDACTED]"},
		{"api key colon", "api_key: sk-live-123", []string{"sk-live-123"}, "api_key:[REDACTED]"},
		{"api key hyphen", "api-key=sk-live-456", []string{"sk-live-456"}, "api-key=[REDACTED]"},
		{"bare sk token", "leaked sk-live-789 here", []string{"sk-live-789"}, "[REDACTED]"},
		{"authorization bearer header", "Authorization: Bearer abc.def.ghi", []string{"abc.def.ghi"}, "Authorization:[REDACTED]"},
		{"authorization basic header", "Authorization: Basic dXNlcjpwYXNz", []string{"dXNlcjpwYXNz"}, "Authorization:[REDACTED]"},
		{"proxy authorization basic", "Proxy-Authorization: Basic cHJveHk6c2VjcmV0", []string{"cHJveHk6c2VjcmV0"}, "Proxy-Authorization:[REDACTED]"},
		{"password", "password=hunter2", []string{"hunter2"}, "password=[REDACTED]"},
		{"url userinfo and query", "see https://user:pass@cdn.example.com/a/b.png?X-Amz-Signature=deadbeef#frag now", []string{"user:pass", "deadbeef", "frag"}, "https://cdn.example.com/a/b.png"},
	}
	for _, tc := range cases {
		got := Text(tc.in)
		for _, b := range tc.banned {
			if strings.Contains(got, b) {
				t.Errorf("%s: %q leaked %q in %q", tc.name, tc.in, b, got)
			}
		}
		if tc.keep != "" && !strings.Contains(got, tc.keep) {
			t.Errorf("%s: %q = %q, want substring %q", tc.name, tc.in, got, tc.keep)
		}
	}
	if Text("") != "" {
		t.Fatal("empty text must stay empty")
	}
	if got := Text("nothing sensitive here"); got != "nothing sensitive here" {
		t.Fatalf("benign text changed: %q", got)
	}
}

func copyMap(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
