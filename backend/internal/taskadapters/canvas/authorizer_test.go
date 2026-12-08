package canvas

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type fakeCanvasRepository struct {
	projects map[string]*model.CanvasProject
	users    map[string]*model.User
	err      error
}

func (f *fakeCanvasRepository) CanvasProjectForUser(userID, id string) (*model.CanvasProject, error) {
	if f.err != nil {
		return nil, f.err
	}
	project := f.projects[id]
	if project == nil || project.UserID != userID {
		return nil, gorm.ErrRecordNotFound
	}
	return project, nil
}

func (f *fakeCanvasRepository) User(id string) (*model.User, error) {
	if f.err != nil {
		return nil, f.err
	}
	user := f.users[id]
	if user == nil {
		return nil, gorm.ErrRecordNotFound
	}
	return user, nil
}

func canvasAuthorizerFixture() (*Authorizer, *fakeCanvasRepository, identity.Principal, time.Time) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	repo := &fakeCanvasRepository{
		projects: map[string]*model.CanvasProject{
			"canvas-a": {ID: "canvas-a", UserID: "user-a", Revision: 7},
			"canvas-b": {ID: "canvas-b", UserID: "user-b", Revision: 3},
		},
		users: map[string]*model.User{
			"user-a": {ID: "user-a", Status: model.UserStatusActive},
			"user-b": {ID: "user-b", Status: model.UserStatusDisabled},
		},
	}
	authorizer, err := NewAuthorizer(AuthorizerOptions{Repository: repo, Now: func() time.Time { return now }})
	if err != nil {
		panic(err)
	}
	principal := identity.Principal{
		ID:           "user-a",
		OwnerID:      "user-a",
		Owner:        identity.OwnerScope{Kind: identity.OwnerUser, ID: "user-a"},
		Actor:        identity.ActorRef{Kind: identity.ActorUser, ID: "user-a"},
		Capabilities: identity.NewCapabilitySet(identity.CapabilityRead, identity.CapabilityWrite),
	}
	return authorizer, repo, principal, now
}

func TestCanvasAuthorizerMintsBoundedGrant(t *testing.T) {
	authorizer, _, principal, now := canvasAuthorizerFixture()
	grant, err := authorizer.Authorize(context.Background(), principal, identity.CapabilityWrite, identity.ResourceRef{Kind: KindCanvas, ID: "canvas-a"})
	if err != nil {
		t.Fatal(err)
	}
	if grant.Subject != principal.Subject() || grant.Owner != principal.Owner || grant.Target.ID != "canvas-a" {
		t.Fatalf("grant = %+v", grant)
	}
	if grant.Epoch != 7 || !grant.ExpiresAt.After(now) || !grant.Capabilities.Has(identity.CapabilityWrite) {
		t.Fatalf("grant bounds = %+v", grant)
	}
}

func TestCanvasAuthorizerRejectsCrossAccountAndInactiveOwner(t *testing.T) {
	authorizer, _, principal, _ := canvasAuthorizerFixture()
	if _, err := authorizer.Authorize(context.Background(), principal, identity.CapabilityRead, identity.ResourceRef{Kind: KindCanvas, ID: "canvas-b"}); !errors.Is(err, ErrTargetForbidden) {
		t.Fatalf("cross-account error = %v, want ErrTargetForbidden", err)
	}
	inactive := principal
	inactive.Owner = identity.OwnerScope{Kind: identity.OwnerUser, ID: "user-b"}
	inactive.OwnerID = "user-b"
	inactive.ID = "user-b"
	if _, err := authorizer.Authorize(context.Background(), inactive, identity.CapabilityRead, identity.ResourceRef{Kind: KindCanvas, ID: "canvas-b"}); !errors.Is(err, ErrAccountInactive) {
		t.Fatalf("inactive owner error = %v, want ErrAccountInactive", err)
	}
}

func TestCanvasAuthorizerRequiresCapability(t *testing.T) {
	authorizer, _, principal, _ := canvasAuthorizerFixture()
	readOnly := principal
	readOnly.Capabilities = identity.NewCapabilitySet(identity.CapabilityRead)
	if _, err := authorizer.Authorize(context.Background(), readOnly, identity.CapabilityWrite, identity.ResourceRef{Kind: KindCanvas, ID: "canvas-a"}); !errors.Is(err, ErrCapabilityMissing) {
		t.Fatalf("missing capability error = %v, want ErrCapabilityMissing", err)
	}
	empty := principal
	empty.Capabilities = nil
	empty.Scopes = nil
	if _, err := authorizer.Authorize(context.Background(), empty, identity.CapabilityRead, identity.ResourceRef{Kind: KindCanvas, ID: "canvas-a"}); !errors.Is(err, ErrCapabilityMissing) {
		t.Fatalf("empty authority error = %v, want ErrCapabilityMissing", err)
	}
	legacy := principal
	legacy.Capabilities = nil
	legacy.Scopes = []string{"canvas.read"}
	if _, err := authorizer.Authorize(context.Background(), legacy, identity.CapabilityRead, identity.ResourceRef{Kind: KindCanvas, ID: "canvas-a"}); err != nil {
		t.Fatalf("legacy scope compatibility = %v", err)
	}
}

func TestCommandAuthorizerRejectsCreateWithoutCapability(t *testing.T) {
	authorizer, _, principal, _ := canvasAuthorizerFixture()
	authorize := CommandAuthorizer(authorizer)
	readOnly := principal
	readOnly.Capabilities = identity.NewCapabilitySet(identity.CapabilityRead)
	if err := authorize(context.Background(), commandAuthorizerRepository(t), readOnly, "", "canvas.write"); !errors.Is(err, ErrCapabilityMissing) {
		t.Fatalf("create without write capability = %v, want ErrCapabilityMissing", err)
	}
}

func commandAuthorizerRepository(t *testing.T) *repository.Repository {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "authorizer.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB, _ := db.DB(); _ = sqlDB.Close() })
	if err = db.AutoMigrate(&model.User{}); err != nil {
		t.Fatal(err)
	}
	return repository.New(db)
}
