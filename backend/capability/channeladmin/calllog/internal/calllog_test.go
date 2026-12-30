package internal

import (
	"errors"
	"strings"
	"testing"

	"bashart/backend/capability/channeladmin/api"
	"bashart/backend/foundation/redact"
)

func TestSummary_RedactsCredentialFieldShapes(t *testing.T) {
	cases := []struct {
		name   string
		input  string
		secret string
		keep   string
	}{
		{"client_secret", "client_secret=cs-raw-1", "cs-raw-1", "client_secret=" + redact.Placeholder},
		{"secret_key", "secret_key: sk-raw-2", "sk-raw-2", "secret_key:" + redact.Placeholder},
		{"api_secret", "api_secret=as-raw-3", "as-raw-3", "api_secret=" + redact.Placeholder},
		{"session_token", "session_token=st-raw-4", "st-raw-4", "session_token=" + redact.Placeholder},
		{"id_token", "id_token=it-raw-5", "it-raw-5", "id_token=" + redact.Placeholder},
		{"access_token", "access_token=at-raw-6", "at-raw-6", "access_token=" + redact.Placeholder},
		{"refresh_token", "refresh_token=rt-raw-7", "rt-raw-7", "refresh_token=" + redact.Placeholder},
		{"api_key", "api_key=ak-raw-8", "ak-raw-8", "api_key=" + redact.Placeholder},
		{"password", "password=pw-raw-9", "pw-raw-9", "password=" + redact.Placeholder},
		{"passwd", "passwd=pwd-raw-10", "pwd-raw-10", "passwd=" + redact.Placeholder},
		{"bearer", "upstream said Bearer b-raw-11", "b-raw-11", "Bearer " + redact.Placeholder},
		{"cookie", "Cookie: sid=c-raw-12", "c-raw-12", "Cookie:" + redact.Placeholder},
	}
	g, err := New(Deps{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := g.Summary(tc.input)
			if strings.Contains(got, tc.secret) {
				t.Fatalf("Summary(%q) leaked raw secret %q: %q", tc.input, tc.secret, got)
			}
			if !strings.Contains(got, tc.keep) {
				t.Fatalf("Summary(%q) = %q, want substring %q", tc.input, got, tc.keep)
			}
		})
	}
}

func TestSummary_RedactsURLUserinfoAndQuery(t *testing.T) {
	g, err := New(Deps{})
	if err != nil {
		t.Fatal(err)
	}
	got := g.Summary("GET https://user:pass@api.example.com/v1?client_secret=url-raw-1&x=1 failed")
	for _, banned := range []string{"user:pass", "url-raw-1", "?client_secret", "&x=1"} {
		if strings.Contains(got, banned) {
			t.Fatalf("Summary leaked %q: %q", banned, got)
		}
	}
	if !strings.Contains(got, "https://api.example.com/v1") {
		t.Fatalf("Summary lost the safe URL projection: %q", got)
	}
}

func TestSanitize_RedactsNewCredentialShapesBeforeStore(t *testing.T) {
	g, err := New(Deps{})
	if err != nil {
		t.Fatal(err)
	}
	summary := "upstream failed: client_secret=cs-raw-1 secret_key=sk-raw-2 api_secret=as-raw-3 " +
		"session_token=st-raw-4 id_token=it-raw-5 Bearer b-raw-6 password=pw-raw-7 " +
		"api_key=ak-raw-8 https://user:pass@api.example.com/v1?token=url-raw-9"
	log, err := g.Sanitize(api.ApiCallLog{Status: "error", HTTPStatus: 500, LatencyMS: 3, ErrorSummary: summary})
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{
		"cs-raw-1", "sk-raw-2", "as-raw-3", "st-raw-4", "it-raw-5",
		"b-raw-6", "pw-raw-7", "ak-raw-8", "user:pass", "url-raw-9",
	} {
		if strings.Contains(log.ErrorSummary, secret) {
			t.Fatalf("sanitized summary leaked %q: %q", secret, log.ErrorSummary)
		}
	}
	if !strings.Contains(log.ErrorSummary, redact.Placeholder) {
		t.Fatalf("sanitized summary carries no redaction marker: %q", log.ErrorSummary)
	}
	if !strings.Contains(log.ErrorSummary, "upstream failed:") {
		t.Fatalf("sanitized summary lost the benign prefix: %q", log.ErrorSummary)
	}
}

func TestSanitize_AcceptsClosedOperationVocabulary(t *testing.T) {
	g, err := New(Deps{})
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range []api.CallLogOperation{api.OperationCreate, api.OperationPoll, api.OperationAgent, api.OperationText} {
		log, err := g.Sanitize(api.ApiCallLog{Status: "succeeded", HTTPStatus: 200, LatencyMS: 3, Operation: op})
		if err != nil {
			t.Fatalf("operation %q rejected: %v", op, err)
		}
		if log.Operation != op {
			t.Fatalf("operation = %q, want %q", log.Operation, op)
		}
	}
	// An empty operation is not a vocabulary entry: it stays empty and passes.
	log, err := g.Sanitize(api.ApiCallLog{Status: "succeeded", HTTPStatus: 200, LatencyMS: 3})
	if err != nil {
		t.Fatalf("empty operation rejected: %v", err)
	}
	if log.Operation != "" {
		t.Fatalf("operation = %q, want empty", log.Operation)
	}
}

func TestSanitize_RejectsUnknownOperation(t *testing.T) {
	g, err := New(Deps{})
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{"download", "upload", "query-task", "text_to_image", "CREATE", "agent-step"} {
		_, err := g.Sanitize(api.ApiCallLog{Status: "failed", HTTPStatus: 500, LatencyMS: 3, Operation: api.CallLogOperation(op)})
		if !errors.Is(err, api.ErrInvalidCallLog) {
			t.Fatalf("operation %q: err = %v, want ErrInvalidCallLog", op, err)
		}
	}
}

func TestSummary_BoundsTextAfterRedaction(t *testing.T) {
	g, err := New(Deps{})
	if err != nil {
		t.Fatal(err)
	}
	got := g.Summary("client_secret=cs-raw-1 " + strings.Repeat("x", 5000))
	if len(got) > 4096 {
		t.Fatalf("Summary length = %d, want <= 4096", len(got))
	}
	if strings.Contains(got, "cs-raw-1") {
		t.Fatalf("bounded summary leaked raw secret: %q", got[:64])
	}
}
