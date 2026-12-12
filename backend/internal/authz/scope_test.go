package authz

import (
	"context"
	"errors"
	"testing"
	"time"

	"yingce/backend/internal/identity"
)

var scopeTestNow = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

type scopeTestResolver func(context.Context, identity.Principal, ScopeRef) (ResolvedScope, error)

func (f scopeTestResolver) Resolve(ctx context.Context, principal identity.Principal, scope ScopeRef) (ResolvedScope, error) {
	return f(ctx, principal, scope)
}

type scopeTestSetResolver func(context.Context, identity.Principal, ScopeRef, int) (ResolvedScopeSet, error)

func (f scopeTestSetResolver) Resolve(ctx context.Context, principal identity.Principal, scope ScopeRef) (ResolvedScope, error) {
	set, err := f(ctx, principal, scope, 1)
	if err != nil {
		return ResolvedScope{}, err
	}
	if len(set.Scopes) != 1 {
		return ResolvedScope{}, ErrInvalidResolvedScope
	}
	return set.Scopes[0], nil
}

func (f scopeTestSetResolver) ResolveSet(ctx context.Context, principal identity.Principal, scope ScopeRef, limit int) (ResolvedScopeSet, error) {
	return f(ctx, principal, scope, limit)
}

func scopeTestPrincipal(id string) identity.Principal {
	return identity.Principal{
		ID:           id,
		OwnerID:      id,
		Actor:        identity.ActorRef{Kind: identity.ActorUser, ID: id},
		Owner:        identity.OwnerScope{Kind: identity.OwnerUser, ID: id},
		Capabilities: identity.NewCapabilitySet(identity.CapabilityRead, identity.CapabilityWrite),
	}
}

func scopeTestUserRef(id string) ScopeRef {
	return ScopeRef{Kind: ScopeUser, ID: id}
}

func scopeTestResolved(owner string, expiresAt time.Time) ResolvedScope {
	return ResolvedScope{
		Owner:        identity.OwnerScope{Kind: identity.OwnerUser, ID: owner},
		Capabilities: identity.NewCapabilitySet(identity.CapabilityRead),
		ExpiresAt:    expiresAt,
	}
}

func scopeTestRegistry(t *testing.T, resolver scopeTestResolver) *ScopeRegistry {
	t.Helper()
	registry := newScopeRegistry(func() time.Time { return scopeTestNow })
	if err := registry.RegisterScope(ScopeUser, resolver); err != nil {
		t.Fatalf("register scope: %v", err)
	}
	return registry
}

func TestScopeRegistryDeniesUnregisteredKind(t *testing.T) {
	registry := newScopeRegistry(func() time.Time { return scopeTestNow })
	principal := scopeTestPrincipal("user-a")
	if _, err := registry.Resolve(context.Background(), principal, scopeTestUserRef("user-a")); !errors.Is(err, ErrScopeUnregistered) {
		t.Fatalf("unregistered kind err = %v, want ErrScopeUnregistered", err)
	}
}

func TestScopeRegistryRejectsEmptyInputs(t *testing.T) {
	registry := scopeTestRegistry(t, func(context.Context, identity.Principal, ScopeRef) (ResolvedScope, error) {
		t.Fatal("resolver must not run for invalid input")
		return ResolvedScope{}, nil
	})
	cases := []struct {
		name      string
		principal identity.Principal
		scope     ScopeRef
		want      error
	}{
		{"empty principal", identity.Principal{}, scopeTestUserRef("user-a"), ErrInvalidPrincipal},
		{"owner missing", identity.Principal{Actor: identity.ActorRef{Kind: identity.ActorUser, ID: "user-a"}}, scopeTestUserRef("user-a"), ErrInvalidPrincipal},
		{"empty kind", scopeTestPrincipal("user-a"), ScopeRef{ID: "user-a"}, ErrInvalidScope},
		{"empty id", scopeTestPrincipal("user-a"), ScopeRef{Kind: ScopeUser}, ErrInvalidScope},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, err := registry.Resolve(context.Background(), testCase.principal, testCase.scope); !errors.Is(err, testCase.want) {
				t.Fatalf("err = %v, want %v", err, testCase.want)
			}
		})
	}
}

func TestScopeRegistryRejectsCrossOwnerForgery(t *testing.T) {
	registry := scopeTestRegistry(t, func(context.Context, identity.Principal, ScopeRef) (ResolvedScope, error) {
		return scopeTestResolved("user-b", scopeTestNow.Add(time.Hour)), nil
	})
	if _, err := registry.Resolve(context.Background(), scopeTestPrincipal("user-a"), scopeTestUserRef("user-a")); !errors.Is(err, ErrScopeCapabilityEscalation) {
		t.Fatalf("cross-owner err = %v, want ErrScopeCapabilityEscalation", err)
	}
}

func TestScopeRegistryRejectsForeignScopeID(t *testing.T) {
	registry := scopeTestRegistry(t, func(context.Context, identity.Principal, ScopeRef) (ResolvedScope, error) {
		return scopeTestResolved("user-a", scopeTestNow.Add(time.Hour)), nil
	})
	if _, err := registry.Resolve(context.Background(), scopeTestPrincipal("user-a"), scopeTestUserRef("user-b")); !errors.Is(err, ErrScopeCapabilityEscalation) {
		t.Fatalf("foreign scope id err = %v, want ErrScopeCapabilityEscalation", err)
	}
}

func TestScopeRegistryRejectsEmptyCapabilities(t *testing.T) {
	registry := scopeTestRegistry(t, func(context.Context, identity.Principal, ScopeRef) (ResolvedScope, error) {
		resolved := scopeTestResolved("user-a", scopeTestNow.Add(time.Hour))
		resolved.Capabilities = nil
		return resolved, nil
	})
	if _, err := registry.Resolve(context.Background(), scopeTestPrincipal("user-a"), scopeTestUserRef("user-a")); !errors.Is(err, ErrInvalidResolvedScope) {
		t.Fatalf("empty capability err = %v, want ErrInvalidResolvedScope", err)
	}
}

func TestScopeRegistryRejectsExpiredScope(t *testing.T) {
	registry := scopeTestRegistry(t, func(context.Context, identity.Principal, ScopeRef) (ResolvedScope, error) {
		return scopeTestResolved("user-a", scopeTestNow.Add(-time.Minute)), nil
	})
	if _, err := registry.Resolve(context.Background(), scopeTestPrincipal("user-a"), scopeTestUserRef("user-a")); !errors.Is(err, ErrScopeExpired) {
		t.Fatalf("expired scope err = %v, want ErrScopeExpired", err)
	}
}

func TestScopeRegistryRejectsCapabilityEscalation(t *testing.T) {
	registry := scopeTestRegistry(t, func(context.Context, identity.Principal, ScopeRef) (ResolvedScope, error) {
		resolved := scopeTestResolved("user-a", scopeTestNow.Add(time.Hour))
		resolved.Capabilities = identity.NewCapabilitySet(identity.CapabilityRead, identity.CapabilityAdmin)
		return resolved, nil
	})
	if _, err := registry.Resolve(context.Background(), scopeTestPrincipal("user-a"), scopeTestUserRef("user-a")); !errors.Is(err, ErrScopeCapabilityEscalation) {
		t.Fatalf("capability escalation err = %v, want ErrScopeCapabilityEscalation", err)
	}
}

func TestScopeRegistryRejectsResolverPanic(t *testing.T) {
	registry := scopeTestRegistry(t, func(context.Context, identity.Principal, ScopeRef) (ResolvedScope, error) {
		panic("resolver bug")
	})
	if _, err := registry.Resolve(context.Background(), scopeTestPrincipal("user-a"), scopeTestUserRef("user-a")); !errors.Is(err, ErrScopeResolverFailed) {
		t.Fatalf("panic err = %v, want ErrScopeResolverFailed", err)
	}
}

func TestScopeRegistryWrapsResolverError(t *testing.T) {
	sentinel := errors.New("storage unavailable")
	registry := scopeTestRegistry(t, func(context.Context, identity.Principal, ScopeRef) (ResolvedScope, error) {
		return ResolvedScope{}, sentinel
	})
	_, err := registry.Resolve(context.Background(), scopeTestPrincipal("user-a"), scopeTestUserRef("user-a"))
	if !errors.Is(err, ErrScopeResolverFailed) || !errors.Is(err, sentinel) {
		t.Fatalf("resolver error = %v, want wrapped ErrScopeResolverFailed and sentinel", err)
	}
}

func TestScopeRegistryRejectsDuplicateAndNilRegistration(t *testing.T) {
	registry := newScopeRegistry(func() time.Time { return scopeTestNow })
	resolver := func(context.Context, identity.Principal, ScopeRef) (ResolvedScope, error) {
		return ResolvedScope{}, nil
	}
	if err := registry.RegisterScope(ScopeUser, scopeTestResolver(resolver)); err != nil {
		t.Fatalf("first register: %v", err)
	}
	if err := registry.RegisterScope(ScopeUser, scopeTestResolver(resolver)); !errors.Is(err, ErrScopeAlreadyRegistered) {
		t.Fatalf("duplicate register err = %v, want ErrScopeAlreadyRegistered", err)
	}
	var nilResolver scopeTestResolver
	if err := registry.RegisterScope(ScopeKind("team"), nilResolver); !errors.Is(err, ErrInvalidScopeResolver) {
		t.Fatalf("nil register err = %v, want ErrInvalidScopeResolver", err)
	}
	if err := registry.RegisterScope(ScopeKind(" "), scopeTestResolver(resolver)); !errors.Is(err, ErrInvalidScope) {
		t.Fatalf("empty kind register err = %v, want ErrInvalidScope", err)
	}
}

func TestScopeRegistryRejectsNilReceiverAndContext(t *testing.T) {
	var registry *ScopeRegistry
	if _, err := registry.Resolve(context.Background(), scopeTestPrincipal("user-a"), scopeTestUserRef("user-a")); !errors.Is(err, ErrScopeRegistryUnavailable) {
		t.Fatalf("nil registry err = %v, want ErrScopeRegistryUnavailable", err)
	}
	active := scopeTestRegistry(t, func(context.Context, identity.Principal, ScopeRef) (ResolvedScope, error) {
		return scopeTestResolved("user-a", scopeTestNow.Add(time.Hour)), nil
	})
	if _, err := active.Resolve(nil, scopeTestPrincipal("user-a"), scopeTestUserRef("user-a")); !errors.Is(err, ErrScopeContextRequired) {
		t.Fatalf("nil context err = %v, want ErrScopeContextRequired", err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := active.Resolve(cancelled, scopeTestPrincipal("user-a"), scopeTestUserRef("user-a")); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled context err = %v, want context.Canceled", err)
	}
}

func TestScopeRegistrySetRequiresSetResolver(t *testing.T) {
	registry := scopeTestRegistry(t, func(context.Context, identity.Principal, ScopeRef) (ResolvedScope, error) {
		return scopeTestResolved("user-a", scopeTestNow.Add(time.Hour)), nil
	})
	if _, err := registry.ResolveSet(context.Background(), scopeTestPrincipal("user-a"), scopeTestUserRef("user-a"), 10); !errors.Is(err, ErrInvalidScopeResolver) {
		t.Fatalf("single resolver set err = %v, want ErrInvalidScopeResolver", err)
	}
}

func TestScopeRegistrySetValidatesBoundAndDuplicates(t *testing.T) {
	resolved := scopeTestResolved("user-a", scopeTestNow.Add(time.Hour))
	cases := []struct {
		name  string
		set   ResolvedScopeSet
		limit int
		want  error
	}{
		{"empty set", ResolvedScopeSet{}, 10, ErrEmptyResolvedScope},
		{"over limit", ResolvedScopeSet{Scopes: []ResolvedScope{resolved, resolved}}, 1, ErrScopeLimitExceeded},
		{"duplicate owner", ResolvedScopeSet{Scopes: []ResolvedScope{resolved, resolved}}, 10, ErrDuplicateResolvedOwner},
		{"invalid limit", ResolvedScopeSet{Scopes: []ResolvedScope{resolved}}, 0, ErrInvalidScopeLimit},
		{"oversized limit", ResolvedScopeSet{Scopes: []ResolvedScope{resolved}}, MaxResolvedOwners + 1, ErrInvalidScopeLimit},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if err := ValidateResolvedScopeSet(scopeTestPrincipal("user-a"), scopeTestUserRef("user-a"), testCase.set, scopeTestNow, testCase.limit); !errors.Is(err, testCase.want) {
				t.Fatalf("err = %v, want %v", err, testCase.want)
			}
		})
	}
}

func TestScopeRegistrySetRejectsNilReceiverAndPanic(t *testing.T) {
	var registry *ScopeRegistry
	if _, err := registry.ResolveSet(context.Background(), scopeTestPrincipal("user-a"), scopeTestUserRef("user-a"), 10); !errors.Is(err, ErrScopeRegistryUnavailable) {
		t.Fatalf("nil registry err = %v, want ErrScopeRegistryUnavailable", err)
	}
	active := newScopeRegistry(func() time.Time { return scopeTestNow })
	if err := active.RegisterScope(ScopeUser, scopeTestSetResolver(func(context.Context, identity.Principal, ScopeRef, int) (ResolvedScopeSet, error) {
		panic("resolver bug")
	})); err != nil {
		t.Fatalf("register set resolver: %v", err)
	}
	if _, err := active.ResolveSet(context.Background(), scopeTestPrincipal("user-a"), scopeTestUserRef("user-a"), 10); !errors.Is(err, ErrScopeResolverFailed) {
		t.Fatalf("panic err = %v, want ErrScopeResolverFailed", err)
	}
}

func TestScopeRegistrySetResolvesBoundedOwners(t *testing.T) {
	registry := newScopeRegistry(func() time.Time { return scopeTestNow })
	if err := registry.RegisterScope(ScopeUser, scopeTestSetResolver(func(_ context.Context, principal identity.Principal, _ ScopeRef, limit int) (ResolvedScopeSet, error) {
		if limit != 2 {
			t.Fatalf("limit = %d, want 2", limit)
		}
		resolved := scopeTestResolved(principal.Owner.ID, scopeTestNow.Add(time.Hour))
		return ResolvedScopeSet{Scopes: []ResolvedScope{resolved}}, nil
	})); err != nil {
		t.Fatalf("register set resolver: %v", err)
	}
	set, err := registry.ResolveSet(context.Background(), scopeTestPrincipal("user-a"), scopeTestUserRef("user-a"), 2)
	if err != nil {
		t.Fatalf("resolve set: %v", err)
	}
	if len(set.Scopes) != 1 || set.Scopes[0].Owner.ID != "user-a" {
		t.Fatalf("resolved set = %+v, want single user-a owner", set)
	}
}

func TestScopeRegistrySetDeniesForeignOwner(t *testing.T) {
	registry := newScopeRegistry(func() time.Time { return scopeTestNow })
	if err := registry.RegisterScope(ScopeUser, scopeTestSetResolver(func(_ context.Context, _ identity.Principal, _ ScopeRef, _ int) (ResolvedScopeSet, error) {
		return ResolvedScopeSet{Scopes: []ResolvedScope{
			scopeTestResolved("user-a", scopeTestNow.Add(time.Hour)),
			scopeTestResolved("user-b", scopeTestNow.Add(time.Hour)),
		}}, nil
	})); err != nil {
		t.Fatalf("register set resolver: %v", err)
	}
	if _, err := registry.ResolveSet(context.Background(), scopeTestPrincipal("user-a"), scopeTestUserRef("user-a"), 10); !errors.Is(err, ErrScopeCapabilityEscalation) {
		t.Fatalf("foreign owner set err = %v, want ErrScopeCapabilityEscalation", err)
	}
}

func scopeTestGrant(principal identity.Principal, owner string, target identity.ResourceRef, expiresAt time.Time) *identity.Grant {
	return &identity.Grant{
		ID:           "grant-1",
		Subject:      principal.Subject(),
		Owner:        identity.OwnerScope{Kind: identity.OwnerUser, ID: owner},
		Target:       target,
		Capabilities: identity.NewCapabilitySet(identity.CapabilityRead),
		Epoch:        1,
		ExpiresAt:    expiresAt,
	}
}

func TestValidateResolvedScopeBindsGrantToScopeTarget(t *testing.T) {
	principal := scopeTestPrincipal("user-a")
	ref := scopeTestUserRef("user-a")
	scopeTarget := identity.ResourceRef{Kind: identity.ResourceKind(ref.Kind), ID: ref.ID}
	valid := scopeTestResolved("user-a", scopeTestNow.Add(time.Hour))
	valid.Grant = scopeTestGrant(principal, "user-a", scopeTarget, scopeTestNow.Add(time.Hour))
	if err := ValidateResolvedScope(principal, ref, valid, scopeTestNow); err != nil {
		t.Fatalf("valid grant err = %v, want nil", err)
	}

	unrelatedTarget := valid
	unrelatedTarget.Grant = scopeTestGrant(principal, "user-a", identity.ResourceRef{Kind: "canvas", ID: "canvas-1"}, scopeTestNow.Add(time.Hour))
	if err := ValidateResolvedScope(principal, ref, unrelatedTarget, scopeTestNow); !errors.Is(err, ErrGrantTargetMismatch) {
		t.Fatalf("unrelated grant target err = %v, want ErrGrantTargetMismatch", err)
	}

	foreignSubject := valid
	foreignGrant := scopeTestGrant(scopeTestPrincipal("user-b"), "user-a", scopeTarget, scopeTestNow.Add(time.Hour))
	foreignSubject.Grant = foreignGrant
	if err := ValidateResolvedScope(principal, ref, foreignSubject, scopeTestNow); !errors.Is(err, ErrGrantSubjectMismatch) {
		t.Fatalf("foreign grant subject err = %v, want ErrGrantSubjectMismatch", err)
	}
}

func TestValidateResolvedScopeRejectsGrantExpiryAndEscalation(t *testing.T) {
	principal := scopeTestPrincipal("user-a")
	ref := scopeTestUserRef("user-a")
	scopeTarget := identity.ResourceRef{Kind: identity.ResourceKind(ref.Kind), ID: ref.ID}

	expired := scopeTestResolved("user-a", scopeTestNow.Add(2*time.Hour))
	expired.Grant = scopeTestGrant(principal, "user-a", scopeTarget, scopeTestNow.Add(-time.Minute))
	if err := ValidateResolvedScope(principal, ref, expired, scopeTestNow); !errors.Is(err, ErrGrantExpired) {
		t.Fatalf("expired grant err = %v, want ErrGrantExpired", err)
	}

	escalated := scopeTestResolved("user-a", scopeTestNow.Add(time.Hour))
	escalated.Grant = scopeTestGrant(principal, "user-a", scopeTarget, scopeTestNow.Add(time.Hour))
	escalated.Capabilities = identity.NewCapabilitySet(identity.CapabilityRead, identity.CapabilityManage)
	if err := ValidateResolvedScope(principal, ref, escalated, scopeTestNow); !errors.Is(err, ErrScopeCapabilityEscalation) {
		t.Fatalf("escalated capability err = %v, want ErrScopeCapabilityEscalation", err)
	}

	outlives := scopeTestResolved("user-a", scopeTestNow.Add(2*time.Hour))
	outlives.Grant = scopeTestGrant(principal, "user-a", scopeTarget, scopeTestNow.Add(time.Hour))
	if err := ValidateResolvedScope(principal, ref, outlives, scopeTestNow); !errors.Is(err, ErrScopeOutlivesGrant) {
		t.Fatalf("outlives grant err = %v, want ErrScopeOutlivesGrant", err)
	}
}
