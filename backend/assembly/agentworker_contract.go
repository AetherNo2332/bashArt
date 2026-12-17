package assembly

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
)

// Agent Worker R02b v1 contract constants. B04/B05/B06 share only this file
// for wire authentication and approval/delegation token formats; business
// policy remains in each endpoint's owning file.
const (
	agentWorkerContractVersion = "1"

	agentWorkerContractHeader   = "X-Bashart-Agent-Contract-Version"
	agentWorkerUserHeader       = "X-Bashart-Agent-User-ID"
	agentWorkerLoginHeader      = "X-Bashart-Agent-Session-ID"
	agentWorkerDelegationHeader = "X-Bashart-Agent-Delegation"
	agentWorkerRequestIDHeader  = "X-Bashart-Agent-Request-ID"
	agentWorkerApprovalHeader   = "X-Bashart-Agent-Approval-Credential"

	agentWorkerPlatformBase = "/internal/platform/agent/v1"
)

// agentWorkerError is the frozen platform/gateway JSON error shape.
type agentWorkerError struct {
	HTTPStatus int
	Code       string
	Message    string
	Retryable  bool
}

func (e *agentWorkerError) Error() string {
	if e == nil {
		return ""
	}
	return e.Code + ": " + e.Message
}

func newAgentWorkerError(status int, code, message string, retryable bool) *agentWorkerError {
	return &agentWorkerError{HTTPStatus: status, Code: code, Message: message, Retryable: retryable}
}

func writeAgentWorkerError(w http.ResponseWriter, err error) {
	var e *agentWorkerError
	if !errors.As(err, &e) || e == nil {
		e = newAgentWorkerError(http.StatusInternalServerError, "internal", "internal error", false)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(e.HTTPStatus)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{
		"code": e.Code, "message": e.Message, "retryable": e.Retryable,
	}})
}

func agentWorkerWriteJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

type agentWorkerTokenHeader struct {
	Alg string `json:"alg"`
	Typ string `json:"typ"`
	V   int    `json:"v"`
}

type agentDelegationClaims struct {
	V     int    `json:"v"`
	Aud   string `json:"aud"`
	Sub   string `json:"sub"`
	Sid   string `json:"sid,omitempty"`
	Scope string `json:"scope"`
	Iat   int64  `json:"iat"`
	Exp   int64  `json:"exp"`
}

type agentApprovalTarget struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

type agentApprovalClaims struct {
	V                 int                 `json:"v"`
	Aud               string              `json:"aud"`
	ApprovalID        string              `json:"approval_id"`
	OwnerUserID       string              `json:"owner_user_id"`
	RunID             string              `json:"run_id"`
	OperationID       string              `json:"operation_id"`
	Target            agentApprovalTarget `json:"target"`
	DefinitionID      string              `json:"definition_id"`
	DefinitionVersion int                 `json:"definition_version"`
	ToolName          string              `json:"tool_name"`
	ToolVersion       int                 `json:"tool_version"`
	CallDigest        string              `json:"call_digest"`
	Iat               int64               `json:"iat"`
	Exp               int64               `json:"exp"`
}

const (
	agentDelegationTokenType = "AgentDelegation"
	agentApprovalTokenType   = "AgentApproval"
	agentApprovalAudience    = "agent-platform"
	agentDelegationAudience  = "agent-worker"
	agentDefaultClockSkew    = 5 * time.Second
)

func agentWorkerB64(data []byte) string { return base64.RawURLEncoding.EncodeToString(data) }

func agentWorkerSignToken(typ string, payload any, key []byte) (string, error) {
	if len(key) == 0 {
		return "", errors.New("agent worker token key is empty")
	}
	header, err := json.Marshal(agentWorkerTokenHeader{Alg: "HS256", Typ: typ, V: 1})
	if err != nil {
		return "", err
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	signed := agentWorkerB64(header) + "." + agentWorkerB64(body)
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(signed))
	return signed + "." + agentWorkerB64(mac.Sum(nil)), nil
}

func agentWorkerVerifyToken(token, typ string, key []byte, now time.Time, skew time.Duration) (json.RawMessage, error) {
	if strings.TrimSpace(token) == "" || len(key) == 0 {
		return nil, errors.New("missing token or key")
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, errors.New("malformed token")
	}
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, errors.New("malformed token header")
	}
	bodyBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, errors.New("malformed token payload")
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, errors.New("malformed token signature")
	}
	var header agentWorkerTokenHeader
	if err := json.Unmarshal(headerBytes, &header); err != nil || header.Alg != "HS256" || header.Typ != typ || header.V != 1 {
		return nil, errors.New("unexpected token header")
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(parts[0] + "." + parts[1]))
	if subtle.ConstantTimeCompare(sig, mac.Sum(nil)) != 1 {
		return nil, errors.New("token signature is invalid")
	}
	if skew < 0 {
		skew = 0
	}
	var envelope struct {
		V   int    `json:"v"`
		Aud string `json:"aud"`
		Iat int64  `json:"iat"`
		Exp int64  `json:"exp"`
	}
	if err := json.Unmarshal(bodyBytes, &envelope); err != nil || envelope.V != 1 {
		return nil, errors.New("unsupported token version")
	}
	_ = envelope.Aud
	nowUnix := now.Unix()
	if envelope.Exp <= 0 || nowUnix > envelope.Exp+int64(skew/time.Second) {
		return nil, errors.New("token is expired")
	}
	if envelope.Iat > 0 && envelope.Iat > nowUnix+int64(skew/time.Second) {
		return nil, errors.New("token issued in the future")
	}
	return json.RawMessage(bodyBytes), nil
}

func agentWorkerSignDelegation(key []byte, claims agentDelegationClaims) (string, error) {
	claims.V = 1
	if claims.Aud == "" {
		claims.Aud = agentDelegationAudience
	}
	if claims.Scope == "" {
		claims.Scope = "agent"
	}
	if claims.Sub == "" || claims.Aud != agentDelegationAudience || claims.Scope != "agent" || claims.Exp <= 0 {
		return "", errors.New("invalid delegation claims")
	}
	return agentWorkerSignToken(agentDelegationTokenType, claims, key)
}

func agentWorkerVerifyDelegation(token string, key []byte, now time.Time, skew time.Duration) (agentDelegationClaims, error) {
	raw, err := agentWorkerVerifyToken(token, agentDelegationTokenType, key, now, skew)
	if err != nil {
		return agentDelegationClaims{}, err
	}
	var claims agentDelegationClaims
	if err := json.Unmarshal(raw, &claims); err != nil {
		return agentDelegationClaims{}, errors.New("invalid delegation payload")
	}
	if claims.V != 1 || claims.Sub == "" || claims.Aud != agentDelegationAudience || claims.Scope != "agent" {
		return agentDelegationClaims{}, errors.New("invalid delegation claims")
	}
	return claims, nil
}

func agentWorkerSignApproval(key []byte, claims agentApprovalClaims) (string, error) {
	claims.V = 1
	if claims.Aud == "" {
		claims.Aud = agentApprovalAudience
	}
	if claims.ApprovalID == "" || claims.OwnerUserID == "" || claims.RunID == "" || claims.OperationID == "" ||
		claims.ToolName == "" || claims.ToolVersion < 1 || claims.CallDigest == "" || claims.DefinitionVersion < 1 ||
		claims.Target.Type == "" || claims.Target.ID == "" || claims.Exp <= 0 {
		return "", errors.New("invalid approval claims")
	}
	return agentWorkerSignToken(agentApprovalTokenType, claims, key)
}

func agentWorkerVerifyApproval(token string, key []byte, now time.Time, skew time.Duration) (agentApprovalClaims, error) {
	raw, err := agentWorkerVerifyToken(token, agentApprovalTokenType, key, now, skew)
	if err != nil {
		return agentApprovalClaims{}, err
	}
	var claims agentApprovalClaims
	if err := json.Unmarshal(raw, &claims); err != nil {
		return agentApprovalClaims{}, errors.New("invalid approval payload")
	}
	if claims.V != 1 || claims.Aud != agentApprovalAudience || claims.OwnerUserID == "" || claims.RunID == "" ||
		claims.OperationID == "" || claims.ToolName == "" || claims.ToolVersion < 1 || claims.CallDigest == "" ||
		claims.DefinitionVersion < 1 || claims.Target.Type == "" || claims.Target.ID == "" {
		return agentApprovalClaims{}, errors.New("invalid approval claims")
	}
	return claims, nil
}

// agentWorkerPlatformAuth validates the shared service identity and (unless
// allowServiceOnly) the user delegation. A valid service token never replaces
// user delegation for user-scoped platform execution.
func agentWorkerPlatformAuth(r *http.Request, serviceToken, delegationKey string, now time.Time, skew time.Duration, allowServiceOnly bool) (agentDelegationClaims, error) {
	if r == nil {
		return agentDelegationClaims{}, newAgentWorkerError(http.StatusUnauthorized, "unauthorized", "missing request", false)
	}
	if strings.TrimSpace(r.Header.Get(agentWorkerContractHeader)) != agentWorkerContractVersion {
		return agentDelegationClaims{}, newAgentWorkerError(http.StatusUpgradeRequired, "contract_version_unsupported", "agent worker contract version is not supported", false)
	}
	if serviceToken == "" {
		return agentDelegationClaims{}, newAgentWorkerError(http.StatusUnauthorized, "unauthorized", "platform service token is not configured", false)
	}
	raw := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(raw, "Bearer ") ||
		subtle.ConstantTimeCompare([]byte(strings.TrimSpace(strings.TrimPrefix(raw, "Bearer "))), []byte(serviceToken)) != 1 {
		return agentDelegationClaims{}, newAgentWorkerError(http.StatusUnauthorized, "unauthorized", "platform service authentication failed", false)
	}
	token := strings.TrimSpace(r.Header.Get(agentWorkerDelegationHeader))
	if token == "" {
		if allowServiceOnly {
			return agentDelegationClaims{}, nil
		}
		return agentDelegationClaims{}, newAgentWorkerError(http.StatusUnauthorized, "unauthorized", "user delegation is required", false)
	}
	claims, err := agentWorkerVerifyDelegation(token, []byte(delegationKey), now, skew)
	if err != nil {
		return agentDelegationClaims{}, newAgentWorkerError(http.StatusUnauthorized, "unauthorized", "user delegation is invalid or expired", false)
	}
	return claims, nil
}

func agentWorkerRequireOwner(claims agentDelegationClaims, ownerUserID string) error {
	if claims.Sub == "" || strings.TrimSpace(ownerUserID) == "" || claims.Sub != ownerUserID {
		return newAgentWorkerError(http.StatusForbidden, "forbidden", "owner does not match the delegated subject", false)
	}
	return nil
}

// agentWorkerCanonicalJSON sorts object keys recursively, preserves array
// order and emits compact JSON. Both Node and Go use the resulting bytes for
// args digests and approval bindings.
func agentWorkerCanonicalJSON(raw []byte) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil {
		return nil, err
	}
	var normalized any
	switch v := value.(type) {
	case map[string]any:
		normalized = agentWorkerNormalizeMap(v)
	case []any:
		normalized = agentWorkerNormalizeArray(v)
	default:
		normalized = v
	}
	return json.Marshal(normalized)
}

func agentWorkerNormalizeMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		switch typed := v.(type) {
		case map[string]any:
			out[k] = agentWorkerNormalizeMap(typed)
		case []any:
			out[k] = agentWorkerNormalizeArray(typed)
		default:
			out[k] = typed
		}
	}
	return out
}

func agentWorkerNormalizeArray(in []any) []any {
	out := make([]any, len(in))
	for i, v := range in {
		switch typed := v.(type) {
		case map[string]any:
			out[i] = agentWorkerNormalizeMap(typed)
		case []any:
			out[i] = agentWorkerNormalizeArray(typed)
		default:
			out[i] = typed
		}
	}
	return out
}

func agentWorkerArgsDigest(raw json.RawMessage) (string, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = json.RawMessage("{}")
	}
	canonical, err := agentWorkerCanonicalJSON(raw)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}

// Keep sort imported for stable debug helpers in the shared package and guard
// accidental drift if a future canonicalizer uses it.
var _ = sort.Strings
var _ = fmt.Sprintf
