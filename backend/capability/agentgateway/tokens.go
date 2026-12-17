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

// Wire constants frozen by the B02 worker contract for the HS256
// AgentDelegation and AgentApproval tokens. Both the Go verifier and the Node
// worker use these values; this package is the single Go source.
const (
	DelegationAudience  = "agent-worker"
	ApprovalAudience    = "agent-platform"
	DelegationTokenType = "AgentDelegation"
	ApprovalTokenType   = "AgentApproval"
	DelegationScope     = "agent"
)

// ErrApprovalExpired classifies an AgentApproval credential whose signed
// expiry is in the past (or absent). Other verification failures such as a
// forged signature, wrong token type or invalid claims never match it.
var ErrApprovalExpired = errors.New("agentgateway: approval credential has expired")

// errTokenExpired is the internal expiry cause shared by delegation and
// approval verification; only VerifyApproval maps it to ErrApprovalExpired.
var errTokenExpired = errors.New("agentgateway: token is expired")

// tokenHeader is the frozen HS256 token header shape.
type tokenHeader struct {
	Alg string `json:"alg"`
	Typ string `json:"typ"`
	V   int    `json:"v"`
}

// DelegationClaims is the signed user delegation claim set for the platform
// and gateway v1 worker contract.
type DelegationClaims struct {
	V     int    `json:"v"`
	Aud   string `json:"aud"`
	Sub   string `json:"sub"`
	Sid   string `json:"sid,omitempty"`
	Scope string `json:"scope"`
	Iat   int64  `json:"iat"`
	Exp   int64  `json:"exp"`
}

// ApprovalTarget is the frozen target binding inside an approval credential.
type ApprovalTarget struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

// ApprovalClaims is the signed AgentApproval credential bound to one exact
// run, operation, tool and target.
type ApprovalClaims struct {
	V                 int            `json:"v"`
	Aud               string         `json:"aud"`
	ApprovalID        string         `json:"approval_id"`
	OwnerUserID       string         `json:"owner_user_id"`
	RunID             string         `json:"run_id"`
	OperationID       string         `json:"operation_id"`
	Target            ApprovalTarget `json:"target"`
	DefinitionID      string         `json:"definition_id"`
	DefinitionVersion int            `json:"definition_version"`
	ToolName          string         `json:"tool_name"`
	ToolVersion       int            `json:"tool_version"`
	CallDigest        string         `json:"call_digest"`
	Iat               int64          `json:"iat"`
	Exp               int64          `json:"exp"`
}

func tokenB64(data []byte) string { return base64.RawURLEncoding.EncodeToString(data) }

// SignToken emits base64url(header).base64url(payload).base64url(HMAC-SHA256)
// with the exact header/payload shapes frozen by B02. Production flows should
// use SignDelegation or SignApproval; SignToken exposes the same wire codec so
// verification can be exercised with deliberately non-conforming claim sets.
func SignToken(typ string, payload any, key []byte) (string, error) {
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
		return nil, errTokenExpired
	}
	if envelope.Iat > 0 && envelope.Iat > nowUnix+skewSeconds {
		return nil, errors.New("agentgateway: token issued in the future")
	}
	return json.RawMessage(bodyBytes), nil
}

// SignDelegation signs a user delegation for the platform service. Empty aud
// and scope default to the frozen values; the claim set must otherwise be
// complete and unexpired at signing time.
func SignDelegation(key []byte, claims DelegationClaims) (string, error) {
	claims.V = 1
	if claims.Aud == "" {
		claims.Aud = DelegationAudience
	}
	if claims.Scope == "" {
		claims.Scope = DelegationScope
	}
	if claims.Sub == "" || claims.Aud != DelegationAudience || claims.Scope != DelegationScope || claims.Exp <= 0 {
		return "", errors.New("agentgateway: invalid delegation claims")
	}
	return SignToken(DelegationTokenType, claims, key)
}

// VerifyDelegation verifies a user delegation token and returns its claims.
func VerifyDelegation(token string, key []byte, now time.Time, skew time.Duration) (DelegationClaims, error) {
	raw, err := verifyToken(token, DelegationTokenType, key, now, skew)
	if err != nil {
		return DelegationClaims{}, err
	}
	var claims DelegationClaims
	if err := json.Unmarshal(raw, &claims); err != nil {
		return DelegationClaims{}, errors.New("agentgateway: invalid delegation payload")
	}
	if claims.V != 1 || claims.Sub == "" || claims.Aud != DelegationAudience || claims.Scope != DelegationScope {
		return DelegationClaims{}, errors.New("agentgateway: invalid delegation claims")
	}
	return claims, nil
}

// SignApproval signs an AgentApproval credential for an eligible approval. Empty
// aud defaults to the frozen value; all binding fields and a positive exp are
// required.
func SignApproval(key []byte, claims ApprovalClaims) (string, error) {
	claims.V = 1
	if claims.Aud == "" {
		claims.Aud = ApprovalAudience
	}
	if claims.ApprovalID == "" || claims.OwnerUserID == "" || claims.RunID == "" || claims.OperationID == "" ||
		claims.ToolName == "" || claims.ToolVersion < 1 || claims.CallDigest == "" || claims.DefinitionVersion < 1 ||
		claims.Target.Type == "" || claims.Target.ID == "" || claims.Exp <= 0 {
		return "", errors.New("agentgateway: invalid approval claims")
	}
	return SignToken(ApprovalTokenType, claims, key)
}

// VerifyApproval verifies an AgentApproval credential and returns its claims.
// A correctly signed credential past its expiry returns ErrApprovalExpired;
// every other verification failure returns a distinct error.
func VerifyApproval(token string, key []byte, now time.Time, skew time.Duration) (ApprovalClaims, error) {
	raw, err := verifyToken(token, ApprovalTokenType, key, now, skew)
	if err != nil {
		if errors.Is(err, errTokenExpired) {
			return ApprovalClaims{}, ErrApprovalExpired
		}
		return ApprovalClaims{}, err
	}
	var claims ApprovalClaims
	if err := json.Unmarshal(raw, &claims); err != nil {
		return ApprovalClaims{}, errors.New("agentgateway: invalid approval payload")
	}
	if claims.V != 1 || claims.Aud != ApprovalAudience || claims.OwnerUserID == "" || claims.RunID == "" ||
		claims.OperationID == "" || claims.ToolName == "" || claims.ToolVersion < 1 || claims.CallDigest == "" ||
		claims.DefinitionVersion < 1 || claims.Target.Type == "" || claims.Target.ID == "" {
		return ApprovalClaims{}, errors.New("agentgateway: invalid approval claims")
	}
	return claims, nil
}

// PlatformError is the frozen platform v1 JSON error payload. HTTPStatus,
// Code, Message and Retryable form the error envelope written by
// WritePlatformError; secret values never belong in Message.
type PlatformError struct {
	HTTPStatus int
	Code       string
	Message    string
	Retryable  bool
}

// NewPlatformError builds one classified platform/gateway error.
func NewPlatformError(status int, code, message string, retryable bool) *PlatformError {
	return &PlatformError{HTTPStatus: status, Code: code, Message: message, Retryable: retryable}
}

func (e *PlatformError) Error() string {
	if e == nil {
		return ""
	}
	return e.Code + ": " + e.Message
}

// VerifyPlatformAuth validates the shared service identity and (unless
// allowServiceOnly) the user delegation. A valid service token never replaces
// user delegation for user-scoped platform execution; a supplied delegation is
// always verified, even on service-only endpoints.
func VerifyPlatformAuth(r *http.Request, serviceToken string, delegationKey []byte, now time.Time, skew time.Duration, allowServiceOnly bool) (DelegationClaims, *PlatformError) {
	if r == nil {
		return DelegationClaims{}, NewPlatformError(http.StatusUnauthorized, "unauthorized", "missing request", false)
	}
	if strings.TrimSpace(r.Header.Get(ContractVersionHeader)) != ContractVersion {
		return DelegationClaims{}, NewPlatformError(http.StatusUpgradeRequired, "contract_version_unsupported", "agent worker contract version is not supported", false)
	}
	if serviceToken == "" {
		return DelegationClaims{}, NewPlatformError(http.StatusUnauthorized, "unauthorized", "platform service token is not configured", false)
	}
	raw := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(raw, "Bearer ") ||
		subtle.ConstantTimeCompare([]byte(strings.TrimSpace(strings.TrimPrefix(raw, "Bearer "))), []byte(serviceToken)) != 1 {
		return DelegationClaims{}, NewPlatformError(http.StatusUnauthorized, "unauthorized", "platform service authentication failed", false)
	}
	token := strings.TrimSpace(r.Header.Get(DelegationHeader))
	if token == "" {
		if allowServiceOnly {
			return DelegationClaims{}, nil
		}
		return DelegationClaims{}, NewPlatformError(http.StatusUnauthorized, "unauthorized", "user delegation is required", false)
	}
	claims, err := VerifyDelegation(token, delegationKey, now, skew)
	if err != nil {
		return DelegationClaims{}, NewPlatformError(http.StatusUnauthorized, "unauthorized", "user delegation is invalid or expired", false)
	}
	return claims, nil
}

// RequireDelegatedOwner enforces that a body's owner_user_id equals the
// delegated subject. It is the frozen 403 forbidden semantic.
func RequireDelegatedOwner(claims DelegationClaims, ownerUserID string) *PlatformError {
	if claims.Sub == "" || strings.TrimSpace(ownerUserID) == "" || claims.Sub != ownerUserID {
		return NewPlatformError(http.StatusForbidden, "forbidden", "owner does not match the delegated subject", false)
	}
	return nil
}
