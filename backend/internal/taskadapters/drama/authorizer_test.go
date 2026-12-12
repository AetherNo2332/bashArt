package drama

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
	productions map[string]*model.DramaProduction
	users       map[string]*model.User
}

func (f *fakeRepository) DramaProduction(projectID string) (*model.DramaProduction, error) {
	production := f.productions[projectID]
	if production == nil {
		return nil, errors.New("not found")
	}
	return production, nil
}

func (f *fakeRepository) User(id string) (*model.User, error) {
	user := f.users[id]
	if user == nil {
		return nil, errors.New("not found")
	}
	return user, nil
}

func dramaTestPrincipal(t *testing.T, userID string, capabilities ...identity.Capability) identity.Principal {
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

func dramaTestTarget(projectID string) identity.ResourceRef {
	return identity.ResourceRef{Kind: KindDramaProject, ID: projectID}
}

func newDramaTestAuthorizer(t *testing.T) (*Authorizer, *fakeRepository, time.Time) {
	t.Helper()
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	repo := &fakeRepository{
		productions: map[string]*model.DramaProduction{
			"project-a": {ProjectID: "project-a", UserID: "user-a", Revision: 7},
			"project-b": {ProjectID: "project-b", UserID: "user-b", Revision: 3},
		},
		users: map[string]*model.User{
			"user-a": {ID: "user-a", Status: model.UserStatusActive},
			"user-b": {ID: "user-b", Status: model.UserStatusDisabled},
		},
	}
	authorizer, err := NewAuthorizer(AuthorizerOptions{
		Repository: repo,
		Now:        func() time.Time { return now },
		TTL:        time.Hour,
	})
	if err != nil {
		t.Fatalf("authorizer: %v", err)
	}
	return authorizer, repo, now
}

func TestNewAuthorizerRequiresRepository(t *testing.T) {
	if _, err := NewAuthorizer(AuthorizerOptions{}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("want ErrUnavailable, got %v", err)
	}
}

func TestAuthorizerMintsBoundedGrant(t *testing.T) {
	authorizer, _, now := newDramaTestAuthorizer(t)
	principal := dramaTestPrincipal(t, "user-a", identity.CapabilityRead, identity.CapabilityWrite)
	grant, err := authorizer.Authorize(context.Background(), principal, identity.CapabilityWrite, dramaTestTarget("project-a"))
	if err != nil {
		t.Fatalf("authorize: %v", err)
	}
	if grant.ID == "" || grant.Subject != principal.Subject() || grant.Owner != principal.Owner {
		t.Fatalf("grant identity mismatch: %+v", grant)
	}
	if grant.Target != dramaTestTarget("project-a") || grant.Epoch != 7 {
		t.Fatalf("grant target/epoch mismatch: %+v", grant)
	}
	if !grant.ExpiresAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("grant expiry = %v", grant.ExpiresAt)
	}
	if !grant.Capabilities.Has(identity.CapabilityRead) || !grant.Capabilities.Has(identity.CapabilityWrite) {
		t.Fatalf("grant capabilities: %+v", grant.Capabilities)
	}
}

func TestAuthorizerUsesRevisionFloorOfOne(t *testing.T) {
	authorizer, repo, _ := newDramaTestAuthorizer(t)
	repo.productions["project-zero"] = &model.DramaProduction{ProjectID: "project-zero", UserID: "user-a", Revision: 0}
	principal := dramaTestPrincipal(t, "user-a", identity.CapabilityRead)
	grant, err := authorizer.Authorize(context.Background(), principal, identity.CapabilityRead, dramaTestTarget("project-zero"))
	if err != nil {
		t.Fatalf("authorize: %v", err)
	}
	if grant.Epoch != 1 {
		t.Fatalf("epoch = %d, want 1", grant.Epoch)
	}
}

func TestAuthorizerRejectsCrossAccountProject(t *testing.T) {
	authorizer, _, _ := newDramaTestAuthorizer(t)
	principal := dramaTestPrincipal(t, "user-a", identity.CapabilityWrite)
	_, err := authorizer.Authorize(context.Background(), principal, identity.CapabilityWrite, dramaTestTarget("project-b"))
	if !errors.Is(err, ErrTargetForbidden) {
		t.Fatalf("want ErrTargetForbidden, got %v", err)
	}
}

func TestAuthorizerRejectsForgedOwnerTargetMismatch(t *testing.T) {
	authorizer, _, _ := newDramaTestAuthorizer(t)
	principal := dramaTestPrincipal(t, "user-a", identity.CapabilityWrite)
	principal.Owner = identity.OwnerScope{Kind: identity.OwnerUser, ID: "user-b"}
	_, err := authorizer.Authorize(context.Background(), principal, identity.CapabilityWrite, dramaTestTarget("project-a"))
	if !errors.Is(err, ErrTargetForbidden) {
		t.Fatalf("want ErrTargetForbidden, got %v", err)
	}
}

func TestAuthorizerRejectsEmptyPrincipal(t *testing.T) {
	authorizer, _, _ := newDramaTestAuthorizer(t)
	for _, principal := range []identity.Principal{
		{},
		{ID: "user-a"},
		{Owner: identity.OwnerScope{Kind: identity.OwnerUser, ID: "user-a"}},
	} {
		if _, err := authorizer.Authorize(context.Background(), principal, identity.CapabilityRead, dramaTestTarget("project-a")); !errors.Is(err, ErrPrincipalRequired) {
			t.Fatalf("principal %+v: want ErrPrincipalRequired, got %v", principal, err)
		}
	}
}

func TestAuthorizerRejectsNonUserOwner(t *testing.T) {
	authorizer, _, _ := newDramaTestAuthorizer(t)
	principal := dramaTestPrincipal(t, "user-a", identity.CapabilityWrite)
	principal.Owner = identity.OwnerScope{Kind: identity.OwnerKind("workspace"), ID: "user-a"}
	_, err := authorizer.Authorize(context.Background(), principal, identity.CapabilityWrite, dramaTestTarget("project-a"))
	if !errors.Is(err, ErrTargetForbidden) {
		t.Fatalf("want ErrTargetForbidden, got %v", err)
	}
}

func TestAuthorizerRejectsWrongTargetKind(t *testing.T) {
	authorizer, _, _ := newDramaTestAuthorizer(t)
	principal := dramaTestPrincipal(t, "user-a", identity.CapabilityWrite)
	_, err := authorizer.Authorize(context.Background(), principal, identity.CapabilityWrite, identity.ResourceRef{Kind: "canvas", ID: "project-a"})
	if !errors.Is(err, ErrTargetForbidden) {
		t.Fatalf("want ErrTargetForbidden, got %v", err)
	}
}

func TestAuthorizerRejectsDisabledAccount(t *testing.T) {
	authorizer, _, _ := newDramaTestAuthorizer(t)
	principal := dramaTestPrincipal(t, "user-b", identity.CapabilityWrite)
	_, err := authorizer.Authorize(context.Background(), principal, identity.CapabilityWrite, dramaTestTarget("project-b"))
	if !errors.Is(err, ErrAccountInactive) {
		t.Fatalf("want ErrAccountInactive, got %v", err)
	}
}

func TestAuthorizerRejectsMissingCapability(t *testing.T) {
	authorizer, _, _ := newDramaTestAuthorizer(t)
	readOnly := dramaTestPrincipal(t, "user-a", identity.CapabilityRead)
	if _, err := authorizer.Authorize(context.Background(), readOnly, identity.CapabilityWrite, dramaTestTarget("project-a")); !errors.Is(err, ErrCapabilityMissing) {
		t.Fatalf("want ErrCapabilityMissing, got %v", err)
	}
	manager, err := authz.NewFactory().User(authz.UserFacts{
		ID: "user-a", Role: authz.AccountRoleAdmin, Status: authz.AccountStatusActive,
		Capabilities: identity.NewCapabilitySet(identity.CapabilityManage),
	})
	if err != nil {
		t.Fatalf("admin principal: %v", err)
	}
	if _, err := authorizer.Authorize(context.Background(), manager, identity.CapabilityManage, dramaTestTarget("project-a")); !errors.Is(err, ErrCapabilityMissing) {
		t.Fatalf("manage: want ErrCapabilityMissing, got %v", err)
	}
}
