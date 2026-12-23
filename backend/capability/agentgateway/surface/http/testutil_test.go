package http

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/agentgateway"
	"bashart/backend/capability/agentgateway/api"
	"bashart/backend/capability/agentgateway/api/contracttest"
	identityapi "bashart/backend/capability/identity/api"
)

const (
	testPlatformToken = "platform-service-token"
	testDelegationKey = "delegation-signing-key-for-tests"
	testApprovalKey   = "approval-signing-key-for-tests"
)

// The frozen contract values these tests pin, aliased from the contract
// package so an assertion reads the same name the wire uses.
const (
	ContractVersion          = api.ContractVersion
	ContractVersionHeader    = api.ContractVersionHeader
	UserIDHeader             = api.UserIDHeader
	SessionIDHeader          = api.SessionIDHeader
	DelegationHeader         = api.DelegationHeader
	RequestIDHeader          = api.RequestIDHeader
	ApprovalCredentialHeader = api.ApprovalCredentialHeader
	OwnerCheckPath           = api.OwnerCheckPath
	PlatformBasePath         = api.PlatformBasePath
	DelegationAudience       = api.DelegationAudience
	ApprovalAudience         = api.ApprovalAudience
	DelegationTokenType      = api.DelegationTokenType
	ApprovalTokenType        = api.ApprovalTokenType
	DelegationScope          = api.DelegationScope
	DefaultDelegationTTL     = api.DefaultDelegationTTL
	DefaultApprovalTTL       = api.DefaultApprovalTTL
	DefaultClockSkew         = api.DefaultClockSkew
)

// The contract claim sets the tests pin, aliased from the contract package.
type (
	DelegationClaims = api.DelegationClaims
	ApprovalClaims   = api.ApprovalClaims
	ApprovalTarget   = api.ApprovalTarget
)

var testNow = time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

var errTestConnectionRefused = errors.New("dial tcp: connection refused")

// ownerPort is the narrow account port the surface's module needs. It is
// declared locally so the test never names the contract's declared port.
type ownerPort interface {
	TaskPrincipal(ctx context.Context, userID string) (identityapi.Principal, error)
}

type gatewayTestOptions struct {
	nodeURL       string
	now           func() time.Time
	resolve       func(*http.Request) (identityapi.Principal, error)
	owner         ownerPort
	httpClient    *http.Client
	delegationTTL time.Duration
	approvalTTL   time.Duration
	clockSkew     time.Duration
	requestID     func() (string, error)
	logf          func(string, ...any)
}

// newTestGateway builds the capability module and the HTTP surface over it,
// exactly the way assembly wires them.
func newTestGateway(t *testing.T, opts gatewayTestOptions) *Handler {
	t.Helper()
	if opts.now == nil {
		opts.now = func() time.Time { return testNow }
	}
	if opts.resolve == nil {
		opts.resolve = func(*http.Request) (identityapi.Principal, error) {
			return identityapi.Principal{UserID: "alice", SessionID: "login-session-1", Status: "active"}, nil
		}
	}
	if opts.owner == nil {
		opts.owner = &fakeOwnerIdentity{result: identityapi.Principal{UserID: "alice", Status: "active"}}
	}
	deps, _ := contracttest.NewDeps()
	deps.Config.NodeBaseURL = opts.nodeURL
	deps.Config.DelegationTTL = opts.delegationTTL
	deps.Config.ApprovalTTL = opts.approvalTTL
	deps.Config.ClockSkew = opts.clockSkew
	deps.Now = opts.now
	deps.OwnerIdentity = opts.owner
	module, err := agentgateway.New(deps)
	if err != nil {
		t.Fatalf("agentgateway.New: %v", err)
	}
	handler, err := New(Deps{
		Module:         module,
		HTTPClient:     opts.httpClient,
		ResolveRequest: opts.resolve,
		RequestID:      opts.requestID,
		Logf:           opts.logf,
	})
	if err != nil {
		t.Fatalf("http.New: %v", err)
	}
	return handler
}

// testDelegationToken signs a delegation with the test key.
func testDelegationToken(t *testing.T, subject, sessionID string, issued, expires time.Time) string {
	t.Helper()
	token, err := agentgateway.SignDelegation([]byte(testDelegationKey), api.DelegationClaims{
		Aud: api.DelegationAudience, Sub: subject, Sid: sessionID, Scope: api.DelegationScope,
		Iat: issued.Unix(), Exp: expires.Unix(),
	})
	if err != nil {
		t.Fatalf("sign delegation: %v", err)
	}
	return token
}

func doGateway(gw *Handler, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	gw.ServeHTTP(rec, req)
	return rec
}

// recordedHTTPRequest is a snapshot of what a fake Node handler observed.
type recordedHTTPRequest struct {
	method   string
	path     string
	rawQuery string
	header   http.Header
	body     []byte
}

type fakeOwnerIdentity struct {
	mu     sync.Mutex
	calls  []string
	result identityapi.Principal
	err    error
}

func (f *fakeOwnerIdentity) TaskPrincipal(_ context.Context, userID string) (identityapi.Principal, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, userID)
	if f.err != nil {
		return identityapi.Principal{}, f.err
	}
	principal := f.result
	if principal.UserID == "" {
		principal.UserID = userID
	}
	return principal, nil
}

func (f *fakeOwnerIdentity) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeOwnerIdentity) recordedCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func publicErrorReason(t *testing.T, body []byte) string {
	t.Helper()
	var out struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("decode public error %q: %v", body, err)
	}
	return out.Error
}

type platformErrorEnvelope struct {
	Error struct {
		Code      string `json:"code"`
		Message   string `json:"message"`
		Retryable bool   `json:"retryable"`
	} `json:"error"`
}

func decodePlatformError(t *testing.T, body []byte) platformErrorEnvelope {
	t.Helper()
	var out platformErrorEnvelope
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("decode platform error %q: %v", body, err)
	}
	if out.Error.Code == "" {
		t.Fatalf("platform error has no code: %s", body)
	}
	return out
}

// tokenHeader is the frozen HS256 token header shape the tests decode.
type tokenHeader struct {
	Alg string `json:"alg"`
	Typ string `json:"typ"`
	V   int    `json:"v"`
}

// tokenParts decodes the raw JWT-like wire format so tests pin exact field
// names and header values independently of the verify helpers.
func tokenParts(t *testing.T, token string) (tokenHeader, map[string]any, string) {
	t.Helper()
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("token has %d parts, want 3", len(parts))
	}
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		t.Fatalf("decode token header: %v", err)
	}
	var header tokenHeader
	if err := json.Unmarshal(headerBytes, &header); err != nil {
		t.Fatalf("unmarshal token header: %v", err)
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatalf("decode token payload: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(payloadBytes, &payload); err != nil {
		t.Fatalf("unmarshal token payload: %v", err)
	}
	return header, payload, parts[0] + "." + parts[1]
}

// nodeCheckTrustedRequest simulates the Node worker's v1 checks for a gateway
// -> Node management request: contract header, user header, valid delegation
// bound to that user, and no leaked browser credentials.
func nodeCheckTrustedRequest(r recordedHTTPRequest, key []byte, now time.Time, skew time.Duration) (api.DelegationClaims, error) {
	if r.header.Get(ContractVersionHeader) != ContractVersion {
		return api.DelegationClaims{}, errors.New("contract version missing or unsupported")
	}
	user := r.header.Get(UserIDHeader)
	if strings.TrimSpace(user) == "" {
		return api.DelegationClaims{}, errors.New("user header is missing")
	}
	claims, err := agentgateway.VerifyDelegation(r.header.Get(DelegationHeader), key, now, skew)
	if err != nil {
		return api.DelegationClaims{}, err
	}
	if claims.Sub != user {
		return api.DelegationClaims{}, errors.New("delegation subject does not match user header")
	}
	if r.header.Get("Cookie") != "" || r.header.Get("Authorization") != "" {
		return api.DelegationClaims{}, errors.New("browser credentials leaked to the node worker")
	}
	return claims, nil
}

func readAllBody(r *http.Request) []byte {
	body, _ := io.ReadAll(r.Body)
	return body
}
