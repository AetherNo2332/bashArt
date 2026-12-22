// Package api is the contract surface of the agent gateway capability.
//
// It declares the frozen B02 worker contract (version 1): the wire constants,
// the signed credential claim sets, the Node approval binding the gateway
// verifies, the platform error envelope and the static configuration. It holds
// no rule, no clock and no IO: the credential rules live in the token
// subpackage, the orchestration in the module and the HTTP transport in
// surface/http.
package api

import (
	"bytes"
	"encoding/json"
	"time"
)

// Wire constants frozen by the B02 worker contract, version 1. This package is
// the single Go source; the Node worker and assembly use the same values.
const (
	// ContractVersion is the only contract version this gateway speaks.
	ContractVersion = "1"

	ContractVersionHeader    = "X-Bashart-Agent-Contract-Version"
	UserIDHeader             = "X-Bashart-Agent-User-ID"
	SessionIDHeader          = "X-Bashart-Agent-Session-ID"
	DelegationHeader         = "X-Bashart-Agent-Delegation"
	RequestIDHeader          = "X-Bashart-Agent-Request-ID"
	ApprovalCredentialHeader = "X-Bashart-Agent-Approval-Credential"

	// PlatformBasePath is the Node -> Go platform v1 prefix.
	PlatformBasePath = "/internal/platform/agent/v1"
	// OwnerCheckPath is the service-only owner check mounted by assembly.
	OwnerCheckPath = PlatformBasePath + "/owner/check"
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

// Defaults for optional Config durations.
const (
	DefaultDelegationTTL = 24 * time.Hour
	DefaultApprovalTTL   = 30 * time.Minute
	DefaultClockSkew     = 5 * time.Second
)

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

// ApprovalExpiry is the Node approval row's expires_at value. It accepts an
// RFC3339 (nano) string, a positive Unix-seconds number or a positive
// Unix-milliseconds number. Anything else is invalid, which makes the approval
// ineligible rather than accidentally extending it.
type ApprovalExpiry struct {
	Time  time.Time
	Valid bool
}

// UnmarshalJSON accepts the Node JSON representation of expires_at: an RFC3339
// (nano) string, or a positive Unix-seconds / Unix-milliseconds number.
// Anything else is invalid, which makes the approval ineligible rather than
// accidentally extending it.
func (t *ApprovalExpiry) UnmarshalJSON(data []byte) error {
	t.Time = time.Time{}
	t.Valid = false
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	if trimmed[0] == '"' {
		var value string
		if err := json.Unmarshal(trimmed, &value); err != nil {
			return err
		}
		if value == "" {
			return nil
		}
		parsed, err := time.Parse(time.RFC3339Nano, value)
		if err != nil {
			return err
		}
		t.Time = parsed
		t.Valid = true
		return nil
	}
	var raw int64
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return err
	}
	if raw <= 0 {
		return nil
	}
	// Distinguish epoch milliseconds (JS Date.now()) from epoch seconds; no
	// realistic approval expiry expressed in seconds reaches 1e12.
	if raw >= 1_000_000_000_000 {
		t.Time = time.UnixMilli(raw).UTC()
	} else {
		t.Time = time.Unix(raw, 0).UTC()
	}
	t.Valid = true
	return nil
}

// ApprovalBinding is the subset of the Node-owned approval row that Go needs
// to verify ownership and mint a credential bound to the exact operation.
type ApprovalBinding struct {
	ID                string         `json:"id"`
	OwnerUserID       string         `json:"owner_user_id"`
	RunID             string         `json:"run_id"`
	OperationID       string         `json:"operation_id"`
	Target            ApprovalTarget `json:"target"`
	DefinitionID      string         `json:"definition_id"`
	DefinitionVersion int            `json:"definition_version"`
	ToolName          string         `json:"tool_name"`
	ToolVersion       int            `json:"tool_version"`
	CallDigest        string         `json:"call_digest"`
	Status            string         `json:"status"`
	ExpiresAt         ApprovalExpiry `json:"expires_at"`
	Summary           string         `json:"summary"`
}

// PlatformError is the frozen platform v1 JSON error payload. HTTPStatus,
// Code, Message and Retryable form the error envelope written by the HTTP
// surface; secret values never belong in Message.
type PlatformError struct {
	HTTPStatus int
	Code       string
	Message    string
	Retryable  bool
}

// Error renders the classified envelope as "code: message".
func (e *PlatformError) Error() string {
	if e == nil {
		return ""
	}
	return e.Code + ": " + e.Message
}

// Config is the static configuration of the gateway. Secrets are used only to
// build request headers and are never written to logs, errors or responses.
type Config struct {
	// NodeBaseURL is the private base URL of the Agent worker, for example
	// http://127.0.0.1:4310. It must be an absolute http(s) URL without
	// userinfo, query or fragment. An optional path prefix is preserved.
	NodeBaseURL string
	// PlatformToken is the shared service credential the Node worker presents
	// to Go platform endpoints and that owner/check verifies.
	PlatformToken string
	// DelegationKey signs the AgentDelegation token placed on every forwarded
	// public request.
	DelegationKey []byte
	// ApprovalKey signs the AgentApproval credential attached to an eligible
	// approve decision.
	ApprovalKey []byte
	// DelegationTTL is the lifetime of a freshly signed delegation. Zero uses
	// DefaultDelegationTTL (86400 seconds).
	DelegationTTL time.Duration
	// ApprovalTTL caps a signed approval credential's lifetime. Zero uses
	// DefaultApprovalTTL. The effective exp is min(approval.expires_at,
	// now+ApprovalTTL).
	ApprovalTTL time.Duration
	// ClockSkew is the skew allowed when verifying the platform service token
	// request's optional delegation. When ClockSkewSet is false, zero uses
	// DefaultClockSkew (5s). When ClockSkewSet is true, ClockSkew is used as
	// given, so an explicit zero disables the skew allowance.
	ClockSkew time.Duration
	// ClockSkewSet marks ClockSkew as explicitly chosen, distinguishing an
	// explicit zero from an unset zero. The composition root sets it when it
	// forwards an already-parsed configuration value.
	ClockSkewSet bool
}
