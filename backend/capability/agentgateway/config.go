// Package agentgateway is the public Go edge for the Node Agent worker.
//
// It authenticates the caller, signs a per-request user delegation, forwards
// the B01 public /agent/* surface to the private Node management API without
// interpreting its response bodies, and attaches the Go-signed approval
// credential on an eligible approve decision. It also serves the service-only
// platform owner check. It never reads or writes Agent tables, never schedules
// work, and never falls back to the retired Go agent loop.
package agentgateway

import (
	"context"
	"net/http"
	"time"

	identityapi "bashart/backend/capability/identity/api"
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

	internalApprovalPathPrefix = "/internal/agent/approvals/"
	publicAgentPrefix          = "/agent/"
)

// Defaults for optional Config durations.
const (
	DefaultDelegationTTL = 24 * time.Hour
	DefaultApprovalTTL   = 30 * time.Minute
	DefaultClockSkew     = 5 * time.Second
)

// Bounds on bodies the gateway itself has to inspect. Forwarded request and
// response bodies are otherwise streamed without gateway-level buffering.
const (
	maxDecideBodyBytes         = 1 << 16
	maxIntrospectionBodyBytes  = 1 << 20
	maxOwnerCheckBodyBytes     = 1 << 16
	defaultResponseHeaderLimit = 30 * time.Second
)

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

// OwnerIdentity is the narrow live Identity active-account port used by
// owner/check. *identity.Module satisfies it; only TaskPrincipal is needed.
//
// TaskPrincipal mints a principal for an active account and returns
// identityapi.ErrUnauthenticated for a missing account and
// identityapi.ErrDenied for an inactive one. The gateway maps those to the
// frozen platform errors not_found and owner_inactive respectively.
type OwnerIdentity interface {
	TaskPrincipal(ctx context.Context, userID string) (identityapi.Principal, error)
}

// Deps is the complete dependency statement of the gateway.
type Deps struct {
	Config Config
	// HTTPClient is optional. New uses its Transport (if any), forces Timeout
	// to zero so SSE responses are never cut off, drops any cookie jar, and
	// refuses redirects so trust headers cannot be replayed to another host.
	HTTPClient *http.Client
	// Now is the clock; optional, defaults to time.Now.
	Now func() time.Time
	// ResolveRequest authenticates the public Bearer/cookie session. assembly
	// injects the existing resolveRequestPrincipal so this package imports
	// neither the identity implementation nor the old agent package.
	ResolveRequest func(*http.Request) (identityapi.Principal, error)
	// OwnerIdentity is the live Identity active-account check for owner/check.
	OwnerIdentity OwnerIdentity
	// RequestID returns the per-request correlation ID; optional, defaults to
	// a crypto-random 128-bit hex ID.
	RequestID func() (string, error)
	// Logf is an optional logger. It receives no secrets, tokens, cookies,
	// approval credentials or request bodies.
	Logf func(format string, args ...any)
}
