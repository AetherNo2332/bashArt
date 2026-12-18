package agentgateway

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"

	identityapi "bashart/backend/capability/identity/api"
)

func validGatewayDeps() Deps {
	return Deps{
		Config: Config{
			NodeBaseURL:   "http://127.0.0.1:4310",
			PlatformToken: testPlatformToken,
			DelegationKey: []byte(testDelegationKey),
			ApprovalKey:   []byte(testApprovalKey),
		},
		ResolveRequest: func(*http.Request) (identityapi.Principal, error) {
			return identityapi.Principal{UserID: "alice", Status: "active"}, nil
		},
		OwnerIdentity: &fakeOwnerIdentity{result: identityapi.Principal{UserID: "alice", Status: "active"}},
	}
}

func TestNew_FailsClosedOnMissingOrInvalidDependencies(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Deps)
	}{
		{"missing node base url", func(d *Deps) { d.Config.NodeBaseURL = "" }},
		{"relative node base url", func(d *Deps) { d.Config.NodeBaseURL = "127.0.0.1:4310" }},
		{"unsupported scheme", func(d *Deps) { d.Config.NodeBaseURL = "ftp://127.0.0.1:4310" }},
		{"base url without host", func(d *Deps) { d.Config.NodeBaseURL = "http:///worker" }},
		{"base url with userinfo", func(d *Deps) { d.Config.NodeBaseURL = "http://user:pass@127.0.0.1:4310" }},
		{"base url with query", func(d *Deps) { d.Config.NodeBaseURL = "http://127.0.0.1:4310?x=1" }},
		{"base url with fragment", func(d *Deps) { d.Config.NodeBaseURL = "http://127.0.0.1:4310#frag" }},
		{"missing platform token", func(d *Deps) { d.Config.PlatformToken = "   " }},
		{"missing delegation key", func(d *Deps) { d.Config.DelegationKey = nil }},
		{"empty delegation key", func(d *Deps) { d.Config.DelegationKey = []byte{} }},
		{"missing approval key", func(d *Deps) { d.Config.ApprovalKey = nil }},
		{"sub-second delegation ttl", func(d *Deps) { d.Config.DelegationTTL = time.Millisecond }},
		{"negative delegation ttl", func(d *Deps) { d.Config.DelegationTTL = -time.Second }},
		{"sub-second approval ttl", func(d *Deps) { d.Config.ApprovalTTL = time.Millisecond }},
		{"negative approval ttl", func(d *Deps) { d.Config.ApprovalTTL = -time.Second }},
		{"negative clock skew", func(d *Deps) { d.Config.ClockSkew = -time.Second }},
		{"missing request resolver", func(d *Deps) { d.ResolveRequest = nil }},
		{"missing owner identity", func(d *Deps) { d.OwnerIdentity = nil }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			deps := validGatewayDeps()
			tc.mutate(&deps)
			gw, err := New(deps)
			if err == nil {
				t.Fatalf("New accepted invalid dependencies; got gateway %+v", gw)
			}
			if gw != nil {
				t.Fatalf("New returned a gateway together with error %v", err)
			}
		})
	}
	if _, err := New(validGatewayDeps()); err != nil {
		t.Fatalf("valid deps rejected: %v", err)
	}
}

func TestNew_AppliesDefaultsAndHardensHTTPClient(t *testing.T) {
	gw, err := New(validGatewayDeps())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if gw.delegationTTL != DefaultDelegationTTL || gw.delegationTTL.Seconds() != 86400 {
		t.Fatalf("default delegation TTL = %s, want 86400s", gw.delegationTTL)
	}
	if gw.approvalTTL != DefaultApprovalTTL || gw.approvalTTL.Minutes() != 30 {
		t.Fatalf("default approval TTL = %s, want 30m", gw.approvalTTL)
	}
	if gw.clockSkew != DefaultClockSkew || gw.clockSkew.Seconds() != 5 {
		t.Fatalf("default clock skew = %s, want 5s", gw.clockSkew)
	}
	// An explicit zero is distinguishable from an unset zero and disables the
	// skew allowance instead of being silently replaced by the 5s default.
	explicitZero := validGatewayDeps()
	explicitZero.Config.ClockSkew = 0
	explicitZero.Config.ClockSkewSet = true
	zeroGateway, err := New(explicitZero)
	if err != nil {
		t.Fatalf("New with explicit zero clock skew: %v", err)
	}
	if zeroGateway.clockSkew != 0 {
		t.Fatalf("explicit zero clock skew = %s, want 0", zeroGateway.clockSkew)
	}
	if gw.now == nil {
		t.Fatal("default clock is nil")
	}
	if gw.client.Timeout != 0 {
		t.Fatalf("client timeout = %s, want 0 (SSE must not time out)", gw.client.Timeout)
	}
	if gw.client.CheckRedirect == nil {
		t.Fatal("redirects are not disabled")
	}
	req, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1:4310/agent/x", nil)
	if err := gw.client.CheckRedirect(req, nil); !errors.Is(err, http.ErrUseLastResponse) {
		t.Fatalf("CheckRedirect = %v, want http.ErrUseLastResponse", err)
	}

	// A supplied client contributes only its Transport: its overall timeout is
	// discarded (SSE), its cookie jar is dropped, and redirects stay refused.
	transport := &failingRoundTripper{err: errors.New("unused")}
	provided := &http.Client{Transport: transport, Timeout: 5 * time.Second}
	deps := validGatewayDeps()
	deps.HTTPClient = provided
	gw, err = New(deps)
	if err != nil {
		t.Fatalf("New with client: %v", err)
	}
	if gw.client == provided {
		t.Fatal("gateway stored the caller's client pointer instead of its own copy")
	}
	if gw.client.Timeout != 0 {
		t.Fatalf("supplied client timeout leaked into the gateway: %s", gw.client.Timeout)
	}
	if gw.client.Transport != transport {
		t.Fatal("supplied client transport was not reused")
	}
	if gw.client.Jar != nil {
		t.Fatal("supplied cookie jar was reused; client cookies must never reach Node")
	}

	// Configuration key slices are copied so caller mutation cannot change
	// what an already-built gateway signs with.
	deps = validGatewayDeps()
	originalDelegationKey := append([]byte(nil), deps.Config.DelegationKey...)
	originalApprovalKey := append([]byte(nil), deps.Config.ApprovalKey...)
	first, err := New(deps)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	deps.Config.DelegationKey[0] = 'X'
	deps.Config.ApprovalKey[0] = 'X'
	delegation, err := SignDelegation(first.delegationKey, DelegationClaims{
		Sub: "alice", Iat: testNow.Unix(), Exp: testNow.Add(time.Hour).Unix(),
	})
	if err != nil {
		t.Fatalf("sign with gateway delegation key: %v", err)
	}
	if _, err := VerifyDelegation(delegation, originalDelegationKey, testNow, DefaultClockSkew); err != nil {
		t.Fatalf("gateway delegation key was mutated through the caller slice: %v", err)
	}
	approval, err := SignApproval(first.approvalKey, ApprovalClaims{
		ApprovalID: "appr_1", OwnerUserID: "alice", RunID: "run_1", OperationID: "op_1",
		Target: ApprovalTarget{Type: "asset", ID: "asset_1"}, DefinitionID: "critique.agent",
		DefinitionVersion: 2, ToolName: "critique.review.cancel", ToolVersion: 1,
		CallDigest: "digest-abc", Iat: testNow.Unix(), Exp: testNow.Add(time.Hour).Unix(),
	})
	if err != nil {
		t.Fatalf("sign with gateway approval key: %v", err)
	}
	if _, err := VerifyApproval(approval, originalApprovalKey, testNow, DefaultClockSkew); err != nil {
		t.Fatalf("gateway approval key was mutated through the caller slice: %v", err)
	}
}

func TestGateway_JoinURLPreservesBasePrefixAndEscapedPath(t *testing.T) {
	gw, err := New(validGatewayDeps())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	gw.baseURL = &url.URL{Scheme: "http", Host: "node.internal:4310", Path: "/agent-worker"}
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
			got := gw.joinURL(tc.in)
			if got.Path != tc.wantPath || got.RawQuery != tc.wantQuery {
				t.Fatalf("joinURL = path %q query %q, want %q %q", got.Path, got.RawQuery, tc.wantPath, tc.wantQuery)
			}
			if got.String() != tc.wantString {
				t.Fatalf("joinURL string = %q, want %q", got.String(), tc.wantString)
			}
		})
	}
}

func TestApprovalTime_AcceptsRFC3339AndUnixSeconds(t *testing.T) {
	var fromString approvalTime
	if err := fromString.UnmarshalJSON([]byte(`"2026-12-17T12:10:00.5Z"`)); err != nil || !fromString.Valid {
		t.Fatalf("RFC3339 string: valid=%v err=%v", fromString.Valid, err)
	}
	if !fromString.Time.Equal(testNow.Add(10*time.Minute + 500*time.Millisecond)) {
		t.Fatalf("parsed time = %s", fromString.Time)
	}
	var fromNumber approvalTime
	if err := fromNumber.UnmarshalJSON([]byte(strconv.FormatInt(testNow.Unix(), 10))); err != nil || !fromNumber.Valid {
		t.Fatalf("unix seconds: valid=%v err=%v", fromNumber.Valid, err)
	}
	if fromNumber.Time.Unix() != testNow.Unix() {
		t.Fatalf("unix parse = %d, want %d", fromNumber.Time.Unix(), testNow.Unix())
	}
	var fromMillis approvalTime
	if err := fromMillis.UnmarshalJSON([]byte(strconv.FormatInt(testNow.UnixMilli(), 10))); err != nil || !fromMillis.Valid {
		t.Fatalf("unix milliseconds: valid=%v err=%v", fromMillis.Valid, err)
	}
	if !fromMillis.Time.Equal(testNow) {
		t.Fatalf("unix millis parse = %s, want %s", fromMillis.Time, testNow)
	}
	for _, raw := range []string{`null`, `""`, `0`, `-1`, `"not-a-time"`, `{}`} {
		var parsed approvalTime
		if err := parsed.UnmarshalJSON([]byte(raw)); err == nil && parsed.Valid {
			t.Errorf("%s parsed as a valid approval time", raw)
		}
	}
}
