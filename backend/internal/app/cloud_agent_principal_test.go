package app

import (
	"errors"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func cloudAgentPrincipalFixture(t *testing.T) (*Service, *repository.Repository, *gorm.DB, *model.CloudAgentExecution) {
	t.Helper()
	s, db, _, _ := creationTestService(t)
	run := &model.CloudAgentExecution{ID: "agent-run", UserID: "user", Status: "running", Revision: 1}
	return s, s.repo, db, run
}

func TestCloudAgentPrincipalMintsAgentActorForActiveOwner(t *testing.T) {
	_, repo, _, run := cloudAgentPrincipalFixture(t)
	principal, err := cloudAgentPrincipal(repo, run, identity.CapabilityRead, identity.CapabilityWrite)
	if err != nil {
		t.Fatal(err)
	}
	if principal.Actor != (identity.ActorRef{Kind: identity.ActorAgent, ID: run.ID}) {
		t.Fatalf("actor = %+v", principal.Actor)
	}
	if principal.Owner != (identity.OwnerScope{Kind: identity.OwnerUser, ID: run.UserID}) || principal.OwnerID != run.UserID {
		t.Fatalf("owner = %+v ownerID=%q", principal.Owner, principal.OwnerID)
	}
	if principal.ClientID != "agent:"+run.ID {
		t.Fatalf("client = %q", principal.ClientID)
	}
	if !principal.HasCapability(identity.CapabilityRead) || !principal.HasCapability(identity.CapabilityWrite) {
		t.Fatalf("capabilities = %v", principal.Capabilities)
	}
	if principal.HasCapability(identity.CapabilityManage) || principal.HasCapability(identity.CapabilityAdmin) {
		t.Fatalf("principal exceeded read/write: %v", principal.Capabilities)
	}
	for _, legacy := range identity.OwnerScopes() {
		if legacy != "canvas.read" && legacy != "canvas.write" && principal.HasScope(legacy) {
			t.Fatalf("principal retained legacy scope %q: %v", legacy, principal.Scopes)
		}
	}
}

func TestCloudAgentPrincipalDeniesDisabledAndMissingAccounts(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(t *testing.T, db *gorm.DB, run *model.CloudAgentExecution)
	}{
		{
			name: "disabled",
			mutate: func(t *testing.T, db *gorm.DB, run *model.CloudAgentExecution) {
				if err := db.Model(&model.User{}).Where("id = ?", run.UserID).Update("status", model.UserStatusDisabled).Error; err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "missing",
			mutate: func(t *testing.T, _ *gorm.DB, run *model.CloudAgentExecution) {
				run.UserID = "missing-user"
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, repo, db, run := cloudAgentPrincipalFixture(t)
			tt.mutate(t, db, run)
			principal, err := cloudAgentPrincipal(repo, run, identity.CapabilityRead)
			if err == nil || principal.Actor.Valid() {
				t.Fatalf("denied account minted principal: %+v err=%v", principal, err)
			}
			var appErr *AppError
			if !errors.As(err, &appErr) || appErr.Status != 403 {
				t.Fatalf("expected stable forbidden error, got %v", err)
			}
		})
	}
}

func TestCloudAgentPrincipalRequiresRequestedCapability(t *testing.T) {
	_, repo, _, run := cloudAgentPrincipalFixture(t)
	if _, err := cloudAgentPrincipal(repo, run); err == nil {
		t.Fatal("principal minted without a requested capability")
	}
	if _, err := cloudAgentPrincipal(repo, nil, identity.CapabilityRead); err == nil {
		t.Fatal("principal minted without a run")
	}
}

func TestCloudAgentPrincipalRejectsElevatedCapability(t *testing.T) {
	_, repo, _, run := cloudAgentPrincipalFixture(t)
	for _, capability := range []identity.Capability{identity.CapabilityManage, identity.CapabilityAdmin} {
		principal, err := cloudAgentPrincipal(repo, run, identity.CapabilityRead, capability)
		var appErr *AppError
		if err == nil || principal.Actor.Valid() || !errors.As(err, &appErr) || appErr.Status != 403 {
			t.Fatalf("capability %q minted principal: %+v err=%v", capability, principal, err)
		}
	}
}

func TestCloudAgentRunPrincipalLoadsRunAndFailsClosed(t *testing.T) {
	_, repo, db, run := cloudAgentPrincipalFixture(t)
	if err := db.Create(run).Error; err != nil {
		t.Fatal(err)
	}
	state := &cloudAgentRuntime{RuntimeRunID: run.ID}
	principal, err := cloudAgentRunPrincipal(repo, state, run.UserID, identity.CapabilityRead)
	if err != nil {
		t.Fatal(err)
	}
	if principal.Actor != (identity.ActorRef{Kind: identity.ActorAgent, ID: run.ID}) {
		t.Fatalf("actor = %+v", principal.Actor)
	}
	for _, denied := range []struct {
		name  string
		state *cloudAgentRuntime
		user  string
	}{
		{name: "missing run", state: &cloudAgentRuntime{RuntimeRunID: "other-run"}, user: run.UserID},
		{name: "foreign user", state: state, user: "other-user"},
		{name: "missing runtime", state: nil, user: run.UserID},
	} {
		principal, err := cloudAgentRunPrincipal(repo, denied.state, denied.user, identity.CapabilityRead)
		var appErr *AppError
		if err == nil || principal.Actor.Valid() || !errors.As(err, &appErr) || appErr.Status != 403 {
			t.Fatalf("%s minted principal: %+v err=%v", denied.name, principal, err)
		}
	}
}
