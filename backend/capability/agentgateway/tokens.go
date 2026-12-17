package agentgateway

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
)

// Token constants mirror backend/assembly/agentworker_contract.go and B02.
// They are intentionally duplicated here so the gateway is independently
// buildable and testable while the shared helper is assembly-private.
const (
	delegationAudience  = "agent-worker"
	approvalAudience    = "agent-platform"
	delegationTokenType = "AgentDelegation"
	approvalTokenType   = "AgentApproval"
	delegationScope     = "agent"
)

type tokenHeader struct {
	Alg string `json:"alg"`
	Typ string `json:"typ"`
	V   int    `json:"v"`
}

type delegationClaims struct {
	V     int    `json:"v"`
	Aud   string `json:"aud"`
	Sub   string `json:"sub"`
	Sid   string `json:"sid,omitempty"`
	Scope string `json:"scope"`
	Iat   int64  `json:"iat"`
	Exp   int64  `json:"exp"`
}

type approvalTarget struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

type approvalClaims struct {
	V                 int            `json:"v"`
	Aud               string         `json:"aud"`
	ApprovalID        string         `json:"approval_id"`
	OwnerUserID       string         `json:"owner_user_id"`
	RunID             string         `json:"run_id"`
	OperationID       string         `json:"operation_id"`
	Target            approvalTarget `json:"target"`
	DefinitionID      string         `json:"definition_id"`
	DefinitionVersion int            `json:"definition_version"`
	ToolName          string         `json:"tool_name"`
	ToolVersion       int            `json:"tool_version"`
	CallDigest        string         `json:"call_digest"`
	Iat               int64          `json:"iat"`
	Exp               int64          `json:"exp"`
}

func tokenB64(data []byte) string { return base64.RawURLEncoding.EncodeToString(data) }

// signToken emits base64url(header).base64url(payload).base64url(HMAC-SHA256)
// with the exact header/payload shapes frozen by B02.
func signToken(typ string, payload any, key []byte) (string, error) {
	if len(key) == 0 {
		return "", errors.New("agentgateway: token signing key is empty")
	}
	header, err := json.Marshal(tokenHeader{Alg: "HS256", Typ: typ, V: 1})
	if err != nil {
		return "", err
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	signed := tokenB64(header) + "." + tokenB64(body)
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(signed))
	return signed + "." + tokenB64(mac.Sum(nil)), nil
}

// verifyToken checks structure, header type, signature bytes, version and
// iat/exp (with skew), and returns the raw payload for typed decoding.
func verifyToken(token, typ string, key []byte, now time.Time, skew time.Duration) (json.RawMessage, error) {
	if strings.TrimSpace(token) == "" || len(key) == 0 {
		return nil, errors.New("agentgateway: missing token or key")
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, errors.New("agentgateway: malformed token")
	}
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, errors.New("agentgateway: malformed token header")
	}
	bodyBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, errors.New("agentgateway: malformed token payload")
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, errors.New("agentgateway: malformed token signature")
	}
	var header tokenHeader
	if err := json.Unmarshal(headerBytes, &header); err != nil || header.Alg != "HS256" || header.Typ != typ || header.V != 1 {
		return nil, errors.New("agentgateway: unexpected token header")
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(parts[0] + "." + parts[1]))
	if subtle.ConstantTimeCompare(sig, mac.Sum(nil)) != 1 {
		return nil, errors.New("agentgateway: token signature is invalid")
	}
	if skew < 0 {
		skew = 0
	}
	skewSeconds := int64(skew / time.Second)
	var envelope struct {
		V   int    `json:"v"`
		Aud string `json:"aud"`
		Iat int64  `json:"iat"`
		Exp int64  `json:"exp"`
	}
	if err := json.Unmarshal(bodyBytes, &envelope); err != nil || envelope.V != 1 {
		return nil, errors.New("agentgateway: unsupported token version")
	}
	nowUnix := now.Unix()
	if envelope.Exp <= 0 || nowUnix > envelope.Exp+skewSeconds {
		return nil, errors.New("agentgateway: token is expired")
	}
	if envelope.Iat > 0 && envelope.Iat > nowUnix+skewSeconds {
		return nil, errors.New("agentgateway: token issued in the future")
	}
	return json.RawMessage(bodyBytes), nil
}

func signDelegation(key []byte, claims delegationClaims) (string, error) {
	claims.V = 1
	if claims.Aud == "" {
		claims.Aud = delegationAudience
	}
	if claims.Scope == "" {
		claims.Scope = delegationScope
	}
	if claims.Sub == "" || claims.Aud != delegationAudience || claims.Scope != delegationScope || claims.Exp <= 0 {
		return "", errors.New("agentgateway: invalid delegation claims")
	}
	return signToken(delegationTokenType, claims, key)
}

func verifyDelegation(token string, key []byte, now time.Time, skew time.Duration) (delegationClaims, error) {
	raw, err := verifyToken(token, delegationTokenType, key, now, skew)
	if err != nil {
		return delegationClaims{}, err
	}
	var claims delegationClaims
	if err := json.Unmarshal(raw, &claims); err != nil {
		return delegationClaims{}, errors.New("agentgateway: invalid delegation payload")
	}
	if claims.V != 1 || claims.Sub == "" || claims.Aud != delegationAudience || claims.Scope != delegationScope {
		return delegationClaims{}, errors.New("agentgateway: invalid delegation claims")
	}
	return claims, nil
}

func signApproval(key []byte, claims approvalClaims) (string, error) {
	claims.V = 1
	if claims.Aud == "" {
		claims.Aud = approvalAudience
	}
	if claims.ApprovalID == "" || claims.OwnerUserID == "" || claims.RunID == "" || claims.OperationID == "" ||
		claims.ToolName == "" || claims.ToolVersion < 1 || claims.CallDigest == "" || claims.DefinitionVersion < 1 ||
		claims.Target.Type == "" || claims.Target.ID == "" || claims.Exp <= 0 {
		return "", errors.New("agentgateway: invalid approval claims")
	}
	return signToken(approvalTokenType, claims, key)
}

func verifyApproval(token string, key []byte, now time.Time, skew time.Duration) (approvalClaims, error) {
	raw, err := verifyToken(token, approvalTokenType, key, now, skew)
	if err != nil {
		return approvalClaims{}, err
	}
	var claims approvalClaims
	if err := json.Unmarshal(raw, &claims); err != nil {
		return approvalClaims{}, errors.New("agentgateway: invalid approval payload")
	}
	if claims.V != 1 || claims.Aud != approvalAudience || claims.OwnerUserID == "" || claims.RunID == "" ||
		claims.OperationID == "" || claims.ToolName == "" || claims.ToolVersion < 1 || claims.CallDigest == "" ||
		claims.DefinitionVersion < 1 || claims.Target.Type == "" || claims.Target.ID == "" {
		return approvalClaims{}, errors.New("agentgateway: invalid approval claims")
	}
	return claims, nil
}

// platformError is the frozen platform v1 JSON error envelope payload.
type platformError struct {
	status    int
	code      string
	message   string
	retryable bool
}

func (e *platformError) Error() string {
	if e == nil {
		return ""
	}
	return e.code + ": " + e.message
}

// verifyPlatformAuth mirrors the shared platform auth helper: contract
// version, constant-time service token and (unless allowServiceOnly) a valid
// user delegation. A supplied delegation is always verified, even on
// service-only endpoints.
func verifyPlatformAuth(r *http.Request, serviceToken string, delegationKey []byte, now time.Time, skew time.Duration, allowServiceOnly bool) (delegationClaims, *platformError) {
	if r == nil {
		return delegationClaims{}, &platformError{status: http.StatusUnauthorized, code: "unauthorized", message: "missing request"}
	}
	if strings.TrimSpace(r.Header.Get(ContractVersionHeader)) != ContractVersion {
		return delegationClaims{}, &platformError{status: http.StatusUpgradeRequired, code: "contract_version_unsupported", message: "agent worker contract version is not supported"}
	}
	if serviceToken == "" {
		return delegationClaims{}, &platformError{status: http.StatusUnauthorized, code: "unauthorized", message: "platform service token is not configured"}
	}
	raw := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(raw, "Bearer ") ||
		subtle.ConstantTimeCompare([]byte(strings.TrimSpace(strings.TrimPrefix(raw, "Bearer "))), []byte(serviceToken)) != 1 {
		return delegationClaims{}, &platformError{status: http.StatusUnauthorized, code: "unauthorized", message: "platform service authentication failed"}
	}
	token := strings.TrimSpace(r.Header.Get(DelegationHeader))
	if token == "" {
		if allowServiceOnly {
			return delegationClaims{}, nil
		}
		return delegationClaims{}, &platformError{status: http.StatusUnauthorized, code: "unauthorized", message: "user delegation is required"}
	}
	claims, err := verifyDelegation(token, delegationKey, now, skew)
	if err != nil {
		return delegationClaims{}, &platformError{status: http.StatusUnauthorized, code: "unauthorized", message: "user delegation is invalid or expired"}
	}
	return claims, nil
}

// requireDelegatedOwner enforces that a body's owner_user_id equals the
// delegated subject. It is the frozen 403 forbidden semantic.
func requireDelegatedOwner(claims delegationClaims, ownerUserID string) *platformError {
	if claims.Sub == "" || strings.TrimSpace(ownerUserID) == "" || claims.Sub != ownerUserID {
		return &platformError{status: http.StatusForbidden, code: "forbidden", message: "owner does not match the delegated subject"}
	}
	return nil
}
