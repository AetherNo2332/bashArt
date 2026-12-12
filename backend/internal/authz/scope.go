package authz

import (
	"context"
	"strings"
	"time"

	"yingce/backend/internal/identity"
)

// ScopeKind identifies the namespace a caller wants to resolve to owners.
// Only kinds that actually exist may be registered. Additional kinds
// (workspace, team) must be introduced together with their resolver and
// storage contract; they must not be inferred from request parameters.
type ScopeKind string

const (
	ScopeUser ScopeKind = "user"
)

// MaxResolvedOwners bounds any multi-owner resolution. A workspace or team
// scope must never expand into an unbounded owner list.
const MaxResolvedOwners = 100

// ScopeRef is the caller's requested scope. It is an input to authorization,
// never proof of ownership by itself.
type ScopeRef struct {
	Kind ScopeKind `json:"kind"`
	ID   string    `json:"id"`
}

// Valid reports whether the scope has a non-blank kind and ID.
func (s ScopeRef) Valid() bool {
	return strings.TrimSpace(string(s.Kind)) != "" && strings.TrimSpace(s.ID) != ""
}

// ScopeTarget is the canonical grant target for a requested scope. A resolver
// that attaches a grant must use this exact value; the registry rejects a
// grant that proves an unrelated target.
func ScopeTarget(ref ScopeRef) identity.ResourceRef {
	return identity.ResourceRef{Kind: identity.ResourceKind(ref.Kind), ID: ref.ID}
}

// ResolvedScope is the only shape a resolver may return. Capabilities are
// always a subset of the principal snapshot; an optional Grant narrows them
// further and must agree on subject, owner, and expiry.
type ResolvedScope struct {
	Owner        identity.OwnerScope    `json:"owner"`
	Capabilities identity.CapabilitySet `json:"capabilities"`
	Grant        *identity.Grant        `json:"grant,omitempty"`
	ExpiresAt    time.Time              `json:"expiresAt"`
}

// ValidAt reports structural completeness and expiry. It deliberately does not
// bind the scope to a principal or requested scope; use ValidateResolvedScope
// for that.
func (s ResolvedScope) ValidAt(now time.Time) bool {
	if now.IsZero() || !s.Owner.Valid() || !s.Capabilities.Valid() || s.ExpiresAt.IsZero() {
		return false
	}
	if !now.Before(s.ExpiresAt) {
		return false
	}
	if s.Grant == nil {
		return true
	}
	return grantNarrowsResolvedScope(*s.Grant, s, now) == nil
}

// ScopeResolver turns a principal and a requested scope into a bounded owner
// scope. Implementations must fail closed and must not widen capabilities
// beyond the principal snapshot.
type ScopeResolver interface {
	Resolve(ctx context.Context, principal identity.Principal, scope ScopeRef) (ResolvedScope, error)
}

// ScopeSetResolver is the bounded multi-owner extension. It exists only for
// scopes that legitimately resolve to several owners, such as a workspace.
// Implementations must never return more than limit entries.
type ScopeSetResolver interface {
	ResolveSet(ctx context.Context, principal identity.Principal, scope ScopeRef, limit int) (ResolvedScopeSet, error)
}

// ResolvedScopeSet is a bounded multi-owner result. It exists so workspace or
// team resolvers cannot return an empty or unbounded owner list.
type ResolvedScopeSet struct {
	Scopes []ResolvedScope `json:"scopes"`
}

// ValidateResolvedScope checks that a resolver result is bounded by the
// principal, the requested scope, the optional grant, and the clock.
func ValidateResolvedScope(principal identity.Principal, ref ScopeRef, resolved ResolvedScope, now time.Time) error {
	if strings.TrimSpace(principal.Subject()) == "" || !principal.Owner.Valid() {
		return ErrInvalidPrincipal
	}
	if !ref.Valid() {
		return ErrInvalidScope
	}
	if now.IsZero() {
		return ErrScopeClockRequired
	}
	if err := validateResolvedScopeShape(principal, resolved, now); err != nil {
		return err
	}
	if err := validateScopeBinding(principal, ref, resolved); err != nil {
		return err
	}
	if resolved.Grant == nil {
		if resolved.Owner != principal.Owner {
			return ErrGrantOwnerMismatch
		}
		return nil
	}
	return validateResolvedGrant(principal, ref, resolved, now)
}

func validateResolvedScopeShape(principal identity.Principal, resolved ResolvedScope, now time.Time) error {
	if !resolved.Owner.Valid() || !resolved.Capabilities.Valid() || resolved.ExpiresAt.IsZero() {
		return ErrInvalidResolvedScope
	}
	if !now.Before(resolved.ExpiresAt) {
		return ErrScopeExpired
	}
	if !capabilitiesWithin(resolved.Capabilities, principal.Capabilities) {
		return ErrScopeCapabilityEscalation
	}
	return nil
}

// A user-kind scope can only resolve to the caller's own owner scope. Any
// other owner requires a resolver-minted grant that proves the relationship;
// request parameters alone never widen ownership.
func validateScopeBinding(principal identity.Principal, ref ScopeRef, resolved ResolvedScope) error {
	if ref.Kind != ScopeUser {
		return nil
	}
	if ref.ID != principal.Owner.ID || resolved.Owner != principal.Owner {
		return ErrScopeCapabilityEscalation
	}
	return nil
}

func validateResolvedGrant(principal identity.Principal, ref ScopeRef, resolved ResolvedScope, now time.Time) error {
	grant := *resolved.Grant
	if grant.Subject != principal.Subject() {
		return ErrGrantSubjectMismatch
	}
	// The grant must prove the scope resource itself, not an unrelated target
	// that happens to share the owner.
	if grant.Target != ScopeTarget(ref) {
		return ErrGrantTargetMismatch
	}
	return grantNarrowsResolvedScope(grant, resolved, now)
}

func grantNarrowsResolvedScope(grant identity.Grant, resolved ResolvedScope, now time.Time) error {
	if err := ValidateGrant(grant, now); err != nil {
		return err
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

// ValidateResolvedScopeSet checks a bounded multi-owner result. An empty set,
// a non-positive or oversized limit, and duplicate owners are rejected.
func ValidateResolvedScopeSet(principal identity.Principal, ref ScopeRef, set ResolvedScopeSet, now time.Time, limit int) error {
	if limit <= 0 || limit > MaxResolvedOwners {
		return ErrInvalidScopeLimit
	}
	if len(set.Scopes) == 0 {
		return ErrEmptyResolvedScope
	}
	if len(set.Scopes) > limit {
		return ErrScopeLimitExceeded
	}
	seen := make(map[identity.OwnerScope]struct{}, len(set.Scopes))
	for _, resolved := range set.Scopes {
		if err := ValidateResolvedScope(principal, ref, resolved, now); err != nil {
			return err
		}
		if _, exists := seen[resolved.Owner]; exists {
			return ErrDuplicateResolvedOwner
		}
		seen[resolved.Owner] = struct{}{}
	}
	return nil
}
