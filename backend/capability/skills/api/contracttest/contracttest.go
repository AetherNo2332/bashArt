// Package contracttest exercises the public capability/skills contract
// against an in-memory Store port. Consumers call Run with their module constructor.
package contracttest

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/skills/api"
	"bashart/backend/foundation/identity"
	"bashart/backend/foundation/tx"
)

// Contract combines all four skills capability interfaces.
type Contract interface {
	api.SkillCatalog
	api.SkillAdmin
	api.CurationService
	api.DefaultsService
}

// Deps aliases api.Deps for Run callers.
type Deps = api.Deps

// MemoryStore is an in-memory implementation of api.Store for contract tests.
type MemoryStore struct {
	skills     map[string]api.SkillSummary
	versions   map[string][]api.SkillVersion
	files      map[string][]api.SkillPackageFile // key: skillID|versionID
	states     map[string]api.UserSkillState     // key: userID|skillID
	categories map[string]api.SkillLibraryCategory
	curation   api.CurationSnapshot
	defaults   map[string]api.AgentSkillDefaultsSnapshot
}

// NewMemoryStore returns an empty MemoryStore.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		skills:     map[string]api.SkillSummary{},
		versions:   map[string][]api.SkillVersion{},
		files:      map[string][]api.SkillPackageFile{},
		states:     map[string]api.UserSkillState{},
		categories: map[string]api.SkillLibraryCategory{},
		curation: api.CurationSnapshot{
			Roots:       []api.CurationRoot{},
			Categories:  []api.CurationCategory{},
			Assignments: []api.CurationAssignment{},
		},
		defaults: map[string]api.AgentSkillDefaultsSnapshot{},
	}
}

func verKey(skillID, versionID string) string { return skillID + "|" + versionID }
func stateKey(userID, skillID string) string  { return userID + "|" + skillID }
func isVisible(s api.SkillSummary, uid string) bool {
	return s.OwnerUserID == uid || ((s.Scope == api.SkillScopeSystem || s.Scope == api.SkillScopeMarketplace) && s.Status == api.StatusPublished)
}

func (m *MemoryStore) CreateSkill(_ context.Context, skill api.SkillSummary, version api.SkillVersion, files []api.SkillPackageFile, then func(tx.Tx) error) (api.SkillDetail, error) {
	for _, s := range m.skills {
		if s.Slug == skill.Slug {
			return api.SkillDetail{}, api.ErrConflict
		}
	}
	m.skills[skill.ID] = skill
	m.versions[skill.ID] = []api.SkillVersion{version}
	m.files[verKey(skill.ID, version.ID)] = append([]api.SkillPackageFile{}, files...)
	if then != nil {
		if err := then(nil); err != nil {
			return api.SkillDetail{}, err
		}
	}
	return api.SkillDetail{SkillSummary: skill, Versions: []api.SkillVersion{version}, Files: files}, nil
}

func (m *MemoryStore) GetSkill(_ context.Context, id, callerUserID string) (api.SkillDetail, bool, error) {
	sk, ok := m.skills[id]
	if !ok {
		return api.SkillDetail{}, false, nil
	}
	if st, has := m.states[stateKey(callerUserID, id)]; has {
		sk.IsFavorite = st.IsFavorite
		sk.IsAdded = st.IsAdded
		sk.LibraryCategoryID = st.LibraryCategoryID
	}
	return api.SkillDetail{
		SkillSummary: sk,
		Versions:     append([]api.SkillVersion{}, m.versions[id]...),
		Files:        append([]api.SkillPackageFile{}, m.files[verKey(id, sk.CurrentVersionID)]...),
	}, true, nil
}

func (m *MemoryStore) GetSkillSummary(_ context.Context, id string) (api.SkillSummary, bool, error) {
	sk, ok := m.skills[id]
	return sk, ok, nil
}

func (m *MemoryStore) UpdateSkill(_ context.Context, skill api.SkillSummary, expectedRevision int64, then func(tx.Tx) error) (api.SkillSummary, error) {
	cur, ok := m.skills[skill.ID]
	if !ok {
		return api.SkillSummary{}, api.ErrNotFound
	}
	if cur.Revision != expectedRevision {
		return api.SkillSummary{}, api.ErrRevisionConflict
	}
	m.skills[skill.ID] = skill
	if then != nil {
		if err := then(nil); err != nil {
			return api.SkillSummary{}, err
		}
	}
	return skill, nil
}

func (m *MemoryStore) UpdateSkillStatus(_ context.Context, id, status string, expectedRevision int64, updatedAt time.Time, then func(tx.Tx) error) (api.SkillSummary, error) {
	cur, ok := m.skills[id]
	if !ok {
		return api.SkillSummary{}, api.ErrNotFound
	}
	if cur.Revision != expectedRevision {
		return api.SkillSummary{}, api.ErrRevisionConflict
	}
	cur.Status = status
	cur.Revision++
	cur.UpdatedAt = updatedAt
	m.skills[id] = cur
	if then != nil {
		if err := then(nil); err != nil {
			return api.SkillSummary{}, err
		}
	}
	return cur, nil
}

func (m *MemoryStore) DeleteSkill(_ context.Context, id string, then func(tx.Tx) error) error {
	if _, ok := m.skills[id]; !ok {
		return api.ErrNotFound
	}
	delete(m.skills, id)
	delete(m.versions, id)
	for k := range m.states {
		if strings.HasSuffix(k, "|"+id) {
			delete(m.states, k)
		}
	}
	if then != nil {
		return then(nil)
	}
	return nil
}

func (m *MemoryStore) ListSkills(_ context.Context, callerUserID string, query api.ListSkillsQuery) ([]api.SkillSummary, int64, api.SkillCounts, error) {
	var counts api.SkillCounts
	var filtered []api.SkillSummary
	for _, sk := range m.skills {
		st := m.states[stateKey(callerUserID, sk.ID)]
		sk.IsFavorite = st.IsFavorite
		sk.IsAdded = st.IsAdded
		vis := isVisible(sk, callerUserID)
		isMkt := (sk.Scope == api.SkillScopeSystem || sk.Scope == api.SkillScopeMarketplace) && sk.Status == api.StatusPublished
		isCreated := sk.OwnerUserID == callerUserID
		if isMkt {
			counts.Marketplace++
		}
		if isCreated {
			counts.Created++
		}
		if st.IsFavorite && vis {
			counts.Favorites++
		}
		if st.IsAdded && vis {
			counts.Added++
		}
		if isCreated || ((st.IsAdded || st.IsFavorite) && isMkt) {
			counts.Mine++
		}
		var match bool
		switch query.Scope {
		case api.QueryScopeCreated:
			match = isCreated
		case api.QueryScopeFavorites:
			match = st.IsFavorite && vis
		case api.QueryScopeAdded:
			match = st.IsAdded && vis
		case api.QueryScopeMine:
			match = isCreated || ((st.IsAdded || st.IsFavorite) && isMkt)
		default:
			match = isMkt
		}
		if query.Keyword != "" && !strings.Contains(strings.ToLower(sk.Name+sk.Summary+sk.Slug), strings.ToLower(query.Keyword)) {
			match = false
		}
		if query.CategoryID != "" && sk.CategoryID != query.CategoryID {
			match = false
		}
		if match {
			filtered = append(filtered, sk)
		}
	}
	sort.Slice(filtered, func(i, j int) bool { return filtered[i].ID < filtered[j].ID })
	total := int64(len(filtered))
	start := (query.Page - 1) * query.PageSize
	if start >= len(filtered) {
		return []api.SkillSummary{}, total, counts, nil
	}
	end := start + query.PageSize
	if end > len(filtered) {
		end = len(filtered)
	}
	return filtered[start:end], total, counts, nil
}

func (m *MemoryStore) AdminListSkills(_ context.Context, query api.AdminSkillQuery) ([]api.SkillSummary, int64, error) {
	out := make([]api.SkillSummary, 0, len(m.skills))
	for _, sk := range m.skills {
		if query.Status != "" && sk.Status != query.Status {
			continue
		}
		if query.Scope != "" && sk.Scope != query.Scope {
			continue
		}
		out = append(out, sk)
	}
	return out, int64(len(out)), nil
}

func (m *MemoryStore) ReadSkillFiles(_ context.Context, skillID, versionID string) ([]api.SkillPackageFile, error) {
	return append([]api.SkillPackageFile{}, m.files[verKey(skillID, versionID)]...), nil
}

func (m *MemoryStore) SaveSkillFiles(_ context.Context, skillID, baseVersionID string, version api.SkillVersion, files []api.SkillPackageFile, updatedAt time.Time, then func(tx.Tx) error) (api.SaveSkillFilesResult, error) {
	cur, ok := m.skills[skillID]
	if !ok {
		return api.SaveSkillFilesResult{}, api.ErrNotFound
	}
	if cur.CurrentVersionID != baseVersionID {
		return api.SaveSkillFilesResult{}, api.ErrRevisionConflict
	}
	var totalBytes int64
	for _, f := range files {
		totalBytes += f.SizeBytes
	}
	cur.CurrentVersionID = version.ID
	cur.VersionLabel = version.VersionLabel
	cur.FileCount = len(files)
	cur.TotalBytes = totalBytes
	cur.Revision++
	cur.UpdatedAt = updatedAt
	m.skills[skillID] = cur
	m.versions[skillID] = append([]api.SkillVersion{version}, m.versions[skillID]...)
	m.files[verKey(skillID, version.ID)] = append([]api.SkillPackageFile{}, files...)
	if then != nil {
		if err := then(nil); err != nil {
			return api.SaveSkillFilesResult{}, err
		}
	}
	return api.SaveSkillFilesResult{
		SkillID: skillID, VersionID: version.ID, VersionLabel: version.VersionLabel,
		Revision: cur.Revision, FileCount: len(files), TotalBytes: totalBytes, Files: files,
	}, nil
}

func (m *MemoryStore) UpsertUserState(_ context.Context, userID, skillID string, favorite, added *bool, updatedAt time.Time) (api.UserSkillState, error) {
	k := stateKey(userID, skillID)
	st := m.states[k]
	st.UserID = userID
	st.SkillID = skillID
	if favorite != nil {
		st.IsFavorite = *favorite
	}
	if added != nil {
		st.IsAdded = *added
	}
	st.UpdatedAt = updatedAt
	m.states[k] = st
	return st, nil
}

func (m *MemoryStore) ListCategories(_ context.Context, userID string) ([]api.SkillLibraryCategory, error) {
	out := []api.SkillLibraryCategory{}
	for _, c := range m.categories {
		if c.UserID == userID {
			out = append(out, c)
		}
	}
	return out, nil
}

func (m *MemoryStore) AssignLibraryCategory(_ context.Context, userID, skillID, categoryID string, updatedAt time.Time) (api.UserSkillState, error) {
	if categoryID != "" {
		c, ok := m.categories[categoryID]
		if !ok || c.UserID != userID {
			return api.UserSkillState{}, fmt.Errorf("%w: library category does not exist or is not owned by the caller", api.ErrInvalidRequest)
		}
	}
	k := stateKey(userID, skillID)
	st := m.states[k]
	st.UserID = userID
	st.SkillID = skillID
	st.LibraryCategoryID = categoryID
	st.UpdatedAt = updatedAt
	m.states[k] = st
	return st, nil
}

func (m *MemoryStore) CreateCategory(_ context.Context, cat api.SkillLibraryCategory) (api.SkillLibraryCategory, error) {
	m.categories[cat.ID] = cat
	return cat, nil
}

func (m *MemoryStore) DeleteCategory(_ context.Context, userID, id string) error {
	c, ok := m.categories[id]
	if !ok || c.UserID != userID {
		return api.ErrNotFound
	}
	delete(m.categories, id)
	for k, st := range m.states {
		if st.UserID == userID && st.LibraryCategoryID == id {
			st.LibraryCategoryID = ""
			m.states[k] = st
		}
	}
	return nil
}

func (m *MemoryStore) ListEnabledDefaults(_ context.Context, scopes []string) ([]api.AgentSkillDefault, error) {
	want := map[string]bool{}
	for _, s := range scopes {
		want[s] = true
	}
	out := []api.AgentSkillDefault{}
	for sc, snap := range m.defaults {
		if !want[sc] {
			continue
		}
		for _, it := range snap.Items {
			if it.Enabled {
				out = append(out, it)
			}
		}
	}
	return out, nil
}

func (m *MemoryStore) ListAddedSkillIDs(_ context.Context, userID string) ([]string, error) {
	out := []string{}
	for _, st := range m.states {
		if st.UserID == userID && st.IsAdded {
			out = append(out, st.SkillID)
		}
	}
	sort.Strings(out)
	return out, nil
}

func (m *MemoryStore) GetCuration(_ context.Context) (api.CurationSnapshot, error) {
	return m.curation, nil
}

func (m *MemoryStore) SaveCuration(_ context.Context, actor string, in api.UpdateCurationInput, updatedAt time.Time, then func(tx.Tx) error) (api.CurationSnapshot, error) {
	if m.curation.Revision != in.ExpectedRevision {
		return api.CurationSnapshot{}, api.ErrRevisionConflict
	}
	m.curation = api.CurationSnapshot{
		Revision: in.ExpectedRevision + 1, Roots: in.Roots, Categories: in.Categories,
		Assignments: in.Assignments, UpdatedBy: actor, UpdatedAt: updatedAt,
	}
	if then != nil {
		if err := then(nil); err != nil {
			return api.CurationSnapshot{}, err
		}
	}
	return m.curation, nil
}

func (m *MemoryStore) GetAgentSkillDefaults(_ context.Context, scope string) (api.AgentSkillDefaultsSnapshot, error) {
	snap := m.defaults[scope]
	snap.Scope = scope
	for i := range snap.Items {
		sk, ok := m.skills[snap.Items[i].SkillID]
		if !ok {
			snap.Items[i].Dangling = true
			continue
		}
		snap.Items[i].Dangling = false
		snap.Items[i].SkillName = sk.Name
		snap.Items[i].SkillStatus = sk.Status
		snap.Items[i].FileCount = sk.FileCount
		snap.Items[i].TotalBytes = sk.TotalBytes
	}
	return snap, nil
}

func (m *MemoryStore) SaveAgentSkillDefaults(_ context.Context, actor, scope string, expectedRevision int64, items []api.AgentSkillDefaultInput, updatedAt time.Time, then func(tx.Tx) error) (api.AgentSkillDefaultsSnapshot, error) {
	cur := m.defaults[scope]
	if cur.Revision != expectedRevision {
		return api.AgentSkillDefaultsSnapshot{}, api.ErrRevisionConflict
	}
	nextRev := expectedRevision + 1
	out := make([]api.AgentSkillDefault, 0, len(items))
	for _, it := range items {
		sk, ok := m.skills[it.SkillID]
		out = append(out, api.AgentSkillDefault{
			Scope: scope, SkillID: it.SkillID, VersionID: it.VersionID, SortOrder: it.SortOrder,
			Enabled: it.Enabled, Revision: nextRev, UpdatedBy: actor, UpdatedAt: updatedAt,
			SkillName: sk.Name, SkillStatus: sk.Status, FileCount: sk.FileCount, TotalBytes: sk.TotalBytes, Dangling: !ok,
		})
	}
	snap := api.AgentSkillDefaultsSnapshot{Scope: scope, Revision: nextRev, Items: out, UpdatedBy: actor, UpdatedAt: updatedAt}
	if len(out) == 0 {
		snap.Revision = 0
	}
	m.defaults[scope] = snap
	if then != nil {
		if err := then(nil); err != nil {
			return api.AgentSkillDefaultsSnapshot{}, err
		}
	}
	return snap, nil
}

type fixedClock struct{ now time.Time }

func (c fixedClock) Now() time.Time { return c.now }

type seqID struct{ n int }

func (g *seqID) NewID() (string, error) {
	g.n++
	return fmt.Sprintf("id-%d", g.n), nil
}

type allowAuthz struct{}

func (allowAuthz) Authorize(_ context.Context, p identity.Principal, req identity.AccessRequest) error {
	if p.UserID == "" {
		return errors.New("unauthenticated")
	}
	if req.Capability == identity.CapAdmin && p.Role != "admin" {
		return errors.New("admin required")
	}
	for _, owner := range req.Owners {
		if owner != p.UserID {
			return errors.New("cross-owner denied")
		}
	}
	return nil
}

// Run exercises core skills capability invariants against newModule.
func Run(t *testing.T, newModule func(Deps) (Contract, error)) {
	t.Helper()
	ctx := context.Background()
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	user := identity.Principal{UserID: "user-1", Role: "user", Status: "active", Capabilities: []identity.Capability{identity.CapRead, identity.CapWrite}}
	other := identity.Principal{UserID: "user-2", Role: "user", Status: "active", Capabilities: []identity.Capability{identity.CapRead, identity.CapWrite}}
	admin := identity.Principal{UserID: "admin-1", Role: "admin", Status: "active", Capabilities: []identity.Capability{identity.CapAdmin}}

	setup := func() Contract {
		t.Helper()
		mod, err := newModule(Deps{
			Store:      NewMemoryStore(),
			Clock:      fixedClock{now: now},
			IDGen:      &seqID{},
			Authorizer: allowAuthz{},
		})
		if err != nil {
			t.Fatalf("new module: %v", err)
		}
		return mod
	}

	t.Run("markdown_install_and_file_cas", func(t *testing.T) {
		mod := setup()
		detail, err := mod.InstallSkill(ctx, user, api.InstallSkillInput{
			Source:  api.InstallSourceMarkdown,
			Content: "---\nname: Story Helper\nsummary: Helps write shots\ntags: [drama, script]\n---\n# Story Helper\nWrite cleanly.\n",
		})
		if err != nil {
			t.Fatalf("install markdown: %v", err)
		}
		if detail.Name != "Story Helper" || len(detail.Files) != 1 || detail.Files[0].Path != "SKILL.md" {
			t.Fatalf("unexpected detail: %+v", detail)
		}
		// Foreign owner cannot save files.
		if _, err := mod.SaveSkillFiles(ctx, other, detail.ID, api.SaveSkillFilesInput{
			BaseVersionID: detail.CurrentVersionID,
			Files:         []api.SkillFileInput{{Path: "SKILL.md", Content: "hijack"}},
		}); !errors.Is(err, api.ErrForbidden) {
			t.Fatalf("foreign save err = %v, want ErrForbidden", err)
		}
		// First save succeeds.
		saved, err := mod.SaveSkillFiles(ctx, user, detail.ID, api.SaveSkillFilesInput{
			BaseVersionID: detail.CurrentVersionID,
			Files:         []api.SkillFileInput{{Path: "SKILL.md", Content: "# Story Helper v2\n"}},
		})
		if err != nil {
			t.Fatalf("save files: %v", err)
		}
		// Stale base_version_id conflicts.
		if _, err := mod.SaveSkillFiles(ctx, user, detail.ID, api.SaveSkillFilesInput{
			BaseVersionID: detail.CurrentVersionID,
			Files:         []api.SkillFileInput{{Path: "SKILL.md", Content: "stale"}},
		}); !errors.Is(err, api.ErrRevisionConflict) {
			t.Fatalf("stale save err = %v, want ErrRevisionConflict", err)
		}
		if saved.Revision != 2 {
			t.Fatalf("saved revision = %d, want 2", saved.Revision)
		}
	})

	t.Run("remote_install_unsupported_without_fetcher", func(t *testing.T) {
		mod := setup()
		for _, src := range []string{api.InstallSourceGitHub, api.InstallSourceZIP} {
			if _, err := mod.InstallSkill(ctx, user, api.InstallSkillInput{
				Source: src, URL: "https://example.com/skill",
			}); !errors.Is(err, api.ErrUnsupported) {
				t.Fatalf("source %s err = %v, want ErrUnsupported", src, err)
			}
		}
	})

	t.Run("curation_and_defaults_cas_and_dangling", func(t *testing.T) {
		mod := setup()
		if _, err := mod.UpdateCuration(ctx, user, api.UpdateCurationInput{ExpectedRevision: 0}); !errors.Is(err, api.ErrForbidden) {
			t.Fatalf("non-admin curation err = %v, want ErrForbidden", err)
		}
		cur, err := mod.UpdateCuration(ctx, admin, api.UpdateCurationInput{
			ExpectedRevision: 0,
			Roots:            []api.CurationRoot{{RootTag: "video", Label: "Video", Enabled: true}},
		})
		if err != nil || cur.Revision != 1 {
			t.Fatalf("curation = %+v err=%v", cur, err)
		}
		if _, err := mod.UpdateCuration(ctx, admin, api.UpdateCurationInput{ExpectedRevision: 0}); !errors.Is(err, api.ErrRevisionConflict) {
			t.Fatalf("stale curation err = %v, want ErrRevisionConflict", err)
		}
		def, err := mod.UpdateAgentSkillDefaults(ctx, admin, api.UpdateAgentSkillDefaultsInput{
			Scope:            api.DefaultScopeCanvas,
			ExpectedRevision: 0,
			Items:            []api.AgentSkillDefaultInput{{SkillID: "ghost-skill", SortOrder: 1, Enabled: true}},
		})
		if err != nil || def.DanglingCount != 1 {
			t.Fatalf("defaults = %+v err=%v", def, err)
		}
	})

	t.Run("library_category_assignment_and_clearing", func(t *testing.T) {
		mod := setup()
		detail, err := mod.InstallSkill(ctx, user, api.InstallSkillInput{
			Source:  api.InstallSourceMarkdown,
			Content: "---\nname: Category Helper\n---\n# Category Helper\n",
		})
		if err != nil {
			t.Fatalf("install: %v", err)
		}
		cat, err := mod.CreateCategory(ctx, user, api.CreateCategoryInput{Name: "Scripts"})
		if err != nil {
			t.Fatalf("create category: %v", err)
		}
		otherCat, err := mod.CreateCategory(ctx, other, api.CreateCategoryInput{Name: "Other"})
		if err != nil {
			t.Fatalf("create other category: %v", err)
		}
		// A category owned by another user is rejected.
		if _, err := mod.AssignLibraryCategory(ctx, user, detail.ID, otherCat.ID); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("foreign category err = %v, want ErrInvalidRequest", err)
		}
		state, err := mod.AssignLibraryCategory(ctx, user, detail.ID, cat.ID)
		if err != nil || state.LibraryCategoryID != cat.ID {
			t.Fatalf("set category = %+v err=%v", state, err)
		}
		read, err := mod.GetSkill(ctx, user, detail.ID)
		if err != nil || read.LibraryCategoryID != cat.ID {
			t.Fatalf("get skill = %+v err=%v", read, err)
		}
		// A different user cannot see or classify the private skill.
		if _, err := mod.AssignLibraryCategory(ctx, other, detail.ID, otherCat.ID); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("foreign skill err = %v, want ErrNotFound", err)
		}
		cleared, err := mod.AssignLibraryCategory(ctx, user, detail.ID, "")
		if err != nil || cleared.LibraryCategoryID != "" {
			t.Fatalf("clear category = %+v err=%v", cleared, err)
		}
	})

	t.Run("owner_status_and_version_history", func(t *testing.T) {
		mod := setup()
		detail, err := mod.InstallSkill(ctx, user, api.InstallSkillInput{
			Source:  api.InstallSourceMarkdown,
			Content: "# History Helper\nv1\n",
		})
		if err != nil {
			t.Fatalf("install: %v", err)
		}
		v1ID := detail.CurrentVersionID

		// Owners may publish and unpublish their own user-scoped skill.
		published, err := mod.UpdateMySkillStatus(ctx, user, detail.ID, api.UpdateSkillStatusInput{Status: api.StatusPublished})
		if err != nil || published.Status != api.StatusPublished {
			t.Fatalf("owner publish = %+v err=%v", published, err)
		}
		// Disabling stays an administrator decision; non-owners cannot use the
		// owner route and an owner cannot re-enable a disabled skill.
		if _, err := mod.UpdateMySkillStatus(ctx, user, detail.ID, api.UpdateSkillStatusInput{Status: api.StatusDisabled}); !errors.Is(err, api.ErrForbidden) {
			t.Fatalf("owner disable err = %v, want ErrForbidden", err)
		}
		if _, err := mod.UpdateMySkillStatus(ctx, other, detail.ID, api.UpdateSkillStatusInput{Status: api.StatusDraft}); !errors.Is(err, api.ErrForbidden) {
			t.Fatalf("non-owner status err = %v, want ErrForbidden", err)
		}
		if _, err := mod.AdminUpdateSkillStatus(ctx, admin, detail.ID, api.UpdateSkillStatusInput{Status: api.StatusDisabled}); err != nil {
			t.Fatalf("admin disable: %v", err)
		}
		if _, err := mod.UpdateMySkillStatus(ctx, user, detail.ID, api.UpdateSkillStatusInput{Status: api.StatusPublished}); !errors.Is(err, api.ErrForbidden) {
			t.Fatalf("owner re-enable err = %v, want ErrForbidden", err)
		}
		if _, err := mod.AdminUpdateSkillStatus(ctx, admin, detail.ID, api.UpdateSkillStatusInput{Status: api.StatusPublished}); err != nil {
			t.Fatalf("admin re-enable: %v", err)
		}

		// Save v2 and read the immutable v1 snapshot back without moving HEAD.
		saved, err := mod.SaveSkillFiles(ctx, user, detail.ID, api.SaveSkillFilesInput{
			BaseVersionID: v1ID,
			Files:         []api.SkillFileInput{{Path: "SKILL.md", Content: "# History Helper\nv2\n"}},
		})
		if err != nil {
			t.Fatalf("save v2: %v", err)
		}
		draftDetail, err := mod.InstallSkill(ctx, user, api.InstallSkillInput{
			Source:  api.InstallSourceMarkdown,
			Content: "# Private Draft\n",
		})
		if err != nil {
			t.Fatalf("install draft: %v", err)
		}
		if _, err := mod.ReadSkillVersionFiles(ctx, other, draftDetail.ID, draftDetail.CurrentVersionID); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("non-owner draft history err = %v, want ErrNotFound", err)
		}
		if _, err := mod.ReadSkillVersionFiles(ctx, admin, draftDetail.ID, draftDetail.CurrentVersionID); err != nil {
			t.Fatalf("admin draft history: %v", err)
		}
		if _, err := mod.ReadSkillVersionFiles(ctx, user, draftDetail.ID, detail.CurrentVersionID); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("cross-skill version err = %v, want ErrNotFound", err)
		}
		history, err := mod.ReadSkillVersionFiles(ctx, user, detail.ID, v1ID)
		if err != nil {
			t.Fatalf("read v1 history: %v", err)
		}
		if history.VersionID != v1ID || history.VersionLabel != "v1" || history.Revision != saved.Revision ||
			len(history.Files) != 1 || history.Files[0].Content != "# History Helper\nv1\n" {
			t.Fatalf("v1 history = %+v", history)
		}
		current, err := mod.ReadSkillFiles(ctx, user, detail.ID)
		if err != nil || current.VersionID != saved.VersionID || current.Files[0].Content != "# History Helper\nv2\n" {
			t.Fatalf("current files = %+v err=%v", current, err)
		}
	})
}
