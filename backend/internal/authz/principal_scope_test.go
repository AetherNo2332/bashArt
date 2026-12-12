package authz

import (
	"context"
	"errors"
	"testing"
	"time"

	"yingce/backend/internal/identity"
)

var principalScopeNow = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

func principalScopePrincipal(id string, capabilities ...identity.Capability) identity.Principal {
	return identity.Principal{
		ID:           id,
		OwnerID:      id,
		ClientID:     "client-1",
		Actor:        identity.ActorRef{Kind: identity.ActorUser, ID: id},
		Owner:        identity.OwnerScope{Kind: identity.OwnerUser, ID: id},
		Capabilities: identity.NewCapabilitySet(capabilities...),
	}
}

func principalScopeResolver(now time.Time, ttl time.Duration) *PrincipalScopeResolver {
	return NewPrincipalScopeResolver(PrincipalScopeOptions{
		Now: func() time.Time { return now },
		TTL: ttl,
	})
}

func TestPrincipalScopeResolverResolvesCallerOwner(t *testing.T) {
	principal := principalScopePrincipal("user-a", identity.CapabilityRead, identity.CapabilityWrite)
	resolver := principalScopeResolver(principalScopeNow, 3*time.Minute)
	ref := ScopeRef{Kind: ScopeUser, ID: "user-a"}

	resolved, err := resolver.Resolve(context.Background(), principal, ref)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if resolved.Owner != principal.Owner {
		t.Fatalf("owner = %+v, want %+v", resolved.Owner, principal.Owner)
	}
	if !resolved.ExpiresAt.Equal(principalScopeNow.Add(3 * time.Minute)) {
		t.Fatalf("expiresAt = %v, want %v", resolved.ExpiresAt, principalScopeNow.Add(3*time.Minute))
	}
	if !resolved.Capabilities.Has(identity.CapabilityRead) || !resolved.Capabilities.Has(identity.CapabilityWrite) {
		t.Fatalf("capabilities = %v, want principal snapshot", resolved.Capabilities)
	}
	if err := ValidateResolvedScope(principal, ref, resolved, principalScopeNow); err != nil {
		t.Fatalf("validate resolved scope: %v", err)
	}

	resolved.Capabilities[0] = identity.CapabilityAdmin
	if !principal.Capabilities.Has(identity.CapabilityRead) || principal.Capabilities.Has(identity.CapabilityAdmin) {
		t.Fatalf("resolver leaked its capability slice into the principal: %v", principal.Capabilities)
	}
}

func TestPrincipalScopeResolverDefaultsTTL(t *testing.T) {
	resolver := NewPrincipalScopeResolver(PrincipalScopeOptions{Now: func() time.Time { return principalScopeNow }})
	resolved, err := resolver.Resolve(context.Background(), principalScopePrincipal("user-a", identity.CapabilityRead), ScopeRef{Kind: ScopeUser, ID: "user-a"})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if !resolved.ExpiresAt.Equal(principalScopeNow.Add(defaultPrincipalScopeTTL)) {
		t.Fatalf("expiresAt = %v, want default TTL %v", resolved.ExpiresAt, defaultPrincipalScopeTTL)
	}
}

func TestPrincipalScopeResolverDeniesForgeriesAndEmptyInput(t *testing.T) {
	resolver := principalScopeResolver(principalScopeNow, time.Minute)
	valid := principalScopePrincipal("user-a", identity.CapabilityRead)
	noActor := valid
	noActor.Actor = identity.ActorRef{}
	noCapabilities := valid
	noCapabilities.Capabilities = nil
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()

	cases := []struct {
		name      string
		resolver  *PrincipalScopeResolver
		ctx       context.Context
		principal identity.Principal
		scope     ScopeRef
		want      error
	}{
		{"nil resolver", nil, context.Background(), valid, ScopeRef{Kind: ScopeUser, ID: "user-a"}, ErrPrincipalScopeUnavailable},
		{"nil context", resolver, nil, valid, ScopeRef{Kind: ScopeUser, ID: "user-a"}, ErrScopeContextRequired},
		{"cancelled context", resolver, cancelled, valid, ScopeRef{Kind: ScopeUser, ID: "user-a"}, context.Canceled},
		{"empty principal", resolver, context.Background(), identity.Principal{}, ScopeRef{Kind: ScopeUser, ID: "user-a"}, ErrInvalidPrincipal},
		{"principal without actor", resolver, context.Background(), noActor, ScopeRef{Kind: ScopeUser, ID: "user-a"}, ErrInvalidPrincipal},
		{"empty scope", resolver, context.Background(), valid, ScopeRef{}, ErrInvalidScope},
		{"unknown kind", resolver, context.Background(), valid, ScopeRef{Kind: ScopeKind("workspace"), ID: "w-1"}, ErrScopeUnregistered},
		{"forged scope id", resolver, context.Background(), valid, ScopeRef{Kind: ScopeUser, ID: "user-b"}, ErrScopeForbidden},
		{"empty capabilities", resolver, context.Background(), noCapabilities, ScopeRef{Kind: ScopeUser, ID: "user-a"}, ErrInvalidCapability},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, err := testCase.resolver.Resolve(testCase.ctx, testCase.principal, testCase.scope); !errors.Is(err, testCase.want) {
				t.Fatalf("err = %v, want %v", err, testCase.want)
			}
		})
	}
}

func TestPrincipalScopeResolverExpiresAfterTTL(t *testing.T) {
	principal := principalScopePrincipal("user-a", identity.CapabilityRead)
	resolver := principalScopeResolver(principalScopeNow, time.Minute)
	ref := ScopeRef{Kind: ScopeUser, ID: "user-a"}
	resolved, err := resolver.Resolve(context.Background(), principal, ref)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if err := ValidateResolvedScope(principal, ref, resolved, principalScopeNow.Add(time.Minute)); !errors.Is(err, ErrScopeExpired) {
		t.Fatalf("expired scope err = %v, want ErrScopeExpired", err)
	}
}

func TestPrincipalScopeResolverDoesNotEscalateCapabilities(t *testing.T) {
	principal := principalScopePrincipal("user-a", identity.CapabilityRead)
	resolver := principalScopeResolver(principalScopeNow, time.Minute)
	ref := ScopeRef{Kind: ScopeUser, ID: "user-a"}
	resolved, err := resolver.Resolve(context.Background(), principal, ref)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if resolved.Capabilities.Has(identity.CapabilityAdmin) {
		t.Fatalf("resolver escalated capabilities: %v", resolved.Capabilities)
	}
	escalated := resolved
	escalated.Capabilities = identity.NewCapabilitySet(identity.CapabilityRead, identity.CapabilityAdmin)
	if err := ValidateResolvedScope(principal, ref, escalated, principalScopeNow); !errors.Is(err, ErrScopeCapabilityEscalation) {
		t.Fatalf("escalated scope err = %v, want ErrScopeCapabilityEscalation", err)
	}
}

func TestNarrowPrincipalNarrowsOwnerAndCapabilities(t *testing.T) {
	principal := principalScopePrincipal("user-a", identity.CapabilityRead, identity.CapabilityWrite)
	resolved := ResolvedScope{
		Owner:        identity.OwnerScope{Kind: identity.OwnerUser, ID: "user-a"},
		Capabilities: identity.NewCapabilitySet(identity.CapabilityRead),
		ExpiresAt:    principalScopeNow.Add(5 * time.Minute),
	}
	narrowed, err := narrowPrincipalAt(principal, resolved, principalScopeNow)
	if err != nil {
		t.Fatalf("narrow: %v", err)
	}
	if narrowed.Owner != resolved.Owner {
		t.Fatalf("owner = %+v, want %+v", narrowed.Owner, resolved.Owner)
	}
	if narrowed.Capabilities.Has(identity.CapabilityWrite) || !narrowed.Capabilities.Has(identity.CapabilityRead) {
		t.Fatalf("capabilities = %v, want read only", narrowed.Capabilities)
	}
	if narrowed.Actor != principal.Actor || narrowed.ClientID != principal.ClientID {
		t.Fatalf("actor/client changed: %+v", narrowed)
	}
	if narrowed.OwnerID != principal.OwnerID {
		t.Fatalf("legacy owner id changed: %q", narrowed.OwnerID)
	}

	narrowed.Capabilities[0] = identity.CapabilityAdmin
	if principal.Capabilities.Has(identity.CapabilityAdmin) {
		t.Fatalf("narrowing leaked capabilities into the source principal")
	}
}

func TestNarrowPrincipalRejectsInvalidResolvedScopes(t *testing.T) {
	principal := principalScopePrincipal("user-a", identity.CapabilityRead, identity.CapabilityWrite)
	valid := ResolvedScope{
		Owner:        identity.OwnerScope{Kind: identity.OwnerUser, ID: "user-a"},
		Capabilities: identity.NewCapabilitySet(identity.CapabilityRead),
		ExpiresAt:    principalScopeNow.Add(5 * time.Minute),
	}
	escalated := valid
	escalated.Capabilities = identity.NewCapabilitySet(identity.CapabilityRead, identity.CapabilityAdmin)
	expired := valid
	expired.ExpiresAt = principalScopeNow
	emptyOwner := valid
	emptyOwner.Owner = identity.OwnerScope{}
	nonUserOwner := valid
	nonUserOwner.Owner = identity.OwnerScope{Kind: identity.OwnerKind("workspace"), ID: "w-1"}
	foreignOwner := valid
	foreignOwner.Owner = identity.OwnerScope{Kind: identity.OwnerUser, ID: "user-b"}
	emptyCapabilities := valid
	emptyCapabilities.Capabilities = nil

	cases := []struct {
		name     string
		resolved ResolvedScope
		now      time.Time
		want     error
	}{
		{"capability escalation", escalated, principalScopeNow, ErrScopeCapabilityEscalation},
		{"expired", expired, principalScopeNow, ErrScopeExpired},
		{"empty owner", emptyOwner, principalScopeNow, ErrInvalidOwner},
		{"non-user owner", nonUserOwner, principalScopeNow, ErrInvalidOwner},
		{"foreign owner without grant", foreignOwner, principalScopeNow, ErrGrantOwnerMismatch},
		{"empty capabilities", emptyCapabilities, principalScopeNow, ErrInvalidResolvedScope},
		{"zero clock", valid, time.Time{}, ErrScopeClockRequired},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, err := narrowPrincipalAt(principal, testCase.resolved, testCase.now); !errors.Is(err, testCase.want) {
				t.Fatalf("err = %v, want %v", err, testCase.want)
			}
		})
	}
	if _, err := narrowPrincipalAt(identity.Principal{}, valid, principalScopeNow); !errors.Is(err, ErrInvalidPrincipal) {
		t.Fatalf("empty principal err = %v, want ErrInvalidPrincipal", err)
	}
}

func TestNarrowPrincipalAcceptsGrantForForeignOwner(t *testing.T) {
	principal := principalScopePrincipal("user-a", identity.CapabilityRead, identity.CapabilityWrite)
	owner := identity.OwnerScope{Kind: identity.OwnerUser, ID: "user-b"}
	expiresAt := principalScopeNow.Add(10 * time.Minute)
	grant := &identity.Grant{
		ID:           "grant-team",
		Subject:      principal.Subject(),
		Owner:        owner,
		Target:       identity.ResourceRef{Kind: identity.ResourceKind("team"), ID: "team-1"},
		Capabilities: identity.NewCapabilitySet(identity.CapabilityRead),
		Epoch:        1,
		ExpiresAt:    expiresAt,
	}
	resolved := ResolvedScope{
		Owner:        owner,
		Capabilities: identity.NewCapabilitySet(identity.CapabilityRead),
		Grant:        grant,
		ExpiresAt:    expiresAt,
	}
	narrowed, err := narrowPrincipalAt(principal, resolved, principalScopeNow)
	if err != nil {
		t.Fatalf("narrow granted owner: %v", err)
	}
	if narrowed.Owner != owner || narrowed.Actor != principal.Actor {
		t.Fatalf("narrowed = %+v, want owner %+v and original actor", narrowed, owner)
	}

	expiredGrant := resolved
	expiredGrant.Grant = &identity.Grant{
		ID: "grant-team", Subject: principal.Subject(), Owner: owner,
		Target: grant.Target, Capabilities: grant.Capabilities, Epoch: 1,
		ExpiresAt: principalScopeNow.Add(-time.Minute),
	}
	if _, err := narrowPrincipalAt(principal, expiredGrant, principalScopeNow); !errors.Is(err, ErrGrantExpired) {
		t.Fatalf("expired grant err = %v, want ErrGrantExpired", err)
	}
}
