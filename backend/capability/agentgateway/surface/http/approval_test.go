package http

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/agentgateway"
)

const (
	approveBody = `{"decision":"approve","idempotency_key":"idem-1"}`
	denyBody    = `{"decision":"deny","idempotency_key":"idem-1"}`
	decideURL   = "/agent/approvals/appr_1/decide"
)

// approvalNodeFake serves the two Node endpoints the approval flow uses:
// GET /internal/agent/approvals/{id} and POST /agent/approvals/{id}/decide.
type approvalNodeFake struct {
	mu                  sync.Mutex
	approvalBody        []byte
	introspectionStatus int
	decideStatus        int
	decideBody          string
	introspections      []recordedHTTPRequest
	decides             []recordedHTTPRequest
	server              *httptest.Server
}

func newApprovalNodeFake(t *testing.T) *approvalNodeFake {
	t.Helper()
	n := &approvalNodeFake{
		decideStatus: http.StatusOK,
		decideBody:   `{"id":"appr_1","status":"approved"}`,
	}
	n.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := readAllBody(r)
		rec := recordedHTTPRequest{
			method: r.Method, path: r.URL.Path, rawQuery: r.URL.RawQuery,
			header: r.Header.Clone(), body: body,
		}
		n.mu.Lock()
		switch {
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/internal/agent/approvals/"):
			n.introspections = append(n.introspections, rec)
			status := n.introspectionStatus
			if status == 0 {
				status = http.StatusOK
			}
			approvalBody := append([]byte(nil), n.approvalBody...)
			n.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = w.Write(approvalBody)
			return
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/agent/approvals/") && strings.HasSuffix(r.URL.Path, "/decide"):
			n.decides = append(n.decides, rec)
			status := n.decideStatus
			if status == 0 {
				status = http.StatusOK
			}
			decideBody := n.decideBody
			n.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = io.WriteString(w, decideBody)
			return
		default:
			n.mu.Unlock()
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(n.server.Close)
	return n
}

func (n *approvalNodeFake) url() string { return n.server.URL }

func (n *approvalNodeFake) setApproval(t *testing.T, binding map[string]any) {
	t.Helper()
	data, err := json.Marshal(binding)
	if err != nil {
		t.Fatalf("marshal approval binding: %v", err)
	}
	n.mu.Lock()
	n.approvalBody = data
	n.mu.Unlock()
}

func (n *approvalNodeFake) setIntrospectionStatus(status int, body []byte) {
	n.mu.Lock()
	n.introspectionStatus = status
	n.approvalBody = append([]byte(nil), body...)
	n.mu.Unlock()
}

func (n *approvalNodeFake) setDecide(status int, body string) {
	n.mu.Lock()
	n.decideStatus = status
	n.decideBody = body
	n.mu.Unlock()
}

func (n *approvalNodeFake) introspectionRequests() []recordedHTTPRequest {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]recordedHTTPRequest(nil), n.introspections...)
}

func (n *approvalNodeFake) decideRequests() []recordedHTTPRequest {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]recordedHTTPRequest(nil), n.decides...)
}

// approvalBindingMap builds the B02 section 4 introspection payload. Tests
// mutate the returned map for negative cases.
func approvalBindingMap(owner, id string, expires time.Time) map[string]any {
	return map[string]any{
		"id":                 id,
		"owner_user_id":      owner,
		"run_id":             "run_1",
		"operation_id":       "op_1",
		"target":             map[string]any{"type": "asset", "id": "asset_1"},
		"definition_id":      "critique.agent",
		"definition_version": 2,
		"tool_name":          "critique.review.cancel",
		"tool_version":       1,
		"call_digest":        "digest-abc",
		"status":             "pending",
		"expires_at":         expires.UTC().Format(time.RFC3339Nano),
		"summary":            "Cancel review",
	}
}

func postDecide(t *testing.T, gw *Handler, target, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	return doGateway(gw, req)
}

func TestApprovalDecide_ApproveSignsBoundCredentialAndForwardsUnchanged(t *testing.T) {
	node := newApprovalNodeFake(t)
	expiry := testNow.Add(10 * time.Minute)
	node.setApproval(t, approvalBindingMap("alice", "appr_1", expiry))
	node.setDecide(http.StatusOK, `{"id":"appr_1","run_id":"run_1","status":"approved"}`)
	gw := newTestGateway(t, gatewayTestOptions{
		nodeURL:   node.url(),
		requestID: func() (string, error) { return "req-approval-1", nil },
	})

	rec := postDecide(t, gw, decideURL+"?trace=1", approveBody, map[string]string{
		"Authorization":          "Bearer client-session-token",
		"Cookie":                 "bashart_session=client-cookie",
		"Idempotency-Key":        "idem-1",
		ApprovalCredentialHeader: "forged-client-credential",
		UserIDHeader:             "mallory",
	})

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
	}
	if got := rec.Body.String(); got != `{"id":"appr_1","run_id":"run_1","status":"approved"}` {
		t.Fatalf("response body = %q, want the Node body unchanged", got)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("response Content-Type = %q", got)
	}
	if got := rec.Header().Get(RequestIDHeader); got != "req-approval-1" {
		t.Errorf("response request id = %q", got)
	}

	introspections := node.introspectionRequests()
	decides := node.decideRequests()
	if len(introspections) != 1 || len(decides) != 1 {
		t.Fatalf("introspection calls = %d, decide calls = %d, want 1 and 1", len(introspections), len(decides))
	}
	intro := introspections[0]
	decide := decides[0]

	// Binding read: private GET with the same delegation and no approval
	// credential, no browser credentials.
	if intro.method != http.MethodGet || intro.path != "/internal/agent/approvals/appr_1" || intro.rawQuery != "" {
		t.Fatalf("introspection target = %s %s?%s", intro.method, intro.path, intro.rawQuery)
	}
	if intro.header.Get(ContractVersionHeader) != ContractVersion ||
		intro.header.Get(UserIDHeader) != "alice" ||
		intro.header.Get(SessionIDHeader) != "login-session-1" ||
		intro.header.Get(RequestIDHeader) != "req-approval-1" {
		t.Errorf("introspection trust headers = %v", intro.header)
	}
	if values := intro.header.Values(ApprovalCredentialHeader); len(values) != 0 {
		t.Errorf("introspection carried an approval credential: %q", values)
	}
	if intro.header.Get("Authorization") != "" || intro.header.Get("Cookie") != "" {
		t.Errorf("browser credentials leaked on introspection")
	}
	introClaims, err := nodeCheckTrustedRequest(intro, []byte(testDelegationKey), testNow, DefaultClockSkew)
	if err != nil {
		t.Fatalf("node contract check rejected introspection: %v", err)
	}
	if introClaims.Sub != "alice" {
		t.Fatalf("introspection delegation subject = %q, want alice", introClaims.Sub)
	}

	// Decision forward: same path/query/body, same delegation and request ID,
	// plus the gateway-minted credential.
	if decide.method != http.MethodPost || decide.path != "/agent/approvals/appr_1/decide" || decide.rawQuery != "trace=1" {
		t.Fatalf("decide target = %s %s?%s", decide.method, decide.path, decide.rawQuery)
	}
	if string(decide.body) != approveBody {
		t.Fatalf("decide body = %q, want public body unchanged %q", decide.body, approveBody)
	}
	if got := decide.header.Get(DelegationHeader); got != intro.header.Get(DelegationHeader) || got == "" {
		t.Errorf("decide must reuse the introspection delegation (got %q)", got)
	}
	if got := decide.header.Get(RequestIDHeader); got != "req-approval-1" {
		t.Errorf("decide request id = %q, want req-approval-1", got)
	}
	if got := decide.header.Get(UserIDHeader); got != "alice" {
		t.Errorf("decide user header = %q, want alice", got)
	}
	if got := decide.header.Get("Idempotency-Key"); got != "idem-1" {
		t.Errorf("decide Idempotency-Key = %q", got)
	}
	if decide.header.Get("Authorization") != "" || decide.header.Get("Cookie") != "" {
		t.Errorf("browser credentials leaked on decide")
	}
	if _, err := nodeCheckTrustedRequest(decide, []byte(testDelegationKey), testNow, DefaultClockSkew); err != nil {
		t.Fatalf("node contract check rejected decide forward: %v", err)
	}

	credentials := decide.header.Values(ApprovalCredentialHeader)
	if len(credentials) != 1 {
		t.Fatalf("decide approval credential values = %q, want exactly one gateway-signed credential", credentials)
	}
	credential := credentials[0]
	if credential == "forged-client-credential" || credential == "" {
		t.Fatalf("decide did not receive a freshly signed credential: %q", credential)
	}
	header, payload, _ := tokenParts(t, credential)
	if header.Alg != "HS256" || header.Typ != ApprovalTokenType || header.V != 1 {
		t.Fatalf("approval credential header = %+v", header)
	}
	verified, err := agentgateway.VerifyApproval(credential, []byte(testApprovalKey), testNow, DefaultClockSkew)
	if err != nil {
		t.Fatalf("gateway-signed approval credential is not verifiable: %v", err)
	}
	want := ApprovalClaims{
		V: 1, Aud: ApprovalAudience, ApprovalID: "appr_1", OwnerUserID: "alice",
		RunID: "run_1", OperationID: "op_1",
		Target:       ApprovalTarget{Type: "asset", ID: "asset_1"},
		DefinitionID: "critique.agent", DefinitionVersion: 2,
		ToolName: "critique.review.cancel", ToolVersion: 1,
		CallDigest: "digest-abc",
		Iat:        testNow.Unix(), Exp: expiry.Unix(),
	}
	if verified != want {
		t.Fatalf("approval credential claims = %+v, want %+v", verified, want)
	}
	if verified.Exp > expiry.Unix() {
		t.Fatalf("credential exp %d exceeds approval expiry %d", verified.Exp, expiry.Unix())
	}
	if len(payload) != 14 {
		t.Fatalf("approval payload fields = %d, want 14: %v", len(payload), payload)
	}
	if payload["approval_id"] != "appr_1" || payload["owner_user_id"] != "alice" || payload["run_id"] != "run_1" ||
		payload["operation_id"] != "op_1" || payload["definition_id"] != "critique.agent" ||
		payload["tool_name"] != "critique.review.cancel" || payload["call_digest"] != "digest-abc" {
		t.Fatalf("approval payload bindings = %v", payload)
	}
}

func TestApprovalDecide_ApproveCredentialExpiryIsCappedByApprovalOrMaxTTL(t *testing.T) {
	cases := []struct {
		name        string
		approvalTTL time.Duration
		expiry      time.Time
		wantExp     int64
	}{
		{
			name:        "approval expiry shorter than max TTL",
			approvalTTL: 30 * time.Minute,
			expiry:      testNow.Add(5 * time.Minute),
			wantExp:     testNow.Add(5 * time.Minute).Unix(),
		},
		{
			name:        "max TTL shorter than approval expiry",
			approvalTTL: 30 * time.Minute,
			expiry:      testNow.Add(2 * time.Hour),
			wantExp:     testNow.Add(30 * time.Minute).Unix(),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			node := newApprovalNodeFake(t)
			node.setApproval(t, approvalBindingMap("alice", "appr_1", tc.expiry))
			gw := newTestGateway(t, gatewayTestOptions{
				nodeURL:     node.url(),
				approvalTTL: tc.approvalTTL,
				requestID:   func() (string, error) { return "req-cap", nil },
			})
			rec := postDecide(t, gw, decideURL, approveBody, nil)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
			}
			decides := node.decideRequests()
			if len(decides) != 1 {
				t.Fatalf("decide calls = %d, want 1", len(decides))
			}
			credential := decides[0].header.Get(ApprovalCredentialHeader)
			verified, err := agentgateway.VerifyApproval(credential, []byte(testApprovalKey), testNow, DefaultClockSkew)
			if err != nil {
				t.Fatalf("verify approval credential: %v", err)
			}
			if verified.Exp != tc.wantExp {
				t.Fatalf("credential exp = %d, want %d", verified.Exp, tc.wantExp)
			}
			if verified.Exp > tc.expiry.Unix() {
				t.Fatalf("credential exp %d exceeds approval expiry %d", verified.Exp, tc.expiry.Unix())
			}
			if verified.Exp > testNow.Add(tc.approvalTTL).Unix() {
				t.Fatalf("credential exp %d exceeds now+ApprovalTTL %d", verified.Exp, testNow.Add(tc.approvalTTL).Unix())
			}
		})
	}
}

func TestApprovalDecide_DenyForwardsWithoutCredential(t *testing.T) {
	node := newApprovalNodeFake(t)
	node.setApproval(t, approvalBindingMap("alice", "appr_1", testNow.Add(10*time.Minute)))
	node.setDecide(http.StatusOK, `{"id":"appr_1","status":"denied"}`)
	gw := newTestGateway(t, gatewayTestOptions{
		nodeURL:   node.url(),
		requestID: func() (string, error) { return "req-deny", nil },
	})
	rec := postDecide(t, gw, decideURL, denyBody, map[string]string{
		ApprovalCredentialHeader: "forged-client-credential",
		"Authorization":          "Bearer client-session-token",
		"Cookie":                 "bashart_session=client-cookie",
		"Idempotency-Key":        "idem-1",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
	}
	if got := rec.Body.String(); got != `{"id":"appr_1","status":"denied"}` {
		t.Fatalf("response body = %q", got)
	}
	introspections := node.introspectionRequests()
	decides := node.decideRequests()
	if len(introspections) != 1 || len(decides) != 1 {
		t.Fatalf("introspection calls = %d, decide calls = %d, want 1 and 1", len(introspections), len(decides))
	}
	if values := introspections[0].header.Values(ApprovalCredentialHeader); len(values) != 0 {
		t.Errorf("introspection carried an approval credential: %q", values)
	}
	decide := decides[0]
	if string(decide.body) != denyBody {
		t.Fatalf("decide body = %q, want %q", decide.body, denyBody)
	}
	if _, err := nodeCheckTrustedRequest(decide, []byte(testDelegationKey), testNow, DefaultClockSkew); err != nil {
		t.Fatalf("node contract check rejected deny forward: %v", err)
	}
	if values := decide.header.Values(ApprovalCredentialHeader); len(values) != 0 {
		t.Fatalf("deny forwarded an approval credential: %q (client forged value must be stripped)", values)
	}
}

func TestApprovalDecide_CrossOwnerIsLegacyNotFoundWithoutForwarding(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
	}{
		{"approve", approveBody},
		{"deny", denyBody},
	} {
		t.Run(tc.name, func(t *testing.T) {
			node := newApprovalNodeFake(t)
			node.setApproval(t, approvalBindingMap("bob", "appr_1", testNow.Add(10*time.Minute)))
			gw := newTestGateway(t, gatewayTestOptions{
				nodeURL:   node.url(),
				requestID: func() (string, error) { return "req-cross-owner", nil },
			})
			rec := postDecide(t, gw, decideURL, tc.body, map[string]string{
				ApprovalCredentialHeader: "forged-client-credential",
			})
			if rec.Code != http.StatusNotFound {
				t.Fatalf("status = %d, want 404", rec.Code)
			}
			if reason := publicErrorReason(t, rec.Body.Bytes()); reason != "approval_decision_failed" {
				t.Fatalf("error = %q, want approval_decision_failed (legacy not-found shape)", reason)
			}
			if len(node.decideRequests()) != 0 {
				t.Fatal("a cross-owner decision was forwarded to Node")
			}
			introspections := node.introspectionRequests()
			if len(introspections) != 1 {
				t.Fatalf("introspection calls = %d, want 1", len(introspections))
			}
			claims, err := agentgateway.VerifyDelegation(introspections[0].header.Get(DelegationHeader), []byte(testDelegationKey), testNow, DefaultClockSkew)
			if err != nil || claims.Sub != "alice" {
				t.Fatalf("introspection delegation = %+v, err=%v; want caller alice", claims, err)
			}
		})
	}
}

func TestApprovalDecide_ReplayAndConflictForwardWithoutCredential(t *testing.T) {
	cases := []struct {
		name         string
		status       string
		decisionBody string
		decideStatus int
		decideBody   string
	}{
		{
			name: "approve replay already approved", status: "approved", decisionBody: approveBody,
			decideStatus: http.StatusOK, decideBody: `{"id":"appr_1","status":"approved"}`,
		},
		{
			name: "approve replay already denied conflicts", status: "denied", decisionBody: approveBody,
			decideStatus: http.StatusConflict, decideBody: `{"error":"approval_decision_failed"}`,
		},
		{
			name: "deny replay already approved conflicts", status: "approved", decisionBody: denyBody,
			decideStatus: http.StatusConflict, decideBody: `{"error":"approval_decision_failed"}`,
		},
		{
			name: "deny replay already denied", status: "denied", decisionBody: denyBody,
			decideStatus: http.StatusOK, decideBody: `{"id":"appr_1","status":"denied"}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			node := newApprovalNodeFake(t)
			binding := approvalBindingMap("alice", "appr_1", testNow.Add(10*time.Minute))
			binding["status"] = tc.status
			node.setApproval(t, binding)
			node.setDecide(tc.decideStatus, tc.decideBody)
			gw := newTestGateway(t, gatewayTestOptions{
				nodeURL:   node.url(),
				requestID: func() (string, error) { return "req-replay", nil },
			})
			rec := postDecide(t, gw, decideURL, tc.decisionBody, map[string]string{
				ApprovalCredentialHeader: "forged-client-credential",
			})
			if rec.Code != tc.decideStatus {
				t.Fatalf("status = %d, want %d; body = %s", rec.Code, tc.decideStatus, rec.Body.String())
			}
			if strings.TrimSpace(rec.Body.String()) != tc.decideBody {
				t.Fatalf("response body = %q, want Node body %q", rec.Body.String(), tc.decideBody)
			}
			decides := node.decideRequests()
			if len(decides) != 1 {
				t.Fatalf("decide calls = %d, want 1 (Node owns replay/conflict)", len(decides))
			}
			if values := decides[0].header.Values(ApprovalCredentialHeader); len(values) != 0 {
				t.Fatalf("replay/conflict forwarded an approval credential: %q", values)
			}
		})
	}
}

func TestApprovalDecide_StaleOrIncompletePendingNeverGetsCredential(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(binding map[string]any)
	}{
		{
			name: "approval expired one second ago",
			mutate: func(binding map[string]any) {
				binding["expires_at"] = testNow.Add(-time.Second).UTC().Format(time.RFC3339Nano)
			},
		},
		{
			name: "approval expires exactly now",
			mutate: func(binding map[string]any) {
				binding["expires_at"] = testNow.UTC().Format(time.RFC3339Nano)
			},
		},
		{
			name: "status already expired",
			mutate: func(binding map[string]any) {
				binding["status"] = "expired"
			},
		},
		{
			name: "missing call digest",
			mutate: func(binding map[string]any) {
				delete(binding, "call_digest")
			},
		},
		{
			name: "zero definition version",
			mutate: func(binding map[string]any) {
				binding["definition_version"] = 0
			},
		},
		{
			name: "missing target",
			mutate: func(binding map[string]any) {
				delete(binding, "target")
			},
		},
		{
			name: "empty tool name",
			mutate: func(binding map[string]any) {
				binding["tool_name"] = ""
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			node := newApprovalNodeFake(t)
			binding := approvalBindingMap("alice", "appr_1", testNow.Add(10*time.Minute))
			tc.mutate(binding)
			node.setApproval(t, binding)
			gw := newTestGateway(t, gatewayTestOptions{
				nodeURL:   node.url(),
				requestID: func() (string, error) { return "req-stale", nil },
			})
			rec := postDecide(t, gw, decideURL, approveBody, map[string]string{
				ApprovalCredentialHeader: "forged-client-credential",
			})
			if rec.Code != http.StatusConflict {
				t.Fatalf("status = %d, want 409; body = %s", rec.Code, rec.Body.String())
			}
			if reason := publicErrorReason(t, rec.Body.Bytes()); reason != "approval_decision_failed" {
				t.Fatalf("error = %q, want approval_decision_failed", reason)
			}
			if len(node.decideRequests()) != 0 {
				t.Fatal("a stale/incomplete approval was forwarded to Node as an approve decision")
			}
			introspections := node.introspectionRequests()
			if len(introspections) != 1 {
				t.Fatalf("introspection calls = %d, want 1", len(introspections))
			}
			if values := introspections[0].header.Values(ApprovalCredentialHeader); len(values) != 0 {
				t.Errorf("introspection carried an approval credential: %q", values)
			}
		})
	}
}

func TestApprovalDecide_IntrospectionFailureMapping(t *testing.T) {
	cases := []struct {
		name       string
		configure  func(n *approvalNodeFake)
		wantStatus int
		wantReason string
	}{
		{
			name: "node says approval not found",
			configure: func(n *approvalNodeFake) {
				n.setIntrospectionStatus(http.StatusNotFound, []byte(`{"error":{"code":"not_found"}}`))
			},
			wantStatus: http.StatusNotFound, wantReason: "approval_decision_failed",
		},
		{
			name: "node says approval conflict",
			configure: func(n *approvalNodeFake) {
				n.setIntrospectionStatus(http.StatusConflict, []byte(`{"error":{"code":"conflict"}}`))
			},
			wantStatus: http.StatusConflict, wantReason: "approval_decision_failed",
		},
		{
			name: "node unavailable",
			configure: func(n *approvalNodeFake) {
				n.setIntrospectionStatus(http.StatusServiceUnavailable, []byte(`{"error":{"code":"unavailable"}}`))
			},
			wantStatus: http.StatusServiceUnavailable, wantReason: "agent_unavailable",
		},
		{
			name: "node rejects gateway auth",
			configure: func(n *approvalNodeFake) {
				n.setIntrospectionStatus(http.StatusUnauthorized, []byte(`{"error":{"code":"unauthorized"}}`))
			},
			wantStatus: http.StatusServiceUnavailable, wantReason: "agent_unavailable",
		},
		{
			name: "node rejects contract version",
			configure: func(n *approvalNodeFake) {
				n.setIntrospectionStatus(http.StatusUpgradeRequired, []byte(`{"error":{"code":"contract_version_unsupported"}}`))
			},
			wantStatus: http.StatusServiceUnavailable, wantReason: "agent_unavailable",
		},
		{
			name: "node returns malformed binding json",
			configure: func(n *approvalNodeFake) {
				n.setIntrospectionStatus(http.StatusOK, []byte(`{not-json`))
			},
			wantStatus: http.StatusServiceUnavailable, wantReason: "agent_unavailable",
		},
		{
			name: "node returns a different approval id",
			configure: func(n *approvalNodeFake) {
				n.setIntrospectionStatus(http.StatusOK, nil)
				n.setApproval(t, approvalBindingMap("alice", "appr_other", testNow.Add(10*time.Minute)))
			},
			wantStatus: http.StatusServiceUnavailable, wantReason: "agent_unavailable",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			node := newApprovalNodeFake(t)
			if tc.configure != nil {
				tc.configure(node)
			}
			gw := newTestGateway(t, gatewayTestOptions{
				nodeURL:   node.url(),
				requestID: func() (string, error) { return "req-introspection-fail", nil },
			})
			rec := postDecide(t, gw, decideURL, approveBody, nil)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d; body = %s", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if reason := publicErrorReason(t, rec.Body.Bytes()); reason != tc.wantReason {
				t.Fatalf("error = %q, want %q", reason, tc.wantReason)
			}
			if got := rec.Header().Get("Content-Type"); got != "application/json" {
				t.Errorf("Content-Type = %q", got)
			}
			if len(node.decideRequests()) != 0 {
				t.Fatal("decision was forwarded even though binding introspection failed")
			}
		})
	}

	t.Run("introspection transport failure", func(t *testing.T) {
		gw := newTestGateway(t, gatewayTestOptions{
			nodeURL:    "http://node.internal:4310",
			httpClient: &http.Client{Transport: failingRoundTripper{err: errTestConnectionRefused}},
			requestID:  func() (string, error) { return "req-introspection-down", nil },
		})
		rec := postDecide(t, gw, decideURL, approveBody, map[string]string{
			ApprovalCredentialHeader: "forged-client-credential",
		})
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503; body = %s", rec.Code, rec.Body.String())
		}
		if reason := publicErrorReason(t, rec.Body.Bytes()); reason != "agent_unavailable" {
			t.Fatalf("error = %q, want agent_unavailable", reason)
		}
	})
}

func TestApprovalDecide_RejectsInvalidPublicBodyBeforeCallingNode(t *testing.T) {
	cases := []struct {
		name       string
		body       string
		headers    map[string]string
		wantReason string
	}{
		{name: "invalid json", body: `{`, wantReason: "invalid_json"},
		{name: "empty body", body: "", wantReason: "invalid_json"},
		{name: "unknown decision", body: `{"decision":"maybe","idempotency_key":"k"}`, wantReason: "invalid_decision"},
		{name: "missing idempotency key", body: `{"decision":"approve"}`, wantReason: "invalid_decision"},
		{name: "blank idempotency key", body: `{"decision":"approve","idempotency_key":"   "}`, wantReason: "invalid_decision"},
		{
			name:       "oversized body",
			body:       `{"decision":"approve","idempotency_key":"k","pad":"` + strings.Repeat("x", maxDecideBodyBytes) + `"}`,
			wantReason: "invalid_json",
		},
		{
			name:       "forged credential alone with missing decision",
			body:       `{}`,
			headers:    map[string]string{ApprovalCredentialHeader: "forged-client-credential"},
			wantReason: "invalid_decision",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			node := newApprovalNodeFake(t)
			node.setApproval(t, approvalBindingMap("alice", "appr_1", testNow.Add(10*time.Minute)))
			gw := newTestGateway(t, gatewayTestOptions{nodeURL: node.url()})
			rec := postDecide(t, gw, decideURL, tc.body, tc.headers)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400; body = %s", rec.Code, rec.Body.String())
			}
			if reason := publicErrorReason(t, rec.Body.Bytes()); reason != tc.wantReason {
				t.Fatalf("error = %q, want %q", reason, tc.wantReason)
			}
			if len(node.introspectionRequests()) != 0 || len(node.decideRequests()) != 0 {
				t.Fatal("an invalid public decide body reached Node")
			}
		})
	}
}

func TestApprovalDecide_AcceptsWrappedBindingObject(t *testing.T) {
	node := newApprovalNodeFake(t)
	expiry := testNow.Add(10 * time.Minute)
	wrapped, err := json.Marshal(map[string]any{"approval": approvalBindingMap("alice", "appr_1", expiry)})
	if err != nil {
		t.Fatalf("marshal wrapped binding: %v", err)
	}
	node.setIntrospectionStatus(http.StatusOK, wrapped)
	gw := newTestGateway(t, gatewayTestOptions{
		nodeURL:   node.url(),
		requestID: func() (string, error) { return "req-wrapped", nil },
	})
	rec := postDecide(t, gw, decideURL, approveBody, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
	}
	decides := node.decideRequests()
	if len(decides) != 1 {
		t.Fatalf("decide calls = %d, want 1", len(decides))
	}
	verified, err := agentgateway.VerifyApproval(decides[0].header.Get(ApprovalCredentialHeader), []byte(testApprovalKey), testNow, DefaultClockSkew)
	if err != nil {
		t.Fatalf("verify approval credential: %v", err)
	}
	if verified.ApprovalID != "appr_1" || verified.OwnerUserID != "alice" || verified.Exp != expiry.Unix() {
		t.Fatalf("verified wrapped-binding claims = %+v", verified)
	}
}

func TestApprovalDecide_IdempotencyKeyHeaderFallback(t *testing.T) {
	node := newApprovalNodeFake(t)
	node.setApproval(t, approvalBindingMap("alice", "appr_1", testNow.Add(10*time.Minute)))
	gw := newTestGateway(t, gatewayTestOptions{
		nodeURL:   node.url(),
		requestID: func() (string, error) { return "req-idem-header", nil },
	})
	body := `{"decision":"approve"}`
	rec := postDecide(t, gw, decideURL, body, map[string]string{"Idempotency-Key": "idem-from-header"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
	}
	decides := node.decideRequests()
	if len(decides) != 1 {
		t.Fatalf("decide calls = %d, want 1", len(decides))
	}
	if got := decides[0].header.Get("Idempotency-Key"); got != "idem-from-header" {
		t.Errorf("forwarded Idempotency-Key = %q", got)
	}
	if string(decides[0].body) != body {
		t.Errorf("forwarded body = %q, want %q", decides[0].body, body)
	}
	if decides[0].header.Get(ApprovalCredentialHeader) == "" {
		t.Error("eligible approve with header idempotency key did not receive a credential")
	}
}
