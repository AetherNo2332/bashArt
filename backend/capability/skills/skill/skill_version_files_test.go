package skill

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"bashart/backend/capability/skills/api"
	"bashart/backend/foundation/identity"
)

func createVersionedSkill(t *testing.T, f *T, owner identity.Principal) (api.SkillDetail, api.SaveSkillFilesResult) {
	t.Helper()
	detail, err := f.Create(context.Background(), owner, api.CreateSkillInput{
		Name: "Versioned Kit",
		Files: []api.SkillFileInput{
			{Path: "SKILL.md", Content: "# v1 instructions\n"},
			{Path: "notes/guide.md", Content: "v1 note"},
		},
	})
	if err != nil {
		t.Fatalf("create versioned skill: %v", err)
	}
	saved, err := f.SaveFiles(context.Background(), owner, detail.ID, api.SaveSkillFilesInput{
		BaseVersionID: detail.CurrentVersionID,
		VersionLabel:  "v2",
		Summary:       "second cut",
		Files: []api.SkillFileInput{
			{Path: "SKILL.md", Content: "# v2 instructions\n"},
			{Path: "reference.md", Content: "v2 extra"},
		},
	})
	if err != nil {
		t.Fatalf("save second version: %v", err)
	}
	return detail, saved
}

func TestReadSkillVersionFiles_ReturnsHistoricalFilesAndMetadata(t *testing.T) {
	fs := newFakeStore()
	f := newTestSkill(t, fs)
	ctx := context.Background()
	owner := identity.Principal{UserID: "u1", Role: "user"}
	detail, saved := createVersionedSkill(t, f, owner)
	skillID := detail.ID
	v1ID := detail.CurrentVersionID
	v2ID := saved.VersionID

	beforeVersions := len(fs.versions[skillID])
	res, err := f.ReadVersionFiles(ctx, owner, skillID, v1ID)
	if err != nil {
		t.Fatalf("read v1: %v", err)
	}
	if res.SkillID != skillID || res.VersionID != v1ID || res.VersionLabel != "v1" {
		t.Fatalf("v1 result identity = %+v", res)
	}
	if res.Revision != 2 {
		t.Fatalf("v1 revision = %d, want current revision 2", res.Revision)
	}
	wantBytes := int64(len("# v1 instructions\n") + len("v1 note"))
	if res.FileCount != 2 || res.TotalBytes != wantBytes {
		t.Fatalf("v1 file_count=%d total_bytes=%d, want 2 and %d", res.FileCount, res.TotalBytes, wantBytes)
	}
	if res.Files == nil || len(res.Files) != 2 {
		t.Fatalf("v1 files = %#v, want 2 non-nil files", res.Files)
	}
	if res.Files[0].Path != "SKILL.md" || res.Files[0].Content != "# v1 instructions\n" ||
		res.Files[1].Path != "notes/guide.md" || res.Files[1].Content != "v1 note" {
		t.Fatalf("v1 files = %+v", res.Files)
	}
	for _, file := range res.Files {
		if file.SkillID != skillID || file.VersionID != v1ID || file.MimeType == "" || file.SizeBytes != int64(len(file.Content)) {
			t.Fatalf("v1 file metadata = %+v", file)
		}
	}

	v2, err := f.ReadVersionFiles(ctx, owner, skillID, v2ID)
	if err != nil {
		t.Fatalf("read v2: %v", err)
	}
	if v2.VersionID != v2ID || v2.VersionLabel != "v2" || v2.Revision != 2 || v2.FileCount != 2 {
		t.Fatalf("v2 result = %+v", v2)
	}
	if v2.TotalBytes != int64(len("# v2 instructions\n")+len("v2 extra")) {
		t.Fatalf("v2 total_bytes = %d", v2.TotalBytes)
	}
	if len(v2.Files) != 2 || v2.Files[0].Path != "SKILL.md" || v2.Files[0].Content != "# v2 instructions\n" || v2.Files[1].Path != "reference.md" {
		t.Fatalf("v2 files = %+v", v2.Files)
	}

	// Reads must not create versions or move the current pointer.
	if len(fs.versions[skillID]) != beforeVersions {
		t.Fatalf("version count changed by read: %d -> %d", beforeVersions, len(fs.versions[skillID]))
	}
	if fs.skills[skillID].CurrentVersionID != v2ID || fs.skills[skillID].Revision != 2 {
		t.Fatalf("read mutated skill: %+v", fs.skills[skillID])
	}

	// A version with no files still returns a non-nil empty list.
	fs.skills["empty-version"] = api.SkillSummary{
		ID: "empty-version", OwnerUserID: "u1", Scope: api.SkillScopeUser,
		Status: api.StatusDraft, CurrentVersionID: "ver-empty", Revision: 1,
	}
	fs.versions["empty-version"] = []api.SkillVersion{{ID: "ver-empty", SkillID: "empty-version", VersionLabel: "v1"}}
	empty, err := f.ReadVersionFiles(ctx, owner, "empty-version", "ver-empty")
	if err != nil {
		t.Fatalf("read empty version: %v", err)
	}
	if empty.Files == nil || len(empty.Files) != 0 || empty.FileCount != 0 || empty.TotalBytes != 0 {
		t.Fatalf("empty version result = %+v, want non-nil empty files", empty)
	}
}

func TestReadSkillVersionFiles_Authorization(t *testing.T) {
	ctx := context.Background()
	admin := identity.Principal{UserID: "admin-1", Role: "admin"}
	owner := identity.Principal{UserID: "u1", Role: "user"}
	other := identity.Principal{UserID: "u2", Role: "user"}

	t.Run("owner draft", func(t *testing.T) {
		fs := newFakeStore()
		f := newTestSkill(t, fs)
		detail, _ := createVersionedSkill(t, f, owner)
		res, err := f.ReadVersionFiles(ctx, owner, detail.ID, detail.CurrentVersionID)
		if err != nil {
			t.Fatalf("owner draft read: %v", err)
		}
		if len(res.Files) != 2 || res.Files[0].Content != "# v1 instructions\n" {
			t.Fatalf("unexpected v1 content: %+v", res.Files)
		}
	})

	t.Run("admin draft via admin fallback", func(t *testing.T) {
		fs := newFakeStore()
		f := newTestSkill(t, fs)
		detail, _ := createVersionedSkill(t, f, owner)
		res, err := f.ReadVersionFiles(ctx, admin, detail.ID, detail.CurrentVersionID)
		if err != nil {
			t.Fatalf("admin draft read: %v", err)
		}
		if res.VersionID != detail.CurrentVersionID || len(res.Files) != 2 {
			t.Fatalf("admin read result = %+v", res)
		}
	})

	t.Run("visible published public scopes", func(t *testing.T) {
		for _, scope := range []string{api.SkillScopeMarketplace, api.SkillScopeSystem} {
			fs := newFakeStore()
			f := newTestSkill(t, fs)
			pub, err := f.Create(ctx, admin, api.CreateSkillInput{
				Name: "Public " + scope, Scope: scope, Status: api.StatusPublished,
				Files: []api.SkillFileInput{{Path: "SKILL.md", Content: "public " + scope}},
			})
			if err != nil {
				t.Fatalf("create %s: %v", scope, err)
			}
			res, err := f.ReadVersionFiles(ctx, other, pub.ID, pub.CurrentVersionID)
			if err != nil {
				t.Fatalf("non-owner read of published %s: %v", scope, err)
			}
			if len(res.Files) != 1 || res.Files[0].Content != "public "+scope {
				t.Fatalf("published %s files = %+v", scope, res.Files)
			}
		}
	})

	t.Run("non-owner drafts and private scopes are not found", func(t *testing.T) {
		fs := newFakeStore()
		f := newTestSkill(t, fs)
		detail, _ := createVersionedSkill(t, f, owner)
		if _, err := f.ReadVersionFiles(ctx, other, detail.ID, detail.CurrentVersionID); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("non-owner draft err = %v, want ErrNotFound", err)
		}
		// Unpublished marketplace drafts are not visible either.
		draft, err := f.Create(ctx, admin, api.CreateSkillInput{Name: "Market Draft", Scope: api.SkillScopeMarketplace})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.ReadVersionFiles(ctx, other, draft.ID, draft.CurrentVersionID); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("non-owner marketplace draft err = %v, want ErrNotFound", err)
		}
		// A published user-scoped skill stays private to its owner.
		publishedUser, err := f.Create(ctx, owner, api.CreateSkillInput{
			Name: "Private Published", Scope: api.SkillScopeUser, Status: api.StatusPublished,
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.ReadVersionFiles(ctx, other, publishedUser.ID, publishedUser.CurrentVersionID); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("non-owner private published err = %v, want ErrNotFound", err)
		}
	})

	t.Run("unauthenticated", func(t *testing.T) {
		fs := newFakeStore()
		f := newTestSkill(t, fs)
		detail, _ := createVersionedSkill(t, f, owner)
		if _, err := f.ReadVersionFiles(ctx, identity.Principal{}, detail.ID, detail.CurrentVersionID); !errors.Is(err, api.ErrUnauthenticated) {
			t.Fatalf("unauthenticated err = %v, want ErrUnauthenticated", err)
		}
	})
}

func TestReadSkillVersionFiles_RejectsMissingAndCrossSkillVersions(t *testing.T) {
	fs := newFakeStore()
	f := newTestSkill(t, fs)
	ctx := context.Background()
	owner := identity.Principal{UserID: "u1", Role: "user"}
	first, firstSaved := createVersionedSkill(t, f, owner)
	second, err := f.Create(ctx, owner, api.CreateSkillInput{
		Name:  "Other Kit",
		Files: []api.SkillFileInput{{Path: "SKILL.md", Content: "other skill"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := f.ReadVersionFiles(ctx, owner, first.ID, second.CurrentVersionID); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("cross-skill version err = %v, want ErrNotFound", err)
	}
	if _, err := f.ReadVersionFiles(ctx, owner, first.ID, "missing-version"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing version err = %v, want ErrNotFound", err)
	}
	if _, err := f.ReadVersionFiles(ctx, owner, first.ID, ""); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("empty version err = %v, want ErrNotFound", err)
	}
	if _, err := f.ReadVersionFiles(ctx, owner, "missing-skill", first.CurrentVersionID); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing skill err = %v, want ErrNotFound", err)
	}
	// The owning skill still resolves its own versions.
	res, err := f.ReadVersionFiles(ctx, owner, first.ID, firstSaved.VersionID)
	if err != nil || res.VersionID != firstSaved.VersionID || res.Files[0].Content != "# v2 instructions\n" {
		t.Fatalf("own version read = %+v err=%v", res, err)
	}
	if _, err := f.ReadVersionFiles(ctx, owner, second.ID, firstSaved.VersionID); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("reverse cross-skill version err = %v, want ErrNotFound", err)
	}
}

func TestReadSkillVersionFiles_RollbackSavesHistoricalFilesAsNewVersion(t *testing.T) {
	fs := newFakeStore()
	f := newTestSkill(t, fs)
	ctx := context.Background()
	owner := identity.Principal{UserID: "u1", Role: "user"}
	detail, saved := createVersionedSkill(t, f, owner)
	skillID, v1ID, v2ID := detail.ID, detail.CurrentVersionID, saved.VersionID

	v1Before, err := f.ReadVersionFiles(ctx, owner, skillID, v1ID)
	if err != nil {
		t.Fatalf("read v1 before rollback: %v", err)
	}
	v2Before, err := f.ReadVersionFiles(ctx, owner, skillID, v2ID)
	if err != nil {
		t.Fatalf("read v2 before rollback: %v", err)
	}

	// Rolling back means saving the old content as a brand-new version on top
	// of the current latest version; history itself is never rewritten.
	rolledBack, err := f.SaveFiles(ctx, owner, skillID, api.SaveSkillFilesInput{
		BaseVersionID: v2ID,
		VersionLabel:  "rollback-v1",
		Summary:       "restore first cut",
		Files: []api.SkillFileInput{
			{Path: "SKILL.md", Content: v1Before.Files[0].Content},
			{Path: "notes/guide.md", Content: v1Before.Files[1].Content},
		},
	})
	if err != nil {
		t.Fatalf("rollback save: %v", err)
	}
	v3ID := rolledBack.VersionID
	if v3ID == v1ID || v3ID == v2ID {
		t.Fatalf("rollback reused an existing version id %q", v3ID)
	}
	if rolledBack.Revision != 3 || rolledBack.FileCount != 2 || rolledBack.TotalBytes != v1Before.TotalBytes {
		t.Fatalf("rollback result = %+v", rolledBack)
	}
	if rolledBack.VersionLabel != "rollback-v1" {
		t.Fatalf("rollback version label = %q", rolledBack.VersionLabel)
	}

	current, err := f.Get(ctx, owner, skillID)
	if err != nil {
		t.Fatalf("get current: %v", err)
	}
	if current.CurrentVersionID != v3ID {
		t.Fatalf("current version = %q, want %q", current.CurrentVersionID, v3ID)
	}
	if len(current.Files) != 2 || current.Files[0].Content != v1Before.Files[0].Content ||
		current.Files[1].Content != v1Before.Files[1].Content {
		t.Fatalf("current files after rollback = %+v", current.Files)
	}
	if len(current.Versions) != 3 {
		t.Fatalf("version history length = %d, want 3", len(current.Versions))
	}
	if current.Versions[0].ID != v3ID || current.Versions[2].ID != v1ID {
		t.Fatalf("version history order = %+v, want newest first ending with v1", current.Versions)
	}

	// Old versions stay byte-for-byte unchanged after the rollback.
	v1After, err := f.ReadVersionFiles(ctx, owner, skillID, v1ID)
	if err != nil {
		t.Fatalf("read v1 after rollback: %v", err)
	}
	if !reflect.DeepEqual(v1Before.Files, v1After.Files) {
		t.Fatalf("v1 files changed:\nbefore=%+v\nafter=%+v", v1Before.Files, v1After.Files)
	}
	if v1After.VersionLabel != "v1" || v1After.Revision != 3 {
		t.Fatalf("v1 after rollback = %+v", v1After)
	}
	v2After, err := f.ReadVersionFiles(ctx, owner, skillID, v2ID)
	if err != nil {
		t.Fatalf("read v2 after rollback: %v", err)
	}
	if !reflect.DeepEqual(v2Before.Files, v2After.Files) {
		t.Fatalf("v2 files changed:\nbefore=%+v\nafter=%+v", v2Before.Files, v2After.Files)
	}
	if v2After.VersionLabel != "v2" || v2After.Revision != 3 {
		t.Fatalf("v2 after rollback = %+v", v2After)
	}

	v3, err := f.ReadVersionFiles(ctx, owner, skillID, v3ID)
	if err != nil {
		t.Fatalf("read rollback version: %v", err)
	}
	if v3.VersionLabel != "rollback-v1" || v3.FileCount != 2 {
		t.Fatalf("rollback version read = %+v", v3)
	}
	if v3.Files[0].Content != v1Before.Files[0].Content || v3.Files[1].Content != v1Before.Files[1].Content {
		t.Fatalf("rollback files = %+v, want v1 content %+v", v3.Files, v1Before.Files)
	}
	if len(fs.versions[skillID]) != 3 {
		t.Fatalf("stored version count = %d, want 3", len(fs.versions[skillID]))
	}
}
