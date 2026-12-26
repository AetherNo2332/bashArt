package skill

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/skills/api"
	"bashart/backend/capability/skills/skill/internal"
	"bashart/backend/foundation/identity"
	"bashart/backend/foundation/tx"
)

// bundleStubExtractor returns a canned bundle for skill-layer tests and records
// how the skill invariant called the extractor seam.
type bundleStubExtractor struct {
	packages []api.ZipBundlePackage
	err      error

	calls       int
	gotArchive  []byte
	gotFilename string
	gotSubdir   string
}

func (e *bundleStubExtractor) ExtractZIP(_ []byte, _ api.ZIPExtractOptions) (api.RemoteSkillPackage, error) {
	return api.RemoteSkillPackage{}, errors.New("unused in bundle tests")
}

func (e *bundleStubExtractor) ExtractZIPBundle(archive []byte, filename, subdir string) ([]api.ZipBundlePackage, error) {
	e.calls++
	e.gotArchive = append([]byte(nil), archive...)
	e.gotFilename = filename
	e.gotSubdir = subdir
	return e.packages, e.err
}

// capabilityAuthz records every capability the skill invariant asks for and
// then applies the standard fakeAuthz ownership/admin rule.
type capabilityAuthz struct {
	caps []identity.Capability
}

func (a *capabilityAuthz) Authorize(ctx context.Context, p identity.Principal, req identity.AccessRequest) error {
	a.caps = append(a.caps, req.Capability)
	return fakeAuthz{}.Authorize(ctx, p, req)
}

func (a *capabilityAuthz) lastCapability() identity.Capability {
	if len(a.caps) == 0 {
		return ""
	}
	return a.caps[len(a.caps)-1]
}

// slugConflictStore simulates the real store's unique-slug constraint on top of
// the in-memory fake so per-root failure isolation can be exercised.
type slugConflictStore struct {
	*fakeStore
	conflictSlug string
	states       map[string]api.UserSkillState
}

func (s *slugConflictStore) UpsertUserState(_ context.Context, userID, skillID string, fav, add *bool, now time.Time) (api.UserSkillState, error) {
	if s.states == nil {
		s.states = map[string]api.UserSkillState{}
	}
	st := api.UserSkillState{UserID: userID, SkillID: skillID, UpdatedAt: now}
	if prev, ok := s.states[userID+":"+skillID]; ok {
		st.IsFavorite = prev.IsFavorite
		st.IsAdded = prev.IsAdded
	}
	if fav != nil {
		st.IsFavorite = *fav
	}
	if add != nil {
		st.IsAdded = *add
	}
	s.states[userID+":"+skillID] = st
	return st, nil
}

func (s *slugConflictStore) CreateSkill(ctx context.Context, sk api.SkillSummary, v api.SkillVersion, files []api.SkillPackageFile, then func(tx.Tx) error) (api.SkillDetail, error) {
	if s.conflictSlug != "" && sk.Slug == s.conflictSlug {
		return api.SkillDetail{}, fmt.Errorf("%w: skill slug already exists", api.ErrConflict)
	}
	return s.fakeStore.CreateSkill(ctx, sk, v, files, then)
}

func newBundleTestModule(t *testing.T, st store, ext packageExtractor, authz authorizer) *T {
	t.Helper()
	deps := Deps{
		Store:      st,
		Clock:      fakeClock{now: time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)},
		IDGen:      &seqID{},
		Authorizer: authz,
		Extractor:  ext,
	}
	f, err := New(deps)
	if err != nil {
		t.Fatalf("new skill module: %v", err)
	}
	return f
}

func bundleFile(path, content string) api.SkillFileInput {
	return api.SkillFileInput{Path: path, Content: content}
}

func bundleFilesTotal(files []api.SkillFileInput) int64 {
	var total int64
	for _, f := range files {
		total += int64(len(f.Content))
	}
	return total
}

func TestInspectZipBundlePreviewMapping(t *testing.T) {
	goodFiles := []api.SkillFileInput{
		bundleFile("SKILL.md", "# Good Skill\n"),
		bundleFile("references/guide.md", "guide body"),
	}
	tooManyFiles := []api.SkillFileInput{
		bundleFile("SKILL.md", "# Too Many\n"),
		bundleFile("docs/a.md", "abc"),
	}
	ext := &bundleStubExtractor{packages: []api.ZipBundlePackage{
		{
			Path: "skills/good",
			Package: api.RemoteSkillPackage{
				Name: "Good Skill", Summary: "Good summary", Slug: "good-skill",
				Tags: []string{"tag"}, Files: goodFiles,
			},
		},
		{
			Path: "skills/too-many",
			Package: api.RemoteSkillPackage{
				Name: "Too Many", Summary: "Too many summary", Slug: "too-many",
				Files: tooManyFiles,
			},
			Error: "zip archive exceeds maximum of 256 files",
		},
		{
			Path: "skills/bad-slug",
			Package: api.RemoteSkillPackage{
				Name: "Bad Slug", Summary: "Bad slug summary", Slug: "Bad Slug",
				Files: []api.SkillFileInput{bundleFile("SKILL.md", "# Bad\n")},
			},
		},
	}}
	authz := &capabilityAuthz{}
	f := newBundleTestModule(t, newFakeStore(), ext, authz)
	user := identity.Principal{UserID: "u1", Role: "user"}

	preview, err := f.InspectZipBundle(context.Background(), user, api.InspectSkillZipBundleInput{
		Archive: []byte("archive"), Filename: "bundle.zip", Path: "skills",
	})
	if err != nil {
		t.Fatalf("InspectZipBundle: %v", err)
	}
	if ext.calls != 1 || string(ext.gotArchive) != "archive" || ext.gotFilename != "bundle.zip" || ext.gotSubdir != "skills" {
		t.Fatalf("extractor call = calls:%d archive:%q filename:%q subdir:%q", ext.calls, ext.gotArchive, ext.gotFilename, ext.gotSubdir)
	}
	if len(preview.Items) != 3 {
		t.Fatalf("preview items = %d, want 3: %+v", len(preview.Items), preview.Items)
	}

	good := preview.Items[0]
	if good.Path != "skills/good" || !good.Valid || good.Error != "" {
		t.Fatalf("good item = %+v", good)
	}
	if good.Name != "Good Skill" || good.Slug != "good-skill" || good.Summary != "Good summary" {
		t.Fatalf("good item metadata = %+v", good)
	}
	if good.FileCount != len(goodFiles) || good.TotalBytes != bundleFilesTotal(goodFiles) {
		t.Fatalf("good item counts = %d/%d, want %d/%d", good.FileCount, good.TotalBytes, len(goodFiles), bundleFilesTotal(goodFiles))
	}

	tooMany := preview.Items[1]
	if tooMany.Valid || tooMany.Error != "zip archive exceeds maximum of 256 files" {
		t.Fatalf("too-many item = %+v, want invalid with extractor error", tooMany)
	}
	if tooMany.Name != "Too Many" || tooMany.FileCount != len(tooManyFiles) || tooMany.TotalBytes != bundleFilesTotal(tooManyFiles) {
		t.Fatalf("too-many item must still expose counts and metadata: %+v", tooMany)
	}

	badSlug := preview.Items[2]
	if badSlug.Valid || badSlug.Error == "" || !strings.Contains(badSlug.Error, "slug") {
		t.Fatalf("bad-slug item = %+v, want invalid slug error", badSlug)
	}

	if len(authz.caps) != 1 || authz.caps[0] != identity.CapRead {
		t.Fatalf("inspect capabilities = %v, want only read", authz.caps)
	}
}

func TestInspectZipBundleGuards(t *testing.T) {
	user := identity.Principal{UserID: "u1", Role: "user"}
	ctx := context.Background()

	t.Run("nil extractor fails closed as unsupported", func(t *testing.T) {
		f := newBundleTestModule(t, newFakeStore(), nil, fakeAuthz{})
		_, err := f.InspectZipBundle(ctx, user, api.InspectSkillZipBundleInput{Archive: []byte("zip")})
		if !errors.Is(err, api.ErrUnsupported) {
			t.Fatalf("err = %v, want ErrUnsupported", err)
		}
	})

	t.Run("unauthenticated rejected before extractor", func(t *testing.T) {
		ext := &bundleStubExtractor{}
		f := newBundleTestModule(t, newFakeStore(), ext, fakeAuthz{})
		if _, err := f.InspectZipBundle(ctx, identity.Principal{}, api.InspectSkillZipBundleInput{Archive: []byte("zip")}); !errors.Is(err, api.ErrUnauthenticated) {
			t.Fatalf("err = %v, want ErrUnauthenticated", err)
		}
		if ext.calls != 0 {
			t.Fatalf("extractor calls = %d, want 0", ext.calls)
		}
	})

	t.Run("empty archive rejected before extractor", func(t *testing.T) {
		ext := &bundleStubExtractor{}
		f := newBundleTestModule(t, newFakeStore(), ext, fakeAuthz{})
		if _, err := f.InspectZipBundle(ctx, user, api.InspectSkillZipBundleInput{}); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("err = %v, want ErrInvalidRequest", err)
		}
		if ext.calls != 0 {
			t.Fatalf("extractor calls = %d, want 0", ext.calls)
		}
	})

	t.Run("archive over 10 MiB rejected before extractor", func(t *testing.T) {
		ext := &bundleStubExtractor{}
		f := newBundleTestModule(t, newFakeStore(), ext, fakeAuthz{})
		_, err := f.InspectZipBundle(ctx, user, api.InspectSkillZipBundleInput{
			Archive: make([]byte, api.MaxUploadedZipBytes+1),
		})
		if !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("err = %v, want ErrInvalidRequest", err)
		}
		if ext.calls != 0 {
			t.Fatalf("extractor calls = %d, want 0", ext.calls)
		}
	})

	t.Run("extractor invalid request propagated", func(t *testing.T) {
		ext := &bundleStubExtractor{err: fmt.Errorf("%w: zip-slip", api.ErrInvalidRequest)}
		f := newBundleTestModule(t, newFakeStore(), ext, fakeAuthz{})
		if _, err := f.InspectZipBundle(ctx, user, api.InspectSkillZipBundleInput{Archive: []byte("zip")}); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("err = %v, want ErrInvalidRequest", err)
		}
	})

	t.Run("unclassified extractor failure is classified invalid", func(t *testing.T) {
		ext := &bundleStubExtractor{err: errors.New("boom")}
		f := newBundleTestModule(t, newFakeStore(), ext, fakeAuthz{})
		if _, err := f.InspectZipBundle(ctx, user, api.InspectSkillZipBundleInput{Archive: []byte("zip")}); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("err = %v, want ErrInvalidRequest", err)
		}
	})

	t.Run("no candidate roots is invalid", func(t *testing.T) {
		ext := &bundleStubExtractor{}
		f := newBundleTestModule(t, newFakeStore(), ext, fakeAuthz{})
		if _, err := f.InspectZipBundle(ctx, user, api.InspectSkillZipBundleInput{Archive: []byte("zip")}); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("err = %v, want ErrInvalidRequest", err)
		}
	})
}

func TestInstallZipBundlePerItemOutcomes(t *testing.T) {
	goodOne := api.ZipBundlePackage{
		Path: "skills/good-one",
		Package: api.RemoteSkillPackage{
			Name: "Good One", Summary: "First good root", Slug: "good-one", Tags: []string{"pkg-tag"},
			Files: []api.SkillFileInput{
				bundleFile("SKILL.md", "# Good One\n"),
				bundleFile("ref.md", "one body"),
			},
		},
	}
	conflict := api.ZipBundlePackage{
		Path: "skills/taken",
		Package: api.RemoteSkillPackage{
			Name: "Conflict Skill", Summary: "Collides on slug", Slug: "taken-slug",
			Files: []api.SkillFileInput{bundleFile("SKILL.md", "# Conflict\n")},
		},
	}
	goodTwo := api.ZipBundlePackage{
		Path: "skills/good-two",
		Package: api.RemoteSkillPackage{
			Name: "Good Two", Summary: "Second good root", Slug: "good-two",
			Files: []api.SkillFileInput{
				bundleFile("SKILL.md", "# Good Two\n"),
				bundleFile("docs/notes.md", "two body"),
				bundleFile("docs/extra.md", "extra"),
			},
		},
	}
	invalidRoot := api.ZipBundlePackage{
		Path: "skills/invalid",
		Package: api.RemoteSkillPackage{
			Name: "Invalid Root", Summary: "Over the count limit", Slug: "invalid-root",
			Files: []api.SkillFileInput{
				bundleFile("SKILL.md", "# Invalid\n"),
				bundleFile("docs/a.md", "a"),
			},
		},
		Error: "zip archive exceeds maximum of 256 files",
	}
	tagged := api.ZipBundlePackage{
		Path: "skills/tagged",
		Package: api.RemoteSkillPackage{
			Name: "Tagged Skill", Summary: "Keeps package tags", Slug: "tagged-skill",
			Tags:  []string{"package-tag", "second-tag"},
			Files: []api.SkillFileInput{bundleFile("SKILL.md", "# Tagged\n")},
		},
	}
	ext := &bundleStubExtractor{packages: []api.ZipBundlePackage{goodOne, conflict, goodTwo, invalidRoot, tagged}}
	baseStore := newFakeStore()
	store := &slugConflictStore{fakeStore: baseStore, conflictSlug: "taken-slug"}
	authz := &capabilityAuthz{}
	f := newBundleTestModule(t, store, ext, authz)
	user := identity.Principal{UserID: "u1", Role: "user"}
	ctx := context.Background()

	res, err := f.InstallZipBundle(ctx, user, api.InstallSkillZipBundleInput{
		Archive:  []byte("archive"),
		Filename: "bundle.zip",
		Path:     "skills",
		Paths: []string{
			"skills/good-one",
			"skills/taken",
			"skills/good-two",
			"skills/invalid",
			"skills/unknown",
			"skills/good-one", // duplicate selection
			"../escape",       // invalid root path
			"",                // empty selection entry
		},
		Tags:       []string{"  input-tag  ", "input-tag"},
		CategoryID: "cat-1",
	})
	if err != nil {
		t.Fatalf("InstallZipBundle: %v", err)
	}
	if ext.calls != 1 || string(ext.gotArchive) != "archive" || ext.gotFilename != "bundle.zip" || ext.gotSubdir != "skills" {
		t.Fatalf("extractor call = calls:%d archive:%q filename:%q subdir:%q", ext.calls, ext.gotArchive, ext.gotFilename, ext.gotSubdir)
	}
	if len(res.Items) != 8 || res.Succeeded != 2 || res.Failed != 6 {
		t.Fatalf("result = succeeded %d failed %d items %d, want 2/6/8", res.Succeeded, res.Failed, len(res.Items))
	}

	wantPaths := []string{
		"skills/good-one", "skills/taken", "skills/good-two", "skills/invalid",
		"skills/unknown", "skills/good-one", "../escape", "",
	}
	for i, want := range wantPaths {
		if res.Items[i].Path != want {
			t.Errorf("item %d path = %q, want %q", i, res.Items[i].Path, want)
		}
	}

	// 0: good-one succeeds with the real SkillID and preview metadata.
	item := res.Items[0]
	if !item.Success || item.SkillID == "" || item.Error != "" || !item.Valid {
		t.Fatalf("good-one item = %+v, want success", item)
	}
	if item.Name != "Good One" || item.Slug != "good-one" || item.Summary != "First good root" ||
		item.FileCount != 2 || item.TotalBytes != bundleFilesTotal(goodOne.Package.Files) {
		t.Fatalf("good-one preview fields = %+v", item)
	}

	// 1: unique-slug conflict is an item failure, not a call failure.
	item = res.Items[1]
	if item.Success || item.SkillID != "" || item.Error == "" {
		t.Fatalf("conflict item = %+v, want failed with error and no SkillID", item)
	}
	if !item.Valid || item.Name != "Conflict Skill" {
		t.Fatalf("conflict item must retain its preview fields: %+v", item)
	}

	// 2: the sibling after the failure still succeeds on its own.
	item = res.Items[2]
	if !item.Success || item.SkillID == "" || item.Error != "" || item.Name != "Good Two" || item.FileCount != 3 {
		t.Fatalf("good-two item = %+v, want success after the failed sibling", item)
	}

	// 3: invalid root fails with the extractor's limit error.
	item = res.Items[3]
	if item.Success || item.SkillID != "" || item.Valid || item.Error != "zip archive exceeds maximum of 256 files" {
		t.Fatalf("invalid item = %+v", item)
	}

	// 4, 5, 6, 7: unknown, duplicate, invalid and empty selections fail.
	for _, idx := range []int{4, 5, 6, 7} {
		it := res.Items[idx]
		if it.Success || it.SkillID != "" || it.Error == "" {
			t.Errorf("item %d = %+v, want failed with error", idx, it)
		}
	}
	if !strings.Contains(res.Items[4].Error, "unknown") {
		t.Errorf("unknown path error = %q", res.Items[4].Error)
	}
	if !strings.Contains(res.Items[5].Error, "duplicate") {
		t.Errorf("duplicate path error = %q", res.Items[5].Error)
	}
	if !strings.Contains(res.Items[6].Error, "invalid") {
		t.Errorf("invalid path error = %q", res.Items[6].Error)
	}
	if !res.Items[5].Valid || res.Items[5].Name != "Good One" {
		t.Errorf("duplicate item must keep preview fields: %+v", res.Items[5])
	}

	// Only the two succeeded roots were created; the failed roots left nothing.
	if len(baseStore.skills) != 2 {
		t.Fatalf("stored skills = %d, want 2 (only the successful roots): %+v", len(baseStore.skills), baseStore.skills)
	}
	bySlug := map[string]api.SkillSummary{}
	for _, sk := range baseStore.skills {
		bySlug[sk.Slug] = sk
	}
	installed, ok := bySlug["good-one"]
	if !ok {
		t.Fatalf("good-one was not created: %v", bySlug)
	}
	if installed.ID != res.Items[0].SkillID || installed.Scope != api.SkillScopeUser || installed.Status != api.StatusDraft {
		t.Fatalf("installed good-one = %+v", installed)
	}
	if installed.CategoryID != "cat-1" || len(installed.Tags) != 1 || installed.Tags[0] != "input-tag" {
		t.Fatalf("input metadata not applied to good-one: %+v", installed)
	}
	if installed.FileCount != 2 || installed.TotalBytes != bundleFilesTotal(goodOne.Package.Files) {
		t.Fatalf("installed good-one counts = %d/%d", installed.FileCount, installed.TotalBytes)
	}
	// Newly installed user skills are immediately added to the installer's library.
	addedState, ok := store.states[user.UserID+":"+installed.ID]
	if !ok || !addedState.IsAdded {
		t.Fatalf("installed good-one user state = (%+v, ok=%v), want IsAdded=true", addedState, ok)
	}
	if _, ok := bySlug["taken-slug"]; ok {
		t.Fatalf("conflicting slug must not be created: %v", bySlug)
	}
	if _, ok := bySlug["invalid-root"]; ok {
		t.Fatalf("invalid root must not be created: %v", bySlug)
	}

	// No input tags: the package's own tags apply to every selected root.
	tagRes, err := f.InstallZipBundle(ctx, user, api.InstallSkillZipBundleInput{
		Archive: []byte("archive"), Filename: "bundle.zip", Path: "skills",
		Paths: []string{"skills/tagged"},
	})
	if err != nil {
		t.Fatalf("InstallZipBundle(tagged): %v", err)
	}
	if tagRes.Succeeded != 1 || tagRes.Failed != 0 || len(tagRes.Items) != 1 || !tagRes.Items[0].Success {
		t.Fatalf("tagged result = %+v", tagRes)
	}
	var taggedSkill *api.SkillSummary
	for _, sk := range baseStore.skills {
		if sk.Slug == "tagged-skill" {
			cp := sk
			taggedSkill = &cp
		}
	}
	if taggedSkill == nil {
		t.Fatalf("tagged-skill was not created")
	}
	if len(taggedSkill.Tags) != 2 || taggedSkill.Tags[0] != "package-tag" || taggedSkill.Tags[1] != "second-tag" {
		t.Fatalf("package tags not applied: %+v", taggedSkill.Tags)
	}

	// Bundle install is a write path: every authorization request asks for write.
	if len(authz.caps) == 0 || authz.lastCapability() != identity.CapWrite {
		t.Fatalf("install capabilities = %v, want write", authz.caps)
	}
	for _, capability := range authz.caps {
		if capability != identity.CapWrite {
			t.Fatalf("bundle install asked for capability %q, want only write", capability)
		}
	}
}

func TestInstallZipBundleInputAndExtractorGuards(t *testing.T) {
	user := identity.Principal{UserID: "u1", Role: "user"}
	ctx := context.Background()
	validPkg := api.ZipBundlePackage{
		Path: "skills/a",
		Package: api.RemoteSkillPackage{
			Name: "A", Slug: "a", Files: []api.SkillFileInput{bundleFile("SKILL.md", "# A\n")},
		},
	}

	t.Run("nil extractor fails closed as unsupported", func(t *testing.T) {
		f := newBundleTestModule(t, newFakeStore(), nil, fakeAuthz{})
		_, err := f.InstallZipBundle(ctx, user, api.InstallSkillZipBundleInput{Archive: []byte("zip"), Paths: []string{"skills/a"}})
		if !errors.Is(err, api.ErrUnsupported) {
			t.Fatalf("err = %v, want ErrUnsupported", err)
		}
	})

	t.Run("unauthenticated rejected before extractor", func(t *testing.T) {
		ext := &bundleStubExtractor{packages: []api.ZipBundlePackage{validPkg}}
		f := newBundleTestModule(t, newFakeStore(), ext, fakeAuthz{})
		_, err := f.InstallZipBundle(ctx, identity.Principal{}, api.InstallSkillZipBundleInput{Archive: []byte("zip"), Paths: []string{"skills/a"}})
		if !errors.Is(err, api.ErrUnauthenticated) {
			t.Fatalf("err = %v, want ErrUnauthenticated", err)
		}
		if ext.calls != 0 {
			t.Fatalf("extractor calls = %d, want 0", ext.calls)
		}
	})

	for _, tc := range []struct {
		name  string
		paths []string
	}{
		{name: "nil paths", paths: nil},
		{name: "empty paths", paths: []string{}},
		{name: "only empty strings", paths: []string{"", "   "}},
	} {
		t.Run("empty selection: "+tc.name, func(t *testing.T) {
			ext := &bundleStubExtractor{packages: []api.ZipBundlePackage{validPkg}}
			f := newBundleTestModule(t, newFakeStore(), ext, fakeAuthz{})
			_, err := f.InstallZipBundle(ctx, user, api.InstallSkillZipBundleInput{Archive: []byte("zip"), Paths: tc.paths})
			if !errors.Is(err, api.ErrInvalidRequest) {
				t.Fatalf("err = %v, want ErrInvalidRequest", err)
			}
			if ext.calls != 0 {
				t.Fatalf("extractor calls = %d, want 0", ext.calls)
			}
		})
	}

	t.Run("empty archive rejected", func(t *testing.T) {
		ext := &bundleStubExtractor{packages: []api.ZipBundlePackage{validPkg}}
		f := newBundleTestModule(t, newFakeStore(), ext, fakeAuthz{})
		_, err := f.InstallZipBundle(ctx, user, api.InstallSkillZipBundleInput{Paths: []string{"skills/a"}})
		if !errors.Is(err, api.ErrInvalidRequest) || ext.calls != 0 {
			t.Fatalf("err = %v calls = %d, want ErrInvalidRequest and no extractor call", err, ext.calls)
		}
	})

	t.Run("archive over 10 MiB rejected", func(t *testing.T) {
		ext := &bundleStubExtractor{packages: []api.ZipBundlePackage{validPkg}}
		f := newBundleTestModule(t, newFakeStore(), ext, fakeAuthz{})
		_, err := f.InstallZipBundle(ctx, user, api.InstallSkillZipBundleInput{
			Archive: make([]byte, api.MaxUploadedZipBytes+1),
			Paths:   []string{"skills/a"},
		})
		if !errors.Is(err, api.ErrInvalidRequest) || ext.calls != 0 {
			t.Fatalf("err = %v calls = %d, want ErrInvalidRequest and no extractor call", err, ext.calls)
		}
	})

	t.Run("invalid input tags fail the request before extraction", func(t *testing.T) {
		tooManyTags := make([]string, 0, 33)
		for i := 0; i < 33; i++ {
			tooManyTags = append(tooManyTags, fmt.Sprintf("tag-%d", i))
		}
		for _, tags := range [][]string{tooManyTags, {strings.Repeat("x", 65)}} {
			ext := &bundleStubExtractor{packages: []api.ZipBundlePackage{validPkg}}
			f := newBundleTestModule(t, newFakeStore(), ext, fakeAuthz{})
			_, err := f.InstallZipBundle(ctx, user, api.InstallSkillZipBundleInput{
				Archive: []byte("zip"), Paths: []string{"skills/a"}, Tags: tags,
			})
			if !errors.Is(err, api.ErrInvalidRequest) {
				t.Fatalf("tags len=%d first=%q: err = %v, want ErrInvalidRequest", len(tags), tags[0][:min(len(tags[0]), 8)], err)
			}
			if ext.calls != 0 {
				t.Fatalf("extractor calls = %d, want 0 for invalid input tags", ext.calls)
			}
		}
	})

	t.Run("extractor invalid request propagated", func(t *testing.T) {
		ext := &bundleStubExtractor{err: fmt.Errorf("%w: zip-slip", api.ErrInvalidRequest)}
		f := newBundleTestModule(t, newFakeStore(), ext, fakeAuthz{})
		_, err := f.InstallZipBundle(ctx, user, api.InstallSkillZipBundleInput{Archive: []byte("zip"), Paths: []string{"skills/a"}})
		if !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("err = %v, want ErrInvalidRequest", err)
		}
	})

	t.Run("unclassified extractor failure is classified invalid", func(t *testing.T) {
		ext := &bundleStubExtractor{err: errors.New("boom")}
		f := newBundleTestModule(t, newFakeStore(), ext, fakeAuthz{})
		_, err := f.InstallZipBundle(ctx, user, api.InstallSkillZipBundleInput{Archive: []byte("zip"), Paths: []string{"skills/a"}})
		if !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("err = %v, want ErrInvalidRequest", err)
		}
	})
}

func TestInstallZipBundleTruthfulFailureLeavesStoreEmpty(t *testing.T) {
	// A single selected root that fails validation creates nothing at all.
	ext := &bundleStubExtractor{packages: []api.ZipBundlePackage{{
		Path: "skills/bad",
		Package: api.RemoteSkillPackage{
			Name: "Bad", Summary: "Bad slug", Slug: "Bad Slug",
			Files: []api.SkillFileInput{bundleFile("SKILL.md", "# Bad\n")},
		},
	}}}
	fs := newFakeStore()
	f := newBundleTestModule(t, fs, ext, fakeAuthz{})
	user := identity.Principal{UserID: "u1", Role: "user"}

	res, err := f.InstallZipBundle(context.Background(), user, api.InstallSkillZipBundleInput{
		Archive: []byte("zip"), Paths: []string{"skills/bad"},
	})
	if err != nil {
		t.Fatalf("InstallZipBundle: %v", err)
	}
	if res.Succeeded != 0 || res.Failed != 1 || len(res.Items) != 1 {
		t.Fatalf("result = %+v, want one failed item", res)
	}
	item := res.Items[0]
	if item.Success || item.SkillID != "" || item.Valid || item.Error == "" {
		t.Fatalf("bad item = %+v, want failed invalid item", item)
	}
	if len(fs.skills) != 0 {
		t.Fatalf("store must stay empty after failed root, got %+v", fs.skills)
	}
}

func TestCreateAndSaveFilesUseUnifiedFileCountLimit(t *testing.T) {
	files := make([]api.SkillFileInput, 0, api.MaxFilesPerSkill)
	for i := 0; i < api.MaxFilesPerSkill; i++ {
		files = append(files, bundleFile(fmt.Sprintf("docs/f%03d.md", i), "ok"))
	}
	fs := newFakeStore()
	f := newTestSkill(t, fs)
	user := identity.Principal{UserID: "u1", Role: "user"}
	ctx := context.Background()

	created, err := f.Create(ctx, user, api.CreateSkillInput{Name: "Exact Limit", Files: files})
	if err != nil {
		t.Fatalf("Create with 256 files: %v", err)
	}
	if created.FileCount != api.MaxFilesPerSkill || len(created.Files) != api.MaxFilesPerSkill {
		t.Fatalf("created counts = %d/%d, want %d", created.FileCount, len(created.Files), api.MaxFilesPerSkill)
	}

	overflow := append(append([]api.SkillFileInput{}, files...), bundleFile("docs/overflow.md", "no"))
	if _, err := f.Create(ctx, user, api.CreateSkillInput{Name: "Over Limit", Files: overflow}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("Create with 257 files err = %v, want ErrInvalidRequest", err)
	}
	if _, err := f.SaveFiles(ctx, user, created.ID, api.SaveSkillFilesInput{
		BaseVersionID: created.CurrentVersionID, Files: overflow,
	}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("SaveFiles with 257 files err = %v, want ErrInvalidRequest", err)
	}

	// The size gates remain the api constants (1 MiB per file / 8 MiB per package).
	tooBig := []api.SkillFileInput{bundleFile("docs/huge.md", strings.Repeat("a", api.MaxFileBytes+1))}
	if _, err := f.Create(ctx, user, api.CreateSkillInput{Name: "Huge File", Files: tooBig}); !errors.Is(err, api.ErrInvalidRequest) || !strings.Contains(err.Error(), fmt.Sprintf("%d", api.MaxFileBytes)) {
		t.Fatalf("1 MiB limit err = %v", err)
	}
	heavy := []api.SkillFileInput{bundleFile("SKILL.md", "# Heavy\n")}
	oneMiB := strings.Repeat("b", api.MaxFileBytes)
	for i := 0; i < 9; i++ {
		heavy = append(heavy, bundleFile(fmt.Sprintf("docs/chunk-%02d.md", i), oneMiB))
	}
	if _, err := f.Create(ctx, user, api.CreateSkillInput{Name: "Heavy Package", Files: heavy}); !errors.Is(err, api.ErrInvalidRequest) || !strings.Contains(err.Error(), fmt.Sprintf("%d", api.MaxTotalPackageBytes)) {
		t.Fatalf("8 MiB limit err = %v", err)
	}
}

func TestResolvePopulatesReadableTextFileHints(t *testing.T) {
	files := []api.SkillFileInput{
		bundleFile("SKILL.md", "---\nname: Readable Files\n---\n# Readable Files\n\nInstructions body.\n"),
		bundleFile("references/guide.md", "guide body\n"),
		bundleFile("references/notes.txt", "notes\twith\ttabs\r\n"),
		bundleFile("data/config.json", `{"a":1}`),
		bundleFile("scripts/run.py", "print('hi')\n"),
		bundleFile("assets/diagram.svg", "<svg><rect/></svg>"),
		bundleFile("docs/中文说明.md", "中文内容"),
		bundleFile("docs/windows.md", "line1\r\nline2\n"),
		// Excluded: hidden path segments.
		bundleFile("docs/.hidden/notes.md", "hidden dir"),
		bundleFile(".env", "SECRET=1"),
		// Excluded: secret-like basenames even with a text extension.
		bundleFile("docs/credentials.json", `{"token":"secret"}`),
		bundleFile("docs/secrets.yaml", "token: x"),
		bundleFile("docs/id_rsa", "ssh private key"),
		// Excluded: non-text extensions / binary media.
		bundleFile("media/poster.png", "not text"),
		bundleFile("archive.zip", "PK"),
		bundleFile("data/model.bin", "binary-ish"),
		// Excluded: binary or control-character content despite a text extension.
		bundleFile("docs/bad-control.md", "bad\x01control"),
		bundleFile("docs/bad-del.md", "bad\x7fdel"),
		bundleFile("docs/bad-c1.md", "bad\u0085c1"),
		{Path: "docs/bad-utf8.md", Content: string([]byte{0xff, 0xfe, 0xfd})},
		// Excluded: paths the frozen skill.file.read shape rejects (colon,
		// over-long, invalid UTF-8) even though the package store accepts them.
		bundleFile("docs/notes: v2.md", "colon in path"),
		bundleFile("docs/"+strings.Repeat("a", 1001)+".md", "over-long path"),
		{Path: "docs/bad-\xff.md", Content: "invalid utf8 path"},
	}
	want := []string{
		"SKILL.md",
		"references/guide.md",
		"references/notes.txt",
		"data/config.json",
		"scripts/run.py",
		"assets/diagram.svg",
		"docs/中文说明.md",
		"docs/windows.md",
	}
	sort.Strings(want)

	fs := newFakeStore()
	f := newTestSkill(t, fs)
	admin := identity.Principal{UserID: "admin-1", Role: "admin"}
	user := identity.Principal{UserID: "u1", Role: "user"}
	created, err := f.Create(context.Background(), admin, api.CreateSkillInput{
		Name:   "Readable Files",
		Scope:  api.SkillScopeMarketplace,
		Status: api.StatusPublished,
		Files:  files,
	})
	if err != nil {
		t.Fatalf("create skill: %v", err)
	}
	if len(created.Files) != len(files) {
		t.Fatalf("stored files = %d, want all %d (even unreadable ones persist)", len(created.Files), len(files))
	}
	fs.defaults = []api.AgentSkillDefault{
		{Scope: api.DefaultScopeGlobal, SkillID: created.ID, Enabled: true, SortOrder: 1},
	}

	snap, err := f.Resolve(context.Background(), user, api.DefaultScopeGlobal)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if len(snap.Items) != 1 {
		t.Fatalf("resolved items = %d, want 1", len(snap.Items))
	}
	item := snap.Items[0]
	if len(item.Files) != len(want) {
		t.Fatalf("resolved Files = %v, want %v", item.Files, want)
	}
	for i := range want {
		if item.Files[i] != want[i] {
			t.Fatalf("resolved Files[%d] = %q, want %q (full: %v)", i, item.Files[i], want[i], item.Files)
		}
	}
	if !sort.StringsAreSorted(item.Files) {
		t.Fatalf("resolved Files are not sorted: %v", item.Files)
	}
	// The hint is paths only: instructions, byte and token estimates stay
	// sourced from the entry file exactly as before.
	if item.EntryPath != "SKILL.md" || item.Bytes != int64(len(files[0].Content)) {
		t.Fatalf("entry/bytes changed by Files hint: entry=%q bytes=%d want %d", item.EntryPath, item.Bytes, len(files[0].Content))
	}
	if item.EstimatedTokens != internal.EstimateTokens(item.Bytes) {
		t.Fatalf("estimated tokens = %d, want %d", item.EstimatedTokens, internal.EstimateTokens(item.Bytes))
	}
}

func TestReadableTextFilePathsBoundAndDedupe(t *testing.T) {
	files := make([]api.SkillPackageFile, 0, 300)
	for i := 0; i < 300; i++ {
		files = append(files, api.SkillPackageFile{
			Path:    fmt.Sprintf("docs/f%03d.md", i),
			Content: "ok",
		})
	}
	got := internal.ReadableTextFilePaths(files)
	if len(got) != api.MaxFilesPerSkill {
		t.Fatalf("readable paths = %d, want capped %d", len(got), api.MaxFilesPerSkill)
	}
	if !sort.StringsAreSorted(got) {
		t.Fatalf("readable paths not sorted: %v", got[:5])
	}
	if got[0] != "docs/f000.md" || got[len(got)-1] != "docs/f255.md" {
		t.Fatalf("cap window = %q..%q, want docs/f000.md..docs/f255.md", got[0], got[len(got)-1])
	}

	dup := append(append([]api.SkillPackageFile{}, files[:3]...), files[:3]...)
	got = internal.ReadableTextFilePaths(dup)
	if len(got) != 3 || got[0] != "docs/f000.md" || got[1] != "docs/f001.md" || got[2] != "docs/f002.md" {
		t.Fatalf("duplicate paths were not collapsed: %v", got)
	}
	if gotNil := internal.ReadableTextFilePaths(nil); gotNil == nil || len(gotNil) != 0 {
		t.Fatalf("empty input should return a non-nil empty list, got %#v", gotNil)
	}
}
