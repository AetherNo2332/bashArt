package token

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/agentgateway/api"
)

const (
	testDelegationKey = "delegation-signing-key-for-tests"
	testApprovalKey   = "approval-signing-key-for-tests"
)

var testNow = time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

func testDelegationToken(t *testing.T, subject, sessionID string, issued, expires time.Time) string {
	t.Helper()
	token, err := SignDelegation([]byte(testDelegationKey), api.DelegationClaims{
		Aud: api.DelegationAudience, Sub: subject, Sid: sessionID, Scope: api.DelegationScope,
		Iat: issued.Unix(), Exp: expires.Unix(),
	})
	if err != nil {
		t.Fatalf("sign delegation: %v", err)
	}
	return token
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

func TestDelegationToken_WireFormatAndVerification(t *testing.T) {
	expires := testNow.Add(api.DefaultDelegationTTL)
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

	claims, err := VerifyDelegation(token, []byte(testDelegationKey), testNow, api.DefaultClockSkew)
	if err != nil {
		t.Fatalf("verify delegation: %v", err)
	}
	if claims.Sub != "alice" || claims.Sid != "login-session-1" || claims.V != 1 ||
		claims.Aud != api.DelegationAudience || claims.Scope != api.DelegationScope ||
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
	expires := testNow.Add(api.DefaultDelegationTTL)
	token := testDelegationToken(t, "alice", "login-session-1", testNow, expires)
	key := []byte(testDelegationKey)

	t.Run("forged signature", func(t *testing.T) {
		parts := strings.Split(token, ".")
		forged := parts[0] + "." + parts[1] + "." + tokenB64([]byte("not-the-real-signature"))
		if _, err := VerifyDelegation(forged, key, testNow, api.DefaultClockSkew); err == nil {
			t.Fatal("forged signature was accepted")
		}
	})
	t.Run("signed with another key", func(t *testing.T) {
		other, err := SignDelegation([]byte("some-other-delegation-key"), api.DelegationClaims{
			Sub: "alice", Iat: testNow.Unix(), Exp: expires.Unix(),
		})
		if err != nil {
			t.Fatalf("sign with other key: %v", err)
		}
		if _, err := VerifyDelegation(other, key, testNow, api.DefaultClockSkew); err == nil {
			t.Fatal("token signed with a different key was accepted")
		}
	})
	t.Run("tampered payload", func(t *testing.T) {
		parts := strings.Split(token, ".")
		claims, err := SignDelegation(key, api.DelegationClaims{
			Sub: "mallory", Iat: testNow.Unix(), Exp: expires.Unix(),
		})
		if err != nil {
			t.Fatalf("sign tampered claims: %v", err)
		}
		tampered := strings.Split(claims, ".")
		// Keep Alice's signature but substitute Mallory's payload.
		replaced := parts[0] + "." + tampered[1] + "." + parts[2]
		if _, err := VerifyDelegation(replaced, key, testNow, api.DefaultClockSkew); err == nil {
			t.Fatal("tampered payload was accepted")
		}
	})
	t.Run("expired and skew boundary", func(t *testing.T) {
		if _, err := VerifyDelegation(token, key, testNow.Add(api.DefaultDelegationTTL+api.DefaultClockSkew), api.DefaultClockSkew); err != nil {
			t.Fatalf("token at the skew boundary should be accepted: %v", err)
		}
		if _, err := VerifyDelegation(token, key, testNow.Add(api.DefaultDelegationTTL+api.DefaultClockSkew+time.Second), api.DefaultClockSkew); err == nil {
			t.Fatal("expired delegation was accepted")
		}
	})
	t.Run("issued in the future", func(t *testing.T) {
		future, err := SignDelegation(key, api.DelegationClaims{
			Sub: "alice", Iat: testNow.Add(20 * time.Second).Unix(), Exp: expires.Unix(),
		})
		if err != nil {
			t.Fatalf("sign future token: %v", err)
		}
		if _, err := VerifyDelegation(future, key, testNow, api.DefaultClockSkew); err == nil {
			t.Fatal("future-issued delegation was accepted")
		}
	})
	t.Run("unsupported claims version", func(t *testing.T) {
		// Same signature path, but the signed payload declares v=2.
		bad, err := SignToken(api.DelegationTokenType, api.DelegationClaims{
			V: 2, Aud: api.DelegationAudience, Sub: "alice", Scope: api.DelegationScope,
			Iat: testNow.Unix(), Exp: expires.Unix(),
		}, key)
		if err != nil {
			t.Fatalf("sign v2 token: %v", err)
		}
		if _, err := VerifyDelegation(bad, key, testNow, api.DefaultClockSkew); err == nil {
			t.Fatal("delegation with unknown payload version was accepted")
		}
	})
	t.Run("wrong token type", func(t *testing.T) {
		approval, err := SignApproval(key, api.ApprovalClaims{
			ApprovalID: "appr_1", OwnerUserID: "alice", RunID: "run_1", OperationID: "op_1",
			Target: api.ApprovalTarget{Type: "asset", ID: "asset_1"}, DefinitionID: "critique.agent",
			DefinitionVersion: 2, ToolName: "critique.review.cancel", ToolVersion: 1,
			CallDigest: "digest-abc", Iat: testNow.Unix(), Exp: expires.Unix(),
		})
		if err != nil {
			t.Fatalf("sign approval: %v", err)
		}
		if _, err := VerifyDelegation(approval, key, testNow, api.DefaultClockSkew); err == nil {
			t.Fatal("an approval token was accepted as a delegation")
		}
	})
	t.Run("missing token", func(t *testing.T) {
		if _, err := VerifyDelegation("", key, testNow, api.DefaultClockSkew); err == nil {
			t.Fatal("empty delegation was accepted")
		}
	})
}

func TestApprovalToken_WireFormatAndVerification(t *testing.T) {
	expires := testNow.Add(10 * time.Minute)
	claims := api.ApprovalClaims{
		Aud: api.ApprovalAudience, ApprovalID: "appr_1", OwnerUserID: "alice", RunID: "run_1",
		OperationID: "op_1", Target: api.ApprovalTarget{Type: "asset", ID: "asset_1"},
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

	verified, err := VerifyApproval(token, []byte(testApprovalKey), testNow, api.DefaultClockSkew)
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

	if _, err := VerifyApproval(token, []byte("another-approval-key"), testNow, api.DefaultClockSkew); err == nil {
		t.Fatal("approval token verified with the wrong key")
	}
	parts := strings.Split(token, ".")
	forged := parts[0] + "." + parts[1] + "." + tokenB64([]byte("forged"))
	if _, err := VerifyApproval(forged, []byte(testApprovalKey), testNow, api.DefaultClockSkew); err == nil {
		t.Fatal("approval token with a forged signature was accepted")
	}
	if _, err := VerifyApproval(token, []byte(testApprovalKey), expires.Add(api.DefaultClockSkew+time.Second), api.DefaultClockSkew); err == nil {
		t.Fatal("expired approval token was accepted")
	}
	if _, err := VerifyDelegation(token, []byte(testApprovalKey), testNow, api.DefaultClockSkew); err == nil {
		t.Fatal("approval token was accepted as a delegation")
	}
	if _, err := SignApproval([]byte(testApprovalKey), api.ApprovalClaims{
		ApprovalID: "appr_1", OwnerUserID: "alice", RunID: "run_1", OperationID: "op_1",
		Target: api.ApprovalTarget{Type: "asset", ID: "asset_1"}, DefinitionID: "critique.agent",
		DefinitionVersion: 2, ToolName: "critique.review.cancel", ToolVersion: 1,
		Exp: expires.Unix(),
	}); err == nil {
		t.Fatal("approval claims without a call digest were signed")
	}
}

func TestApprovalToken_ExpiredSentinel(t *testing.T) {
	expires := testNow.Add(10 * time.Minute)
	claims := api.ApprovalClaims{
		Aud: api.ApprovalAudience, ApprovalID: "appr_1", OwnerUserID: "alice", RunID: "run_1",
		OperationID: "op_1", Target: api.ApprovalTarget{Type: "asset", ID: "asset_1"},
		DefinitionID: "critique.agent", DefinitionVersion: 2,
		ToolName: "critique.review.cancel", ToolVersion: 1,
		CallDigest: "digest-abc", Iat: testNow.Unix(), Exp: expires.Unix(),
	}
	key := []byte(testApprovalKey)
	token, err := SignApproval(key, claims)
	if err != nil {
		t.Fatalf("sign approval: %v", err)
	}
	if _, err := VerifyApproval(token, key, expires.Add(api.DefaultClockSkew), api.DefaultClockSkew); err != nil {
		t.Fatalf("approval at the skew boundary should be accepted: %v", err)
	}
	if _, err := VerifyApproval(token, key, expires.Add(api.DefaultClockSkew+time.Second), api.DefaultClockSkew); !errors.Is(err, api.ErrApprovalExpired) {
		t.Fatalf("expired approval err = %v, want ErrApprovalExpired", err)
	}

	wrongKey, err := SignApproval([]byte("another-approval-key"), claims)
	if err != nil {
		t.Fatalf("sign with wrong key: %v", err)
	}
	parts := strings.Split(token, ".")
	forged := parts[0] + "." + parts[1] + "." + tokenB64([]byte("forged"))
	delegation, err := SignToken(api.DelegationTokenType, api.DelegationClaims{
		V: 1, Aud: api.DelegationAudience, Sub: "alice", Scope: api.DelegationScope,
		Iat: testNow.Unix(), Exp: expires.Unix(),
	}, key)
	if err != nil {
		t.Fatalf("sign delegation envelope with approval key: %v", err)
	}
	badVersion, err := SignToken(api.ApprovalTokenType, struct {
		V   int    `json:"v"`
		Aud string `json:"aud"`
		Exp int64  `json:"exp"`
	}{V: 2, Aud: api.ApprovalAudience, Exp: expires.Unix()}, key)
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
			if _, err := VerifyApproval(tc.token, key, tc.at.Add(-time.Hour), 0); err == nil || errors.Is(err, api.ErrApprovalExpired) {
				t.Fatalf("err = %v, want non-expiry failure", err)
			}
		})
	}

	// A delegation that expires is not misclassified as an approval expiry.
	expiredDelegation := testDelegationToken(t, "alice", "", testNow, testNow.Add(time.Minute))
	if _, err := VerifyDelegation(expiredDelegation, []byte(testDelegationKey), testNow.Add(2*time.Minute+api.DefaultClockSkew), api.DefaultClockSkew); err == nil || errors.Is(err, api.ErrApprovalExpired) {
		t.Fatalf("expired delegation err = %v, want non-approval failure", err)
	}
}

func TestRequireDelegatedOwner(t *testing.T) {
	claims := api.DelegationClaims{Sub: "alice"}
	if perr := RequireDelegatedOwner(claims, "alice"); perr != nil {
		t.Fatalf("matching owner rejected: %v", perr)
	}
	for _, owner := range []string{"bob", "", "   "} {
		perr := RequireDelegatedOwner(claims, owner)
		if perr == nil {
			t.Fatalf("owner %q was accepted", owner)
		}
		if perr.HTTPStatus != api.StatusForbidden || perr.Code != "forbidden" {
			t.Fatalf("owner %q: error = %d/%s, want 403/forbidden", owner, perr.HTTPStatus, perr.Code)
		}
	}
	if perr := RequireDelegatedOwner(api.DelegationClaims{}, "alice"); perr == nil {
		t.Fatal("an empty delegation subject was accepted")
	}
}

func TestNew_RejectsMissingKeysAndCopiesThem(t *testing.T) {
	if _, err := New(Deps{}); err == nil {
		t.Fatal("an empty key was accepted")
	}
	if _, err := New(Deps{DelegationKey: []byte(testDelegationKey)}); err == nil {
		t.Fatal("a missing approval key was accepted")
	}
	if _, err := New(Deps{ApprovalKey: []byte(testApprovalKey)}); err == nil {
		t.Fatal("a missing delegation key was accepted")
	}
	// The keys are copied, so a later mutation of the caller's slice cannot
	// change what an already-built authority signs with.
	delegationKey := []byte(testDelegationKey)
	approvalKey := []byte(testApprovalKey)
	authority, err := New(Deps{DelegationKey: delegationKey, ApprovalKey: approvalKey})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	delegationKey[0] = 'X'
	approvalKey[0] = 'X'
	signed, err := authority.SignDelegation(api.DelegationClaims{
		Sub: "alice", Iat: testNow.Unix(), Exp: testNow.Add(time.Hour).Unix(),
	})
	if err != nil {
		t.Fatalf("sign with the bound delegation key: %v", err)
	}
	if _, err := VerifyDelegation(signed, []byte(testDelegationKey), testNow, api.DefaultClockSkew); err != nil {
		t.Fatalf("the bound delegation key was mutated through the caller slice: %v", err)
	}
	approval, err := authority.SignApproval(api.ApprovalClaims{
		ApprovalID: "appr_1", OwnerUserID: "alice", RunID: "run_1", OperationID: "op_1",
		Target: api.ApprovalTarget{Type: "asset", ID: "asset_1"}, DefinitionID: "critique.agent",
		DefinitionVersion: 2, ToolName: "critique.review.cancel", ToolVersion: 1,
		CallDigest: "digest-abc", Iat: testNow.Unix(), Exp: testNow.Add(time.Hour).Unix(),
	})
	if err != nil {
		t.Fatalf("sign with the bound approval key: %v", err)
	}
	if _, err := VerifyApproval(approval, []byte(testApprovalKey), testNow, api.DefaultClockSkew); err != nil {
		t.Fatalf("the bound approval key was mutated through the caller slice: %v", err)
	}
}
