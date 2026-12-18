package agentgateway

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testDelegationToken(t *testing.T, subject, sessionID string, issued, expires time.Time) string {
	t.Helper()
	token, err := SignDelegation([]byte(testDelegationKey), DelegationClaims{
		Aud: DelegationAudience, Sub: subject, Sid: sessionID, Scope: DelegationScope,
		Iat: issued.Unix(), Exp: expires.Unix(),
	})
	if err != nil {
		t.Fatalf("sign delegation: %v", err)
	}
	return token
}

func TestDelegationToken_WireFormatAndVerification(t *testing.T) {
	expires := testNow.Add(DefaultDelegationTTL)
	token := testDelegationToken(t, "alice", "login-session-1", testNow, expires)

	header, payload, _ := tokenParts(t, token)
	if header.Alg != "HS256" || header.Typ != "AgentDelegation" || header.V != 1 {
		t.Fatalf("header = %+v, want HS256/AgentDelegation/v1", header)
	}
	if len(payload) != 7 {
		t.Fatalf("payload fields = %d, want 7: %v", len(payload), payload)
	}
	for key, want := range map[string]any{
		"v": float64(1), "aud": "agent-worker", "sub": "alice", "sid": "login-session-1",
		"scope": "agent", "iat": float64(testNow.Unix()), "exp": float64(expires.Unix()),
	} {
		if payload[key] != want {
			t.Errorf("payload[%q] = %v, want %v", key, payload[key], want)
		}
	}

	claims, err := VerifyDelegation(token, []byte(testDelegationKey), testNow, DefaultClockSkew)
	if err != nil {
		t.Fatalf("verify delegation: %v", err)
	}
	if claims.Sub != "alice" || claims.Sid != "login-session-1" || claims.V != 1 ||
		claims.Aud != DelegationAudience || claims.Scope != DelegationScope ||
		claims.Iat != testNow.Unix() || claims.Exp != expires.Unix() {
		t.Fatalf("claims = %+v", claims)
	}

	// A session-less delegation omits sid rather than emitting an empty claim.
	noSID := testDelegationToken(t, "alice", "", testNow, expires)
	_, noSIDPayload, _ := tokenParts(t, noSID)
	if _, present := noSIDPayload["sid"]; present {
		t.Fatalf("empty sid must be omitted, payload = %v", noSIDPayload)
	}
}

func TestDelegationToken_RejectsForgeryExpiryAndWrongSubject(t *testing.T) {
	expires := testNow.Add(DefaultDelegationTTL)
	token := testDelegationToken(t, "alice", "login-session-1", testNow, expires)
	key := []byte(testDelegationKey)

	t.Run("forged signature", func(t *testing.T) {
		parts := strings.Split(token, ".")
		forged := parts[0] + "." + parts[1] + "." + tokenB64([]byte("not-the-real-signature"))
		if _, err := VerifyDelegation(forged, key, testNow, DefaultClockSkew); err == nil {
			t.Fatal("forged signature was accepted")
		}
	})
	t.Run("signed with another key", func(t *testing.T) {
		other, err := SignDelegation([]byte("some-other-delegation-key"), DelegationClaims{
			Sub: "alice", Iat: testNow.Unix(), Exp: expires.Unix(),
		})
		if err != nil {
			t.Fatalf("sign with other key: %v", err)
		}
		if _, err := VerifyDelegation(other, key, testNow, DefaultClockSkew); err == nil {
			t.Fatal("token signed with a different key was accepted")
		}
	})
	t.Run("tampered payload", func(t *testing.T) {
		parts := strings.Split(token, ".")
		claims, err := SignDelegation(key, DelegationClaims{
			Sub: "mallory", Iat: testNow.Unix(), Exp: expires.Unix(),
		})
		if err != nil {
			t.Fatalf("sign tampered claims: %v", err)
		}
		tampered := strings.Split(claims, ".")
		// Keep Alice's signature but substitute Mallory's payload.
		replaced := parts[0] + "." + tampered[1] + "." + parts[2]
		if _, err := VerifyDelegation(replaced, key, testNow, DefaultClockSkew); err == nil {
			t.Fatal("tampered payload was accepted")
		}
	})
	t.Run("expired and skew boundary", func(t *testing.T) {
		if _, err := VerifyDelegation(token, key, testNow.Add(DefaultDelegationTTL+DefaultClockSkew), DefaultClockSkew); err != nil {
			t.Fatalf("token at the skew boundary should be accepted: %v", err)
		}
		if _, err := VerifyDelegation(token, key, testNow.Add(DefaultDelegationTTL+DefaultClockSkew+time.Second), DefaultClockSkew); err == nil {
			t.Fatal("expired delegation was accepted")
		}
	})
	t.Run("issued in the future", func(t *testing.T) {
		future, err := SignDelegation(key, DelegationClaims{
			Sub: "alice", Iat: testNow.Add(20 * time.Second).Unix(), Exp: expires.Unix(),
		})
		if err != nil {
			t.Fatalf("sign future token: %v", err)
		}
		if _, err := VerifyDelegation(future, key, testNow, DefaultClockSkew); err == nil {
			t.Fatal("future-issued delegation was accepted")
		}
	})
	t.Run("unsupported claims version", func(t *testing.T) {
		// Same signature path, but the signed payload declares v=2.
		bad, err := SignToken(DelegationTokenType, DelegationClaims{
			V: 2, Aud: DelegationAudience, Sub: "alice", Scope: DelegationScope,
			Iat: testNow.Unix(), Exp: expires.Unix(),
		}, key)
		if err != nil {
			t.Fatalf("sign v2 token: %v", err)
		}
		if _, err := VerifyDelegation(bad, key, testNow, DefaultClockSkew); err == nil {
			t.Fatal("delegation with unknown payload version was accepted")
		}
	})
	t.Run("wrong token type", func(t *testing.T) {
		approval, err := SignApproval(key, ApprovalClaims{
			ApprovalID: "appr_1", OwnerUserID: "alice", RunID: "run_1", OperationID: "op_1",
			Target: ApprovalTarget{Type: "asset", ID: "asset_1"}, DefinitionID: "critique.agent",
			DefinitionVersion: 2, ToolName: "critique.review.cancel", ToolVersion: 1,
			CallDigest: "digest-abc", Iat: testNow.Unix(), Exp: expires.Unix(),
		})
		if err != nil {
			t.Fatalf("sign approval: %v", err)
		}
		if _, err := VerifyDelegation(approval, key, testNow, DefaultClockSkew); err == nil {
			t.Fatal("an approval token was accepted as a delegation")
		}
	})
	t.Run("missing token", func(t *testing.T) {
		if _, err := VerifyDelegation("", key, testNow, DefaultClockSkew); err == nil {
			t.Fatal("empty delegation was accepted")
		}
	})

	// Simulated Node request checks: good header set is accepted, a token for
	// Alice presented under Bob's user header is rejected, expired is rejected.
	trustedHeader := func(user string) http.Header {
		header := make(http.Header)
		header.Set(ContractVersionHeader, ContractVersion)
		header.Set(UserIDHeader, user)
		header.Set(DelegationHeader, token)
		return header
	}
	good := recordedHTTPRequest{header: trustedHeader("alice")}
	if claims, err := nodeCheckTrustedRequest(good, key, testNow, DefaultClockSkew); err != nil || claims.Sub != "alice" {
		t.Fatalf("node check rejected a valid request: claims=%+v err=%v", claims, err)
	}
	wrongUser := recordedHTTPRequest{header: trustedHeader("bob")}
	if _, err := nodeCheckTrustedRequest(wrongUser, key, testNow, DefaultClockSkew); err == nil {
		t.Fatal("node accepted Alice's delegation under Bob's user header")
	}
	expiredRequest := recordedHTTPRequest{header: trustedHeader("alice")}
	if _, err := nodeCheckTrustedRequest(expiredRequest, key, testNow.Add(2*DefaultDelegationTTL), DefaultClockSkew); err == nil {
		t.Fatal("node accepted an expired delegation")
	}
}

func TestApprovalToken_WireFormatAndVerification(t *testing.T) {
	expires := testNow.Add(10 * time.Minute)
	claims := ApprovalClaims{
		Aud: ApprovalAudience, ApprovalID: "appr_1", OwnerUserID: "alice", RunID: "run_1",
		OperationID: "op_1", Target: ApprovalTarget{Type: "asset", ID: "asset_1"},
		DefinitionID: "critique.agent", DefinitionVersion: 2,
		ToolName: "critique.review.cancel", ToolVersion: 1,
		CallDigest: "digest-abc", Iat: testNow.Unix(), Exp: expires.Unix(),
	}
	token, err := SignApproval([]byte(testApprovalKey), claims)
	if err != nil {
		t.Fatalf("sign approval: %v", err)
	}
	header, payload, _ := tokenParts(t, token)
	if header.Alg != "HS256" || header.Typ != "AgentApproval" || header.V != 1 {
		t.Fatalf("header = %+v, want HS256/AgentApproval/v1", header)
	}
	if len(payload) != 14 {
		t.Fatalf("payload fields = %d, want 14: %v", len(payload), payload)
	}
	target, ok := payload["target"].(map[string]any)
	if !ok || target["type"] != "asset" || target["id"] != "asset_1" {
		t.Fatalf("target claim = %v", payload["target"])
	}
	for key, want := range map[string]any{
		"v": float64(1), "aud": "agent-platform", "approval_id": "appr_1",
		"owner_user_id": "alice", "run_id": "run_1", "operation_id": "op_1",
		"definition_id": "critique.agent", "definition_version": float64(2),
		"tool_name": "critique.review.cancel", "tool_version": float64(1),
		"call_digest": "digest-abc", "iat": float64(testNow.Unix()), "exp": float64(expires.Unix()),
	} {
		if payload[key] != want {
			t.Errorf("payload[%q] = %v, want %v", key, payload[key], want)
		}
	}

	verified, err := VerifyApproval(token, []byte(testApprovalKey), testNow, DefaultClockSkew)
	if err != nil {
		t.Fatalf("verify approval: %v", err)
	}
	if verified.ApprovalID != "appr_1" || verified.OwnerUserID != "alice" || verified.RunID != "run_1" ||
		verified.OperationID != "op_1" || verified.Target.Type != "asset" || verified.Target.ID != "asset_1" ||
		verified.DefinitionID != "critique.agent" || verified.DefinitionVersion != 2 ||
		verified.ToolName != "critique.review.cancel" || verified.ToolVersion != 1 ||
		verified.CallDigest != "digest-abc" || verified.Iat != testNow.Unix() || verified.Exp != expires.Unix() {
		t.Fatalf("verified claims = %+v", verified)
	}

	if _, err := VerifyApproval(token, []byte("another-approval-key"), testNow, DefaultClockSkew); err == nil {
		t.Fatal("approval token verified with the wrong key")
	}
	parts := strings.Split(token, ".")
	forged := parts[0] + "." + parts[1] + "." + tokenB64([]byte("forged"))
	if _, err := VerifyApproval(forged, []byte(testApprovalKey), testNow, DefaultClockSkew); err == nil {
		t.Fatal("approval token with a forged signature was accepted")
	}
	if _, err := VerifyApproval(token, []byte(testApprovalKey), expires.Add(DefaultClockSkew+time.Second), DefaultClockSkew); err == nil {
		t.Fatal("expired approval token was accepted")
	}
	if _, err := VerifyDelegation(token, []byte(testApprovalKey), testNow, DefaultClockSkew); err == nil {
		t.Fatal("approval token was accepted as a delegation")
	}
	if _, err := SignApproval([]byte(testApprovalKey), ApprovalClaims{
		ApprovalID: "appr_1", OwnerUserID: "alice", RunID: "run_1", OperationID: "op_1",
		Target: ApprovalTarget{Type: "asset", ID: "asset_1"}, DefinitionID: "critique.agent",
		DefinitionVersion: 2, ToolName: "critique.review.cancel", ToolVersion: 1,
		Exp: expires.Unix(),
	}); err == nil {
		t.Fatal("approval claims without a call digest were signed")
	}
}

func TestApprovalToken_ExpiredSentinel(t *testing.T) {
	expires := testNow.Add(10 * time.Minute)
	claims := ApprovalClaims{
		Aud: ApprovalAudience, ApprovalID: "appr_1", OwnerUserID: "alice", RunID: "run_1",
		OperationID: "op_1", Target: ApprovalTarget{Type: "asset", ID: "asset_1"},
		DefinitionID: "critique.agent", DefinitionVersion: 2,
		ToolName: "critique.review.cancel", ToolVersion: 1,
		CallDigest: "digest-abc", Iat: testNow.Unix(), Exp: expires.Unix(),
	}
	key := []byte(testApprovalKey)
	token, err := SignApproval(key, claims)
	if err != nil {
		t.Fatalf("sign approval: %v", err)
	}
	if _, err := VerifyApproval(token, key, expires.Add(DefaultClockSkew), DefaultClockSkew); err != nil {
		t.Fatalf("approval at the skew boundary should be accepted: %v", err)
	}
	if _, err := VerifyApproval(token, key, expires.Add(DefaultClockSkew+time.Second), DefaultClockSkew); !errors.Is(err, ErrApprovalExpired) {
		t.Fatalf("expired approval err = %v, want ErrApprovalExpired", err)
	}

	wrongKey, err := SignApproval([]byte("another-approval-key"), claims)
	if err != nil {
		t.Fatalf("sign with wrong key: %v", err)
	}
	parts := strings.Split(token, ".")
	forged := parts[0] + "." + parts[1] + "." + tokenB64([]byte("forged"))
	delegation, err := SignToken(DelegationTokenType, DelegationClaims{
		V: 1, Aud: DelegationAudience, Sub: "alice", Scope: DelegationScope,
		Iat: testNow.Unix(), Exp: expires.Unix(),
	}, key)
	if err != nil {
		t.Fatalf("sign delegation envelope with approval key: %v", err)
	}
	badVersion, err := SignToken(ApprovalTokenType, struct {
		V   int    `json:"v"`
		Aud string `json:"aud"`
		Exp int64  `json:"exp"`
	}{V: 2, Aud: ApprovalAudience, Exp: expires.Unix()}, key)
	if err != nil {
		t.Fatalf("sign v2 approval: %v", err)
	}
	nonExpiry := map[string]struct {
		token string
		at    time.Time
	}{
		"missing token":       {"", testNow},
		"malformed token":     {"a.b.c", testNow},
		"wrong signing key":   {wrongKey, testNow},
		"forged signature":    {forged, testNow},
		"wrong token type":    {delegation, testNow},
		"unsupported version": {badVersion, testNow},
		"delegation token":    {testDelegationToken(t, "alice", "", testNow, expires), testNow},
	}
	for name, tc := range nonExpiry {
		t.Run(name, func(t *testing.T) {
			// Verify before expiry so only the token's own non-expiry defect
			// can explain the failure.
			if _, err := VerifyApproval(tc.token, key, tc.at.Add(-time.Hour), 0); err == nil || errors.Is(err, ErrApprovalExpired) {
				t.Fatalf("err = %v, want non-expiry failure", err)
			}
		})
	}

	// A delegation that expires is not misclassified as an approval expiry.
	expiredDelegation := testDelegationToken(t, "alice", "", testNow, testNow.Add(time.Minute))
	if _, err := VerifyDelegation(expiredDelegation, []byte(testDelegationKey), testNow.Add(2*time.Minute+DefaultClockSkew), DefaultClockSkew); err == nil || errors.Is(err, ErrApprovalExpired) {
		t.Fatalf("expired delegation err = %v, want non-approval failure", err)
	}
}

func TestPlatformAuth_ServiceTokenAndDelegation(t *testing.T) {
	key := []byte(testDelegationKey)
	validDelegation := testDelegationToken(t, "alice", "login-session-1", testNow, testNow.Add(time.Hour))
	expiredDelegation := testDelegationToken(t, "alice", "login-session-1", testNow.Add(-2*time.Hour), testNow.Add(-time.Hour))
	forgedDelegation, err := SignDelegation([]byte("another-key"), DelegationClaims{
		Sub: "alice", Iat: testNow.Unix(), Exp: testNow.Add(time.Hour).Unix(),
	})
	if err != nil {
		t.Fatalf("sign forged delegation: %v", err)
	}
	withHeaders := func(headers map[string]string) *http.Request {
		req := httptest.NewRequest(http.MethodPost, OwnerCheckPath, nil)
		for name, value := range headers {
			req.Header.Set(name, value)
		}
		return req
	}
	base := func() map[string]string {
		return map[string]string{
			ContractVersionHeader: ContractVersion,
			"Authorization":       "Bearer " + testPlatformToken,
		}
	}
	cases := []struct {
		name             string
		headers          map[string]string
		allowServiceOnly bool
		wantStatus       int
		wantCode         string
		wantSub          string
	}{
		{
			name: "missing contract version", allowServiceOnly: true,
			headers:    map[string]string{"Authorization": "Bearer " + testPlatformToken},
			wantStatus: http.StatusUpgradeRequired, wantCode: "contract_version_unsupported",
		},
		{
			name: "unknown contract version", allowServiceOnly: true,
			headers:    map[string]string{ContractVersionHeader: "2", "Authorization": "Bearer " + testPlatformToken},
			wantStatus: http.StatusUpgradeRequired, wantCode: "contract_version_unsupported",
		},
		{
			name: "missing service token", allowServiceOnly: true,
			headers:    map[string]string{ContractVersionHeader: ContractVersion},
			wantStatus: http.StatusUnauthorized, wantCode: "unauthorized",
		},
		{
			name: "wrong service token", allowServiceOnly: true,
			headers:    map[string]string{ContractVersionHeader: ContractVersion, "Authorization": "Bearer wrong"},
			wantStatus: http.StatusUnauthorized, wantCode: "unauthorized",
		},
		{
			name: "non-bearer authorization", allowServiceOnly: true,
			headers:    map[string]string{ContractVersionHeader: ContractVersion, "Authorization": "Basic " + testPlatformToken},
			wantStatus: http.StatusUnauthorized, wantCode: "unauthorized",
		},
		{
			name: "service only without delegation is allowed", allowServiceOnly: true,
			headers: base(),
		},
		{
			name: "delegation required when not service only", allowServiceOnly: false,
			headers:    base(),
			wantStatus: http.StatusUnauthorized, wantCode: "unauthorized",
		},
		{
			name: "valid delegation is accepted", allowServiceOnly: false,
			headers: func() map[string]string {
				h := base()
				h[DelegationHeader] = validDelegation
				return h
			}(),
			wantSub: "alice",
		},
		{
			name: "valid delegation is accepted on service endpoint", allowServiceOnly: true,
			headers: func() map[string]string {
				h := base()
				h[DelegationHeader] = validDelegation
				return h
			}(),
			wantSub: "alice",
		},
		{
			name: "expired delegation is rejected", allowServiceOnly: false,
			headers: func() map[string]string {
				h := base()
				h[DelegationHeader] = expiredDelegation
				return h
			}(),
			wantStatus: http.StatusUnauthorized, wantCode: "unauthorized",
		},
		{
			name: "forged delegation is rejected", allowServiceOnly: false,
			headers: func() map[string]string {
				h := base()
				h[DelegationHeader] = forgedDelegation
				return h
			}(),
			wantStatus: http.StatusUnauthorized, wantCode: "unauthorized",
		},
		{
			name: "invalid delegation is rejected even on service endpoint", allowServiceOnly: true,
			headers: func() map[string]string {
				h := base()
				h[DelegationHeader] = forgedDelegation
				return h
			}(),
			wantStatus: http.StatusUnauthorized, wantCode: "unauthorized",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			claims, perr := VerifyPlatformAuth(withHeaders(tc.headers), testPlatformToken, key, testNow, DefaultClockSkew, tc.allowServiceOnly)
			if tc.wantStatus == 0 {
				if perr != nil {
					t.Fatalf("unexpected error: %v", perr)
				}
				if claims.Sub != tc.wantSub {
					t.Fatalf("claims.Sub = %q, want %q", claims.Sub, tc.wantSub)
				}
				return
			}
			if perr == nil {
				t.Fatalf("expected status %d (%s), got success claims=%+v", tc.wantStatus, tc.wantCode, claims)
			}
			if perr.HTTPStatus != tc.wantStatus || perr.Code != tc.wantCode {
				t.Fatalf("error = %d/%s, want %d/%s", perr.HTTPStatus, perr.Code, tc.wantStatus, tc.wantCode)
			}
		})
	}

	// The platform errors serialize with the frozen envelope and retryable flag.
	rec := httptest.NewRecorder()
	WritePlatformError(rec, NewPlatformError(http.StatusUnauthorized, "unauthorized", "nope", false))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d", rec.Code)
	}
	env := decodePlatformError(t, rec.Body.Bytes())
	if env.Error.Code != "unauthorized" || env.Error.Retryable {
		t.Fatalf("error envelope = %+v", env)
	}
}

func TestRequireDelegatedOwner(t *testing.T) {
	claims := DelegationClaims{Sub: "alice"}
	if perr := RequireDelegatedOwner(claims, "alice"); perr != nil {
		t.Fatalf("matching owner rejected: %v", perr)
	}
	for _, owner := range []string{"bob", "", "   "} {
		perr := RequireDelegatedOwner(claims, owner)
		if perr == nil {
			t.Fatalf("owner %q was accepted", owner)
		}
		if perr.HTTPStatus != http.StatusForbidden || perr.Code != "forbidden" {
			t.Fatalf("owner %q: error = %d/%s, want 403/forbidden", owner, perr.HTTPStatus, perr.Code)
		}
	}
	if perr := RequireDelegatedOwner(DelegationClaims{}, "alice"); perr == nil {
		t.Fatal("an empty delegation subject was accepted")
	}
}
