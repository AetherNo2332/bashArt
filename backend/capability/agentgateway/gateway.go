package agentgateway

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	identityapi "bashart/backend/capability/identity/api"
	"bashart/backend/foundation/outbound"
)

// AgentWorkerGateway implements http.Handler for the public /agent/ surface
// and exposes OwnerCheckHandler for the service-only platform check.
//
// The type is immutable after New and safe for concurrent use; all mutable
// request state is local to ServeHTTP.
type AgentWorkerGateway struct {
	baseURL       *url.URL
	platformToken string
	delegationKey []byte
	approvalKey   []byte
	delegationTTL time.Duration
	approvalTTL   time.Duration
	clockSkew     time.Duration
	client        *http.Client
	now           func() time.Time
	resolve       func(*http.Request) (identityapi.Principal, error)
	owners        OwnerIdentity
	requestID     func() (string, error)
	logf          func(format string, args ...any)
}

// New validates every dependency and builds the gateway. Missing or invalid
// configuration fails closed at construction instead of at first request.
func New(deps Deps) (*AgentWorkerGateway, error) {
	cfg := deps.Config
	base, err := parseNodeBaseURL(cfg.NodeBaseURL)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.PlatformToken) == "" {
		return nil, errors.New("agentgateway: PlatformToken is required")
	}
	if len(cfg.DelegationKey) == 0 {
		return nil, errors.New("agentgateway: DelegationKey is required")
	}
	if len(cfg.ApprovalKey) == 0 {
		return nil, errors.New("agentgateway: ApprovalKey is required")
	}
	delegationTTL := cfg.DelegationTTL
	if delegationTTL == 0 {
		delegationTTL = DefaultDelegationTTL
	}
	if delegationTTL < time.Second {
		return nil, errors.New("agentgateway: DelegationTTL must be at least one second")
	}
	approvalTTL := cfg.ApprovalTTL
	if approvalTTL == 0 {
		approvalTTL = DefaultApprovalTTL
	}
	if approvalTTL < time.Second {
		return nil, errors.New("agentgateway: ApprovalTTL must be at least one second")
	}
	skew := cfg.ClockSkew
	if skew == 0 && !cfg.ClockSkewSet {
		skew = DefaultClockSkew
	}
	if skew < 0 {
		return nil, errors.New("agentgateway: ClockSkew must not be negative")
	}
	if deps.ResolveRequest == nil {
		return nil, errors.New("agentgateway: ResolveRequest is required")
	}
	if deps.OwnerIdentity == nil {
		return nil, errors.New("agentgateway: OwnerIdentity is required")
	}

	now := deps.Now
	if now == nil {
		now = time.Now
	}
	// The gateway always streams towards the caller (including SSE), so the
	// supplied client's overall Timeout is deliberately discarded. Only its
	// Transport is reused; a cookie jar stays behind because client cookies
	// must never travel to the Node worker.
	client := &http.Client{}
	if deps.HTTPClient != nil {
		client.Transport = deps.HTTPClient.Transport
	}
	if client.Transport == nil {
		client.Transport = defaultHTTPTransport()
	}
	client.Timeout = 0
	// The target is a fixed trusted base URL. Refuse redirects so the signed
	// delegation and user headers can never be replayed to another host and a
	// private Node Location is never exposed to the public caller.
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	return &AgentWorkerGateway{
		baseURL:       base,
		platformToken: cfg.PlatformToken,
		delegationKey: append([]byte(nil), cfg.DelegationKey...),
		approvalKey:   append([]byte(nil), cfg.ApprovalKey...),
		delegationTTL: delegationTTL,
		approvalTTL:   approvalTTL,
		clockSkew:     skew,
		client:        client,
		now:           now,
		resolve:       deps.ResolveRequest,
		owners:        deps.OwnerIdentity,
		requestID:     deps.RequestID,
		logf:          deps.Logf,
	}, nil
}

func parseNodeBaseURL(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("agentgateway: NodeBaseURL is required")
	}
	// NodeBaseURL is trusted internal wiring (loopback/private Node is valid),
	// so it uses the single outbound URL validator with explicit private and
	// insecure allowances while keeping the stricter control-URL checks below.
	u, err := outbound.CheckURL(raw, outbound.Policy{AllowPrivate: true, AllowInsecure: true})
	if err != nil {
		return nil, fmt.Errorf("agentgateway: invalid NodeBaseURL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New("agentgateway: NodeBaseURL must use http or https")
	}
	if u.Host == "" || u.Hostname() == "" {
		return nil, errors.New("agentgateway: NodeBaseURL must include a host")
	}
	if u.Opaque != "" {
		return nil, errors.New("agentgateway: NodeBaseURL must be an absolute http(s) URL")
	}
	if u.User != nil {
		return nil, errors.New("agentgateway: NodeBaseURL must not contain userinfo")
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, errors.New("agentgateway: NodeBaseURL must not contain a query or fragment")
	}
	owned := *u
	return &owned, nil
}

func defaultHTTPTransport() *http.Transport {
	return &http.Transport{
		// The worker URL is an explicit trusted destination; never route the
		// signed internal traffic through an environment proxy.
		Proxy: nil,
		DialContext: (&net.Dialer{
			Timeout:   5 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: time.Second,
		// SSE responses send headers promptly. This bound only detects a Node
		// that never produced headers; the response body is never timed out.
		ResponseHeaderTimeout: defaultResponseHeaderLimit,
		// Keep the wire body exactly what Node sends (SSE chunks included).
		DisableCompression: true,
	}
}

// ServeHTTP is the public /agent/* entry. It authenticates the caller, signs
// the delegation, handles the eligible approval decide flow and otherwise
// proxies the request/response unchanged.
func (g *AgentWorkerGateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	principal, err := g.resolve(r)
	if err != nil || strings.TrimSpace(principal.UserID) == "" {
		writePublicError(w, http.StatusUnauthorized, "unauthenticated")
		return
	}
	// This handler owns only /agent/*. Refusing dot segments and backslashes
	// keeps a crafted public path from reaching Node's private endpoints by
	// path traversal; unknown ordinary /agent/* paths still flow to Node so
	// its 404/405 contract is preserved.
	if !safePublicPath(r.URL.Path) {
		writePublicError(w, http.StatusNotFound, "not_found")
		return
	}
	now := g.now()
	reqID, err := g.nextRequestID()
	if err != nil {
		g.log("agentgateway: request id generation failed: %v", err)
		writePublicError(w, http.StatusInternalServerError, "internal")
		return
	}
	delegation, err := SignDelegation(g.delegationKey, DelegationClaims{
		V:     1,
		Aud:   DelegationAudience,
		Sub:   principal.UserID,
		Sid:   principal.SessionID,
		Scope: DelegationScope,
		Iat:   now.Unix(),
		Exp:   now.Add(g.delegationTTL).Unix(),
	})
	if err != nil {
		g.log("agentgateway: delegation signing failed: %v", err)
		writePublicError(w, http.StatusInternalServerError, "internal")
		return
	}
	w.Header().Set(RequestIDHeader, reqID)

	if approvalID, ok := decideApprovalID(r); ok {
		g.serveApprovalDecide(w, r, principal, reqID, delegation, approvalID)
		return
	}
	g.forward(w, r, principal, reqID, delegation, r.Body, r.ContentLength, "")
}

func (g *AgentWorkerGateway) log(format string, args ...any) {
	if g.logf != nil {
		g.logf(format, args...)
	}
}

func (g *AgentWorkerGateway) nextRequestID() (string, error) {
	if g.requestID != nil {
		id, err := g.requestID()
		if err != nil {
			return "", err
		}
		id = strings.TrimSpace(id)
		if id == "" {
			return "", errors.New("agentgateway: request id is empty")
		}
		return id, nil
	}
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return "agw_" + hex.EncodeToString(raw[:]), nil
}

func safePublicPath(path string) bool {
	if !safePublicPathShape(path) {
		return false
	}
	// Reject a double-encoded traversal that a second decoding pass in a
	// private router might resolve (for example %252e%252e). A path that is
	// not valid percent encoding cannot become a dot segment either, so fail
	// closed on that rare shape as well.
	decoded, err := url.PathUnescape(path)
	if err != nil {
		return false
	}
	if decoded != path && !safePublicPathShape(decoded) {
		return false
	}
	return true
}

func safePublicPathShape(path string) bool {
	if !strings.HasPrefix(path, publicAgentPrefix) || strings.Contains(path, "\\") {
		return false
	}
	for _, segment := range strings.Split(path, "/") {
		if segment == "." || segment == ".." {
			return false
		}
	}
	return true
}

func validApprovalID(id string) bool {
	return id != "" && id != "." && id != ".." && !strings.ContainsAny(id, "/\\")
}

// decideApprovalID reports whether the request is the frozen public decision
// route, POST /agent/approvals/{approvalID}/decide. Anything else (including
// extra path segments or a trailing slash) is an ordinary forward, preserving
// Node's 404/405 behavior.
func decideApprovalID(r *http.Request) (string, bool) {
	if r.Method != http.MethodPost {
		return "", false
	}
	const prefix = "/agent/approvals/"
	const suffix = "/decide"
	path := r.URL.Path
	if !strings.HasPrefix(path, prefix) || !strings.HasSuffix(path, suffix) {
		return "", false
	}
	id := strings.TrimSuffix(strings.TrimPrefix(path, prefix), suffix)
	if !validApprovalID(id) {
		return "", false
	}
	return id, true
}

// forward proxies one request to the Node management base with the trusted
// headers, then streams the Node status, headers and body back. It never
// interprets Node's response body.
func (g *AgentWorkerGateway) forward(w http.ResponseWriter, r *http.Request, principal identityapi.Principal, reqID, delegation string, body io.Reader, contentLength int64, approvalCredential string) {
	target := g.joinURL(r.URL)
	upstream, err := http.NewRequestWithContext(r.Context(), r.Method, target.String(), body)
	if err != nil {
		g.log("agentgateway: building node request failed: %v", err)
		writePublicError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	// A fresh header map is the stripping boundary: no client Cookie,
	// Authorization, X-Bashart-Agent-* (including a forged approval
	// credential), forwarding header or arbitrary header survives.
	upstream.Header = make(http.Header)
	copyAllowedRequestHeaders(upstream.Header, r.Header)
	upstream.Header.Set(ContractVersionHeader, ContractVersion)
	upstream.Header.Set(UserIDHeader, principal.UserID)
	if principal.SessionID != "" {
		upstream.Header.Set(SessionIDHeader, principal.SessionID)
	}
	upstream.Header.Set(DelegationHeader, delegation)
	upstream.Header.Set(RequestIDHeader, reqID)
	if approvalCredential != "" {
		upstream.Header.Set(ApprovalCredentialHeader, approvalCredential)
	}
	if contentLength >= 0 {
		upstream.ContentLength = contentLength
	}

	resp, err := g.client.Do(upstream)
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		g.log("agentgateway: node request failed: %v", err)
		writePublicError(w, http.StatusServiceUnavailable, "agent_unavailable")
		return
	}
	defer resp.Body.Close()

	copyResponseHeaders(w.Header(), resp.Header)
	stream := strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream")
	controller := http.NewResponseController(w)
	if stream {
		if err := controller.SetWriteDeadline(time.Time{}); err != nil && !errors.Is(err, http.ErrNotSupported) {
			return
		}
	}
	w.WriteHeader(resp.StatusCode)
	flush(w)

	buf := make([]byte, 32*1024)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if stream {
				if err := controller.SetWriteDeadline(time.Now().Add(30 * time.Second)); err != nil && !errors.Is(err, http.ErrNotSupported) {
					return
				}
			}
			if _, writeErr := w.Write(buf[:n]); writeErr != nil {
				return
			}
			// One Flush per read preserves SSE chunks and backpressure.
			flush(w)
		}
		if readErr != nil {
			if readErr == io.EOF || r.Context().Err() != nil {
				return
			}
			// Headers are already committed. Abort instead of terminating the
			// stream cleanly, so an SSE client cannot mistake a truncated Node
			// stream for a normal (terminal) close.
			g.log("agentgateway: node response stream interrupted: %v", readErr)
			panic(http.ErrAbortHandler)
		}
	}
}

// copyAllowedRequestHeaders applies the complete client -> Node header
// allowlist. Every other client header is dropped, including Cookie,
// Authorization and all X-Bashart-Agent-* values.
func copyAllowedRequestHeaders(dst, src http.Header) {
	for _, name := range []string{"Content-Type", "Accept", "Last-Event-ID", "Idempotency-Key"} {
		for _, value := range src.Values(name) {
			dst.Add(name, value)
		}
	}
}

// copyResponseHeaders forwards end-to-end Node headers only. Hop-by-hop
// headers, cookies, redirects and internal X-Bashart-Agent-* headers are not
// exposed to the public client; the gateway's own request id header remains.
func copyResponseHeaders(dst, src http.Header) {
	connection := make(map[string]bool)
	for _, value := range src.Values("Connection") {
		for _, field := range strings.Split(value, ",") {
			if field = strings.TrimSpace(field); field != "" {
				connection[http.CanonicalHeaderKey(field)] = true
			}
		}
	}
	for name, values := range src {
		canonical := http.CanonicalHeaderKey(name)
		if connection[canonical] {
			continue
		}
		switch canonical {
		case "Connection", "Proxy-Connection", "Keep-Alive", "Proxy-Authenticate", "Proxy-Authorization",
			"Te", "Trailer", "Transfer-Encoding", "Upgrade", "Set-Cookie", "Location":
			continue
		}
		if strings.HasPrefix(strings.ToLower(canonical), "x-bashart-agent-") {
			continue
		}
		for _, value := range values {
			dst.Add(canonical, value)
		}
	}
}

func flush(w http.ResponseWriter) {
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
}

func writePublicError(w http.ResponseWriter, status int, reason string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": reason})
}

// joinURL places the incoming path under the private Node base URL, preserving
// the raw escaped path and query exactly as the client sent them.
func (g *AgentWorkerGateway) joinURL(in *url.URL) *url.URL {
	out := *g.baseURL
	out.Path, out.RawPath = joinURLPath(g.baseURL, in)
	out.RawQuery = in.RawQuery
	out.ForceQuery = in.ForceQuery
	return &out
}

func joinURLPath(a, b *url.URL) (path, rawpath string) {
	if a.RawPath == "" && b.RawPath == "" {
		return singleJoiningSlash(a.Path, b.Path), ""
	}
	apath := a.EscapedPath()
	bpath := b.EscapedPath()
	aslash := strings.HasSuffix(apath, "/")
	bslash := strings.HasPrefix(bpath, "/")
	switch {
	case aslash && bslash:
		return a.Path + b.Path[1:], apath + bpath[1:]
	case !aslash && !bslash:
		return a.Path + "/" + b.Path, apath + "/" + bpath
	}
	return a.Path + b.Path, apath + bpath
}

func singleJoiningSlash(a, b string) string {
	aslash := strings.HasSuffix(a, "/")
	bslash := strings.HasPrefix(b, "/")
	switch {
	case aslash && bslash:
		return a + b[1:]
	case !aslash && !bslash:
		return a + "/" + b
	}
	return a + b
}
