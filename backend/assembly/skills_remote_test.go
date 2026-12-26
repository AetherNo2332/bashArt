package assembly

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/identity"
	identityapi "bashart/backend/capability/identity/api"
	identitystore "bashart/backend/capability/identity/store"
	skillsapi "bashart/backend/capability/skills/api"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/outbound"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"

	_ "modernc.org/sqlite"
)

type testZipEntry struct {
	name string
	body []byte
	mode os.FileMode
}

func buildTestZIP(t *testing.T, entries []testZipEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		h := &zip.FileHeader{
			Name:   e.name,
			Method: zip.Deflate,
		}
		if e.mode != 0 {
			h.SetMode(e.mode)
		} else if !strings.HasSuffix(e.name, "/") {
			h.SetMode(0o644)
		}
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatalf("create zip header %q: %v", e.name, err)
		}
		if strings.HasSuffix(e.name, "/") {
			continue
		}
		if _, err := w.Write(e.body); err != nil {
			t.Fatalf("write zip entry %q: %v", e.name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return buf.Bytes()
}

func newTestOutboundClient(t *testing.T, allowPrivate, allowInsecure bool, maxBody int64) *outbound.Client {
	t.Helper()
	c, err := outbound.New(outbound.Deps{
		Policy: outbound.Policy{
			AllowPrivate:  allowPrivate,
			AllowInsecure: allowInsecure,
			MaxBodyBytes:  maxBody,
			MaxRedirects:  0,
			Timeout:       5 * time.Second,
		},
	})
	if err != nil {
		t.Fatalf("outbound.New: %v", err)
	}
	return c
}

func TestSkillsRemoteGitHubURLParsing(t *testing.T) {
	t.Run("valid repo and tree subpath", func(t *testing.T) {
		got, err := parseGitHubSkillURL("https://github.com/acme/skill-pack", "", "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.owner != "acme" || got.repo != "skill-pack" || got.fetchRef != "HEAD" || got.explicitRef != "" || got.subdir != "" {
			t.Fatalf("unexpected parse result: %+v", got)
		}

		gotTree, err := parseGitHubSkillURL("https://github.com/acme/skill-pack/tree/v1.2.3/skills/director", "", "")
		if err != nil {
			t.Fatalf("unexpected tree error: %v", err)
		}
		if gotTree.fetchRef != "v1.2.3" || gotTree.explicitRef != "v1.2.3" || gotTree.subdir != "skills/director" {
			t.Fatalf("unexpected tree parse result: %+v", gotTree)
		}

		zipURL := buildGitHubZipURL(githubCodeloadOrigin, gotTree.owner, gotTree.repo, gotTree.fetchRef)
		if zipURL != "https://codeload.github.com/acme/skill-pack/zip/v1.2.3" {
			t.Fatalf("zipURL = %q", zipURL)
		}

		gotExplicit, err := parseGitHubSkillURL("https://github.com/acme/skill-pack.git/", "release/1.0", "sub/dir/")
		if err != nil {
			t.Fatalf("unexpected explicit error: %v", err)
		}
		if gotExplicit.repo != "skill-pack" || gotExplicit.fetchRef != "release/1.0" || gotExplicit.subdir != "sub/dir" {
			t.Fatalf("unexpected explicit result: %+v", gotExplicit)
		}
		if u := buildGitHubZipURL(githubCodeloadOrigin, gotExplicit.owner, gotExplicit.repo, gotExplicit.fetchRef); u != "https://codeload.github.com/acme/skill-pack/zip/release/1.0" {
			t.Fatalf("release zipURL = %q", u)
		}
	})

	rejected := []struct {
		name string
		url  string
		ref  string
		path string
	}{
		{"http scheme", "http://github.com/acme/skill-pack", "", ""},
		{"file scheme", "file:///etc/passwd", "", ""},
		{"embedded credentials", "https://user:pass@github.com/acme/skill-pack", "", ""},
		{"non-github host", "https://evil.example/acme/skill-pack", "", ""},
		{"spoofed subdomain", "https://github.com.evil.example/acme/skill-pack", "", ""},
		{"custom port", "https://github.com:8443/acme/skill-pack", "", ""},
		{"query string", "https://github.com/acme/skill-pack?token=1", "", ""},
		{"fragment", "https://github.com/acme/skill-pack#x", "", ""},
		{"missing repo", "https://github.com/acme", "", ""},
		{"unsupported blob path", "https://github.com/acme/skill-pack/blob/main/SKILL.md", "", ""},
		{"percent escape traversal", "https://github.com/acme/skill-pack/tree/main/%2e%2e/secret", "", ""},
		{"conflicting ref", "https://github.com/acme/skill-pack/tree/main/sub", "dev", ""},
		{"conflicting path", "https://github.com/acme/skill-pack/tree/main/sub", "", "other"},
		{"bad ref traversal", "https://github.com/acme/skill-pack", "../main", ""},
		{"bad ref lock", "https://github.com/acme/skill-pack", "main.lock", ""},
		{"bad subdir backslash", "https://github.com/acme/skill-pack", "", `a\b`},
		{"bad subdir leading slash", "https://github.com/acme/skill-pack", "", "/abs"},
		{"bad subdir drive letter", "https://github.com/acme/skill-pack", "", "C:/win"},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseGitHubSkillURL(tc.url, tc.ref, tc.path); !errors.Is(err, skillsapi.ErrInvalidRequest) {
				t.Fatalf("expected ErrInvalidRequest for %+v, got %v", tc, err)
			}
		})
	}
}

func TestSkillsRemoteSSRFBlocking(t *testing.T) {
	fetcher, err := newSkillsRemoteFetcher()
	if err != nil {
		t.Fatalf("newSkillsRemoteFetcher: %v", err)
	}
	blockedURLs := []string{
		"http://example.com/skill.zip",
		"file:///etc/passwd",
		"https://user:pass@example.com/skill.zip",
		"https://127.0.0.1/skill.zip",
		"https://10.0.0.1/skill.zip",
		"https://172.16.0.1/skill.zip",
		"https://192.168.1.1/skill.zip",
		"https://169.254.169.254/latest/meta-data/",
		"https://[::1]/skill.zip",
		"https://[fe80::1]/skill.zip",
		"https://0.0.0.0/skill.zip",
		"https://100.64.0.1/skill.zip",
	}
	for _, raw := range blockedURLs {
		t.Run(raw, func(t *testing.T) {
			_, err := fetcher.FetchSkill(context.Background(), skillsapi.RemoteFetchRequest{
				Source: skillsapi.InstallSourceZIP,
				URL:    raw,
			})
			if !errors.Is(err, skillsapi.ErrInvalidRequest) {
				t.Fatalf("FetchSkill(%q) err = %v, want ErrInvalidRequest", raw, err)
			}
		})
	}

	t.Run("redirect to private IP blocked", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://169.254.169.254/latest/meta-data/", http.StatusFound)
		}))
		defer srv.Close()

		testFetcher := newSkillsRemoteFetcherWithClient(
			newTestOutboundClient(t, true, true, maxRemoteCompressedBytes),
			srv.URL,
		)
		// redirectPolicy remains strict (AllowPrivate: false, AllowInsecure: false).
		_, err := testFetcher.FetchSkill(context.Background(), skillsapi.RemoteFetchRequest{
			Source: skillsapi.InstallSourceZIP,
			URL:    srv.URL + "/skill.zip",
		})
		if !errors.Is(err, skillsapi.ErrInvalidRequest) {
			t.Fatalf("expected ErrInvalidRequest on private redirect, got %v", err)
		}
	})

	t.Run("redirect limit enforced", func(t *testing.T) {
		hops := 0
		var srv *httptest.Server
		srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hops++
			http.Redirect(w, r, srv.URL+"/hop", http.StatusFound)
		}))
		defer srv.Close()

		testFetcher := newSkillsRemoteFetcherWithClient(
			newTestOutboundClient(t, true, true, maxRemoteCompressedBytes),
			srv.URL,
		)
		testFetcher.redirectPolicy = outbound.Policy{AllowPrivate: true, AllowInsecure: true}
		_, err := testFetcher.FetchSkill(context.Background(), skillsapi.RemoteFetchRequest{
			Source: skillsapi.InstallSourceZIP,
			URL:    srv.URL + "/start",
		})
		if !errors.Is(err, skillsapi.ErrInvalidRequest) {
			t.Fatalf("expected ErrInvalidRequest on excessive redirects, got %v", err)
		}
		if hops != maxRemoteRedirects+1 {
			t.Fatalf("hops = %d, want %d", hops, maxRemoteRedirects+1)
		}
	})

	t.Run("unsupported source rejected", func(t *testing.T) {
		_, err := fetcher.FetchSkill(context.Background(), skillsapi.RemoteFetchRequest{
			Source: "ftp",
			URL:    "https://example.com/skill.zip",
		})
		if !errors.Is(err, skillsapi.ErrUnsupported) {
			t.Fatalf("expected ErrUnsupported, got %v", err)
		}
	})
}

func TestSkillsRemoteGitHubAndZIPExtraction(t *testing.T) {
	skillMD := strings.Join([]string{
		"---",
		"name: Storyboard Helper",
		"summary: Turns outlines into shot lists",
		"slug: storyboard-helper",
		"tags: [drama, storyboard]",
		"---",
		"# Storyboard Helper",
		"",
		"Use this skill for shot planning.",
	}, "\n")

	archive := buildTestZIP(t, []testZipEntry{
		{name: "skill-pack-main/", mode: os.ModeDir | 0o755},
		{name: "skill-pack-main/README.md", body: []byte("# Root Repo")},
		{name: "skill-pack-main/skills/director/SKILL.md", body: []byte(skillMD)},
		{name: "skill-pack-main/skills/director/notes.md", body: []byte("framing notes")},
		{name: "skill-pack-main/skills/director/icon.bin", body: []byte{0xff, 0xfe, 0x00, 0x01}},
		{name: "__MACOSX/skill-pack-main/skills/director/._SKILL.md", body: []byte("junk")},
		{name: "skill-pack-main/skills/director/.DS_Store", body: []byte("junk")},
	})

	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/zip")
		_, _ = w.Write(archive)
	}))
	defer srv.Close()

	fetcher := newSkillsRemoteFetcherWithClient(
		newTestOutboundClient(t, true, true, maxRemoteCompressedBytes),
		srv.URL,
	)

	pkg, err := fetcher.FetchSkill(context.Background(), skillsapi.RemoteFetchRequest{
		Source: skillsapi.InstallSourceGitHub,
		URL:    "https://github.com/acme/skill-pack/tree/main/skills/director",
	})
	if err != nil {
		t.Fatalf("FetchSkill github: %v", err)
	}
	if gotPath != "/acme/skill-pack/zip/main" {
		t.Fatalf("codeload path = %q, want /acme/skill-pack/zip/main", gotPath)
	}
	if pkg.Name != "Storyboard Helper" || pkg.Summary != "Turns outlines into shot lists" || pkg.Slug != "storyboard-helper" || pkg.VersionLabel != "main" {
		t.Fatalf("unexpected metadata: %+v", pkg)
	}
	if len(pkg.Tags) != 2 || pkg.Tags[0] != "drama" || pkg.Tags[1] != "storyboard" {
		t.Fatalf("unexpected tags: %+v", pkg.Tags)
	}
	if len(pkg.Files) != 2 || pkg.Files[0].Path != "SKILL.md" || pkg.Files[1].Path != "notes.md" {
		t.Fatalf("unexpected files: %+v", pkg.Files)
	}
}

func TestSkillsRemoteZipValidationErrors(t *testing.T) {
	t.Run("zip slip rejected", func(t *testing.T) {
		archive := buildTestZIP(t, []testZipEntry{
			{name: "../evil.md", body: []byte("pwned")},
			{name: "SKILL.md", body: []byte("# Ok")},
		})
		if _, _, err := extractSkillZIP(archive, "", false); !errors.Is(err, skillsapi.ErrInvalidRequest) {
			t.Fatalf("expected ErrInvalidRequest for zip-slip, got %v", err)
		}
	})

	t.Run("symlink rejected", func(t *testing.T) {
		archive := buildTestZIP(t, []testZipEntry{
			{name: "SKILL.md", body: []byte("# Ok")},
			{name: "link.md", body: []byte("/etc/passwd"), mode: os.ModeSymlink | 0o777},
		})
		if _, _, err := extractSkillZIP(archive, "", false); !errors.Is(err, skillsapi.ErrInvalidRequest) {
			t.Fatalf("expected ErrInvalidRequest for symlink, got %v", err)
		}
	})

	t.Run("missing SKILL.md rejected", func(t *testing.T) {
		archive := buildTestZIP(t, []testZipEntry{
			{name: "README.md", body: []byte("# Not a skill")},
		})
		if _, _, err := extractSkillZIP(archive, "", false); !errors.Is(err, skillsapi.ErrInvalidRequest) {
			t.Fatalf("expected ErrInvalidRequest for missing SKILL.md, got %v", err)
		}
	})

	t.Run("oversized single file rejected", func(t *testing.T) {
		archive := buildTestZIP(t, []testZipEntry{
			{name: "SKILL.md", body: bytes.Repeat([]byte("a"), maxRemoteFileBytes+1)},
		})
		if _, _, err := extractSkillZIP(archive, "", false); !errors.Is(err, skillsapi.ErrInvalidRequest) {
			t.Fatalf("expected ErrInvalidRequest for oversized file, got %v", err)
		}
	})

	t.Run("too many files rejected", func(t *testing.T) {
		entries := make([]testZipEntry, 0, maxRemoteFiles+1)
		entries = append(entries, testZipEntry{name: "SKILL.md", body: []byte("# Many")})
		for i := 0; i < maxRemoteFiles; i++ {
			entries = append(entries, testZipEntry{
				name: fmt.Sprintf("docs/f%03d.md", i),
				body: []byte("ok"),
			})
		}
		archive := buildTestZIP(t, entries)
		if _, _, err := extractSkillZIP(archive, "", false); !errors.Is(err, skillsapi.ErrInvalidRequest) {
			t.Fatalf("expected ErrInvalidRequest for too many files, got %v", err)
		}
	})

	t.Run("oversized compressed download rejected", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(bytes.Repeat([]byte("z"), 256))
		}))
		defer srv.Close()

		fetcher := newSkillsRemoteFetcherWithClient(newTestOutboundClient(t, true, true, 64), srv.URL)
		_, err := fetcher.FetchSkill(context.Background(), skillsapi.RemoteFetchRequest{
			Source: skillsapi.InstallSourceZIP,
			URL:    srv.URL + "/huge.zip",
		})
		if !errors.Is(err, skillsapi.ErrInvalidRequest) {
			t.Fatalf("expected ErrInvalidRequest for oversized download, got %v", err)
		}
	})

	t.Run("fallback name and version from zip url", func(t *testing.T) {
		archive := buildTestZIP(t, []testZipEntry{
			{name: "wrapped/SKILL.md", body: []byte("Just plain instructions.")},
		})
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(archive)
		}))
		defer srv.Close()

		fetcher := newSkillsRemoteFetcherWithClient(newTestOutboundClient(t, true, true, maxRemoteCompressedBytes), srv.URL)
		pkg, err := fetcher.FetchSkill(context.Background(), skillsapi.RemoteFetchRequest{
			Source: skillsapi.InstallSourceZIP,
			URL:    srv.URL + "/my-cool-skill.zip",
		})
		if err != nil {
			t.Fatalf("FetchSkill zip: %v", err)
		}
		if pkg.Name != "my-cool-skill" || pkg.VersionLabel != "1.0.0" || pkg.Summary != "Just plain instructions." {
			t.Fatalf("unexpected pkg: %+v", pkg)
		}
	})

	t.Run("ExtractZIP shares metadata fallback and truncation with FetchSkill", func(t *testing.T) {
		fetcher := newSkillsRemoteFetcherWithClient(nil, "")
		archive := buildTestZIP(t, []testZipEntry{
			{name: "SKILL.md", body: []byte("   ")},
		})
		pkg, err := fetcher.ExtractZIP(archive, "", "")
		if err != nil {
			t.Fatalf("ExtractZIP: %v", err)
		}
		if pkg.Name != "imported-skill" || pkg.VersionLabel != defaultRemoteVersionLabel {
			t.Fatalf("unexpected fallback pkg: %+v", pkg)
		}

		longName := strings.Repeat("字", maxRemoteNameRunes+10)
		longSummary := strings.Repeat("文", maxRemoteSummaryRunes+10)
		metaMD := fmt.Sprintf("---\nname: \"  %s  \"\nsummary: \"  %s  \"\nslug: \"  demo-slug  \"\n---\n", longName, longSummary)
		files := []skillsapi.SkillFileInput{{Path: "SKILL.md", Content: metaMD}}
		got := buildRemoteSkillPackage(files, metaMD, "fallback", "v2")
		if len([]rune(got.Name)) != maxRemoteNameRunes {
			t.Fatalf("Name runes = %d, want %d", len([]rune(got.Name)), maxRemoteNameRunes)
		}
		if len([]rune(got.Summary)) != maxRemoteSummaryRunes {
			t.Fatalf("Summary runes = %d, want %d", len([]rune(got.Summary)), maxRemoteSummaryRunes)
		}
		if got.Slug != "demo-slug" || got.VersionLabel != "v2" {
			t.Fatalf("unexpected built package: %+v", got)
		}
	})
}

type skillsTestKV struct{}

func (skillsTestKV) Exists(context.Context, string) (bool, error)                    { return false, nil }
func (skillsTestKV) Increment(context.Context, string, time.Duration) (int64, error) { return 1, nil }
func (skillsTestKV) Remember(context.Context, string, time.Duration) (bool, error)   { return true, nil }

type skillsTestMail struct{}

func (skillsTestMail) Deliver(context.Context, identityapi.Delivery) error { return nil }
func (skillsTestMail) EmailAllowed(context.Context, string) (bool, error)  { return true, nil }

type skillsTestPolicy struct{}

func (skillsTestPolicy) RegistrationPolicy(context.Context) (identityapi.RegistrationPolicy, error) {
	return identityapi.RegistrationPolicy{LoginMode: "modal"}, nil
}

type skillsTestAudit struct{}

func (skillsTestAudit) Append(context.Context, auditmodel.Entry) error { return nil }

func TestWireSkillsInjectsRemoteFetcher(t *testing.T) {
	ctx := context.Background()
	conn, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "skills-remote.db"))
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	conn.SetMaxOpenConns(1)
	defer conn.Close()
	if err := migrations.ApplyDialect(ctx, conn, "sqlite"); err != nil {
		t.Fatalf("migrations.ApplyDialect: %v", err)
	}
	handle, err := sqldb.Open(conn, "sqlite")
	if err != nil {
		t.Fatalf("sqldb.Open: %v", err)
	}
	now := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	seq := 0
	newID := func() (string, error) {
		seq++
		return fmt.Sprintf("00000000-0000-7000-8000-%012d", seq), nil
	}
	idStore, err := identitystore.New(identitystore.Deps{DB: handle})
	if err != nil {
		t.Fatalf("identitystore.New: %v", err)
	}
	auth, err := identity.New(identityapi.Deps{
		Directory:        idStore,
		Registrar:        idStore,
		Sessions:         idStore,
		Identities:       idStore,
		Codes:            idStore,
		States:           idStore,
		Admin:            idStore,
		KV:               skillsTestKV{},
		Mail:             skillsTestMail{},
		Policy:           skillsTestPolicy{},
		Audit:            skillsTestAudit{},
		Now:              func() time.Time { return now },
		NewID:            newID,
		Fetch: func(context.Context, identityapi.OutboundRequest) (*outbound.Response, error) {
			return nil, errors.New("unused")
		},
		Rand: rand.Reader,
		Providers: []identityapi.Provider{{
			Name: "test-oidc", AuthorizeURL: "https://id.example.com/authorize",
			TokenURL: "https://id.example.com/token", UserInfoURL: "https://id.example.com/userinfo",
			RedirectURL: "https://app.example.com/callback", ClientID: "cid", ClientSecret: "csecret", Scopes: "openid",
		}},
		Scopes:           []string{"user", skillsapi.AuthzKind},
		GrantKeys:        [][]byte{bytes.Repeat([]byte("k"), 32)},
		RegistrationGate: func(context.Context) (bool, error) { return true, nil },
	})
	if err != nil {
		t.Fatalf("identity.New: %v", err)
	}
	sess, err := auth.Register(ctx, "alice", "alice@example.com", "alice-password-1", "Alice")
	if err != nil {
		t.Fatalf("auth.Register: %v", err)
	}
	principal, err := auth.TaskPrincipal(ctx, sess.UserID)
	if err != nil {
		t.Fatalf("auth.TaskPrincipal: %v", err)
	}
	module, handler, err := wireSkills(handle, func() time.Time { return now }, newID, auth, nil)
	if err != nil {
		t.Fatalf("wireSkills: %v", err)
	}
	if module == nil || handler == nil {
		t.Fatal("wireSkills returned nil module or handler")
	}
	// RemoteFetcher must now validate and fail closed with ErrInvalidRequest (not ErrUnsupported).
	_, err = module.InstallSkill(ctx, principal, skillsapi.InstallSkillInput{
		Source: skillsapi.InstallSourceZIP,
		URL:    "https://127.0.0.1/skill.zip",
	})
	if !errors.Is(err, skillsapi.ErrInvalidRequest) {
		t.Fatalf("expected ErrInvalidRequest from wired RemoteFetcher, got %v", err)
	}
	if errors.Is(err, skillsapi.ErrUnsupported) {
		t.Fatalf("expected RemoteFetcher to be wired (not ErrUnsupported), got %v", err)
	}

	// PackageExtractor must extract local ZIP uploads using the same rules.
	archive := buildTestZIP(t, []testZipEntry{
		{name: "my-skill/SKILL.md", body: []byte("---\nname: Local Archive\ndescription: From upload\n---\n# Local Archive\n")},
		{name: "my-skill/ref.txt", body: []byte("reference text")},
	})
	detail, err := module.InstallSkillZip(ctx, principal, skillsapi.InstallSkillZipInput{
		Archive:  archive,
		Filename: "my-skill.zip",
	})
	if err != nil {
		t.Fatalf("InstallSkillZip: %v", err)
	}
	if detail.Name != "Local Archive" || detail.Summary != "From upload" || len(detail.Files) != 2 {
		t.Fatalf("unexpected detail from InstallSkillZip: %+v", detail)
	}
	if detail.AuthorName != "Alice" {
		t.Fatalf("installed skill author_name = %q, want identity display name Alice", detail.AuthorName)
	}
	listed, err := module.ListSkills(ctx, principal, skillsapi.ListSkillsQuery{
		Scope:    skillsapi.QueryScopeCreated,
		Page:     1,
		PageSize: 20,
	})
	if err != nil {
		t.Fatalf("ListSkills after install: %v", err)
	}
	if len(listed.Items) != 1 || listed.Items[0].AuthorName != "Alice" {
		t.Fatalf("listed skills author_name = %+v, want Alice", listed.Items)
	}
}
