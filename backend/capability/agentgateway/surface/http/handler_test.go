package http

import (
	"errors"
	"net/http"
	"net/url"
	"testing"
	"time"

	"bashart/backend/capability/agentgateway"
	"bashart/backend/capability/agentgateway/api/contracttest"
	"bashart/backend/foundation/identity"
)

func TestNew_FailsClosedOnMissingDependencies(t *testing.T) {
	deps, _ := contracttest.NewDeps()
	module, err := agentgateway.New(deps)
	if err != nil {
		t.Fatalf("agentgateway.New: %v", err)
	}
	if _, err := New(Deps{Module: module}); err == nil {
		t.Fatal("a missing request resolver was accepted")
	}
	if _, err := New(Deps{ResolveRequest: func(*http.Request) (identity.Principal, error) { return identity.Principal{}, nil }}); err == nil {
		t.Fatal("a missing module was accepted")
	}
}

func TestNew_HardensHTTPClient(t *testing.T) {
	handler := newTestGateway(t, gatewayTestOptions{nodeURL: "http://127.0.0.1:4310"})
	if handler.client.Timeout != 0 {
		t.Fatalf("client timeout = %s, want 0 (SSE must not time out)", handler.client.Timeout)
	}
	if handler.client.CheckRedirect == nil {
		t.Fatal("redirects are not disabled")
	}
	req, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1:4310/agent/x", nil)
	if err := handler.client.CheckRedirect(req, nil); !errors.Is(err, http.ErrUseLastResponse) {
		t.Fatalf("CheckRedirect = %v, want http.ErrUseLastResponse", err)
	}

	// A supplied client contributes only its Transport: its overall timeout is
	// discarded (SSE), its cookie jar is dropped, and redirects stay refused.
	transport := &failingRoundTripper{err: errors.New("unused")}
	provided := &http.Client{Transport: transport, Timeout: 5 * time.Second}
	handler = newTestGateway(t, gatewayTestOptions{nodeURL: "http://127.0.0.1:4310", httpClient: provided})
	if handler.client == provided {
		t.Fatal("the surface stored the caller's client pointer instead of its own copy")
	}
	if handler.client.Timeout != 0 {
		t.Fatalf("supplied client timeout leaked into the gateway: %s", handler.client.Timeout)
	}
	if handler.client.Transport != transport {
		t.Fatal("supplied client transport was not reused")
	}
	if handler.client.Jar != nil {
		t.Fatal("supplied cookie jar was reused; client cookies must never reach Node")
	}
}

func TestHandler_JoinURLPreservesBasePrefixAndEscapedPath(t *testing.T) {
	handler := newTestGateway(t, gatewayTestOptions{nodeURL: "http://127.0.0.1:4310"})
	handler.baseURL = &url.URL{Scheme: "http", Host: "node.internal:4310", Path: "/agent-worker"}
	cases := []struct {
		name       string
		in         *url.URL
		wantPath   string
		wantQuery  string
		wantString string
	}{
		{
			name:       "public path with query",
			in:         &url.URL{Path: "/agent/runs/run_1/events", RawQuery: "after=7"},
			wantPath:   "/agent-worker/agent/runs/run_1/events",
			wantQuery:  "after=7",
			wantString: "http://node.internal:4310/agent-worker/agent/runs/run_1/events?after=7",
		},
		{
			name:       "escaped path segment is preserved",
			in:         &url.URL{Path: "/agent/sessions/s/1/queue", RawPath: "/agent/sessions/s%2F1/queue"},
			wantPath:   "/agent-worker/agent/sessions/s/1/queue",
			wantString: "http://node.internal:4310/agent-worker/agent/sessions/s%2F1/queue",
		},
		{
			name:       "internal approval path",
			in:         &url.URL{Path: "/internal/agent/approvals/appr_1"},
			wantPath:   "/agent-worker/internal/agent/approvals/appr_1",
			wantString: "http://node.internal:4310/agent-worker/internal/agent/approvals/appr_1",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := handler.joinURL(tc.in)
			if got.Path != tc.wantPath || got.RawQuery != tc.wantQuery {
				t.Fatalf("joinURL = path %q query %q, want %q %q", got.Path, got.RawQuery, tc.wantPath, tc.wantQuery)
			}
			if got.String() != tc.wantString {
				t.Fatalf("joinURL string = %q, want %q", got.String(), tc.wantString)
			}
		})
	}
}
