package bootstrap

import (
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/agent/sessionprincipal"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type cloudAgentPrincipalFixtureState struct {
	service *Host
	repo    *repository.Repository
	db      *gorm.DB
	run     *model.CloudAgentExecution
	session *model.CloudAgentPiSession
}

func cloudAgentPrincipalFixture(t *testing.T) *cloudAgentPrincipalFixtureState {
	t.Helper()
	s, db, _, _ := creationTestService(t)
	now := time.Now().UTC()
	expires := now.Add(time.Hour)
	run := &model.CloudAgentExecution{
		ID: "agent-run", UserID: "user", Status: "running", Engine: "pi", Revision: 1,
		ConversationID: "agent-run", CanvasID: "agent-canvas",
		LeaseOwner: "worker-a@3", LeaseExpiresAt: &expires,
	}
	session := &model.CloudAgentPiSession{
		ID: model.PiSessionStorageID(run.UserID, run.ConversationID), UserID: run.UserID,
		ConversationID: run.ConversationID, CanvasID: run.CanvasID,
		ActiveRunID: run.ID, LeaseOwner: "worker-a@3", LeaseEpoch: 3, LeaseExpiresAt: &expires,
		FormatVersion: 3, HeaderJSON: "{}", Revision: 1,
	}
	if err := db.Create(run).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(session).Error; err != nil {
		t.Fatal(err)
	}
	return &cloudAgentPrincipalFixtureState{service: s, repo: s.repo, db: db, run: run, session: session}
}

func TestCloudAgentPrincipalMintsAgentFromLiveLease(t *testing.T) {
	f := cloudAgentPrincipalFixture(t)
	principal, err := cloudAgentPrincipal(f.repo, f.run, identity.CapabilityRead, identity.CapabilityWrite)
	if err != nil {
		t.Fatal(err)
	}
	if principal.Actor != (identity.ActorRef{Kind: identity.ActorAgent, ID: f.run.ID}) {
		t.Fatalf("actor = %+v", principal.Actor)
	}
	if principal.Owner != (identity.OwnerScope{Kind: identity.OwnerUser, ID: f.run.UserID}) {
		t.Fatalf("owner = %+v", principal.Owner)
	}
	if principal.ClientID != "agent:"+f.run.ID {
		t.Fatalf("client = %q", principal.ClientID)
	}
	if principal.Role != "agent" || principal.ID != "agent:"+f.run.ID {
		t.Fatalf("legacy role/id = %q/%q", principal.Role, principal.ID)
	}
	if !principal.HasCapability(identity.CapabilityRead) || !principal.HasCapability(identity.CapabilityWrite) {
		t.Fatalf("capabilities = %v", principal.Capabilities)
	}
	if principal.HasCapability(identity.CapabilityManage) || principal.HasCapability(identity.CapabilityAdmin) {
		t.Fatalf("principal exceeded read/write: %v", principal.Capabilities)
	}
	for _, legacy := range principal.Scopes {
		if legacy != "canvas.read" && legacy != "canvas.write" {
			t.Fatalf("unexpected legacy scope %q", legacy)
		}
	}
}

func TestCloudAgentPrincipalRejectsMissingOrExpiredLeases(t *testing.T) {
	now := time.Now().UTC()
	past := now.Add(-time.Minute)
	tests := []struct {
		name   string
		mutate func(*testing.T, *cloudAgentPrincipalFixtureState)
	}{
		{name: "missing run lease owner", mutate: func(_ *testing.T, f *cloudAgentPrincipalFixtureState) { f.run.LeaseOwner = "" }},
		{name: "missing run lease expiry", mutate: func(_ *testing.T, f *cloudAgentPrincipalFixtureState) { f.run.LeaseExpiresAt = nil }},
		{name: "expired run lease", mutate: func(_ *testing.T, f *cloudAgentPrincipalFixtureState) { f.run.LeaseExpiresAt = &past }},
		{name: "missing session", mutate: func(t *testing.T, f *cloudAgentPrincipalFixtureState) {
			if err := f.db.Where("id = ?", f.session.ID).Delete(&model.CloudAgentPiSession{}).Error; err != nil {
				t.Fatal(err)
			}
		}},
		{name: "session active run mismatch", mutate: func(t *testing.T, f *cloudAgentPrincipalFixtureState) {
			if err := f.db.Model(&model.CloudAgentPiSession{}).Where("id = ?", f.session.ID).Update("active_run_id", "other-run").Error; err != nil {
				t.Fatal(err)
			}
		}},
		{name: "session lease owner mismatch", mutate: func(t *testing.T, f *cloudAgentPrincipalFixtureState) {
			if err := f.db.Model(&model.CloudAgentPiSession{}).Where("id = ?", f.session.ID).Update("lease_owner", "worker-b@3").Error; err != nil {
				t.Fatal(err)
			}
		}},
		{name: "session zero epoch", mutate: func(t *testing.T, f *cloudAgentPrincipalFixtureState) {
			if err := f.db.Model(&model.CloudAgentPiSession{}).Where("id = ?", f.session.ID).Update("lease_epoch", 0).Error; err != nil {
				t.Fatal(err)
			}
		}},
		{name: "session expired lease", mutate: func(t *testing.T, f *cloudAgentPrincipalFixtureState) {
			if err := f.db.Model(&model.CloudAgentPiSession{}).Where("id = ?", f.session.ID).Update("lease_expires_at", past).Error; err != nil {
				t.Fatal(err)
			}
		}},
		{name: "run and session epoch mismatch", mutate: func(t *testing.T, f *cloudAgentPrincipalFixtureState) {
			f.run.LeaseOwner = "worker-a@4"
			if err := f.db.Model(&model.CloudAgentExecution{}).Where("id = ?", f.run.ID).Update("lease_owner", "worker-a@4").Error; err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := cloudAgentPrincipalFixture(t)
			tt.mutate(t, f)
			principal, err := cloudAgentPrincipal(f.repo, f.run, identity.CapabilityRead)
			if err == nil || principal.Actor.Valid() {
				t.Fatalf("denied lease minted principal: %+v err=%v", principal, err)
			}
			var appErr *AppError
			if !errors.As(err, &appErr) || appErr.Status != 403 {
				t.Fatalf("expected stable forbidden error, got %v", err)
			}
		})
	}
}

func TestCloudAgentPrincipalDeniesDisabledAndMissingAccounts(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*testing.T, *cloudAgentPrincipalFixtureState)
	}{
		{name: "disabled", mutate: func(t *testing.T, f *cloudAgentPrincipalFixtureState) {
			if err := f.db.Model(&model.User{}).Where("id = ?", f.run.UserID).Update("status", model.UserStatusDisabled).Error; err != nil {
				t.Fatal(err)
			}
		}},
		{name: "missing", mutate: func(_ *testing.T, f *cloudAgentPrincipalFixtureState) { f.run.UserID = "missing-user" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := cloudAgentPrincipalFixture(t)
			tt.mutate(t, f)
			principal, err := cloudAgentPrincipal(f.repo, f.run, identity.CapabilityRead)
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
	f := cloudAgentPrincipalFixture(t)
	if _, err := cloudAgentPrincipal(f.repo, f.run); err == nil {
		t.Fatal("principal minted without a requested capability")
	}
	if _, err := cloudAgentPrincipal(f.repo, nil, identity.CapabilityRead); err == nil {
		t.Fatal("principal minted without a run")
	}
}

func TestCloudAgentPrincipalRejectsElevatedCapability(t *testing.T) {
	f := cloudAgentPrincipalFixture(t)
	for _, capability := range []identity.Capability{identity.CapabilityManage, identity.CapabilityAdmin} {
		principal, err := cloudAgentPrincipal(f.repo, f.run, identity.CapabilityRead, capability)
		var appErr *AppError
		if err == nil || principal.Actor.Valid() || !errors.As(err, &appErr) || appErr.Status != 403 {
			t.Fatalf("capability %q minted principal: %+v err=%v", capability, principal, err)
		}
	}
}

func TestCloudAgentRunPrincipalLoadsRunAndFailsClosed(t *testing.T) {
	f := cloudAgentPrincipalFixture(t)
	state := &cloudAgentRuntime{RuntimeRunID: f.run.ID}
	principal, err := cloudAgentRunPrincipal(f.repo, state, f.run.UserID, identity.CapabilityRead)
	if err != nil {
		t.Fatal(err)
	}
	if principal.Actor != (identity.ActorRef{Kind: identity.ActorAgent, ID: f.run.ID}) {
		t.Fatalf("actor = %+v", principal.Actor)
	}
	// 前两类是授权拒绝，必须回稳定的 403；缺 runtime 是装配缺失，生产与夹具都回
	// ErrUnavailable。两者都必须 fail closed，但只有前者是 403。
	for _, denied := range []struct {
		name   string
		state  *cloudAgentRuntime
		user   string
		status int
	}{
		{name: "missing run", state: &cloudAgentRuntime{RuntimeRunID: "other-run"}, user: f.run.UserID, status: 403},
		{name: "foreign user", state: state, user: "other-user", status: 403},
		{name: "missing runtime", state: nil, user: f.run.UserID, status: 0},
	} {
		principal, err := cloudAgentRunPrincipal(f.repo, denied.state, denied.user, identity.CapabilityRead)
		if err == nil || principal.Actor.Valid() {
			t.Fatalf("%s minted principal: %+v err=%v", denied.name, principal, err)
		}
		if denied.status == 0 {
			if !errors.Is(err, sessionprincipal.ErrUnavailable) {
				t.Fatalf("%s must fail closed as unavailable, got %v", denied.name, err)
			}
			continue
		}
		var appErr *AppError
		if !errors.As(err, &appErr) || appErr.Status != denied.status {
			t.Fatalf("%s expected stable forbidden error, got %v", denied.name, err)
		}
	}
}

func TestCloudAgentPrewarmUsesAuthenticatedUserPrincipal(t *testing.T) {
	f := cloudAgentPrincipalFixture(t)
	principal, err := cloudAgentRunPrincipal(f.repo, &cloudAgentRuntime{RuntimeRunID: "prewarm"}, f.run.UserID, identity.CapabilityRead)
	if err != nil {
		t.Fatal(err)
	}
	if principal.Actor != (identity.ActorRef{Kind: identity.ActorUser, ID: f.run.UserID}) {
		t.Fatalf("prewarm actor = %+v", principal.Actor)
	}
	if principal.ClientID != "prewarm" {
		t.Fatalf("prewarm client = %q", principal.ClientID)
	}
	if !principal.HasCapability(identity.CapabilityRead) {
		t.Fatalf("prewarm capabilities = %v", principal.Capabilities)
	}
}

func TestCloudAgentNonPiRunUsesAuthenticatedUserPrincipal(t *testing.T) {
	f := cloudAgentPrincipalFixture(t)
	run := &model.CloudAgentExecution{ID: "cli-run", UserID: f.run.UserID, Engine: "canvas-cli"}
	principal, err := cloudAgentPrincipal(f.repo, run, identity.CapabilityRead)
	if err != nil {
		t.Fatal(err)
	}
	if principal.Actor != (identity.ActorRef{Kind: identity.ActorUser, ID: f.run.UserID}) {
		t.Fatalf("cli actor = %+v", principal.Actor)
	}
}
