// axis: agentgateway.token | root: T

// Package token holds the credential rules of the agent gateway capability.
//
// It enforces one invariant: a caller may only act under a credential the
// capability itself signed, and a caller may only act on what it owns. It
// holds the frozen HS256 AgentDelegation / AgentApproval wire codec, the
// platform v1 authentication order (contract version, service credential,
// optional user delegation) and the owner-subject rule. It never performs IO,
// never reads a clock of its own and never decides a status code: the HTTP
// surface maps the classified failures to the frozen platform error envelope.
package token

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"bashart/backend/capability/agentgateway/api"
)

// Deps binds the credential authority to its keys.
type Deps struct {
	// DelegationKey signs and verifies the AgentDelegation token.
	DelegationKey []byte
	// ApprovalKey signs and verifies the AgentApproval credential.
	ApprovalKey []byte
}

// T is the credential authority bound to the delegation and approval keys. It
// is immutable after New and safe for concurrent use.
type T struct {
	delegationKey []byte
	approvalKey   []byte
}

// New validates the keys and returns the credential authority. The keys are
// copied, so a later mutation of the caller's slice cannot change what an
// already-built authority signs with.
func New(deps Deps) (*T, error) {
	if len(deps.DelegationKey) == 0 {
		return nil, errors.New("agentgateway: DelegationKey is required")
	}
	if len(deps.ApprovalKey) == 0 {
		return nil, errors.New("agentgateway: ApprovalKey is required")
	}
	return &T{
		delegationKey: append([]byte(nil), deps.DelegationKey...),
		approvalKey:   append([]byte(nil), deps.ApprovalKey...),
	}, nil
}

// SignDelegation signs a user delegation with the bound delegation key.
func (t *T) SignDelegation(claims api.DelegationClaims) (string, error) {
	return SignDelegation(t.delegationKey, claims)
}

// VerifyDelegation verifies a user delegation with the bound delegation key.
func (t *T) VerifyDelegation(raw string, now time.Time, skew time.Duration) (api.DelegationClaims, error) {
	return VerifyDelegation(raw, t.delegationKey, now, skew)
}

// SignApproval signs an AgentApproval credential with the bound approval key.
func (t *T) SignApproval(claims api.ApprovalClaims) (string, error) {
	return SignApproval(t.approvalKey, claims)
}

// VerifyApproval verifies an AgentApproval credential with the bound approval
// key. A correctly signed credential past its expiry reports
// api.ErrApprovalExpired.
func (t *T) VerifyApproval(raw string, now time.Time, skew time.Duration) (api.ApprovalClaims, error) {
	return VerifyApproval(raw, t.approvalKey, now, skew)
}

// AuthenticatePlatform applies the platform authentication order with the
// bound delegation key.
func (t *T) AuthenticatePlatform(contractVersion, authorization, delegation, serviceToken string, now time.Time, skew time.Duration, allowServiceOnly bool) (api.DelegationClaims, *api.PlatformError) {
	return AuthenticatePlatform(contractVersion, authorization, delegation, serviceToken, t.delegationKey, now, skew, allowServiceOnly)
}

// tokenHeader is the frozen HS256 token header shape.
type tokenHeader struct {
	Alg string `json:"alg"`
	Typ string `json:"typ"`
	V   int    `json:"v"`
}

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

func tokenB64(data []byte) string { return base64.RawURLEncoding.EncodeToString(data) }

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

// errTokenExpired is the internal expiry cause shared by delegation and
// approval verification; only VerifyApproval maps it to api.ErrApprovalExpired.
var errTokenExpired = errors.New("agentgateway: token is expired")

// SignDelegation signs a user delegation for the platform service. Empty aud
// and scope default to the frozen values; the claim set must otherwise be
// complete and unexpired at signing time.
func SignDelegation(key []byte, claims api.DelegationClaims) (string, error) {
	claims.V = 1
	if claims.Aud == "" {
		claims.Aud = api.DelegationAudience
	}
	if claims.Scope == "" {
		claims.Scope = api.DelegationScope
	}
	if claims.Sub == "" || claims.Aud != api.DelegationAudience || claims.Scope != api.DelegationScope || claims.Exp <= 0 {
		return "", errors.New("agentgateway: invalid delegation claims")
	}
	return SignToken(api.DelegationTokenType, claims, key)
}

// VerifyDelegation verifies a user delegation token and returns its claims.
func VerifyDelegation(raw string, key []byte, now time.Time, skew time.Duration) (api.DelegationClaims, error) {
	payload, err := verifyToken(raw, api.DelegationTokenType, key, now, skew)
	if err != nil {
		return api.DelegationClaims{}, err
	}
	var claims api.DelegationClaims
	if err := json.Unmarshal(payload, &claims); err != nil {
		return api.DelegationClaims{}, errors.New("agentgateway: invalid delegation payload")
	}
	if claims.V != 1 || claims.Sub == "" || claims.Aud != api.DelegationAudience || claims.Scope != api.DelegationScope {
		return api.DelegationClaims{}, errors.New("agentgateway: invalid delegation claims")
	}
	return claims, nil
}

// SignApproval signs an AgentApproval credential for an eligible approval. Empty
// aud defaults to the frozen value; all binding fields and a positive exp are
// required.
func SignApproval(key []byte, claims api.ApprovalClaims) (string, error) {
	claims.V = 1
	if claims.Aud == "" {
		claims.Aud = api.ApprovalAudience
	}
	if claims.ApprovalID == "" || claims.OwnerUserID == "" || claims.RunID == "" || claims.OperationID == "" ||
		claims.ToolName == "" || claims.ToolVersion < 1 || claims.CallDigest == "" || claims.DefinitionVersion < 1 ||
		claims.Target.Type == "" || claims.Target.ID == "" || claims.Exp <= 0 {
		return "", errors.New("agentgateway: invalid approval claims")
	}
	return SignToken(api.ApprovalTokenType, claims, key)
}

// VerifyApproval verifies an AgentApproval credential and returns its claims.
// A correctly signed credential past its expiry returns api.ErrApprovalExpired;
// every other verification failure returns a distinct error.
func VerifyApproval(raw string, key []byte, now time.Time, skew time.Duration) (api.ApprovalClaims, error) {
	payload, err := verifyToken(raw, api.ApprovalTokenType, key, now, skew)
	if err != nil {
		if errors.Is(err, errTokenExpired) {
			return api.ApprovalClaims{}, api.ErrApprovalExpired
		}
		return api.ApprovalClaims{}, err
	}
	var claims api.ApprovalClaims
	if err := json.Unmarshal(payload, &claims); err != nil {
		return api.ApprovalClaims{}, errors.New("agentgateway: invalid approval payload")
	}
	if claims.V != 1 || claims.Aud != api.ApprovalAudience || claims.OwnerUserID == "" || claims.RunID == "" ||
		claims.OperationID == "" || claims.ToolName == "" || claims.ToolVersion < 1 || claims.CallDigest == "" ||
		claims.DefinitionVersion < 1 || claims.Target.Type == "" || claims.Target.ID == "" {
		return api.ApprovalClaims{}, errors.New("agentgateway: invalid approval claims")
	}
	return claims, nil
}

// AuthenticatePlatform applies the frozen platform v1 authentication order:
// the contract version, the shared service credential and then the optional
// user delegation. A missing delegation is refused unless allowServiceOnly is
// set; a supplied delegation is always verified. Each failure is reported with
// its own sentinel so the HTTP surface can map it to the frozen platform error
// envelope.
func AuthenticatePlatform(contractVersion, authorization, delegation, serviceToken string, delegationKey []byte, now time.Time, skew time.Duration, allowServiceOnly bool) (api.DelegationClaims, *api.PlatformError) {
	if strings.TrimSpace(contractVersion) != api.ContractVersion {
		return api.DelegationClaims{}, platformError(api.StatusUpgradeRequired, "contract_version_unsupported",
			"agent worker contract version is not supported")
	}
	if serviceToken == "" {
		return api.DelegationClaims{}, platformError(api.StatusUnauthorized, "unauthorized",
			"platform service token is not configured")
	}
	raw := strings.TrimSpace(authorization)
	if !strings.HasPrefix(raw, "Bearer ") ||
		subtle.ConstantTimeCompare([]byte(strings.TrimSpace(strings.TrimPrefix(raw, "Bearer "))), []byte(serviceToken)) != 1 {
		return api.DelegationClaims{}, platformError(api.StatusUnauthorized, "unauthorized",
			"platform service authentication failed")
	}
	credential := strings.TrimSpace(delegation)
	if credential == "" {
		if allowServiceOnly {
			return api.DelegationClaims{}, nil
		}
		return api.DelegationClaims{}, platformError(api.StatusUnauthorized, "unauthorized",
			"user delegation is required")
	}
	claims, err := VerifyDelegation(credential, delegationKey, now, skew)
	if err != nil {
		return api.DelegationClaims{}, platformError(api.StatusUnauthorized, "unauthorized",
			"user delegation is invalid or expired")
	}
	return claims, nil
}

// RequireDelegatedOwner enforces that a body's owner_user_id equals the
// delegated subject. It is the frozen forbidden semantic.
func RequireDelegatedOwner(claims api.DelegationClaims, ownerUserID string) *api.PlatformError {
	if claims.Sub == "" || strings.TrimSpace(ownerUserID) == "" || claims.Sub != ownerUserID {
		return platformError(api.StatusForbidden, "forbidden", "owner does not match the delegated subject")
	}
	return nil
}

// platformError builds one classified platform failure.
func platformError(status int, code, message string) *api.PlatformError {
	return &api.PlatformError{HTTPStatus: status, Code: code, Message: message, Retryable: false}
}
