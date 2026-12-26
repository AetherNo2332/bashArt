package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/skills/api"
	"bashart/backend/foundation/sqldb"
	_ "modernc.org/sqlite"
)

// skillsTestDDL mirrors backend/migrations/00082_skills.sql followed by the
// 00083_skills.sql column drop.
const skillsTestDDL = `
CREATE TABLE IF NOT EXISTS skills (
  id                 TEXT PRIMARY KEY,
  slug               TEXT NOT NULL DEFAULT '',
  owner_user_id      TEXT NOT NULL,
  scope              TEXT NOT NULL DEFAULT 'user' CHECK (scope IN ('system', 'marketplace', 'user')),
  name               TEXT NOT NULL,
  summary            TEXT NOT NULL DEFAULT '',
  status             TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'published', 'disabled')),
  tags_json          TEXT NOT NULL DEFAULT '[]',
  icon_resource_id   TEXT NOT NULL DEFAULT '',
  category_id        TEXT NOT NULL DEFAULT '',
  current_version_id TEXT NOT NULL DEFAULT '',
  version_label      TEXT NOT NULL DEFAULT 'v1',
  file_count         INTEGER NOT NULL DEFAULT 0,
  total_bytes        BIGINT NOT NULL DEFAULT 0,
  revision           BIGINT NOT NULL DEFAULT 1,
  created_at         TEXT NOT NULL,
  updated_at         TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_skills_slug
  ON skills (slug) WHERE slug <> '';
CREATE INDEX IF NOT EXISTS idx_skills_owner ON skills (owner_user_id, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_skills_scope_status ON skills (scope, status, updated_at DESC);

CREATE TABLE IF NOT EXISTS skill_versions (
  id            TEXT PRIMARY KEY,
  skill_id      TEXT NOT NULL,
  version_label TEXT NOT NULL,
  summary       TEXT NOT NULL DEFAULT '',
  created_by    TEXT NOT NULL DEFAULT '',
  created_at    TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_skill_versions_skill
  ON skill_versions (skill_id, created_at DESC);

CREATE TABLE IF NOT EXISTS skill_files (
  id         TEXT PRIMARY KEY,
  skill_id   TEXT NOT NULL,
  version_id TEXT NOT NULL,
  path       TEXT NOT NULL,
  content    TEXT NOT NULL DEFAULT '',
  mime_type  TEXT NOT NULL DEFAULT 'text/plain; charset=utf-8',
  size_bytes BIGINT NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE (version_id, path)
);

CREATE INDEX IF NOT EXISTS idx_skill_files_skill
  ON skill_files (skill_id);

CREATE TABLE IF NOT EXISTS user_skill_states (
  user_id             TEXT NOT NULL,
  skill_id            TEXT NOT NULL,
  is_favorite         INTEGER NOT NULL DEFAULT 0,
  is_added            INTEGER NOT NULL DEFAULT 0,
  library_category_id TEXT NOT NULL DEFAULT '',
  updated_at          TEXT NOT NULL,
  PRIMARY KEY (user_id, skill_id)
);

CREATE INDEX IF NOT EXISTS idx_user_skill_states_skill
  ON user_skill_states (skill_id);

CREATE TABLE IF NOT EXISTS skill_library_categories (
  id         TEXT PRIMARY KEY,
  user_id    TEXT NOT NULL,
  name       TEXT NOT NULL,
  sort_order INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_skill_library_categories_user
  ON skill_library_categories (user_id, sort_order ASC, name ASC);

CREATE TABLE IF NOT EXISTS skill_curation_settings (
  id         INTEGER PRIMARY KEY CHECK (id = 1),
  revision   BIGINT NOT NULL DEFAULT 1,
  updated_by TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS skill_curation_roots (
  id         TEXT PRIMARY KEY,
  root_tag   TEXT NOT NULL DEFAULT '',
  label      TEXT NOT NULL,
  icon       TEXT NOT NULL DEFAULT '',
  sort_order INTEGER NOT NULL DEFAULT 0,
  enabled    INTEGER NOT NULL DEFAULT 1
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_skill_curation_roots_tag
  ON skill_curation_roots (root_tag) WHERE root_tag <> '';

CREATE TABLE IF NOT EXISTS skill_curation_categories (
  id         TEXT PRIMARY KEY,
  root_tag   TEXT NOT NULL,
  name       TEXT NOT NULL,
  sort_order INTEGER NOT NULL DEFAULT 0,
  enabled    INTEGER NOT NULL DEFAULT 1
);

CREATE INDEX IF NOT EXISTS idx_skill_curation_categories_root
  ON skill_curation_categories (root_tag, sort_order ASC);

CREATE TABLE IF NOT EXISTS skill_curation_assignments (
  skill_id    TEXT NOT NULL,
  root_tag    TEXT NOT NULL,
  category_id TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (skill_id, root_tag, category_id)
);

CREATE INDEX IF NOT EXISTS idx_skill_curation_assignments_root_cat
  ON skill_curation_assignments (root_tag, category_id);

CREATE TABLE IF NOT EXISTS skill_agent_defaults (
  scope      TEXT NOT NULL CHECK (scope IN ('global', 'canvas', 'drama', 'platform', 'home')),
  skill_id   TEXT NOT NULL,
  version_id TEXT NOT NULL DEFAULT '',
  sort_order INTEGER NOT NULL DEFAULT 0,
  enabled    INTEGER NOT NULL DEFAULT 1,
  revision   BIGINT NOT NULL DEFAULT 1,
  updated_by TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL,
  PRIMARY KEY (scope, skill_id)
);
`

func openSQLite(t *testing.T) *S {
	t.Helper()
	sqlDB, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if _, err := sqlDB.Exec(skillsTestDDL); err != nil {
		t.Fatalf("apply inline DDL: %v", err)
	}
	handle, err := sqldb.Open(sqlDB, "sqlite")
	if err != nil {
		t.Fatalf("sqldb open: %v", err)
	}
	s, err := New(Deps{DB: handle})
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	return s
}

func fixedTime() time.Time { return time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC) }

func seedSkill(t *testing.T, s *S, id, slug, owner, scope, status, versionID, content string) api.SkillDetail {
	t.Helper()
	now := fixedTime()
	detail, err := s.CreateSkill(context.Background(),
		api.SkillSummary{
			ID: id, Slug: slug, OwnerUserID: owner, Scope: scope, Name: "Skill " + id,
			Summary: "Summary " + id, Status: status, Tags: []string{"drama", "shot"},
			CurrentVersionID: versionID, VersionLabel: "v1", FileCount: 1,
			TotalBytes: int64(len(content)), Revision: 1, CreatedAt: now, UpdatedAt: now,
		},
		api.SkillVersion{ID: versionID, SkillID: id, VersionLabel: "v1", Summary: "init", CreatedBy: owner, CreatedAt: now},
		[]api.SkillPackageFile{{
			ID: "file-" + versionID, SkillID: id, VersionID: versionID, Path: "SKILL.md",
			Content: content, MimeType: "text/markdown; charset=utf-8", SizeBytes: int64(len(content)),
			CreatedAt: now, UpdatedAt: now,
		}},
		nil,
	)
	if err != nil {
		t.Fatalf("seedSkill(%s): %v", id, err)
	}
	return detail
}

func TestSQLite_SkillLifecycleCountsAndVersionCAS(t *testing.T) {
	s := openSQLite(t)
	ctx := context.Background()
	now := fixedTime()

	mkt := seedSkill(t, s, "s-mkt", "mkt-skill", "admin-1", api.SkillScopeMarketplace, api.StatusPublished, "v-mkt-1", "# Mkt\n100% ready")
	own := seedSkill(t, s, "s-own", "own-skill", "user-1", api.SkillScopeUser, api.StatusDraft, "v-own-1", "# Own\nhello")
	seedSkill(t, s, "s-other", "other-skill", "user-2", api.SkillScopeUser, api.StatusDraft, "v-other-1", "# Other")

	// Duplicate slug fails with ErrConflict.
	_, err := s.CreateSkill(ctx,
		api.SkillSummary{ID: "dup", Slug: "mkt-skill", OwnerUserID: "user-1", Scope: api.SkillScopeUser, Name: "Dup", Status: api.StatusDraft, Tags: []string{}, CurrentVersionID: "v-dup", VersionLabel: "v1", Revision: 1, CreatedAt: now, UpdatedAt: now},
		api.SkillVersion{ID: "v-dup", SkillID: "dup", VersionLabel: "v1", CreatedBy: "user-1", CreatedAt: now},
		nil, nil,
	)
	if !errors.Is(err, api.ErrConflict) {
		t.Fatalf("duplicate slug err = %v, want ErrConflict", err)
	}

	// Favorite and add marketplace skill.
	tr := true
	if _, err := s.UpsertUserState(ctx, "user-1", mkt.ID, &tr, &tr, now); err != nil {
		t.Fatalf("upsert state: %v", err)
	}

	// Counts remain independent of search keyword filter!
	items, total, counts, err := s.ListSkills(ctx, "user-1", api.ListSkillsQuery{
		Scope: api.QueryScopeMarketplace, Keyword: "100% missing", Page: 1, PageSize: 10,
	})
	if err != nil {
		t.Fatalf("list skills: %v", err)
	}
	if len(items) != 0 || total != 0 {
		t.Fatalf("expected 0 filtered items, got %d total=%d", len(items), total)
	}
	if counts.Marketplace != 1 || counts.Created != 1 || counts.Favorites != 1 || counts.Added != 1 || counts.Mine != 2 {
		t.Fatalf("unexpected filter-independent counts: %+v", counts)
	}

	// Save files with matching base_version_id succeeds, stale fails with ErrRevisionConflict.
	saved, err := s.SaveSkillFiles(ctx, own.ID, "v-own-1",
		api.SkillVersion{ID: "v-own-2", SkillID: own.ID, VersionLabel: "v2", CreatedBy: "user-1", CreatedAt: now.Add(time.Minute)},
		[]api.SkillPackageFile{{ID: "f-own-2", SkillID: own.ID, VersionID: "v-own-2", Path: "SKILL.md", Content: "# Own v2", MimeType: "text/markdown; charset=utf-8", SizeBytes: 8, CreatedAt: now, UpdatedAt: now}},
		now.Add(time.Minute), nil,
	)
	if err != nil || saved.Revision != 2 || saved.VersionID != "v-own-2" {
		t.Fatalf("save files = %+v err=%v", saved, err)
	}
	if _, err := s.SaveSkillFiles(ctx, own.ID, "v-own-1",
		api.SkillVersion{ID: "v-own-3", SkillID: own.ID, VersionLabel: "v3", CreatedBy: "user-1", CreatedAt: now},
		nil, now, nil,
	); !errors.Is(err, api.ErrRevisionConflict) {
		t.Fatalf("stale save files err = %v, want ErrRevisionConflict", err)
	}

	// Personal library categories CRUD.
	cat, err := s.CreateCategory(ctx, api.SkillLibraryCategory{ID: "cat-u1", UserID: "user-1", Name: "Favorites", SortOrder: 1, CreatedAt: now, UpdatedAt: now})
	if err != nil {
		t.Fatalf("create category: %v", err)
	}
	cats, err := s.ListCategories(ctx, "user-1")
	if err != nil || len(cats) != 1 || cats[0].ID != cat.ID {
		t.Fatalf("list categories = %+v err=%v", cats, err)
	}
	if err := s.DeleteCategory(ctx, "user-2", cat.ID); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign delete category err = %v, want ErrNotFound", err)
	}
	if err := s.DeleteCategory(ctx, "user-1", cat.ID); err != nil {
		t.Fatalf("delete category: %v", err)
	}
}

func TestSQLite_CurationCAS(t *testing.T) {
	s := openSQLite(t)
	ctx := context.Background()
	now := fixedTime()

	initial, err := s.GetCuration(ctx)
	if err != nil || initial.Revision != 0 {
		t.Fatalf("initial curation = %+v err=%v", initial, err)
	}
	if _, err := s.SaveCuration(ctx, "admin-1", api.UpdateCurationInput{ExpectedRevision: 1}, now, nil); !errors.Is(err, api.ErrRevisionConflict) {
		t.Fatalf("wrong initial expected_revision err = %v, want ErrRevisionConflict", err)
	}
	saved, err := s.SaveCuration(ctx, "admin-1", api.UpdateCurationInput{
		ExpectedRevision: 0,
		Roots:            []api.CurationRoot{{ID: "r1", RootTag: "drama", Label: "Drama", SortOrder: 1, Enabled: true}},
		Categories:       []api.CurationCategory{{ID: "c1", RootTag: "drama", Name: "Script", SortOrder: 1, Enabled: true}},
		Assignments:      []api.CurationAssignment{{SkillID: "s1", RootTag: "drama", CategoryID: "c1"}},
	}, now, nil)
	if err != nil || saved.Revision != 1 || len(saved.Assignments) != 1 {
		t.Fatalf("saved curation = %+v err=%v", saved, err)
	}
	if _, err := s.SaveCuration(ctx, "admin-1", api.UpdateCurationInput{ExpectedRevision: 0}, now, nil); !errors.Is(err, api.ErrRevisionConflict) {
		t.Fatalf("stale curation err = %v, want ErrRevisionConflict", err)
	}
}

func TestSQLite_AgentDefaultsCASAndDanglingReference(t *testing.T) {
	s := openSQLite(t)
	ctx := context.Background()
	now := fixedTime()

	live := seedSkill(t, s, "s-live", "live-skill", "admin-1", api.SkillScopeMarketplace, api.StatusPublished, "v-live-1", "1234567890")
	saved, err := s.SaveAgentSkillDefaults(ctx, "admin-1", api.DefaultScopeCanvas, 0, []api.AgentSkillDefaultInput{
		{SkillID: live.ID, VersionID: "v-live-1", SortOrder: 1, Enabled: true},
		{SkillID: "s-gone", VersionID: "", SortOrder: 2, Enabled: true},
	}, now, nil)
	if err != nil || saved.Revision != 1 || len(saved.Items) != 2 {
		t.Fatalf("saved defaults = %+v err=%v", saved, err)
	}
	if _, err := s.SaveAgentSkillDefaults(ctx, "admin-1", api.DefaultScopeCanvas, 0, nil, now, nil); !errors.Is(err, api.ErrRevisionConflict) {
		t.Fatalf("stale defaults err = %v, want ErrRevisionConflict", err)
	}

	// Delete the live skill: its default entry remains preserved and flagged dangling.
	if err := s.DeleteSkill(ctx, live.ID, nil); err != nil {
		t.Fatalf("delete live skill: %v", err)
	}
	snap, err := s.GetAgentSkillDefaults(ctx, api.DefaultScopeCanvas)
	if err != nil {
		t.Fatalf("get defaults: %v", err)
	}
	if len(snap.Items) != 2 {
		t.Fatalf("expected 2 preserved rows, got %+v", snap.Items)
	}
	for _, it := range snap.Items {
		if !it.Dangling {
			t.Fatalf("expected dangling=true for %+v", it)
		}
	}
}

func TestSQLite_AssignLibraryCategoryUpsertsPreservesFlagsAndClears(t *testing.T) {
	s := openSQLite(t)
	ctx := context.Background()
	now := fixedTime()
	own := seedSkill(t, s, "s-own", "own-skill", "user-1", api.SkillScopeUser, api.StatusDraft, "v-own-1", "# Own")
	other := seedSkill(t, s, "s-other", "other-skill", "user-2", api.SkillScopeUser, api.StatusDraft, "v-other-1", "# Other")

	cat, err := s.CreateCategory(ctx, api.SkillLibraryCategory{ID: "cat-u1", UserID: "user-1", Name: "Scripts", SortOrder: 1, CreatedAt: now, UpdatedAt: now})
	if err != nil {
		t.Fatalf("create category: %v", err)
	}
	foreignCat, err := s.CreateCategory(ctx, api.SkillLibraryCategory{ID: "cat-u2", UserID: "user-2", Name: "Foreign", SortOrder: 1, CreatedAt: now, UpdatedAt: now})
	if err != nil {
		t.Fatalf("create foreign category: %v", err)
	}

	// No user_skill_states row yet: must insert with favorite/added false.
	state, err := s.AssignLibraryCategory(ctx, "user-1", own.ID, cat.ID, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("set category (insert): %v", err)
	}
	if state.LibraryCategoryID != cat.ID || state.IsFavorite || state.IsAdded || !state.UpdatedAt.Equal(now.Add(time.Minute)) {
		t.Fatalf("insert state = %+v", state)
	}
	detail, ok, err := s.GetSkill(ctx, own.ID, "user-1")
	if err != nil || !ok || detail.LibraryCategoryID != cat.ID {
		t.Fatalf("get skill after insert = %+v ok=%v err=%v", detail, ok, err)
	}

	// Favorite/added flags survive a category assignment.
	yes := true
	if _, err := s.UpsertUserState(ctx, "user-1", own.ID, &yes, &yes, now); err != nil {
		t.Fatalf("upsert favorite/added: %v", err)
	}
	state, err = s.AssignLibraryCategory(ctx, "user-1", own.ID, cat.ID, now.Add(2*time.Minute))
	if err != nil || !state.IsFavorite || !state.IsAdded || state.LibraryCategoryID != cat.ID {
		t.Fatalf("state after category update = %+v err=%v", state, err)
	}

	// A category owned by another user is rejected and leaves the assignment intact.
	if _, err := s.AssignLibraryCategory(ctx, "user-1", own.ID, foreignCat.ID, now); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("foreign category err = %v, want ErrInvalidRequest", err)
	}
	detail, _, _ = s.GetSkill(ctx, own.ID, "user-1")
	if detail.LibraryCategoryID != cat.ID {
		t.Fatalf("rejected foreign category changed assignment to %q", detail.LibraryCategoryID)
	}

	// Foreign user's skill state stays separate (store is keyed by user+skill).
	if _, err := s.AssignLibraryCategory(ctx, "user-2", other.ID, cat.ID, now); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("cross-user category err = %v, want ErrInvalidRequest", err)
	}

	// Clearing with an empty id updates the existing row and keeps flags.
	cleared, err := s.AssignLibraryCategory(ctx, "user-1", own.ID, "", now.Add(3*time.Minute))
	if err != nil || cleared.LibraryCategoryID != "" || !cleared.IsFavorite || !cleared.IsAdded {
		t.Fatalf("cleared state = %+v err=%v", cleared, err)
	}

	// Re-assigning and then deleting the category clears the state column.
	if _, err := s.AssignLibraryCategory(ctx, "user-1", own.ID, cat.ID, now.Add(4*time.Minute)); err != nil {
		t.Fatalf("reassign category: %v", err)
	}
	if err := s.DeleteCategory(ctx, "user-1", cat.ID); err != nil {
		t.Fatalf("delete category: %v", err)
	}
	detail, _, _ = s.GetSkill(ctx, own.ID, "user-1")
	if detail.LibraryCategoryID != "" {
		t.Fatalf("library category after delete = %q, want empty", detail.LibraryCategoryID)
	}
}
