package authz

import (
	"context"
	"errors"
	"testing"
	"time"

	"yingce/backend/internal/identity"
)

var _ TargetRegistry = (*Registry)(nil)

type stubAuthorizer struct {
	grant identity.Grant
	err   error
	calls int
}

func (s *stubAuthorizer) Authorize(context.Context, identity.Principal, identity.Capability, identity.ResourceRef) (identity.Grant, error) {
	s.calls++
	return s.grant, s.err
}

func testPrincipal(t *testing.T) identity.Principal {
	t.Helper()
	principal, err := NewFactory().User(validUserFacts())
	if err != nil {
		t.Fatalf("test principal: %v", err)
	}
	return principal
}

func testTarget() identity.ResourceRef {
	return identity.ResourceRef{Kind: "canvas", ID: "canvas-1"}
}

func validGrant(principal identity.Principal, target identity.ResourceRef, now time.Time) identity.Grant {
	return identity.Grant{
		ID:           "grant-1",
		Subject:      principal.Subject(),
		Owner:        principal.Owner,
		Target:       target,
		Capabilities: identity.NewCapabilitySet(identity.CapabilityRead),
		Epoch:        3,
		ExpiresAt:    now.Add(time.Minute),
	}
}

func registryAt(now time.Time) *Registry {
	registry := NewRegistry()
	registry.now = func() time.Time { return now }
	return registry
}

func TestRegistryRegisterTargetFailClosed(t *testing.T) {
	registry := NewRegistry()
	if err := registry.RegisterTarget("", &stubAuthorizer{}); !errors.Is(err, ErrInvalidTarget) {
		t.Fatalf("empty kind error = %v, want ErrInvalidTarget", err)
	}
	if err := registry.RegisterTarget("canvas", nil); !errors.Is(err, ErrInvalidAuthorizer) {
		t.Fatalf("nil authorizer error = %v, want ErrInvalidAuthorizer", err)
	}
	var typedNil *stubAuthorizer
	if err := registry.RegisterTarget("canvas", typedNil); !errors.Is(err, ErrInvalidAuthorizer) {
		t.Fatalf("typed nil authorizer error = %v, want ErrInvalidAuthorizer", err)
	}
	if err := registry.RegisterTarget("canvas", &stubAuthorizer{}); err != nil {
		t.Fatalf("first registration error = %v", err)
	}
	if err := registry.RegisterTarget("canvas", &stubAuthorizer{}); !errors.Is(err, ErrTargetAlreadyRegistered) {
		t.Fatalf("duplicate registration error = %v, want ErrTargetAlreadyRegistered", err)
	}
	var nilRegistry *Registry
	if err := nilRegistry.RegisterTarget("canvas", &stubAuthorizer{}); !errors.Is(err, ErrRegistryUnavailable) {
		t.Fatalf("nil registry register error = %v, want ErrRegistryUnavailable", err)
	}
}

func TestRegistryAuthorizeSuccess(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	principal := testPrincipal(t)
	target := testTarget()
	authorizer := &stubAuthorizer{grant: validGrant(principal, target, now)}
	registry := registryAt(now)
	if err := registry.RegisterTarget(target.Kind, authorizer); err != nil {
		t.Fatalf("RegisterTarget() error = %v", err)
	}
	grant, err := registry.Authorize(context.Background(), principal, identity.CapabilityRead, target)
	if err != nil {
		t.Fatalf("Authorize() error = %v", err)
	}
	if grant.ID != "grant-1" || authorizer.calls != 1 {
		t.Fatalf("grant/calls = %q/%d", grant.ID, authorizer.calls)
	}
}

func TestRegistryAuthorizeRejectsEmptyInput(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	principal := testPrincipal(t)
	target := testTarget()
	registry := registryAt(now)
	if err := registry.RegisterTarget(target.Kind, &stubAuthorizer{grant: validGrant(principal, target, now)}); err != nil {
		t.Fatalf("RegisterTarget() error = %v", err)
	}
	if _, err := registry.Authorize(context.Background(), identity.Principal{}, identity.CapabilityRead, target); !errors.Is(err, ErrInvalidPrincipal) {
		t.Fatalf("empty principal error = %v, want ErrInvalidPrincipal", err)
	}
	noOwner := principal
	noOwner.Owner = identity.OwnerScope{}
	if _, err := registry.Authorize(context.Background(), noOwner, identity.CapabilityRead, target); !errors.Is(err, ErrInvalidOwner) {
		t.Fatalf("empty owner error = %v, want ErrInvalidOwner", err)
	}
	if _, err := registry.Authorize(context.Background(), principal, identity.CapabilityRead, identity.ResourceRef{}); !errors.Is(err, ErrInvalidTarget) {
		t.Fatalf("empty target error = %v, want ErrInvalidTarget", err)
	}
	if _, err := registry.Authorize(context.Background(), principal, "", target); !errors.Is(err, ErrInvalidCapability) {
		t.Fatalf("empty capability error = %v, want ErrInvalidCapability", err)
	}
	unknown := identity.ResourceRef{Kind: "project", ID: "project-1"}
	if _, err := registry.Authorize(context.Background(), principal, identity.CapabilityRead, unknown); !errors.Is(err, ErrTargetUnregistered) {
		t.Fatalf("unregistered target error = %v, want ErrTargetUnregistered", err)
	}
	var nilRegistry *Registry
	if _, err := nilRegistry.Authorize(context.Background(), principal, identity.CapabilityRead, target); !errors.Is(err, ErrRegistryUnavailable) {
		t.Fatalf("nil registry error = %v, want ErrRegistryUnavailable", err)
	}
}

func TestRegistryAuthorizeValidatesGrant(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	principal := testPrincipal(t)
	target := testTarget()
	valid := validGrant(principal, target, now)
	cases := []struct {
		name   string
		mutate func(*identity.Grant)
		want   error
	}{
		{"expired", func(grant *identity.Grant) { grant.ExpiresAt = now }, ErrGrantExpired},
		{"missing id", func(grant *identity.Grant) { grant.ID = "" }, ErrInvalidGrant},
		{"subject", func(grant *identity.Grant) { grant.Subject = "user:other" }, ErrGrantSubjectMismatch},
		{"owner", func(grant *identity.Grant) { grant.Owner = identity.OwnerScope{Kind: identity.OwnerUser, ID: "other"} }, ErrGrantOwnerMismatch},
		{"target", func(grant *identity.Grant) { grant.Target = identity.ResourceRef{Kind: "canvas", ID: "other"} }, ErrGrantTargetMismatch},
		{"capability", func(grant *identity.Grant) { grant.Capabilities = identity.NewCapabilitySet(identity.CapabilityWrite) }, ErrGrantCapabilityMissing},
		{"escalation", func(grant *identity.Grant) {
			grant.Capabilities = identity.NewCapabilitySet(identity.CapabilityRead, identity.CapabilityAdmin)
		}, ErrGrantCapabilityEscalation},
		{"zero epoch", func(grant *identity.Grant) { grant.Epoch = 0 }, ErrInvalidGrant},
		{"empty caps", func(grant *identity.Grant) { grant.Capabilities = nil }, ErrInvalidGrant},
	}
	for _, testCase := range cases {
		grant := valid
		testCase.mutate(&grant)
		registry := registryAt(now)
		if err := registry.RegisterTarget(target.Kind, &stubAuthorizer{grant: grant}); err != nil {
			t.Fatalf("%s: RegisterTarget() error = %v", testCase.name, err)
		}
		if _, err := registry.Authorize(context.Background(), principal, identity.CapabilityRead, target); !errors.Is(err, testCase.want) {
			t.Fatalf("%s: error = %v, want %v", testCase.name, err, testCase.want)
		}
	}
}

func TestRegistryAuthorizePropagatesAuthorizerError(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	principal := testPrincipal(t)
	target := testTarget()
	authorizerErr := errors.New("authorizer failure")
	registry := registryAt(now)
	if err := registry.RegisterTarget(target.Kind, &stubAuthorizer{err: authorizerErr}); err != nil {
		t.Fatalf("RegisterTarget() error = %v", err)
	}
	if _, err := registry.Authorize(context.Background(), principal, identity.CapabilityRead, target); !errors.Is(err, authorizerErr) {
		t.Fatalf("authorizer error = %v, want wrapped authorizer failure", err)
	}
}

func TestRegistryZeroValueIsUsable(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	principal := testPrincipal(t)
	target := testTarget()
	registry := &Registry{}
	registry.now = func() time.Time { return now }
	if err := registry.RegisterTarget(target.Kind, &stubAuthorizer{grant: validGrant(principal, target, now)}); err != nil {
		t.Fatalf("RegisterTarget() error = %v", err)
	}
	if _, err := registry.Authorize(context.Background(), principal, identity.CapabilityRead, target); err != nil {
		t.Fatalf("Authorize() error = %v", err)
	}
}
