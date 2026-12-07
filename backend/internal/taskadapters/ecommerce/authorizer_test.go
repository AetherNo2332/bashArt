package ecommerce

import (
	"context"
	"errors"
	"testing"
	"time"

	"yingce/backend/internal/authz"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
)

type fakeRepository struct {
	projects map[string]*model.EcommerceProject
	users    map[string]*model.User
}

func (f *fakeRepository) EcommerceProject(userID, id string) (*model.EcommerceProject, error) {
	project := f.projects[userID+"/"+id]
	if project == nil {
		return nil, errors.New("not found")
	}
	return project, nil
}

func (f *fakeRepository) User(id string) (*model.User, error) {
	user := f.users[id]
	if user == nil {
		return nil, errors.New("not found")
	}
	return user, nil
}

func ecommerceTestPrincipal(t *testing.T, userID string, capabilities ...identity.Capability) identity.Principal {
	t.Helper()
	principal, err := authz.NewFactory().User(authz.UserFacts{
		ID: userID, Role: authz.AccountRoleUser, Status: authz.AccountStatusActive,
		Capabilities: identity.NewCapabilitySet(capabilities...),
	})
	if err != nil {
		t.Fatalf("principal: %v", err)
	}
	return principal
}

func ecommerceTestTarget(projectID string) identity.ResourceRef {
	return identity.ResourceRef{Kind: KindEcommerceProject, ID: projectID}
}

func newEcommerceTestAuthorizer(t *testing.T) (*Authorizer, *fakeRepository) {
	t.Helper()
	repo := &fakeRepository{
		projects: map[string]*model.EcommerceProject{
			"user-a/project-1": {ID: "project-1", UserID: "user-a", Revision: 4},
			"user-b/project-b": {ID: "project-b", UserID: "user-b", Revision: 2},
		},
		users: map[string]*model.User{
			"user-a": {ID: "user-a", Status: model.UserStatusActive},
			"user-b": {ID: "user-b", Status: model.UserStatusDisabled},
		},
	}
	authorizer, err := NewAuthorizer(AuthorizerOptions{Repository: repo, TTL: time.Hour})
	if err != nil {
		t.Fatalf("authorizer: %v", err)
	}
	return authorizer, repo
}

func TestNewAuthorizerRequiresRepository(t *testing.T) {
	if _, err := NewAuthorizer(AuthorizerOptions{}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("want ErrUnavailable, got %v", err)
	}
}

func TestAuthorizerMintsBoundedGrant(t *testing.T) {
	authorizer, _ := newEcommerceTestAuthorizer(t)
	principal := ecommerceTestPrincipal(t, "user-a", identity.CapabilityRead, identity.CapabilityWrite)
	grant, err := authorizer.Authorize(context.Background(), principal, identity.CapabilityWrite, ecommerceTestTarget("project-1"))
	if err != nil {
		t.Fatalf("authorize: %v", err)
	}
	if grant.Subject != principal.Subject() || grant.Owner != principal.Owner {
		t.Fatalf("grant identity mismatch: %+v", grant)
	}
	if grant.Target != ecommerceTestTarget("project-1") || grant.Epoch != 4 {
		t.Fatalf("grant target/epoch mismatch: %+v", grant)
	}
	if !grant.Capabilities.Has(identity.CapabilityWrite) || !grant.Capabilities.Has(identity.CapabilityRead) {
		t.Fatalf("grant capabilities: %+v", grant.Capabilities)
	}
	if grant.ID == "" || !grant.ExpiresAt.After(time.Now()) {
		t.Fatalf("grant not bounded: %+v", grant)
	}
}

func TestAuthorizerRejectsCrossAccountProject(t *testing.T) {
	authorizer, _ := newEcommerceTestAuthorizer(t)
	principal := ecommerceTestPrincipal(t, "user-a", identity.CapabilityWrite)
	_, err := authorizer.Authorize(context.Background(), principal, identity.CapabilityWrite, ecommerceTestTarget("project-b"))
	if !errors.Is(err, ErrTargetForbidden) {
		t.Fatalf("want ErrTargetForbidden, got %v", err)
	}
}

func TestAuthorizerRejectsEmptyPrincipal(t *testing.T) {
	authorizer, _ := newEcommerceTestAuthorizer(t)
	_, err := authorizer.Authorize(context.Background(), identity.Principal{}, identity.CapabilityWrite, ecommerceTestTarget("project-1"))
	if !errors.Is(err, ErrPrincipalRequired) {
		t.Fatalf("want ErrPrincipalRequired, got %v", err)
	}
}

func TestAuthorizerRejectsNonUserOwner(t *testing.T) {
	authorizer, _ := newEcommerceTestAuthorizer(t)
	principal := ecommerceTestPrincipal(t, "user-a", identity.CapabilityWrite)
	principal.Owner = identity.OwnerScope{Kind: identity.OwnerKind("workspace"), ID: "user-a"}
	_, err := authorizer.Authorize(context.Background(), principal, identity.CapabilityWrite, ecommerceTestTarget("project-1"))
	if !errors.Is(err, ErrTargetForbidden) {
		t.Fatalf("want ErrTargetForbidden, got %v", err)
	}
}

func TestAuthorizerRejectsDisabledAccount(t *testing.T) {
	authorizer, _ := newEcommerceTestAuthorizer(t)
	principal := ecommerceTestPrincipal(t, "user-b", identity.CapabilityWrite)
	_, err := authorizer.Authorize(context.Background(), principal, identity.CapabilityWrite, ecommerceTestTarget("project-b"))
	if !errors.Is(err, ErrAccountInactive) {
		t.Fatalf("want ErrAccountInactive, got %v", err)
	}
}

func TestAuthorizerRejectsWrongTargetKind(t *testing.T) {
	authorizer, _ := newEcommerceTestAuthorizer(t)
	principal := ecommerceTestPrincipal(t, "user-a", identity.CapabilityWrite)
	_, err := authorizer.Authorize(context.Background(), principal, identity.CapabilityWrite, identity.ResourceRef{Kind: "canvas", ID: "project-1"})
	if !errors.Is(err, ErrTargetForbidden) {
		t.Fatalf("want ErrTargetForbidden, got %v", err)
	}
}

func TestAuthorizerRejectsMissingCapability(t *testing.T) {
	authorizer, _ := newEcommerceTestAuthorizer(t)
	principal := ecommerceTestPrincipal(t, "user-a", identity.CapabilityRead)
	_, err := authorizer.Authorize(context.Background(), principal, identity.CapabilityWrite, ecommerceTestTarget("project-1"))
	if !errors.Is(err, ErrCapabilityMissing) {
		t.Fatalf("want ErrCapabilityMissing, got %v", err)
	}
}

func TestAuthorizerRejectsCanceledContext(t *testing.T) {
	authorizer, _ := newEcommerceTestAuthorizer(t)
	principal := ecommerceTestPrincipal(t, "user-a", identity.CapabilityWrite)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := authorizer.Authorize(ctx, principal, identity.CapabilityWrite, ecommerceTestTarget("project-1"))
	if !errors.Is(err, ErrTargetForbidden) {
		t.Fatalf("want ErrTargetForbidden, got %v", err)
	}
}
