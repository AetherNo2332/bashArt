package internal

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/provider/api"
	"bashart/backend/foundation/redact"
)

type fakeFetch struct {
	response api.FetchResponse
	err      error
}

func (f fakeFetch) Do(context.Context, api.FetchRequest) (api.FetchResponse, error) {
	return f.response, f.err
}

func TestExecute_RedactsCredentialFieldShapesFromUpstreamErrors(t *testing.T) {
	cases := []struct {
		name   string
		body   string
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
		{"bearer", "Bearer b-raw-11", "b-raw-11", "Bearer " + redact.Placeholder},
		{"cookie", "Cookie: sid=c-raw-12", "c-raw-12", "Cookie:" + redact.Placeholder},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g, err := New(Deps{Fetch: fakeFetch{response: api.FetchResponse{
				Status: 401, Body: []byte("upstream rejected: " + tc.body),
			}}})
			if err != nil {
				t.Fatal(err)
			}
			_, err = g.Execute(context.Background(), api.ExecuteRequest{
				BaseURL: "https://api.example.com", Spec: api.RequestSpec{Method: "GET", Path: "/x"},
			})
			if !errors.Is(err, api.ErrUpstreamStatus) {
				t.Fatalf("Execute err = %v, want ErrUpstreamStatus", err)
			}
			message := err.Error()
			if strings.Contains(message, tc.secret) {
				t.Fatalf("error leaked raw secret %q: %s", tc.secret, message)
			}
			if !strings.Contains(message, tc.keep) {
				t.Fatalf("error = %q, want substring %q", message, tc.keep)
			}
			if !strings.Contains(message, "upstream rejected:") {
				t.Fatalf("error lost benign upstream text: %q", message)
			}
		})
	}
}

func TestExecute_RedactsURLsAndNULFromUpstreamErrors(t *testing.T) {
	g, err := New(Deps{Fetch: fakeFetch{response: api.FetchResponse{
		Status: 401,
		Body:   []byte("bad\x00body fetch https://user:pass@cdn.example.test/a.png?X-Amz-Signature=deadbeef#frag failed"),
	}}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = g.Execute(context.Background(), api.ExecuteRequest{
		BaseURL: "https://api.example.com", Spec: api.RequestSpec{Method: "GET", Path: "/x"},
	})
	if !errors.Is(err, api.ErrUpstreamStatus) {
		t.Fatalf("Execute err = %v, want ErrUpstreamStatus", err)
	}
	message := err.Error()
	for _, banned := range []string{"user:pass", "deadbeef", "frag", "\x00"} {
		if strings.Contains(message, banned) {
			t.Fatalf("error leaked %q: %s", banned, message)
		}
	}
	if !strings.Contains(message, "https://cdn.example.test/a.png") {
		t.Fatalf("error lost the safe URL projection: %q", message)
	}
}

func TestRequestTimeout_ResolverFallsBackToDefault(t *testing.T) {
	// A nil resolver keeps the fail-closed default.
	g, err := New(Deps{Fetch: fakeFetch{}})
	if err != nil {
		t.Fatal(err)
	}
	if got := g.requestTimeout(); got != requestTimeoutDefault {
		t.Fatalf("default = %s, want %s", got, requestTimeoutDefault)
	}

	// A non-positive resolver result falls back to the default as well.
	g2, err := New(Deps{Fetch: fakeFetch{}, Timeout: func() time.Duration { return 0 }})
	if err != nil {
		t.Fatal(err)
	}
	if got := g2.requestTimeout(); got != requestTimeoutDefault {
		t.Fatalf("zero fallback = %s, want %s", got, requestTimeoutDefault)
	}

	// A configured positive duration is honored.
	g3, err := New(Deps{Fetch: fakeFetch{}, Timeout: func() time.Duration { return 90 * time.Second }})
	if err != nil {
		t.Fatal(err)
	}
	if got := g3.requestTimeout(); got != 90*time.Second {
		t.Fatalf("configured = %s, want 90s", got)
	}
}
