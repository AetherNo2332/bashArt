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
		"op":            "login",
	})
	if got["authorization"] != Placeholder || got["password"] != Placeholder {
		t.Fatalf("sensitive keys not redacted: %v", got)
	}
	if got["op"] != "login" {
		t.Fatalf("benign key redacted: %v", got)
	}
	line := String(map[string]string{"b": "2", "a": "1", "token": "t"})
	if !strings.HasPrefix(line, "{a=1,b=2") || strings.Contains(line, "t}") {
		t.Fatalf("String = %q", line)
	}
}

func copyMap(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
