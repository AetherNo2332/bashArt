package agentgateway

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"bashart/backend/capability/agentgateway/api"
	"bashart/backend/capability/agentgateway/token"
	"bashart/backend/foundation/identity"
	"bashart/backend/foundation/outbound"
)

// Module is the agent gateway aggregate. It holds the validated Node base URL,
// the credential authority and the one live account port; every operation it
// exposes is transport-neutral, so the HTTP surface never owns a rule.
//
// The module is immutable after New and safe for concurrent use.
type Module struct {
	baseURL       *url.URL
	platformToken string
	delegationTTL time.Duration
	approvalTTL   time.Duration
	clockSkew     time.Duration
	credentials   *token.T
	owners        api.OwnerIdentity
	now           func() time.Time
}

// New validates every dependency and builds the gateway module. Missing or
// invalid configuration fails closed at construction instead of at first
// request.
func New(deps api.Deps) (*Module, error) {
	cfg := deps.Config
	base, err := parseNodeBaseURL(cfg.NodeBaseURL)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.PlatformToken) == "" {
		return nil, errors.New("agentgateway: PlatformToken is required")
	}
	if len(cfg.DelegationKey) == 0 {
		return nil, errors.New("agentgateway: DelegationKey is required")
	}
	if len(cfg.ApprovalKey) == 0 {
		return nil, errors.New("agentgateway: ApprovalKey is required")
	}
	delegationTTL := cfg.DelegationTTL
	if delegationTTL == 0 {
		delegationTTL = api.DefaultDelegationTTL
	}
	if delegationTTL < time.Second {
		return nil, errors.New("agentgateway: DelegationTTL must be at least one second")
	}
	approvalTTL := cfg.ApprovalTTL
	if approvalTTL == 0 {
		approvalTTL = api.DefaultApprovalTTL
	}
	if approvalTTL < time.Second {
		return nil, errors.New("agentgateway: ApprovalTTL must be at least one second")
	}
	skew := cfg.ClockSkew
	if skew == 0 && !cfg.ClockSkewSet {
		skew = api.DefaultClockSkew
	}
	if skew < 0 {
		return nil, errors.New("agentgateway: ClockSkew must not be negative")
	}
	if deps.OwnerIdentity == nil {
		return nil, errors.New("agentgateway: OwnerIdentity is required")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	credentials, err := token.New(token.Deps{
		DelegationKey: cfg.DelegationKey,
		ApprovalKey:   cfg.ApprovalKey,
	})
	if err != nil {
		return nil, err
	}
	return &Module{
		baseURL:       base,
		platformToken: cfg.PlatformToken,
		delegationTTL: delegationTTL,
		approvalTTL:   approvalTTL,
		clockSkew:     skew,
		credentials:   credentials,
		owners:        deps.OwnerIdentity,
		now:           now,
	}, nil
}

// SignDelegation signs the per-request user delegation for one principal.
// The delegation is bound to the principal, its session and the delegation
// lifetime the module was built with.
func (m *Module) SignDelegation(principal identity.Principal) (string, error) {
	now := m.now()
	return m.credentials.SignDelegation(api.DelegationClaims{
		V:     1,
		Aud:   api.DelegationAudience,
		Sub:   principal.UserID,
		Sid:   principal.SessionID,
		Scope: api.DelegationScope,
		Iat:   now.Unix(),
		Exp:   now.Add(m.delegationTTL).Unix(),
	})
}

// ApprovalCredential mints the signed AgentApproval credential for one
// approval binding. It reports ok=false when the binding is not eligible for
// a fresh credential (a stale, expired or incomplete pending row); a signing
// failure is returned as an error.
func (m *Module) ApprovalCredential(binding api.ApprovalBinding) (credential string, ok bool, err error) {
	now := m.now()
	if !eligibleForApproval(binding, now) {
		return "", false, nil
	}
	claims, ok := m.approvalClaimsFor(binding, now)
	if !ok {
		return "", false, nil
	}
	signed, err := m.credentials.SignApproval(claims)
	if err != nil {
		return "", false, err
	}
	return signed, true, nil
}

// TaskPrincipal resolves the live owner account for the service-only owner
// check. The identity capability owns the decision; the module only forwards
// the narrow port and its classified errors.
func (m *Module) TaskPrincipal(ctx context.Context, userID string) (identity.Principal, error) {
	return m.owners.TaskPrincipal(ctx, userID)
}

// AuthenticatePlatform applies the platform v1 authentication order with the
// capability's own service token and delegation key. Each failure is reported
// with its own sentinel, so the HTTP surface maps it to the frozen platform
// error envelope.
func (m *Module) AuthenticatePlatform(contractVersion, authorization, delegation string, allowServiceOnly bool) (api.DelegationClaims, *api.PlatformError) {
	return m.credentials.AuthenticatePlatform(contractVersion, authorization, delegation,
		m.platformToken, m.now(), m.clockSkew, allowServiceOnly)
}

// NodeBaseURL returns the private Node management base URL the HTTP surface
// forwards to. The caller receives its own copy.
func (m *Module) NodeBaseURL() *url.URL {
	base := *m.baseURL
	return &base
}

// eligibleForApproval reports whether a pending approval may receive a fresh
// signed credential. It requires every bound field and a still-future expiry.
func eligibleForApproval(binding api.ApprovalBinding, now time.Time) bool {
	if binding.Status != "pending" || !binding.ExpiresAt.Valid || !binding.ExpiresAt.Time.After(now) {
		return false
	}
	return nonEmpty(binding.RunID) && nonEmpty(binding.OperationID) &&
		nonEmpty(binding.Target.Type) && nonEmpty(binding.Target.ID) &&
		nonEmpty(binding.DefinitionID) && binding.DefinitionVersion >= 1 &&
		nonEmpty(binding.ToolName) && binding.ToolVersion >= 1 &&
		nonEmpty(binding.CallDigest)
}

// approvalClaimsFor builds the frozen AgentApproval claims for an eligible
// binding. exp is min(approval.expires_at, now+ApprovalTTL) and must be in
// the future; iat is the issuing clock.
func (m *Module) approvalClaimsFor(binding api.ApprovalBinding, now time.Time) (api.ApprovalClaims, bool) {
	if !eligibleForApproval(binding, now) {
		return api.ApprovalClaims{}, false
	}
	nowUnix := now.Unix()
	exp := binding.ExpiresAt.Time.Unix()
	if capExp := now.Add(m.approvalTTL).Unix(); capExp < exp {
		exp = capExp
	}
	if exp <= nowUnix {
		return api.ApprovalClaims{}, false
	}
	return api.ApprovalClaims{
		V:                 1,
		Aud:               api.ApprovalAudience,
		ApprovalID:        binding.ID,
		OwnerUserID:       binding.OwnerUserID,
		RunID:             binding.RunID,
		OperationID:       binding.OperationID,
		Target:            api.ApprovalTarget{Type: binding.Target.Type, ID: binding.Target.ID},
		DefinitionID:      binding.DefinitionID,
		DefinitionVersion: binding.DefinitionVersion,
		ToolName:          binding.ToolName,
		ToolVersion:       binding.ToolVersion,
		CallDigest:        binding.CallDigest,
		Iat:               nowUnix,
		Exp:               exp,
	}, true
}

func nonEmpty(value string) bool { return strings.TrimSpace(value) != "" }

// parseNodeBaseURL validates the private Node management base URL. It uses
// the single outbound URL validator with explicit private and insecure
// allowances while keeping the stricter control-URL checks below.
func parseNodeBaseURL(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("agentgateway: NodeBaseURL is required")
	}
	// NodeBaseURL is trusted internal wiring (loopback/private Node is valid),
	// so it uses the single outbound URL validator with explicit private and
	// insecure allowances while keeping the stricter control-URL checks below.
	u, err := outbound.CheckURL(raw, outbound.Policy{AllowPrivate: true, AllowInsecure: true})
	if err != nil {
		return nil, fmt.Errorf("agentgateway: invalid NodeBaseURL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New("agentgateway: NodeBaseURL must use http or https")
	}
	if u.Host == "" || u.Hostname() == "" {
		return nil, errors.New("agentgateway: NodeBaseURL must include a host")
	}
	if u.Opaque != "" {
		return nil, errors.New("agentgateway: NodeBaseURL must be an absolute http(s) URL")
	}
	if u.User != nil {
		return nil, errors.New("agentgateway: NodeBaseURL must not contain userinfo")
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, errors.New("agentgateway: NodeBaseURL must not contain a query or fragment")
	}
	owned := *u
	return &owned, nil
}
