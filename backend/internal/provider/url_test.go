package provider

import (
	"net/http"
	"testing"

	"yingce/backend/internal/model"
)

func TestAPIURLNormalizesConfiguredVersionPrefix(t *testing.T) {
	tests := []struct {
		name string
		base string
		path string
		want string
	}{
		{name: "host", base: "http://provider.test:8000", path: "/chat/completions", want: "http://provider.test:8000/v1/chat/completions"},
		{name: "host slash", base: "http://provider.test:8000/", path: "/chat/completions", want: "http://provider.test:8000/v1/chat/completions"},
		{name: "v1", base: "http://provider.test:8000/v1", path: "/chat/completions", want: "http://provider.test:8000/v1/chat/completions"},
		{name: "path carries v2", base: "http://provider.test:8000/v1", path: "/v2/tasks", want: "http://provider.test:8000/v2/tasks"},
		{name: "empty path", base: "http://provider.test:8000/v1/", path: "", want: "http://provider.test:8000/v1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := APIURL(tt.base, tt.path); got != tt.want {
				t.Fatalf("APIURL(%q, %q) = %q, want %q", tt.base, tt.path, got, tt.want)
			}
		})
	}
}

func TestAPIURLForProtocolUsesGeminiDefault(t *testing.T) {
	got := APIURLForProtocol("https://generativelanguage.googleapis.com", "/models/gemini:generateContent", model.ChannelInterfaceGeminiVeo)
	want := "https://generativelanguage.googleapis.com/v1beta/models/gemini:generateContent"
	if got != want {
		t.Fatalf("Gemini URL = %q, want %q", got, want)
	}
}

func TestAPIURLForProtocolUsesAgnesOriginPollPath(t *testing.T) {
	got := APIURLForProtocol("https://apihub.agnes-ai.com/v1", "/agnesapi?video_id=video-1", model.ChannelInterfaceAgnesVideo)
	if got != "https://apihub.agnes-ai.com/agnesapi?video_id=video-1" {
		t.Fatalf("Agnes poll URL = %q", got)
	}
}

func TestRequestClassificationAndBillableBoundaries(t *testing.T) {
	if got := RequestKind(http.MethodGet, "/videos/1/content"); got != "download" {
		t.Fatalf("GET content kind = %q, want download", got)
	}
	if got := RequestKind(http.MethodGet, "/videos/1"); got != "poll" {
		t.Fatalf("GET poll kind = %q, want poll", got)
	}
	if got := RequestKind(http.MethodPost, "/tasks/repair"); got != "repair" {
		t.Fatalf("POST repair kind = %q, want repair", got)
	}
	if got := RequestKind(http.MethodPost, "/videos"); got != "create" {
		t.Fatalf("POST create kind = %q, want create", got)
	}
	if RequestIsBillable(http.MethodGet, "poll") {
		t.Fatal("GET must never be billable")
	}
	for _, kind := range []string{"cancel", "cache-create", "cache-delete", "upload"} {
		if RequestIsBillable(http.MethodPost, kind) {
			t.Fatalf("POST %s must not be billable", kind)
		}
	}
	if !RequestIsBillable(http.MethodPost, "create") {
		t.Fatal("POST create must be billable")
	}
}

func TestProviderMediaFilenameStripsUnsafeCharacters(t *testing.T) {
	got := ProviderMediaFilename("../../a b/c?", "image/png")
	if got != "reference-abc.png" {
		t.Fatalf("ProviderMediaFilename() = %q, want reference-abc.png", got)
	}
	if got := ProviderMediaFilename("", "application/octet-stream"); got != "reference-reference.bin" {
		t.Fatalf("empty filename = %q", got)
	}
}

func TestSameProviderOriginRejectsDifferentHostAndInvalidURL(t *testing.T) {
	if !SameProviderOrigin("https://api.example.com/v1", "https://api.example.com/file.png") {
		t.Fatal("same host should match")
	}
	if SameProviderOrigin("https://api.example.com/v1", "https://cdn.example.net/file.png") {
		t.Fatal("different host must not match")
	}
	if SameProviderOrigin("not-a-url", "https://api.example.com/file.png") {
		t.Fatal("invalid base URL must not match")
	}
}

func TestParseRetryAfterBoundaries(t *testing.T) {
	now := timeFixture()
	if got := ParseRetryAfter("7", now); got.Seconds() != 7 {
		t.Fatalf("seconds retry-after = %v", got)
	}
	if got := ParseRetryAfter("-1", now); got != 0 {
		t.Fatalf("negative retry-after = %v, want 0", got)
	}
	if got := ParseRetryAfter("not-a-date", now); got != 0 {
		t.Fatalf("invalid retry-after = %v, want 0", got)
	}
}
