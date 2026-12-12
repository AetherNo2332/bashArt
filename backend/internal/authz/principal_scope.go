package authz

import (
	"context"
	"errors"
	"strings"
	"time"

	"yingce/backend/internal/identity"
)

// PrincipalScopeResolver resolves the caller's own user scope without reading
// storage. It deliberately supports only ScopeUser: workspace and team scopes
// must arrive together with their member storage and a real resolver.
//
// The resolver never widens the principal snapshot. It copies the principal
// capabilities, keeps the principal owner, and stamps a short expiry from the
// injected clock so query adapters cannot treat a scope as permanent authority.
type PrincipalScopeResolver struct {
	now func() time.Time
	ttl time.Duration
}

// defaultPrincipalScopeTTL keeps a resolved query scope short-lived. Query
// adapters must resolve again for later requests instead of caching authority.
const defaultPrincipalScopeTTL = 5 * time.Minute

// PrincipalScopeOptions wires the storage-free user scope resolver.
type PrincipalScopeOptions struct {
	Now func() time.Time
	TTL time.Duration
}

// NewPrincipalScopeResolver returns a resolver using the system clock and a
// five-minute TTL by default.
func NewPrincipalScopeResolver(options PrincipalScopeOptions) *PrincipalScopeResolver {
	now := options.Now
	if now == nil {
		now = time.Now
	}
	ttl := options.TTL
	if ttl <= 0 {
		ttl = defaultPrincipalScopeTTL
	}
	return &PrincipalScopeResolver{now: now, ttl: ttl}
}

var (
	ErrPrincipalScopeUnavailable = errors.New("authz: principal scope resolver unavailable")
	ErrScopeForbidden            = errors.New("authz: scope does not belong to the caller")
)

var _ ScopeResolver = (*PrincipalScopeResolver)(nil)

// Resolve maps ScopeUser to the caller's own owner scope. A forged scope ID, a
// foreign owner, an unknown kind, an empty principal, or an empty capability
// snapshot fails closed.
func (r *PrincipalScopeResolver) Resolve(ctx context.Context, principal identity.Principal, scope ScopeRef) (ResolvedScope, error) {
	if r == nil || r.now == nil {
		return ResolvedScope{}, ErrPrincipalScopeUnavailable
	}
	if ctx == nil {
		return ResolvedScope{}, ErrScopeContextRequired
	}
	if err := ctx.Err(); err != nil {
		return ResolvedScope{}, err
	}
	if err := validatePrincipalScopeInput(principal); err != nil {
		return ResolvedScope{}, err
	}
	if !scope.Valid() {
		return ResolvedScope{}, ErrInvalidScope
	}
	if scope.Kind != ScopeUser {
		return ResolvedScope{}, ErrScopeUnregistered
	}
	if principal.Owner.Kind != identity.OwnerUser || scope.ID != principal.Owner.ID {
		return ResolvedScope{}, ErrScopeForbidden
	}
	if !principal.Capabilities.Valid() {
		return ResolvedScope{}, ErrInvalidCapability
	}
	now := r.now()
	if now.IsZero() {
		return ResolvedScope{}, ErrScopeClockRequired
	}
	return ResolvedScope{
		Owner:        principal.Owner,
		Capabilities: principal.Capabilities.Clone(),
		ExpiresAt:    now.Add(r.ttl),
	}, nil
}

func validatePrincipalScopeInput(principal identity.Principal) error {
	if strings.TrimSpace(principal.Subject()) == "" || !principal.Actor.Valid() || !principal.Owner.Valid() {
		return ErrInvalidPrincipal
	}
	return nil
}

// NarrowPrincipal is the only authz-approved entry point for narrowing a
// principal to an already-resolved scope. Query adapters must call this instead
// of assembling identity.Principal{Owner: ..., Capabilities: ...} themselves.
//
// resolved must come from ScopeRegistry.Resolve or ResolveSet, which binds any
// grant to the requested scope target; this function only re-checks the
// principal-facing bounds.
//
// It changes only Owner and Capabilities. Actor, ClientID, and legacy fields
// stay untouched so the caller identity cannot be rewritten by a scope
// resolution result.
func NarrowPrincipal(principal identity.Principal, resolved ResolvedScope) (identity.Principal, error) {
	return narrowPrincipalAt(principal, resolved, time.Now())
}

func narrowPrincipalAt(principal identity.Principal, resolved ResolvedScope, now time.Time) (identity.Principal, error) {
	if err := validatePrincipalScopeInput(principal); err != nil {
		return identity.Principal{}, err
	}
	if !resolved.Owner.Valid() || resolved.Owner.Kind != identity.OwnerUser {
		return identity.Principal{}, ErrInvalidOwner
	}
	if !resolved.Capabilities.Valid() || resolved.ExpiresAt.IsZero() {
		return identity.Principal{}, ErrInvalidResolvedScope
	}
	if now.IsZero() {
		return identity.Principal{}, ErrScopeClockRequired
	}
	if !now.Before(resolved.ExpiresAt) {
		return identity.Principal{}, ErrScopeExpired
	}
	if !capabilitiesWithin(resolved.Capabilities, principal.Capabilities) {
		return identity.Principal{}, ErrScopeCapabilityEscalation
	}
	if err := validateNarrowedGrant(principal, resolved, now); err != nil {
		return identity.Principal{}, err
	}
	narrowed := principal
	narrowed.Owner = resolved.Owner
	narrowed.Capabilities = resolved.Capabilities.Clone()
	return narrowed, nil
}

// validateNarrowedGrant keeps the resolved owner bound to the principal. A
// different owner is allowed only when a grant proves the relationship, and
// the grant must agree on subject, owner, capabilities, and expiry.
func validateNarrowedGrant(principal identity.Principal, resolved ResolvedScope, now time.Time) error {
	if resolved.Grant == nil {
		if resolved.Owner != principal.Owner {
			return ErrGrantOwnerMismatch
		}
		return nil
	}
	grant := *resolved.Grant
	if err := ValidateGrant(grant, now); err != nil {
		return err
	}
	if grant.Subject != principal.Subject() {
		return ErrGrantSubjectMismatch
	}
	if grant.Owner != resolved.Owner {
		return ErrGrantOwnerMismatch
	}
	if !capabilitiesWithin(resolved.Capabilities, grant.Capabilities) {
		return ErrScopeCapabilityEscalation
	}
	if resolved.ExpiresAt.After(grant.ExpiresAt) {
		return ErrScopeOutlivesGrant
	}
	return nil
}
