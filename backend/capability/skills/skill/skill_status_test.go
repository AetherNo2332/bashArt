package skill

import (
	"context"
	"errors"
	"testing"

	"bashart/backend/capability/skills/api"
	"bashart/backend/foundation/identity"
)

func TestUpdateMySkillStatus_OwnerTogglesDraftAndPublished(t *testing.T) {
	fs := newFakeStore()
	sink := &recordingAudit{}
	f := newTestSkill(t, fs, withAuditSink(sink))
	ctx := context.Background()
	user := identity.Principal{UserID: "u1", Role: "user"}

	created, err := f.Create(ctx, user, api.CreateSkillInput{Name: "Toggle Me"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.Status != api.StatusDraft || created.Revision != 1 {
		t.Fatalf("created = %+v, want draft rev 1", created)
	}

	published, err := f.UpdateMyStatus(ctx, user, created.ID, api.UpdateSkillStatusInput{Status: api.StatusPublished})
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	if published.Status != api.StatusPublished || published.Revision != 2 {
		t.Fatalf("published = %+v, want published rev 2", published)
	}

	unpublished, err := f.UpdateMyStatus(ctx, user, created.ID, api.UpdateSkillStatusInput{
		Status:           api.StatusDraft,
		ExpectedRevision: 2,
	})
	if err != nil {
		t.Fatalf("unpublish: %v", err)
	}
	if unpublished.Status != api.StatusDraft || unpublished.Revision != 3 {
		t.Fatalf("unpublished = %+v, want draft rev 3", unpublished)
	}
	assertSkillState(t, fs, created.ID, api.StatusDraft, 3)

	if len(sink.entries) != 2 {
		t.Fatalf("audit entries = %d, want 2", len(sink.entries))
	}
	for _, entry := range sink.entries {
		if entry.Action != "skills.status" || entry.TargetType != "skill" || entry.TargetID != created.ID || entry.ActorUserID != "u1" {
			t.Fatalf("unexpected owner audit entry: %+v", entry)
		}
	}
}

func TestUpdateMySkillStatus_RejectsDisableAndNonUserScopes(t *testing.T) {
	fs := newFakeStore()
	f := newTestSkill(t, fs)
	ctx := context.Background()
	user := identity.Principal{UserID: "u1", Role: "user"}
	other := identity.Principal{UserID: "u2", Role: "user"}
	admin := identity.Principal{UserID: "admin-1", Role: "admin"}

	draft, err := f.Create(ctx, user, api.CreateSkillInput{Name: "Owner Draft"})
	if err != nil {
		t.Fatal(err)
	}

	t.Run("target disabled", func(t *testing.T) {
		_, err := f.UpdateMyStatus(ctx, user, draft.ID, api.UpdateSkillStatusInput{Status: api.StatusDisabled})
		if !errors.Is(err, api.ErrForbidden) {
			t.Fatalf("err = %v, want ErrForbidden", err)
		}
		assertSkillState(t, fs, draft.ID, api.StatusDraft, 1)
	})

	t.Run("existing disabled cannot be re-enabled", func(t *testing.T) {
		disabled, err := f.Create(ctx, user, api.CreateSkillInput{Name: "Disabled Skill", Status: api.StatusDisabled})
		if err != nil {
			t.Fatal(err)
		}
		for _, target := range []string{api.StatusPublished, api.StatusDraft} {
			_, err := f.UpdateMyStatus(ctx, user, disabled.ID, api.UpdateSkillStatusInput{Status: target})
			if !errors.Is(err, api.ErrForbidden) {
				t.Fatalf("target %s err = %v, want ErrForbidden", target, err)
			}
		}
		assertSkillState(t, fs, disabled.ID, api.StatusDisabled, 1)
	})

	t.Run("non-user scopes", func(t *testing.T) {
		for _, scope := range []string{api.SkillScopeMarketplace, api.SkillScopeSystem} {
			owned, err := f.Create(ctx, admin, api.CreateSkillInput{
				Name:  "Admin Owned " + scope,
				Scope: scope,
			})
			if err != nil {
				t.Fatalf("create %s: %v", scope, err)
			}
			_, err = f.UpdateMyStatus(ctx, admin, owned.ID, api.UpdateSkillStatusInput{Status: api.StatusPublished})
			if !errors.Is(err, api.ErrForbidden) {
				t.Fatalf("scope %s err = %v, want ErrForbidden", scope, err)
			}
			assertSkillState(t, fs, owned.ID, api.StatusDraft, 1)
		}
	})

	t.Run("non-owner and admin outsider", func(t *testing.T) {
		for _, caller := range []identity.Principal{other, admin} {
			_, err := f.UpdateMyStatus(ctx, caller, draft.ID, api.UpdateSkillStatusInput{Status: api.StatusPublished})
			if !errors.Is(err, api.ErrForbidden) {
				t.Fatalf("caller %s err = %v, want ErrForbidden", caller.UserID, err)
			}
		}
		assertSkillState(t, fs, draft.ID, api.StatusDraft, 1)
	})
}

func TestUpdateMySkillStatus_ExpectedRevisionAndValidation(t *testing.T) {
	fs := newFakeStore()
	f := newTestSkill(t, fs)
	ctx := context.Background()
	user := identity.Principal{UserID: "u1", Role: "user"}
	unauth := identity.Principal{}

	created, err := f.Create(ctx, user, api.CreateSkillInput{Name: "CAS Skill"})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := f.UpdateMyStatus(ctx, user, created.ID, api.UpdateSkillStatusInput{Status: "archived"}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("invalid status err = %v, want ErrInvalidRequest", err)
	}
	if _, err := f.UpdateMyStatus(ctx, user, created.ID, api.UpdateSkillStatusInput{Status: api.StatusPublished, ExpectedRevision: -1}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("negative revision err = %v, want ErrInvalidRequest", err)
	}
	if _, err := f.UpdateMyStatus(ctx, user, created.ID, api.UpdateSkillStatusInput{Status: api.StatusDraft}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("no-op draft->draft err = %v, want ErrInvalidRequest", err)
	}
	assertSkillState(t, fs, created.ID, api.StatusDraft, 1)

	published, err := f.UpdateMyStatus(ctx, user, created.ID, api.UpdateSkillStatusInput{Status: api.StatusPublished})
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	if published.Revision != 2 {
		t.Fatalf("published revision = %d, want 2", published.Revision)
	}

	for _, stale := range []int64{1, 99} {
		if _, err := f.UpdateMyStatus(ctx, user, created.ID, api.UpdateSkillStatusInput{Status: api.StatusDraft, ExpectedRevision: stale}); !errors.Is(err, api.ErrRevisionConflict) {
			t.Fatalf("stale revision %d err = %v, want ErrRevisionConflict", stale, err)
		}
	}
	assertSkillState(t, fs, created.ID, api.StatusPublished, 2)

	// expected_revision 0 means "the current revision".
	unpublished, err := f.UpdateMyStatus(ctx, user, created.ID, api.UpdateSkillStatusInput{Status: api.StatusDraft})
	if err != nil {
		t.Fatalf("unpublish with zero revision: %v", err)
	}
	if unpublished.Status != api.StatusDraft || unpublished.Revision != 3 {
		t.Fatalf("unpublished = %+v, want draft rev 3", unpublished)
	}
	if _, err := f.UpdateMyStatus(ctx, user, created.ID, api.UpdateSkillStatusInput{Status: api.StatusDraft}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("no-op on current status err = %v, want ErrInvalidRequest", err)
	}
	if _, err := f.UpdateMyStatus(ctx, user, "missing-skill", api.UpdateSkillStatusInput{Status: api.StatusPublished}); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing skill err = %v, want ErrNotFound", err)
	}
	if _, err := f.UpdateMyStatus(ctx, unauth, created.ID, api.UpdateSkillStatusInput{Status: api.StatusPublished}); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("unauthenticated err = %v, want ErrUnauthenticated", err)
	}
}

func TestAdminUpdateSkillStatus_KeepsAdminControlAndAudit(t *testing.T) {
	fs := newFakeStore()
	sink := &recordingAudit{}
	f := newTestSkill(t, fs, withAuditSink(sink))
	ctx := context.Background()
	user := identity.Principal{UserID: "u1", Role: "user"}
	admin := identity.Principal{UserID: "admin-1", Role: "admin"}

	owned, err := f.Create(ctx, user, api.CreateSkillInput{Name: "Admin Managed"})
	if err != nil {
		t.Fatal(err)
	}

	disabled, err := f.AdminUpdateStatus(ctx, admin, owned.ID, api.UpdateSkillStatusInput{Status: api.StatusDisabled})
	if err != nil {
		t.Fatalf("admin disable: %v", err)
	}
	if disabled.Status != api.StatusDisabled || disabled.Revision != 2 {
		t.Fatalf("disabled = %+v, want disabled rev 2", disabled)
	}
	if _, err := f.UpdateMyStatus(ctx, user, owned.ID, api.UpdateSkillStatusInput{Status: api.StatusPublished}); !errors.Is(err, api.ErrForbidden) {
		t.Fatalf("owner re-enable err = %v, want ErrForbidden", err)
	}
	assertSkillState(t, fs, owned.ID, api.StatusDisabled, 2)

	// Admin can re-enable a disabled skill, then move it back to draft.
	enabled, err := f.AdminUpdateStatus(ctx, admin, owned.ID, api.UpdateSkillStatusInput{
		Status:           api.StatusPublished,
		ExpectedRevision: 2,
	})
	if err != nil {
		t.Fatalf("admin enable: %v", err)
	}
	if enabled.Status != api.StatusPublished || enabled.Revision != 3 {
		t.Fatalf("enabled = %+v, want published rev 3", enabled)
	}
	drafted, err := f.AdminUpdateStatus(ctx, admin, owned.ID, api.UpdateSkillStatusInput{Status: api.StatusDraft})
	if err != nil {
		t.Fatalf("admin draft: %v", err)
	}
	if drafted.Status != api.StatusDraft || drafted.Revision != 4 {
		t.Fatalf("drafted = %+v, want draft rev 4", drafted)
	}
	if _, err := f.AdminUpdateStatus(ctx, admin, owned.ID, api.UpdateSkillStatusInput{
		Status:           api.StatusPublished,
		ExpectedRevision: 2,
	}); !errors.Is(err, api.ErrRevisionConflict) {
		t.Fatalf("admin stale revision err = %v, want ErrRevisionConflict", err)
	}
	if _, err := f.AdminUpdateStatus(ctx, admin, owned.ID, api.UpdateSkillStatusInput{Status: "bogus"}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("admin invalid status err = %v, want ErrInvalidRequest", err)
	}
	if _, err := f.AdminUpdateStatus(ctx, admin, owned.ID, api.UpdateSkillStatusInput{
		Status:           api.StatusPublished,
		ExpectedRevision: -1,
	}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("admin negative revision err = %v, want ErrInvalidRequest", err)
	}

	// Admin can publish a marketplace draft owned by the admin account.
	market, err := f.Create(ctx, admin, api.CreateSkillInput{Name: "Market Draft", Scope: api.SkillScopeMarketplace})
	if err != nil {
		t.Fatal(err)
	}
	publishedMarket, err := f.AdminUpdateStatus(ctx, admin, market.ID, api.UpdateSkillStatusInput{Status: api.StatusPublished})
	if err != nil {
		t.Fatalf("admin publish marketplace: %v", err)
	}
	if publishedMarket.Status != api.StatusPublished {
		t.Fatalf("market status = %q, want published", publishedMarket.Status)
	}

	if len(sink.entries) != 4 {
		t.Fatalf("audit entries = %d, want 4", len(sink.entries))
	}
	for _, entry := range sink.entries {
		if entry.Action != "skills.admin.status" {
			t.Fatalf("admin audit action = %q, want skills.admin.status", entry.Action)
		}
		if entry.ActorUserID != "admin-1" || entry.TargetType != "skill" {
			t.Fatalf("unexpected admin audit entry: %+v", entry)
		}
	}
}
