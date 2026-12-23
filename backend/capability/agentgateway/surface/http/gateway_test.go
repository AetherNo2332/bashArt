package http

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"bashart/backend/capability/agentgateway"
	identityapi "bashart/backend/capability/identity/api"
)

func TestGateway_ForwardsPublicRequestWithSignedDelegation(t *testing.T) {
	var (
		mu    sync.Mutex
		got   recordedHTTPRequest
		calls int
	)
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := readAllBody(r)
		mu.Lock()
		calls++
		got = recordedHTTPRequest{
			method: r.Method, path: r.URL.Path, rawQuery: r.URL.RawQuery,
			header: r.Header.Clone(), body: body,
		}
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("X-Node-Trace", "trace-1")
		w.Header().Set("Set-Cookie", "node_internal=1; Path=/")
		w.Header().Set("Location", "http://127.0.0.1:1/private")
		w.Header().Set(RequestIDHeader, "node-internal-request-id")
		w.Header().Set(DelegationHeader, "node-internal-delegation")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"id":"msg_1","ok":true}`)
	}))
	defer node.Close()

	gw := newTestGateway(t, gatewayTestOptions{
		nodeURL:   node.URL,
		requestID: func() (string, error) { return "req-fixed-1", nil },
	})
	body := `{"scope":{"type":"asset","id":"a1"},"text":"hello","idempotency_key":"send-1"}`
	req := httptest.NewRequest(http.MethodPost, "/agent/conversations/messages?trace=1&x=two", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer client-session-token")
	req.Header.Set("Cookie", "bashart_session=client-cookie-secret")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Idempotency-Key", "send-1")
	req.Header.Set("Last-Event-ID", "42")
	req.Header.Set("X-Bashart-Agent-User-ID", "mallory")
	req.Header.Set("X-Bashart-Agent-Session-ID", "mallory-session")
	req.Header.Set("X-Bashart-Agent-Contract-Version", "999")
	req.Header.Set("X-Bashart-Agent-Delegation", "forged.delegation.token")
	req.Header.Set("X-Bashart-Agent-Request-ID", "spoofed-request")
	req.Header.Set("X-Bashart-Agent-Approval-Credential", "forged-approval")
	req.Header.Set("X-Forwarded-For", "203.0.113.9")
	req.Header.Set("X-Custom", "do-not-forward")

	rec := doGateway(gw, req)

	mu.Lock()
	observed := got
	observedCalls := calls
	mu.Unlock()
	if observedCalls != 1 {
		t.Fatalf("node received %d requests, want 1", observedCalls)
	}
	if observed.method != http.MethodPost || observed.path != "/agent/conversations/messages" || observed.rawQuery != "trace=1&x=two" {
		t.Fatalf("forwarded target = %s %s?%s", observed.method, observed.path, observed.rawQuery)
	}
	if string(observed.body) != body {
		t.Fatalf("forwarded body = %q, want %q (public body must stay unchanged)", observed.body, body)
	}

	// The gateway must overwrite client-supplied trust headers and add its own.
	if got := observed.header.Get(ContractVersionHeader); got != ContractVersion {
		t.Errorf("%s = %q, want %q", ContractVersionHeader, got, ContractVersion)
	}
	if got := observed.header.Get(UserIDHeader); got != "alice" {
		t.Errorf("%s = %q, want alice", UserIDHeader, got)
	}
	if got := observed.header.Get(SessionIDHeader); got != "login-session-1" {
		t.Errorf("%s = %q, want login-session-1", SessionIDHeader, got)
	}
	if got := observed.header.Get(RequestIDHeader); got != "req-fixed-1" {
		t.Errorf("%s = %q, want req-fixed-1", RequestIDHeader, got)
	}
	// Browser credentials and arbitrary client headers never reach Node.
	for _, name := range []string{
		"Authorization", "Cookie", "X-Forwarded-For", "X-Custom",
		ApprovalCredentialHeader,
	} {
		if values := observed.header.Values(name); len(values) != 0 {
			t.Errorf("forbidden header %s reached node with values %q", name, values)
		}
	}
	// Only the frozen public header allowlist is forwarded.
	if got := observed.header.Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q", got)
	}
	if got := observed.header.Get("Accept"); got != "application/json" {
		t.Errorf("Accept = %q", got)
	}
	if got := observed.header.Get("Idempotency-Key"); got != "send-1" {
		t.Errorf("Idempotency-Key = %q", got)
	}
	if got := observed.header.Get("Last-Event-ID"); got != "42" {
		t.Errorf("Last-Event-ID = %q", got)
	}

	// The delegation is a valid B02 token bound to the authenticated principal
	// and uses the default 86400s TTL.
	claims, err := nodeCheckTrustedRequest(observed, []byte(testDelegationKey), testNow, DefaultClockSkew)
	if err != nil {
		t.Fatalf("node contract check rejected the forwarded request: %v", err)
	}
	if claims.Sub != "alice" || claims.Sid != "login-session-1" || claims.V != 1 ||
		claims.Aud != DelegationAudience || claims.Scope != DelegationScope {
		t.Fatalf("unexpected delegation claims: %+v", claims)
	}
	if claims.Iat != testNow.Unix() || claims.Exp != testNow.Unix()+int64(DefaultDelegationTTL/time.Second) {
		t.Fatalf("delegation iat/exp = %d/%d, want %d/%d", claims.Iat, claims.Exp, testNow.Unix(), testNow.Unix()+86400)
	}
	header, payload, _ := tokenParts(t, observed.header.Get(DelegationHeader))
	if header.Alg != "HS256" || header.Typ != DelegationTokenType || header.V != 1 {
		t.Fatalf("unexpected delegation header: %+v", header)
	}
	if len(payload) != 7 {
		t.Fatalf("delegation payload has %d fields, want exactly 7: %v", len(payload), payload)
	}
	for key, want := range map[string]any{
		"v": float64(1), "aud": DelegationAudience, "sub": "alice", "sid": "login-session-1",
		"scope": DelegationScope, "iat": float64(testNow.Unix()), "exp": float64(testNow.Unix() + 86400),
	} {
		if payload[key] != want {
			t.Errorf("delegation payload[%q] = %v, want %v", key, payload[key], want)
		}
	}

	// Node status, content type and body are preserved; internal response
	// headers (Set-Cookie, Location) are not exposed.
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201", rec.Code)
	}
	if got := rec.Body.String(); got != `{"id":"msg_1","ok":true}` {
		t.Fatalf("response body = %q", got)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Errorf("response Content-Type = %q", got)
	}
	if got := rec.Header().Get("X-Node-Trace"); got != "trace-1" {
		t.Errorf("end-to-end node response header was not preserved: %q", got)
	}
	if got := rec.Header().Get("Set-Cookie"); got != "" {
		t.Errorf("node Set-Cookie leaked to public response: %q", got)
	}
	if got := rec.Header().Get("Location"); got != "" {
		t.Errorf("private node Location leaked to public response: %q", got)
	}
	if got := rec.Header().Get(DelegationHeader); got != "" {
		t.Errorf("node internal delegation response header leaked to public response: %q", got)
	}
	if got := rec.Header().Get(RequestIDHeader); got != "req-fixed-1" {
		t.Errorf("response request id = %q, want req-fixed-1 (node internal id must not override)", got)
	}
}

func TestGateway_DelegationTTLIsConfigurable(t *testing.T) {
	var (
		mu  sync.Mutex
		got recordedHTTPRequest
	)
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = recordedHTTPRequest{method: r.Method, path: r.URL.Path, rawQuery: r.URL.RawQuery, header: r.Header.Clone(), body: readAllBody(r)}
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer node.Close()

	gw := newTestGateway(t, gatewayTestOptions{
		nodeURL:       node.URL,
		delegationTTL: 90 * time.Second,
		requestID:     func() (string, error) { return "req-ttl", nil },
	})
	rec := doGateway(gw, httptest.NewRequest(http.MethodGet, "/agent/runs/run_1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	mu.Lock()
	observed := got
	mu.Unlock()
	claims, err := agentgateway.VerifyDelegation(observed.header.Get(DelegationHeader), []byte(testDelegationKey), testNow, DefaultClockSkew)
	if err != nil {
		t.Fatalf("verify delegation: %v", err)
	}
	if claims.Exp-claims.Iat != 90 {
		t.Fatalf("delegation lifetime = %ds, want 90s", claims.Exp-claims.Iat)
	}
	if _, err := nodeCheckTrustedRequest(observed, []byte(testDelegationKey), testNow, DefaultClockSkew); err != nil {
		t.Fatalf("node contract check: %v", err)
	}
}

func TestGateway_RejectsUnauthenticatedCallers(t *testing.T) {
	var calls atomic.Int32
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer node.Close()

	cases := []struct {
		name    string
		resolve func(*http.Request) (identityapi.Principal, error)
	}{
		{"resolver error", func(*http.Request) (identityapi.Principal, error) {
			return identityapi.Principal{}, errors.New("no session")
		}},
		{"empty user id", func(*http.Request) (identityapi.Principal, error) {
			return identityapi.Principal{UserID: "   ", SessionID: "login-session-1"}, nil
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gw := newTestGateway(t, gatewayTestOptions{nodeURL: node.URL, resolve: tc.resolve})
			requests := []*http.Request{
				httptest.NewRequest(http.MethodGet, "/agent/runs/run_1", nil),
				httptest.NewRequest(http.MethodPost, "/agent/approvals/appr_1/decide", strings.NewReader(`{"decision":"approve","idempotency_key":"k"}`)),
			}
			for _, req := range requests {
				rec := doGateway(gw, req)
				if rec.Code != http.StatusUnauthorized {
					t.Errorf("%s %s: status = %d, want 401", req.Method, req.URL.Path, rec.Code)
				}
				if reason := publicErrorReason(t, rec.Body.Bytes()); reason != "unauthenticated" {
					t.Errorf("%s %s: error = %q, want unauthenticated", req.Method, req.URL.Path, reason)
				}
				if got := rec.Header().Get("Content-Type"); got != "application/json" {
					t.Errorf("Content-Type = %q, want application/json", got)
				}
			}
		})
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("node received %d requests despite failed authentication", got)
	}
}

// failingRoundTripper simulates a Node worker that cannot be reached before
// any response headers arrive.
type failingRoundTripper struct{ err error }

func (f failingRoundTripper) RoundTrip(*http.Request) (*http.Response, error) { return nil, f.err }

func TestGateway_NodeUnavailableReturnsServiceUnavailable(t *testing.T) {
	gw := newTestGateway(t, gatewayTestOptions{
		nodeURL:    "http://node.internal:4310",
		httpClient: &http.Client{Transport: failingRoundTripper{err: errors.New("dial tcp: connection refused")}},
		requestID:  func() (string, error) { return "req-503", nil },
	})
	rec := doGateway(gw, httptest.NewRequest(http.MethodGet, "/agent/runs/run_1", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
	if reason := publicErrorReason(t, rec.Body.Bytes()); reason != "agent_unavailable" {
		t.Fatalf("error = %q, want agent_unavailable", reason)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q", got)
	}
	if got := rec.Header().Get(RequestIDHeader); got != "req-503" {
		t.Errorf("request id header = %q, want req-503", got)
	}
}

func TestGateway_NodeDownAlsoFailsApprovalDecideWith503(t *testing.T) {
	gw := newTestGateway(t, gatewayTestOptions{
		nodeURL:    "http://node.internal:4310",
		httpClient: &http.Client{Transport: failingRoundTripper{err: errors.New("connection refused")}},
		requestID:  func() (string, error) { return "req-503-decide", nil },
	})
	req := httptest.NewRequest(http.MethodPost, "/agent/approvals/appr_1/decide", strings.NewReader(`{"decision":"approve","idempotency_key":"idem-1"}`))
	rec := doGateway(gw, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
	if reason := publicErrorReason(t, rec.Body.Bytes()); reason != "agent_unavailable" {
		t.Fatalf("error = %q, want agent_unavailable", reason)
	}
}

func TestGateway_PreservesNodeErrorStatusAndBody(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
	}{
		{"not found", http.StatusNotFound, `{"error":"not_found"}`},
		{"method not allowed", http.StatusMethodNotAllowed, `{"error":"not_found"}`},
		{"conflict", http.StatusConflict, `{"error":"approval_decision_failed"}`},
		{"bad request", http.StatusBadRequest, `{"error":"invalid_json"}`},
		{"unprocessable", http.StatusUnprocessableEntity, `{"error":"send_failed"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("X-Node-Error", "1")
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer node.Close()
			gw := newTestGateway(t, gatewayTestOptions{nodeURL: node.URL})
			rec := doGateway(gw, httptest.NewRequest(http.MethodDelete, "/agent/sessions/sess_1", nil))
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d", rec.Code, tc.status)
			}
			if got := strings.TrimSpace(rec.Body.String()); got != tc.body {
				t.Fatalf("body = %q, want %q", got, tc.body)
			}
			if got := rec.Header().Get("Content-Type"); got != "application/json" {
				t.Errorf("Content-Type = %q", got)
			}
			if got := rec.Header().Get("X-Node-Error"); got != "1" {
				t.Errorf("X-Node-Error = %q", got)
			}
		})
	}
}

func TestGateway_RejectsTraversalPathsWithoutCallingNode(t *testing.T) {
	var calls atomic.Int32
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer node.Close()
	gw := newTestGateway(t, gatewayTestOptions{nodeURL: node.URL})

	targets := []string{
		"/agent/../internal/agent/approvals/appr_1",
		"/agent/%2e%2e/internal/agent/approvals/appr_1",
		"/agent/%252e%252e/internal/agent/approvals/appr_1",
		"/agent/approvals/..%2f..%2finternal/agent/approvals/appr_1/decide",
		"/agent/approvals/../decide",
		"/internal/platform/agent/v1/owner/check",
	}
	for _, target := range targets {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		rec := doGateway(gw, req)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: status = %d, want 404", target, rec.Code)
		}
		if reason := publicErrorReason(t, rec.Body.Bytes()); reason != "not_found" {
			t.Errorf("%s: error = %q, want not_found", target, reason)
		}
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("node received %d requests for unsafe paths", got)
	}
}

func TestGateway_StreamsSSEChunkByChunk(t *testing.T) {
	const firstChunk = "event: snapshot\ndata: {\"run\":{\"id\":\"run_1\"}}\n\n"
	const secondChunk = "event: terminal\ndata: {\"status\":\"completed\"}\n\n"
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseUpstream := func() { releaseOnce.Do(func() { close(release) }) }
	upstreamSeen := make(chan recordedHTTPRequest, 1)
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamSeen <- recordedHTTPRequest{
			method: r.Method, path: r.URL.Path, rawQuery: r.URL.RawQuery,
			header: r.Header.Clone(), body: readAllBody(r),
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Accel-Buffering", "no")
		w.WriteHeader(http.StatusOK)
		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Errorf("node test ResponseWriter is not a Flusher")
			return
		}
		_, _ = io.WriteString(w, firstChunk)
		flusher.Flush()
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		_, _ = io.WriteString(w, secondChunk)
		flusher.Flush()
	}))
	defer func() {
		releaseUpstream()
		node.Close()
	}()

	gw := newTestGateway(t, gatewayTestOptions{
		nodeURL:   node.URL,
		requestID: func() (string, error) { return "req-sse", nil },
	})
	server := httptest.NewUnstartedServer(gw)
	server.Config.WriteTimeout = 200 * time.Millisecond
	server.Start()
	defer server.Close()

	req, err := http.NewRequest(http.MethodGet, server.URL+"/agent/runs/run_1/events?after=7", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer client-session-token")
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Last-Event-ID", "7")
	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatalf("open SSE through gateway: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("SSE status = %d, want 200", resp.StatusCode)
	}
	if got := resp.Header.Get("Content-Type"); got != "text/event-stream" {
		t.Fatalf("SSE Content-Type = %q, want text/event-stream", got)
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-cache" {
		t.Errorf("SSE Cache-Control = %q, want no-cache", got)
	}
	if got := resp.Header.Get("X-Accel-Buffering"); got != "no" {
		t.Errorf("SSE X-Accel-Buffering = %q, want no", got)
	}

	// The first event must be readable while Node is still holding the second
	// one, proving the gateway flushes each read instead of buffering the body.
	first := make([]byte, len(firstChunk))
	firstDone := make(chan error, 1)
	go func() {
		_, err := io.ReadFull(resp.Body, first)
		firstDone <- err
	}()
	select {
	case err := <-firstDone:
		if err != nil {
			t.Fatalf("read first SSE chunk: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("first SSE chunk was buffered; it did not arrive before the upstream finished")
	}
	if string(first) != firstChunk {
		t.Fatalf("first SSE chunk = %q, want %q", first, firstChunk)
	}
	time.Sleep(2 * server.Config.WriteTimeout)

	select {
	case upstream := <-upstreamSeen:
		if upstream.method != http.MethodGet || upstream.path != "/agent/runs/run_1/events" || upstream.rawQuery != "after=7" {
			t.Fatalf("upstream target = %s %s?%s", upstream.method, upstream.path, upstream.rawQuery)
		}
		if upstream.header.Get("Last-Event-ID") != "7" {
			t.Errorf("upstream Last-Event-ID = %q, want 7", upstream.header.Get("Last-Event-ID"))
		}
		if upstream.header.Get("Accept") != "text/event-stream" {
			t.Errorf("upstream Accept = %q", upstream.header.Get("Accept"))
		}
		if _, err := nodeCheckTrustedRequest(upstream, []byte(testDelegationKey), testNow, DefaultClockSkew); err != nil {
			t.Errorf("node contract check rejected SSE request: %v", err)
		}
	default:
		t.Fatal("node did not receive the SSE request")
	}

	releaseUpstream()
	restDone := make(chan struct {
		body []byte
		err  error
	}, 1)
	go func() {
		body, err := io.ReadAll(resp.Body)
		restDone <- struct {
			body []byte
			err  error
		}{body: body, err: err}
	}()
	select {
	case result := <-restDone:
		if result.err != nil {
			t.Fatalf("read terminal SSE chunk: %v", result.err)
		}
		if string(result.body) != secondChunk {
			t.Fatalf("terminal SSE chunk = %q, want %q", result.body, secondChunk)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("terminal SSE chunk did not arrive after upstream was released")
	}
}

func TestGateway_CancelsUpstreamOnClientDisconnect(t *testing.T) {
	const firstChunk = "event: snapshot\ndata: {}\n\n"
	cancelObserved := make(chan struct{}, 1)
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Errorf("node test ResponseWriter is not a Flusher")
			return
		}
		_, _ = io.WriteString(w, firstChunk)
		flusher.Flush()
		select {
		case <-r.Context().Done():
			select {
			case cancelObserved <- struct{}{}:
			default:
			}
		case <-time.After(8 * time.Second):
		}
	}))
	defer node.Close()
	gw := newTestGateway(t, gatewayTestOptions{nodeURL: node.URL})
	server := httptest.NewServer(gw)
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/agent/runs/run_1/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer client-session-token")
	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatalf("open SSE through gateway: %v", err)
	}
	defer resp.Body.Close()
	buf := make([]byte, len(firstChunk))
	if _, err := io.ReadFull(resp.Body, buf); err != nil {
		_ = resp.Body.Close()
		t.Fatalf("read first SSE chunk: %v", err)
	}
	if string(buf) != firstChunk {
		_ = resp.Body.Close()
		t.Fatalf("first SSE chunk = %q, want %q", buf, firstChunk)
	}
	// Disconnecting the public caller must cancel the upstream Node request.
	cancel()
	_ = resp.Body.Close()
	select {
	case <-cancelObserved:
	case <-time.After(5 * time.Second):
		t.Fatal("node upstream request was not canceled after the client disconnected")
	}
}
