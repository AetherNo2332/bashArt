// Package agentgateway is the public Go edge for the Node Agent worker.
//
// It authenticates the caller, signs a per-request user delegation, forwards
// the B01 public /agent/* surface to the private Node management API without
// interpreting its response bodies, and attaches the Go-signed approval
// credential on an eligible approve decision. It also serves the service-only
// platform owner check. It never reads or writes Agent tables, never schedules
// work, and never falls back to the retired Go agent loop.
//
// The domain root is a thin aggregate: the contract lives in api/, the
// credential rules in token/, the operation journal in operations/ and the
// HTTP transport in surface/http.
package agentgateway

import (
	"time"

	"bashart/backend/capability/agentgateway/api"
	"bashart/backend/capability/agentgateway/token"
)

// Public aliases only; the rules stay in the capability's own subpackages.
type (
	DelegationClaims = api.DelegationClaims
	ApprovalClaims   = api.ApprovalClaims
	ApprovalTarget   = api.ApprovalTarget
	ApprovalBinding  = api.ApprovalBinding
	ApprovalExpiry   = api.ApprovalExpiry
	PlatformError    = api.PlatformError
	Config           = api.Config
)

const (
	ContractVersion          = api.ContractVersion
	ContractVersionHeader    = api.ContractVersionHeader
	UserIDHeader             = api.UserIDHeader
	SessionIDHeader          = api.SessionIDHeader
	DelegationHeader         = api.DelegationHeader
	RequestIDHeader          = api.RequestIDHeader
	ApprovalCredentialHeader = api.ApprovalCredentialHeader
	PlatformBasePath         = api.PlatformBasePath
	OwnerCheckPath           = api.OwnerCheckPath
	DelegationAudience       = api.DelegationAudience
	ApprovalAudience         = api.ApprovalAudience
	DelegationTokenType      = api.DelegationTokenType
	ApprovalTokenType        = api.ApprovalTokenType
	DelegationScope          = api.DelegationScope
	DefaultDelegationTTL     = api.DefaultDelegationTTL
	DefaultApprovalTTL       = api.DefaultApprovalTTL
	DefaultClockSkew         = api.DefaultClockSkew
)

// The credential codec is forwarded from the token subpackage: every caller
// of the capability signs and verifies the same frozen wire format.
func SignToken(typ string, payload any, key []byte) (string, error) {
	return token.SignToken(typ, payload, key)
}

// SignDelegation signs a user delegation for the platform service.
func SignDelegation(key []byte, claims api.DelegationClaims) (string, error) {
	return token.SignDelegation(key, claims)
}

// VerifyDelegation verifies a user delegation token and returns its claims.
func VerifyDelegation(raw string, key []byte, now time.Time, skew time.Duration) (api.DelegationClaims, error) {
	return token.VerifyDelegation(raw, key, now, skew)
}

// SignApproval signs an AgentApproval credential for an eligible approval.
func SignApproval(key []byte, claims api.ApprovalClaims) (string, error) {
	return token.SignApproval(key, claims)
}

// VerifyApproval verifies an AgentApproval credential and returns its claims.
func VerifyApproval(raw string, key []byte, now time.Time, skew time.Duration) (api.ApprovalClaims, error) {
	return token.VerifyApproval(raw, key, now, skew)
}

// AuthenticatePlatform applies the frozen platform v1 authentication order:
// the contract version, the shared service credential and then the optional
// user delegation.
func AuthenticatePlatform(contractVersion, authorization, delegation, serviceToken string, delegationKey []byte, now time.Time, skew time.Duration, allowServiceOnly bool) (api.DelegationClaims, *api.PlatformError) {
	return token.AuthenticatePlatform(contractVersion, authorization, delegation, serviceToken, delegationKey, now, skew, allowServiceOnly)
}

// RequireDelegatedOwner enforces that a body's owner_user_id equals the
// delegated subject.
func RequireDelegatedOwner(claims api.DelegationClaims, ownerUserID string) *api.PlatformError {
	return token.RequireDelegatedOwner(claims, ownerUserID)
}
