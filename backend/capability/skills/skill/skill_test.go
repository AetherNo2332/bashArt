package skill

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"testing"
	"time"

	"bashart/backend/capability/skills/api"
	"bashart/backend/capability/skills/skill/internal"
	"bashart/backend/foundation/audit"
	"bashart/backend/foundation/identity"
	"bashart/backend/foundation/tx"
)

type fakeClock struct{ now time.Time }

func (c fakeClock) Now() time.Time { return c.now }

type seqID struct{ n int }

func (g *seqID) NewID() (string, error) {
	g.n++
	return fmt.Sprintf("sk-%d", g.n), nil
}

type fakeAuthz struct{}

func (fakeAuthz) Authorize(_ context.Context, p identity.Principal, req identity.AccessRequest) error {
	if p.UserID == "" {
		return errors.New("unauthenticated")
	}
	if req.Capability == identity.CapAdmin && p.Role != "admin" {
		return errors.New("forbidden")
	}
	for _, owner := range req.Owners {
		if owner != p.UserID {
			return errors.New("cross-owner")
		}
	}
	return nil
}

type fakeStore struct {
	skills   map[string]api.SkillSummary
	versions map[string][]api.SkillVersion
	files    map[string][]api.SkillPackageFile
	defaults []api.AgentSkillDefault
	added    []string
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		skills:   map[string]api.SkillSummary{},
		versions: map[string][]api.SkillVersion{},
		files:    map[string][]api.SkillPackageFile{},
	}
}

func (s *fakeStore) CreateSkill(_ context.Context, sk api.SkillSummary, v api.SkillVersion, files []api.SkillPackageFile, _ func(tx.Tx) error) (api.SkillDetail, error) {
	s.skills[sk.ID] = sk
	s.versions[sk.ID] = append(s.versions[sk.ID], v)
	s.files[sk.ID+"|"+v.ID] = files
	return api.SkillDetail{SkillSummary: sk, Versions: []api.SkillVersion{v}, Files: files}, nil
}

func (s *fakeStore) GetSkill(_ context.Context, id, _ string) (api.SkillDetail, bool, error) {
	sk, ok := s.skills[id]
	if !ok {
		return api.SkillDetail{}, false, nil
	}
	return api.SkillDetail{
		SkillSummary: sk,
		Versions:     append([]api.SkillVersion{}, s.versions[id]...),
		Files:        s.files[id+"|"+sk.CurrentVersionID],
	}, true, nil
}

func (s *fakeStore) GetSkillSummary(_ context.Context, id string) (api.SkillSummary, bool, error) {
	sk, ok := s.skills[id]
	return sk, ok, nil
}

func (s *fakeStore) UpdateSkill(_ context.Context, sk api.SkillSummary, expected int64, then func(tx.Tx) error) (api.SkillSummary, error) {
	cur, ok := s.skills[sk.ID]
	if !ok {
		return api.SkillSummary{}, api.ErrNotFound
	}
	if cur.Revision != expected {
		return api.SkillSummary{}, api.ErrRevisionConflict
	}
	s.skills[sk.ID] = sk
	if then != nil {
		if err := then(nil); err != nil {
			return api.SkillSummary{}, err
		}
	}
	return sk, nil
}

func (s *fakeStore) UpdateSkillStatus(_ context.Context, id, status string, expected int64, _ time.Time, then func(tx.Tx) error) (api.SkillSummary, error) {
	cur, ok := s.skills[id]
	if !ok {
		return api.SkillSummary{}, api.ErrNotFound
	}
	if cur.Revision != expected {
		return api.SkillSummary{}, api.ErrRevisionConflict
	}
	cur.Status = status
	cur.Revision++
	s.skills[id] = cur
	if then != nil {
		if err := then(nil); err != nil {
			return api.SkillSummary{}, err
		}
	}
	return cur, nil
}

func (s *fakeStore) DeleteSkill(_ context.Context, id string, _ func(tx.Tx) error) error {
	delete(s.skills, id)
	return nil
}

func (s *fakeStore) ListSkills(_ context.Context, _ string, _ api.ListSkillsQuery) ([]api.SkillSummary, int64, api.SkillCounts, error) {
	out := s.sortedSkills()
	return out, int64(len(out)), api.SkillCounts{}, nil
}

func (s *fakeStore) AdminListSkills(_ context.Context, _ api.AdminSkillQuery) ([]api.SkillSummary, int64, error) {
	out := s.sortedSkills()
	return out, int64(len(out)), nil
}

func (s *fakeStore) sortedSkills() []api.SkillSummary {
	out := make([]api.SkillSummary, 0, len(s.skills))
	for _, sk := range s.skills {
		out = append(out, sk)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (s *fakeStore) ReadSkillFiles(_ context.Context, skillID, versionID string) ([]api.SkillPackageFile, error) {
	return s.files[skillID+"|"+versionID], nil
}

func (s *fakeStore) SaveSkillFiles(_ context.Context, skillID, baseVersionID string, v api.SkillVersion, files []api.SkillPackageFile, updatedAt time.Time, then func(tx.Tx) error) (api.SaveSkillFilesResult, error) {
	cur, ok := s.skills[skillID]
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
	cur.CurrentVersionID = v.ID
	cur.VersionLabel = v.VersionLabel
	cur.FileCount = len(files)
	cur.TotalBytes = totalBytes
	cur.Revision++
	cur.UpdatedAt = updatedAt
	s.skills[skillID] = cur
	s.versions[skillID] = append([]api.SkillVersion{v}, s.versions[skillID]...)
	s.files[skillID+"|"+v.ID] = files
	if then != nil {
		if err := then(nil); err != nil {
			return api.SaveSkillFilesResult{}, err
		}
	}
	return api.SaveSkillFilesResult{
		SkillID:      skillID,
		VersionID:    v.ID,
		VersionLabel: v.VersionLabel,
		Revision:     cur.Revision,
		FileCount:    len(files),
		TotalBytes:   totalBytes,
		Files:        files,
	}, nil
}

func (s *fakeStore) UpsertUserState(_ context.Context, userID, skillID string, fav, add *bool, now time.Time) (api.UserSkillState, error) {
	st := api.UserSkillState{UserID: userID, SkillID: skillID, UpdatedAt: now}
	if fav != nil {
		st.IsFavorite = *fav
	}
	if add != nil {
		st.IsAdded = *add
	}
	return st, nil
}

func (s *fakeStore) AssignLibraryCategory(_ context.Context, userID, skillID, categoryID string, now time.Time) (api.UserSkillState, error) {
	return api.UserSkillState{UserID: userID, SkillID: skillID, LibraryCategoryID: categoryID, UpdatedAt: now}, nil
}

func (s *fakeStore) ListCategories(_ context.Context, _ string) ([]api.SkillLibraryCategory, error) {
	return nil, nil
}

func (s *fakeStore) CreateCategory(_ context.Context, c api.SkillLibraryCategory) (api.SkillLibraryCategory, error) {
	return c, nil
}

func (s *fakeStore) DeleteCategory(_ context.Context, _, _ string) error { return nil }

func (s *fakeStore) ListEnabledDefaults(_ context.Context, _ []string) ([]api.AgentSkillDefault, error) {
	return s.defaults, nil
}

func (s *fakeStore) ListAddedSkillIDs(_ context.Context, _ string) ([]string, error) {
	return s.added, nil
}

type stubRemote struct {
	pkg api.RemoteSkillPackage
	err error
}

func (r stubRemote) FetchSkill(_ context.Context, _ api.RemoteFetchRequest) (api.RemoteSkillPackage, error) {
	return r.pkg, r.err
}

type stubExtractor struct {
	pkg api.RemoteSkillPackage
	err error
}

func (e stubExtractor) ExtractZIP(_ []byte, _ api.ZIPExtractOptions) (api.RemoteSkillPackage, error) {
	return e.pkg, e.err
}

func (e stubExtractor) ExtractZIPBundle(_ []byte, _, _ string) ([]api.ZipBundlePackage, error) {
	return nil, e.err
}

func TestInstallMarkdownAndBlank(t *testing.T) {
	fs := newFakeStore()
	f, err := New(Deps{
		Store:      fs,
		Clock:      fakeClock{now: time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)},
		IDGen:      &seqID{},
		Authorizer: fakeAuthz{},
	})
	if err != nil {
		t.Fatal(err)
	}
	user := identity.Principal{UserID: "u1", Role: "user"}

	md, err := f.Install(context.Background(), user, api.InstallSkillInput{
		Source:  api.InstallSourceMarkdown,
		Content: "---\nname: Lighting Guide\ndescription: Cinematic lighting rules\ntags:\n  - film\n  - light\nversion: v0.1\n---\n# Ignored Heading\nBody text.\n",
	})
	if err != nil {
		t.Fatalf("install markdown: %v", err)
	}
	if md.Name != "Lighting Guide" || md.Summary != "Cinematic lighting rules" || md.VersionLabel != "v0.1" || len(md.Tags) != 2 {
		t.Fatalf("unexpected metadata: %+v", md)
	}

	blank, err := f.Install(context.Background(), user, api.InstallSkillInput{
		Source: api.InstallSourceBlank,
		Name:   "分镜助手",
	})
	if err != nil {
		t.Fatalf("install blank: %v", err)
	}
	if blank.Slug == "" || len(blank.Files) != 1 || blank.Files[0].Path != "SKILL.md" {
		t.Fatalf("unexpected blank skill: %+v", blank)
	}
}

func TestRemoteInstallRespectsFetcher(t *testing.T) {
	user := identity.Principal{UserID: "u1", Role: "user"}
	noRemote, _ := New(Deps{
		Store: newFakeStore(), Clock: fakeClock{now: time.Now()}, IDGen: &seqID{}, Authorizer: fakeAuthz{},
	})
	if _, err := noRemote.Install(context.Background(), user, api.InstallSkillInput{Source: "github", URL: "https://github.com/a/b"}); !errors.Is(err, api.ErrUnsupported) {
		t.Fatalf("expected ErrUnsupported, got %v", err)
	}
	if _, err := noRemote.Install(context.Background(), user, api.InstallSkillInput{Source: "zip", URL: "https://example.com/a.zip"}); !errors.Is(err, api.ErrUnsupported) {
		t.Fatalf("expected ErrUnsupported, got %v", err)
	}

	withRemote, _ := New(Deps{
		Store: newFakeStore(), Clock: fakeClock{now: time.Now()}, IDGen: &seqID{}, Authorizer: fakeAuthz{},
		Remote: stubRemote{pkg: api.RemoteSkillPackage{
			Name:  "Remote Skill",
			Files: []api.SkillFileInput{{Path: "SKILL.md", Content: "# Remote\n"}},
		}},
	})
	got, err := withRemote.Install(context.Background(), user, api.InstallSkillInput{Source: "github", URL: "https://github.com/a/b"})
	if err != nil || got.Name != "Remote Skill" {
		t.Fatalf("remote install = %+v err=%v", got, err)
	}
}

func TestZIPCollectionRootEntry(t *testing.T) {
	entry, body := internal.PickEntryFile([]api.SkillPackageFile{
		{Path: "A/SKILL.md", Content: "child"},
		{Path: "SKILL.md", Content: "root"},
	})
	if entry != "SKILL.md" || body != "root" {
		t.Fatalf("resolved %q with %q", entry, body)
	}
}

func TestInstallZipRespectsExtractor(t *testing.T) {
	user := identity.Principal{UserID: "u1", Role: "user"}
	noExtractor, _ := New(Deps{
		Store: newFakeStore(), Clock: fakeClock{now: time.Now()}, IDGen: &seqID{}, Authorizer: fakeAuthz{},
	})
	if _, err := noExtractor.InstallZip(context.Background(), user, api.InstallSkillZipInput{
		Archive:  []byte("PK"),
		Filename: "demo.zip",
	}); !errors.Is(err, api.ErrUnsupported) {
		t.Fatalf("expected ErrUnsupported, got %v", err)
	}

	withExtractor, _ := New(Deps{
		Store: newFakeStore(), Clock: fakeClock{now: time.Now()}, IDGen: &seqID{}, Authorizer: fakeAuthz{},
		Extractor: stubExtractor{pkg: api.RemoteSkillPackage{
			Name:    "Uploaded ZIP Skill",
			Summary: "From local archive",
			Files:   []api.SkillFileInput{{Path: "SKILL.md", Content: "# Zip\n"}},
		}},
	})
	got, err := withExtractor.InstallZip(context.Background(), user, api.InstallSkillZipInput{
		Archive:    []byte("PK"),
		Filename:   "demo.zip",
		CategoryID: "cat-1",
	})
	if err != nil {
		t.Fatalf("install zip: %v", err)
	}
	if got.Name != "Uploaded ZIP Skill" || got.Status != api.StatusDraft || got.Scope != api.SkillScopeUser || got.CategoryID != "cat-1" {
		t.Fatalf("unexpected zip skill: %+v", got)
	}
}

func TestSaveFilesRejectsTraversalAndStaleBaseVersion(t *testing.T) {
	fs := newFakeStore()
	f, _ := New(Deps{Store: fs, Clock: fakeClock{now: time.Now()}, IDGen: &seqID{}, Authorizer: fakeAuthz{}})
	user := identity.Principal{UserID: "u1", Role: "user"}
	created, err := f.Create(context.Background(), user, api.CreateSkillInput{Name: "Safe"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.SaveFiles(context.Background(), user, created.ID, api.SaveSkillFilesInput{
		BaseVersionID: created.CurrentVersionID,
		Files:         []api.SkillFileInput{{Path: "../secret.md", Content: "no"}},
	}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("traversal err = %v, want ErrInvalidRequest", err)
	}
	if _, err := f.SaveFiles(context.Background(), user, created.ID, api.SaveSkillFilesInput{
		BaseVersionID: "wrong-version",
		Files:         []api.SkillFileInput{{Path: "SKILL.md", Content: "ok"}},
	}); !errors.Is(err, api.ErrRevisionConflict) {
		t.Fatalf("stale err = %v, want ErrRevisionConflict", err)
	}
}

func TestResolveDeduplicatesAndAllowsOwnerDraftUserSkill(t *testing.T) {
	fs := newFakeStore()
	f, _ := New(Deps{Store: fs, Clock: fakeClock{now: time.Now()}, IDGen: &seqID{}, Authorizer: fakeAuthz{}})
	admin := identity.Principal{UserID: "admin-1", Role: "admin"}
	user := identity.Principal{UserID: "u1", Role: "user"}
	other := identity.Principal{UserID: "u2", Role: "user"}

	pub, err := f.Create(context.Background(), admin, api.CreateSkillInput{
		Name: "Global Shot", Scope: api.SkillScopeMarketplace, Status: api.StatusPublished,
		Files: []api.SkillFileInput{{Path: "SKILL.md", Content: "Use close-up shots."}},
	})
	if err != nil {
		t.Fatal(err)
	}
	draft, err := f.Create(context.Background(), user, api.CreateSkillInput{
		Name: "Draft Skill", Scope: api.SkillScopeUser, Status: api.StatusDraft,
		Files: []api.SkillFileInput{{Path: "SKILL.md", Content: "Draft instructions."}},
	})
	if err != nil {
		t.Fatal(err)
	}
	disabledUser, err := f.Create(context.Background(), user, api.CreateSkillInput{
		Name: "Disabled Skill", Scope: api.SkillScopeUser, Status: api.StatusDisabled,
		Files: []api.SkillFileInput{{Path: "SKILL.md", Content: "Disabled instructions."}},
	})
	if err != nil {
		t.Fatal(err)
	}
	marketDraft, err := f.Create(context.Background(), admin, api.CreateSkillInput{
		Name: "Market Draft", Scope: api.SkillScopeMarketplace, Status: api.StatusDraft,
		Files: []api.SkillFileInput{{Path: "SKILL.md", Content: "Unpublished market."}},
	})
	if err != nil {
		t.Fatal(err)
	}
	otherDraft, err := f.Create(context.Background(), other, api.CreateSkillInput{
		Name: "Other Draft", Scope: api.SkillScopeUser, Status: api.StatusDraft,
		Files: []api.SkillFileInput{{Path: "SKILL.md", Content: "Other user draft."}},
	})
	if err != nil {
		t.Fatal(err)
	}
	fs.defaults = []api.AgentSkillDefault{
		{Scope: api.DefaultScopeGlobal, SkillID: pub.ID, Enabled: true, SortOrder: 1},
		{Scope: api.DefaultScopeDrama, SkillID: "deleted-skill", Enabled: true, SortOrder: 2},
		{Scope: api.DefaultScopeDrama, SkillID: marketDraft.ID, Enabled: true, SortOrder: 3},
	}
	fs.added = []string{pub.ID, draft.ID, disabledUser.ID, marketDraft.ID, otherDraft.ID}

	snap, err := f.Resolve(context.Background(), user, api.DefaultScopeDrama)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if len(snap.Items) != 2 {
		t.Fatalf("expected 2 resolved items (default pub + owner draft user), got %+v", snap.Items)
	}
	if snap.Items[0].SkillID != pub.ID || snap.Items[0].Source != api.ResolvedSourceDefault {
		t.Fatalf("unexpected first item: %+v", snap.Items[0])
	}
	if snap.Items[1].SkillID != draft.ID || snap.Items[1].Source != api.ResolvedSourceUser {
		t.Fatalf("unexpected second item: %+v", snap.Items[1])
	}
	wantBytes := int64(len("Use close-up shots.") + len("Draft instructions."))
	if snap.EstimatedTokens == 0 || snap.TotalBytes != wantBytes {
		t.Fatalf("unexpected byte/token estimate: %+v wantBytes=%d", snap, wantBytes)
	}
}

type stubAuthorDirectory struct {
	names     map[string]string
	err       error
	calls     int
	requested [][]string
}

func (d *stubAuthorDirectory) DisplayNames(_ context.Context, userIDs []string) (map[string]string, error) {
	d.calls++
	d.requested = append(d.requested, append([]string(nil), userIDs...))
	return d.names, d.err
}

func (d *stubAuthorDirectory) reset() {
	d.calls = 0
	d.requested = nil
}

type recordingAudit struct {
	entries []audit.Entry
}

func (a *recordingAudit) AppendTx(_ context.Context, _ tx.Tx, entry audit.Entry) error {
	a.entries = append(a.entries, entry)
	return nil
}

func newTestSkill(t *testing.T, fs *fakeStore, configure ...func(*Deps)) *T {
	t.Helper()
	deps := Deps{
		Store:      fs,
		Clock:      fakeClock{now: time.Date(2026, 12, 26, 9, 30, 0, 0, time.UTC)},
		IDGen:      &seqID{},
		Authorizer: fakeAuthz{},
	}
	for _, apply := range configure {
		apply(&deps)
	}
	f, err := New(deps)
	if err != nil {
		t.Fatalf("new skill module: %v", err)
	}
	return f
}

func withDirectory(d *stubAuthorDirectory) func(*Deps) {
	return func(deps *Deps) { deps.AuthorDirectory = d }
}

func withAuditSink(a audit.Sink) func(*Deps) {
	return func(deps *Deps) { deps.Audit = a }
}

func sortedCopy(in []string) []string {
	out := append([]string(nil), in...)
	sort.Strings(out)
	return out
}

func stringPtr(v string) *string { return &v }

func assertSkillState(t *testing.T, fs *fakeStore, id, status string, revision int64) {
	t.Helper()
	sk, ok := fs.skills[id]
	if !ok {
		t.Fatalf("skill %s missing from store", id)
	}
	if sk.Status != status || sk.Revision != revision {
		t.Fatalf("stored skill %s = status %q rev %d, want %q rev %d", id, sk.Status, sk.Revision, status, revision)
	}
}
