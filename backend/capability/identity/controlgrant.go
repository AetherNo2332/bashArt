package identity

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"bashart/backend/capability/identity/api"
	"bashart/backend/capability/identity/principal"
)

// controlGrantKind mirrors the control-grant kind literal owned by the
// workergrant codec. The workergrant facade stays at its three-method export
// budget, so no fourth grant-kind constant is exported from it; the round-trip
// tests pin the two literals together.
const controlGrantKind = "control_grant"

// controlRevokedKey is the shared revocation-marker key of one control grant.
// The workergrant package reads the same key (through api.KV.Exists, as its
// Replay lookup) before accepting a control grant; tests on both sides pin the
// exact prefix so the writer and the reader cannot drift.
func controlRevokedKey(grantID string) string {
	return "bashart:identity:control-grant:revoked:" + grantID
}

// IssueControlGrant mints a 24-hour control grant bound to one target identity,
// its owning account, the target's ownership epoch and a read/write capability
// set.
//
// The existing fail-closed Authorize decision is the gate: the principal must
// be a live active user, the target kind must be registered, and the principal's
// capability ceiling must cover every capability the grant will carry. On top of
// that the grant may only bind the principal's own account: OwnerUserID must be
// the principal, any supplied Owners must name only the principal (an empty
// Owners is derived from it), TargetID must be non-empty and Epoch positive.
// Capabilities is the non-empty read/write subset the grant carries; when it is
// empty it is derived from Capability. Capability is also authorised when set,
// so a request that names one still has to fit the principal's ceiling. Manage
// and admin are never delegable by a control grant. The lifetime is fixed by
// the workergrant codec at 24 hours.
func (m *Module) IssueControlGrant(ctx context.Context, actor api.Principal, request api.AccessRequest) (api.Grant, error) {
	capabilities, err := controlGrantCapabilities(request)
	if err != nil {
		return api.Grant{}, err
	}
	if request.OwnerUserID == "" || request.OwnerUserID != actor.UserID {
		return api.Grant{}, fmt.Errorf("%w: a control grant owner must be the issuing principal", api.ErrDenied)
	}
	for _, owner := range request.Owners {
		if owner != actor.UserID {
			return api.Grant{}, fmt.Errorf("%w: a control grant cannot cross owners", api.ErrDenied)
		}
	}
	if strings.TrimSpace(request.TargetID) == "" {
		return api.Grant{}, fmt.Errorf("%w: a control grant needs a target id", api.ErrInvalid)
	}
	if request.Epoch <= 0 {
		return api.Grant{}, fmt.Errorf("%w: a control grant needs a positive epoch", api.ErrInvalid)
	}

	// Owners are derived from the principal: the control binding is the
	// principal's own account, and the existing decision never reads the new
	// binding fields.
	ceiling := highestControlCapability(capabilities)
	if request.Capability == principal.CapWrite {
		ceiling = principal.CapWrite
	}
	if err := m.Authorize(ctx, actor, api.AccessRequest{
		Kind:       request.Kind,
		Capability: ceiling,
		Owners:     []string{actor.UserID},
	}); err != nil {
		return api.Grant{}, err
	}

	return m.grants.Issue(ctx, api.GrantRequest{
		Kind:         controlGrantKind,
		UserID:       actor.UserID,
		TargetKind:   request.Kind,
		TargetID:     request.TargetID,
		OwnerUserID:  actor.UserID,
		Epoch:        request.Epoch,
		Capabilities: capabilities,
	})
}

// VerifyControlGrant authenticates raw as a control grant bound to exactly the
// target, owner, epoch and capabilities named by expected, then re-reads the
// owner account and requires it to be active. It does not spend a nonce: the
// same grant verifies repeatedly. A revocation-marker read failure, an
// unreadable account and every binding mismatch are refusals. Claims is zero on
// error.
func (m *Module) VerifyControlGrant(ctx context.Context, raw string, expected api.AccessRequest) (api.Claims, error) {
	claims, err := m.grants.VerifyControl(ctx, raw, expected)
	if err != nil {
		return api.Claims{}, err
	}
	if err := m.controlGrantOwnerActive(ctx, claims.UserID); err != nil {
		return api.Claims{}, err
	}
	return claims, nil
}

// RevokeControlGrant records the revocation marker of raw. The token must first
// authenticate and match expected; only the grant's subject/owner or an
// administrator (Role "admin", or an admin capability on an active principal)
// may revoke it. Revoking a grant that is already expired or already revoked is
// an idempotent nil for an authorised actor. The marker is written with the
// remaining lifetime and a failed write is returned as an error, never
// swallowed.
func (m *Module) RevokeControlGrant(ctx context.Context, actor api.Principal, expected api.AccessRequest, raw string) error {
	claims, err := m.grants.VerifyControl(ctx, raw, expected)
	if err != nil {
		// The workergrant verifier returns claims with the error only for an
		// authentic, bound grant that is expired or already revoked. Both are
		// idempotent outcomes; anything else is returned unchanged.
		if claims.GrantID == "" || !(errors.Is(err, api.ErrUnauthenticated) || errors.Is(err, api.ErrDenied)) {
			return err
		}
		return authorizeControlGrantRevocation(actor, claims)
	}
	if err := authorizeControlGrantRevocation(actor, claims); err != nil {
		return err
	}
	now := m.deps.Now().UTC()
	ttl := claims.ExpiresAt.Sub(now)
	if ttl <= 0 {
		return nil
	}
	if _, err := m.deps.KV.Remember(ctx, controlRevokedKey(claims.GrantID), ttl); err != nil {
		return fmt.Errorf("%w: control grant revocation could not be recorded", api.ErrUnavailable)
	}
	return nil
}

// controlGrantCapabilities normalizes the capability set a control grant will
// carry: Capabilities when non-empty, otherwise the single Capability, both
// deduplicated, non-empty and drawn from read and write only. Every other value
// is a refusal. Capability is still validated when Capabilities is set, since
// the issue path also authorizes it.
func controlGrantCapabilities(request api.AccessRequest) ([]api.Capability, error) {
	requested := request.Capabilities
	if len(requested) == 0 {
		if request.Capability == "" {
			return nil, fmt.Errorf("%w: a control grant needs at least one read or write capability", api.ErrInvalid)
		}
		requested = []api.Capability{request.Capability}
	}
	if capability := request.Capability; capability != "" && capability != principal.CapRead && capability != principal.CapWrite {
		return nil, fmt.Errorf("%w: a control grant cannot carry capability %q", api.ErrDenied, capability)
	}
	capabilities := make([]api.Capability, 0, len(requested))
	seen := make(map[api.Capability]bool, len(requested))
	for _, capability := range requested {
		if capability != principal.CapRead && capability != principal.CapWrite {
			return nil, fmt.Errorf("%w: a control grant cannot carry capability %q", api.ErrDenied, capability)
		}
		if seen[capability] {
			continue
		}
		seen[capability] = true
		capabilities = append(capabilities, capability)
	}
	return capabilities, nil
}

// highestControlCapability picks the strongest capability the grant carries so
// one Authorize decision covers the whole ladder (write covers read).
func highestControlCapability(capabilities []api.Capability) api.Capability {
	for _, capability := range capabilities {
		if capability == principal.CapWrite {
			return principal.CapWrite
		}
	}
	return principal.CapRead
}

// controlGrantOwnerActive re-reads the owner account on every verification: a
// grant minted while the account was active stops verifying as soon as the row
// leaves the active status. A missing account is unauthenticated; a
// persistence failure is unavailable. Neither is a pass.
func (m *Module) controlGrantOwnerActive(ctx context.Context, userID string) error {
	user, err := m.deps.Directory.UserByID(ctx, userID)
	if err != nil {
		if errors.Is(err, api.ErrUnauthenticated) {
			return fmt.Errorf("%w: control grant account could not be verified", api.ErrUnauthenticated)
		}
		return fmt.Errorf("%w: control grant account lookup failed", api.ErrUnavailable)
	}
	if user.Status != statusActive {
		return fmt.Errorf("%w: account status %q", api.ErrDenied, user.Status)
	}
	return nil
}

// authorizeControlGrantRevocation accepts the active grant subject/owner, or an
// active administrator identified by the account role or an admin capability.
func authorizeControlGrantRevocation(actor api.Principal, claims api.Claims) error {
	if actor.UserID == "" || actor.Status != statusActive {
		return fmt.Errorf("%w: the revoking principal is not an active account", api.ErrDenied)
	}
	if actor.UserID == claims.UserID || actor.UserID == claims.OwnerUserID {
		return nil
	}
	if actor.Role == roleAdmin {
		return nil
	}
	for _, capability := range actor.Capabilities {
		if capability == principal.CapAdmin {
			return nil
		}
	}
	return fmt.Errorf("%w: only the grant subject, its owner or an administrator may revoke it", api.ErrDenied)
}
