package calllog

import (
	"errors"
	"strings"
	"testing"

	"bashart/backend/capability/channeladmin/api"
)

func TestSanitize_RemovesCredentialsCookiesAndURLQueries(t *testing.T) {
	g, _ := New(Deps{})
	log, err := g.Sanitize(api.ApiCallLog{
		Status: "failed", HTTPStatus: 401, LatencyMS: 12,
		ErrorSummary: "GET https://api.example.com/v1?api_key=sk-live-1&x=1 failed; Authorization: Bearer top-secret; Cookie: sid=abc; token=hidden",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"sk-live-1", "top-secret", "sid=abc", "hidden", "?api_key"} {
		if strings.Contains(log.ErrorSummary, leak) {
			t.Fatalf("summary leaked %q: %q", leak, log.ErrorSummary)
		}
	}
	if !strings.Contains(log.ErrorSummary, "https://api.example.com/v1") {
		t.Fatalf("safe URL projection was lost: %q", log.ErrorSummary)
	}
}

func TestSanitize_ValidatesBounds(t *testing.T) {
	g, _ := New(Deps{})
	if _, err := g.Sanitize(api.ApiCallLog{}); !errors.Is(err, api.ErrInvalidCallLog) {
		t.Fatalf("empty status = %v", err)
	}
	if _, err := g.Sanitize(api.ApiCallLog{Status: "ok", HTTPStatus: 999}); !errors.Is(err, api.ErrInvalidCallLog) {
		t.Fatalf("bad HTTP status = %v", err)
	}
	if _, err := g.Sanitize(api.ApiCallLog{Status: "ok", LatencyMS: -1}); !errors.Is(err, api.ErrInvalidCallLog) {
		t.Fatalf("negative latency = %v", err)
	}
	long := strings.Repeat("x", 20000)
	log, err := g.Sanitize(api.ApiCallLog{Status: "error", ErrorSummary: "token=abc " + long})
	if err != nil || len(log.ErrorSummary) > 4096 {
		t.Fatalf("length cap failed: len=%d err=%v", len(log.ErrorSummary), err)
	}
}
