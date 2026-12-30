package assembly

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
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
			newTestOutboundClient(t, true, true, skillsapi.MaxUploadedZipBytes),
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
			newTestOutboundClient(t, true, true, skillsapi.MaxUploadedZipBytes),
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
		newTestOutboundClient(t, true, true, skillsapi.MaxUploadedZipBytes),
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

	t.Run("backslash rejected", func(t *testing.T) {
		archive := buildTestZIP(t, []testZipEntry{
			{name: `skills\director\SKILL.md`, body: []byte("# Ok")},
		})
		if _, _, err := extractSkillZIP(archive, "", false); !errors.Is(err, skillsapi.ErrInvalidRequest) {
			t.Fatalf("expected ErrInvalidRequest for backslash path, got %v", err)
		}
	})

	t.Run("NUL in entry path rejected", func(t *testing.T) {
		archive := buildTestZIP(t, []testZipEntry{
			{name: "SKILL.md", body: []byte("# Ok")},
			{name: "docs/evil\x00.md", body: []byte("no")},
		})
		if _, _, err := extractSkillZIP(archive, "", false); !errors.Is(err, skillsapi.ErrInvalidRequest) {
			t.Fatalf("expected ErrInvalidRequest for NUL byte in path, got %v", err)
		}
	})

	t.Run("control character in entry path rejected", func(t *testing.T) {
		archive := buildTestZIP(t, []testZipEntry{
			{name: "SKILL.md", body: []byte("# Ok")},
			{name: "docs/evil\x01.md", body: []byte("no")},
		})
		if _, _, err := extractSkillZIP(archive, "", false); !errors.Is(err, skillsapi.ErrInvalidRequest) {
			t.Fatalf("expected ErrInvalidRequest for control character in path, got %v", err)
		}
	})

	t.Run("oversized single file rejected", func(t *testing.T) {
		archive := buildTestZIP(t, []testZipEntry{
			{name: "SKILL.md", body: bytes.Repeat([]byte("a"), skillsapi.MaxFileBytes+1)},
		})
		if _, _, err := extractSkillZIP(archive, "", false); !errors.Is(err, skillsapi.ErrInvalidRequest) {
			t.Fatalf("expected ErrInvalidRequest for oversized file, got %v", err)
		}
	})

	t.Run("oversized package rejected at 8 MiB", func(t *testing.T) {
		entries := []testZipEntry{{name: "SKILL.md", body: []byte("# Heavy\n")}}
		oneMiB := bytes.Repeat([]byte("c"), skillsapi.MaxFileBytes)
		for i := 0; i < 9; i++ { // 9 MiB total: every file fits, the package does not
			entries = append(entries, testZipEntry{name: fmt.Sprintf("docs/chunk-%02d.md", i), body: oneMiB})
		}
		if _, _, err := extractSkillZIP(buildTestZIP(t, entries), "", false); !errors.Is(err, skillsapi.ErrInvalidRequest) {
			t.Fatalf("expected ErrInvalidRequest for package over 8 MiB, got %v", err)
		}
	})

	t.Run("file count limit is 256: 256 accepted and 257 rejected", func(t *testing.T) {
		entries := make([]testZipEntry, 0, skillsapi.MaxFilesPerSkill+1)
		entries = append(entries, testZipEntry{name: "SKILL.md", body: []byte("# Many")})
		for i := 0; i < skillsapi.MaxFilesPerSkill-1; i++ {
			entries = append(entries, testZipEntry{
				name: fmt.Sprintf("docs/f%03d.md", i),
				body: []byte("ok"),
			})
		}
		archive := buildTestZIP(t, entries)
		files, _, err := extractSkillZIP(archive, "", false)
		if err != nil {
			t.Fatalf("256-file archive must be accepted: %v", err)
		}
		if len(files) != skillsapi.MaxFilesPerSkill {
			t.Fatalf("files = %d, want %d", len(files), skillsapi.MaxFilesPerSkill)
		}

		entries = append(entries, testZipEntry{name: "docs/overflow.md", body: []byte("no")})
		archive = buildTestZIP(t, entries)
		if _, _, err := extractSkillZIP(archive, "", false); !errors.Is(err, skillsapi.ErrInvalidRequest) {
			t.Fatalf("expected ErrInvalidRequest for 257 files, got %v", err)
		}
	})

	t.Run("10 MiB archive cap rejects the whole archive", func(t *testing.T) {
		archive := buildOversizeStoredZIP(t)
		if _, _, err := extractSkillZIP(archive, "", false); !errors.Is(err, skillsapi.ErrInvalidRequest) {
			t.Fatalf("expected ErrInvalidRequest for archive over 10 MiB, got %v", err)
		}
	})

	t.Run("single nested skill root accepted", func(t *testing.T) {
		archive := buildTestZIP(t, []testZipEntry{
			{name: "skills/director/SKILL.md", body: []byte("# Director\n")},
			{name: "skills/director/refs/framing.md", body: []byte("framing")},
		})
		files, entry, err := extractSkillZIP(archive, "", false)
		if err != nil {
			t.Fatalf("single nested root must install on the single-skill path: %v", err)
		}
		if entry != "# Director\n" || len(files) != 2 {
			t.Fatalf("unexpected extraction: entry=%q files=%+v", entry, files)
		}
		if files[0].Path != "SKILL.md" || files[1].Path != "refs/framing.md" {
			t.Fatalf("files must be relative to the single root, got %+v", files)
		}
	})

	t.Run("multi-root bundle rejected on single-skill path", func(t *testing.T) {
		archive := buildTestZIP(t, []testZipEntry{
			{name: "skills/alpha/SKILL.md", body: []byte("# Alpha\n")},
			{name: "skills/beta/SKILL.md", body: []byte("# Beta\n")},
		})
		if _, _, err := extractSkillZIP(archive, "", false); !errors.Is(err, skillsapi.ErrInvalidRequest) {
			t.Fatalf("expected ErrInvalidRequest when a bundle hits the single-skill path, got %v", err)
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

		fetcher := newSkillsRemoteFetcherWithClient(newTestOutboundClient(t, true, true, skillsapi.MaxUploadedZipBytes), srv.URL)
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
		pkg, err := fetcher.ExtractZIP(archive, skillsapi.ZIPExtractOptions{})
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

		// When caller passes empty or default 1.0.0, frontmatter version wins.
		verMD := "---\nname: \"Versioned Skill\"\nversion: \"3.3.1\"\n---\nBody."
		gotVer := buildRemoteSkillPackage([]skillsapi.SkillFileInput{{Path: "SKILL.md", Content: verMD}}, verMD, "fallback", defaultRemoteVersionLabel)
		if gotVer.VersionLabel != "3.3.1" {
			t.Fatalf("frontmatter version = %q, want 3.3.1", gotVer.VersionLabel)
		}
		metaVerMD := "---\nname: \"Meta Version\"\nmetadata:\n  version: \"2.4.0\"\n---\nBody."
		gotMetaVer := buildRemoteSkillPackage([]skillsapi.SkillFileInput{{Path: "SKILL.md", Content: metaVerMD}}, metaVerMD, "fallback", "")
		if gotMetaVer.VersionLabel != "2.4.0" {
			t.Fatalf("frontmatter version_label fallback = %q, want 2.4.0", gotMetaVer.VersionLabel)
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
		Directory:  idStore,
		Registrar:  idStore,
		Sessions:   idStore,
		Identities: idStore,
		Codes:      idStore,
		States:     idStore,
		Admin:      idStore,
		KV:         skillsTestKV{},
		Mail:       skillsTestMail{},
		Policy:     skillsTestPolicy{},
		Audit:      skillsTestAudit{},
		Now:        func() time.Time { return now },
		NewID:      newID,
		Fetch: func(context.Context, identityapi.OutboundRequest) (*outbound.Response, error) {
			return nil, errors.New("unused")
		},
		Rand: rand.Reader,
		Providers: []identityapi.OAuthProvider{{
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

	// Bundle inspect previews every skill root of a wrapped multi-skill archive.
	bundleArchive := buildTestZIP(t, []testZipEntry{
		{name: "bundle-main/skills/gamma/SKILL.md", body: []byte("---\nname: Gamma Skill\nslug: gamma-skill\nsummary: Gamma summary\n---\n# Gamma Skill\n")},
		{name: "bundle-main/skills/gamma/ref.md", body: []byte("gamma ref")},
		{name: "bundle-main/skills/delta/SKILL.md", body: []byte("---\nname: Delta Skill\nslug: delta-skill\nsummary: Delta summary\n---\n# Delta Skill\n")},
		{name: "bundle-main/skills/delta/notes.md", body: []byte("delta notes")},
	})
	preview, err := module.InspectSkillZipBundle(ctx, principal, skillsapi.InspectSkillZipBundleInput{
		Archive:  bundleArchive,
		Filename: "bundle.zip",
	})
	if err != nil {
		t.Fatalf("InspectSkillZipBundle: %v", err)
	}
	if len(preview.Items) != 2 {
		t.Fatalf("preview items = %d, want 2: %+v", len(preview.Items), preview.Items)
	}
	if preview.Items[0].Path != "skills/delta" || preview.Items[1].Path != "skills/gamma" {
		t.Fatalf("preview paths = %q/%q, want skills/delta and skills/gamma", preview.Items[0].Path, preview.Items[1].Path)
	}
	for _, item := range preview.Items {
		if !item.Valid || item.Error != "" || item.FileCount != 2 || item.TotalBytes <= 0 || item.Slug == "" || item.Summary == "" {
			t.Fatalf("unexpected preview item: %+v", item)
		}
	}

	// The preview paths are the exact selectors accepted by bundle install.
	selectedPaths := []string{preview.Items[0].Path, preview.Items[1].Path}
	result, err := module.InstallSkillZipBundle(ctx, principal, skillsapi.InstallSkillZipBundleInput{
		Archive:    bundleArchive,
		Filename:   "bundle.zip",
		Paths:      selectedPaths,
		Tags:       []string{"bundle-tag", "bundle-tag", " another "},
		CategoryID: "cat-bundle",
	})
	if err != nil {
		t.Fatalf("InstallSkillZipBundle: %v", err)
	}
	if result.Succeeded != 2 || result.Failed != 0 || len(result.Items) != 2 {
		t.Fatalf("bundle install result = %+v, want 2 succeeded", result)
	}
	for i, item := range result.Items {
		if !item.Success || item.SkillID == "" || item.Path != selectedPaths[i] || !item.Valid {
			t.Fatalf("bundle item %d = %+v", i, item)
		}
	}
	installedDelta, err := module.GetSkill(ctx, principal, result.Items[0].SkillID)
	if err != nil {
		t.Fatalf("GetSkill(installed delta): %v", err)
	}
	if installedDelta.Name != "Delta Skill" || installedDelta.Slug != "delta-skill" || installedDelta.CategoryID != "cat-bundle" ||
		len(installedDelta.Files) != 2 || installedDelta.FileCount != 2 {
		t.Fatalf("installed delta = %+v", installedDelta)
	}
	if len(installedDelta.Tags) != 2 || installedDelta.Tags[0] != "bundle-tag" || installedDelta.Tags[1] != "another" {
		t.Fatalf("installed delta tags = %+v, want normalized bundle tags", installedDelta.Tags)
	}

	// Independent per-root outcomes on the real SQLite store: the first
	// selected root collides with the gamma-skill slug created above and fails;
	// the sibling epsilon root is still created and committed.
	conflictArchive := buildTestZIP(t, []testZipEntry{
		{name: "skills/gamma/SKILL.md", body: []byte("---\nname: Gamma Duplicate\nslug: gamma-skill\n---\n# Duplicate\n")},
		{name: "skills/epsilon/SKILL.md", body: []byte("---\nname: Epsilon Skill\nslug: epsilon-skill\n---\n# Epsilon\n")},
		{name: "skills/epsilon/ref.md", body: []byte("epsilon ref")},
	})
	conflictPreview, err := module.InspectSkillZipBundle(ctx, principal, skillsapi.InspectSkillZipBundleInput{
		Archive:  conflictArchive,
		Filename: "conflict.zip",
	})
	if err != nil {
		t.Fatalf("InspectSkillZipBundle(conflict): %v", err)
	}
	if len(conflictPreview.Items) != 2 || !conflictPreview.Items[0].Valid || !conflictPreview.Items[1].Valid {
		t.Fatalf("conflict preview = %+v, want two valid roots", conflictPreview.Items)
	}
	if conflictPreview.Items[0].Path != "skills/epsilon" || conflictPreview.Items[1].Path != "skills/gamma" {
		t.Fatalf("conflict preview paths = %q/%q, want skills/epsilon and skills/gamma", conflictPreview.Items[0].Path, conflictPreview.Items[1].Path)
	}
	conflictResult, err := module.InstallSkillZipBundle(ctx, principal, skillsapi.InstallSkillZipBundleInput{
		Archive:  conflictArchive,
		Filename: "conflict.zip",
		Paths:    []string{"skills/gamma", "skills/epsilon"},
	})
	if err != nil {
		t.Fatalf("bundle conflict must be reported per item, not fail the call: %v", err)
	}
	if conflictResult.Succeeded != 1 || conflictResult.Failed != 1 || len(conflictResult.Items) != 2 {
		t.Fatalf("conflict result = %+v, want 1 succeeded / 1 failed", conflictResult)
	}
	if conflictResult.Items[0].Success || conflictResult.Items[0].SkillID != "" || conflictResult.Items[0].Error == "" {
		t.Fatalf("duplicate-slug item = %+v, want failed with error and no skill id", conflictResult.Items[0])
	}
	if !conflictResult.Items[1].Success || conflictResult.Items[1].SkillID == "" || conflictResult.Items[1].Error != "" {
		t.Fatalf("sibling item = %+v, want success despite the first root failing", conflictResult.Items[1])
	}
	epsilon, err := module.GetSkill(ctx, principal, conflictResult.Items[1].SkillID)
	if err != nil {
		t.Fatalf("GetSkill(epsilon): %v", err)
	}
	if epsilon.Slug != "epsilon-skill" || len(epsilon.Files) != 2 {
		t.Fatalf("epsilon skill = %+v", epsilon)
	}

	// Unknown, duplicate and syntactically invalid selected paths become failed
	// items; the already-installed epsilon slug collides again on the real store.
	mixedResult, err := module.InstallSkillZipBundle(ctx, principal, skillsapi.InstallSkillZipBundleInput{
		Archive:  conflictArchive,
		Filename: "conflict.zip",
		Paths:    []string{"skills/epsilon", "skills/epsilon", "skills/unknown", "../escape"},
	})
	if err != nil {
		t.Fatalf("mixed selection must report failed items: %v", err)
	}
	if mixedResult.Succeeded != 0 || mixedResult.Failed != 4 || len(mixedResult.Items) != 4 {
		t.Fatalf("mixed result = %+v, want 4 failed items", mixedResult)
	}
	for _, item := range mixedResult.Items {
		if item.Success || item.SkillID != "" || item.Error == "" {
			t.Fatalf("mixed failed item = %+v, want failed with error", item)
		}
	}

	// Empty selection is an invalid request, not a zero-item success.
	if _, err := module.InstallSkillZipBundle(ctx, principal, skillsapi.InstallSkillZipBundleInput{
		Archive:  bundleArchive,
		Filename: "bundle.zip",
	}); !errors.Is(err, skillsapi.ErrInvalidRequest) {
		t.Fatalf("empty bundle paths err = %v, want ErrInvalidRequest", err)
	}

	// Single-skill install still works for an archive whose SKILL.md lives in
	// one nested root (the preview path of a one-candidate archive).
	nestedSingle := buildTestZIP(t, []testZipEntry{
		{name: "skills/nested-one/SKILL.md", body: []byte("---\nname: Nested One\nslug: nested-one\n---\n# Nested One\n")},
		{name: "skills/nested-one/ref.md", body: []byte("nested ref")},
	})
	nestedDetail, err := module.InstallSkillZip(ctx, principal, skillsapi.InstallSkillZipInput{
		Archive:  nestedSingle,
		Filename: "nested-one.zip",
	})
	if err != nil {
		t.Fatalf("InstallSkillZip nested single root: %v", err)
	}
	if nestedDetail.Slug != "nested-one" || len(nestedDetail.Files) != 2 {
		t.Fatalf("nested single install = %+v", nestedDetail)
	}

	listed, err = module.ListSkills(ctx, principal, skillsapi.ListSkillsQuery{
		Scope:    skillsapi.QueryScopeCreated,
		Page:     1,
		PageSize: 20,
	})
	if err != nil {
		t.Fatalf("ListSkills after bundle installs: %v", err)
	}
	// local-archive + gamma + delta + epsilon + nested-one = 5 created skills.
	if listed.Total != 5 {
		t.Fatalf("created skills total = %d, want 5 (%+v)", listed.Total, listed.Items)
	}

	// End-to-end multipart HTTP flow through the wired handler: a real session
	// bearer token, the real extractor and the real SQLite store. The preview
	// paths returned by inspect are the exact selectors accepted by install.
	httpArchive := buildTestZIP(t, []testZipEntry{
		{name: "bundle-main/skills/omega/SKILL.md", body: []byte("---\nname: Omega Skill\nslug: omega-skill\nsummary: Omega summary\n---\n# Omega\n")},
		{name: "bundle-main/skills/omega/ref.md", body: []byte("omega ref")},
		{name: "bundle-main/skills/sigma/SKILL.md", body: []byte("---\nname: Sigma Skill\nslug: sigma-skill\nsummary: Sigma summary\n---\n# Sigma\n")},
	})
	httpRec := postSkillsMultipart(t, handler, sess.Token, "/skills/install/zip/bundle/inspect", httpArchive, [][2]string{{"path", "skills"}})
	if httpRec.Code != http.StatusOK {
		t.Fatalf("HTTP bundle inspect = %d body=%s, want 200", httpRec.Code, httpRec.Body.String())
	}
	var httpPreview skillsapi.SkillZipBundlePreview
	if err := json.Unmarshal(httpRec.Body.Bytes(), &httpPreview); err != nil {
		t.Fatalf("decode HTTP bundle preview: %v body=%s", err, httpRec.Body.String())
	}
	if len(httpPreview.Items) != 2 || httpPreview.Items[0].Path != "skills/omega" || httpPreview.Items[1].Path != "skills/sigma" {
		t.Fatalf("HTTP preview paths = %+v, want skills/omega + skills/sigma", httpPreview.Items)
	}
	if !httpPreview.Items[0].Valid || httpPreview.Items[0].FileCount != 2 || !httpPreview.Items[1].Valid || httpPreview.Items[1].FileCount != 1 {
		t.Fatalf("HTTP preview items = %+v", httpPreview.Items)
	}
	httpRec = postSkillsMultipart(t, handler, sess.Token, "/skills/install/zip/bundle/install", httpArchive, [][2]string{
		{"paths", httpPreview.Items[0].Path},
		{"paths", httpPreview.Items[1].Path},
		{"path", "skills"},
		{"category_id", "cat-http"},
		{"tags", "http-tag"},
	})
	if httpRec.Code != http.StatusOK {
		t.Fatalf("HTTP bundle install = %d body=%s, want 200", httpRec.Code, httpRec.Body.String())
	}
	var httpResult skillsapi.InstallSkillZipBundleResult
	if err := json.Unmarshal(httpRec.Body.Bytes(), &httpResult); err != nil {
		t.Fatalf("decode HTTP bundle install: %v body=%s", err, httpRec.Body.String())
	}
	if httpResult.Succeeded != 2 || httpResult.Failed != 0 || len(httpResult.Items) != 2 {
		t.Fatalf("HTTP bundle install = %+v, want 2 succeeded", httpResult)
	}
	for i, item := range httpResult.Items {
		if !item.Success || item.SkillID == "" || item.Path != httpPreview.Items[i].Path {
			t.Fatalf("HTTP bundle install item %d = %+v", i, item)
		}
	}
	httpOmega, err := module.GetSkill(ctx, principal, httpResult.Items[0].SkillID)
	if err != nil {
		t.Fatalf("GetSkill(omega): %v", err)
	}
	if httpOmega.Slug != "omega-skill" || httpOmega.CategoryID != "cat-http" || len(httpOmega.Tags) != 1 || httpOmega.Tags[0] != "http-tag" || len(httpOmega.Files) != 2 {
		t.Fatalf("HTTP installed omega = %+v", httpOmega)
	}
	listed, err = module.ListSkills(ctx, principal, skillsapi.ListSkillsQuery{
		Scope:    skillsapi.QueryScopeCreated,
		Page:     1,
		PageSize: 20,
	})
	if err != nil {
		t.Fatalf("ListSkills after HTTP bundle install: %v", err)
	}
	if listed.Total != 7 {
		t.Fatalf("created skills total after HTTP installs = %d, want 7", listed.Total)
	}

	httpRec = postSkillsMultipart(t, handler, sess.Token, "/skills/install/zip", httpArchive, [][2]string{{"collection", "true"}})
	if httpRec.Code != http.StatusCreated {
		t.Fatalf("HTTP collection install = %d body=%s", httpRec.Code, httpRec.Body.String())
	}
	var collection skillsapi.SkillDetail
	if err := json.Unmarshal(httpRec.Body.Bytes(), &collection); err != nil {
		t.Fatal(err)
	}
	saved, err := module.GetSkill(ctx, principal, collection.ID)
	if err != nil || !saved.IsAdded || saved.Name != "bundle" || len(saved.Files) != 4 {
		t.Fatalf("collection name=%q added=%v files=%d err=%v", saved.Name, saved.IsAdded, len(saved.Files), err)
	}
	listed, err = module.ListSkills(ctx, principal, skillsapi.ListSkillsQuery{Scope: skillsapi.QueryScopeCreated, Page: 1, PageSize: 20})
	if err != nil || listed.Total != 8 {
		t.Fatalf("expected exactly one new skill, total=%d err=%v", listed.Total, err)
	}
}

// postSkillsMultipart posts one multipart ZIP upload to the wired skills
// handler with a real session bearer token.
func postSkillsMultipart(t *testing.T, handler http.Handler, token, route string, archive []byte, fields [][2]string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", "bundle.zip")
	if err != nil {
		t.Fatalf("create multipart file part: %v", err)
	}
	if _, err := fw.Write(archive); err != nil {
		t.Fatalf("write multipart file part: %v", err)
	}
	for _, f := range fields {
		if err := mw.WriteField(f[0], f[1]); err != nil {
			t.Fatalf("write multipart field %q: %v", f[0], err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, route, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

// buildOversizeStoredZIP builds a real ZIP archive whose on-disk size exceeds
// the 10 MiB upload cap: one incompressible entry stored without deflate.
func buildOversizeStoredZIP(t *testing.T) []byte {
	t.Helper()
	blob := make([]byte, skillsapi.MaxUploadedZipBytes+4096)
	if _, err := rand.Read(blob); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range []struct {
		name string
		body []byte
	}{
		{name: "skills/huge/SKILL.md", body: []byte("# Huge\n")},
		{name: "skills/huge/blob.bin", body: blob},
	} {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: e.name, Method: zip.Store})
		if err != nil {
			t.Fatalf("create stored entry %q: %v", e.name, err)
		}
		if _, err := w.Write(e.body); err != nil {
			t.Fatalf("write stored entry %q: %v", e.name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close stored zip: %v", err)
	}
	if buf.Len() <= skillsapi.MaxUploadedZipBytes {
		t.Fatalf("oversize fixture = %d bytes, want > %d", buf.Len(), skillsapi.MaxUploadedZipBytes)
	}
	return buf.Bytes()
}

// bundleFixtureRoot describes one synthetic skill root of the DEBT-SKILLS-02
// shaped bundle fixture.
type bundleFixtureRoot struct {
	slug      string
	name      string
	summary   string
	fileCount int
}

// buildSkillBundleArchive builds a fully synthetic multi-skill ZIP: 250 text
// files across 11 skill roots under skills/<slug>/, one root with 193 files
// and ten roots with 4-15 files each (57 in total). No external or desktop
// paths are referenced; every entry is generated in Go.
func buildSkillBundleArchive(t *testing.T, wrapper string) []byte {
	t.Helper()
	small := []int{4, 4, 5, 5, 6, 6, 6, 7, 7, 7} // 57 files across 10 roots
	roots := make([]bundleFixtureRoot, 0, 11)
	roots = append(roots, bundleFixtureRoot{
		slug:      "film-expert-bridge",
		name:      "Film Expert Bridge",
		summary:   "Deep film craft references",
		fileCount: 193,
	})
	for i, n := range small {
		roots = append(roots, bundleFixtureRoot{
			slug:      fmt.Sprintf("skill-%02d", i+1),
			name:      fmt.Sprintf("Skill %02d", i+1),
			summary:   fmt.Sprintf("Small skill %02d", i+1),
			fileCount: n,
		})
	}
	prefix := ""
	entries := make([]testZipEntry, 0, 251)
	if wrapper != "" {
		prefix = wrapper + "/"
		entries = append(entries, testZipEntry{name: wrapper + "/", mode: os.ModeDir | 0o755})
	}
	total := 0
	for _, root := range roots {
		base := prefix + "skills/" + root.slug
		entries = append(entries, testZipEntry{
			name: base + "/SKILL.md",
			body: []byte(fmt.Sprintf(
				"---\nname: %s\nsummary: %s\nslug: %s\n---\n# %s\n\nUse this skill.\n",
				root.name, root.summary, root.slug, root.name,
			)),
		})
		for j := 1; j < root.fileCount; j++ {
			entries = append(entries, testZipEntry{
				name: fmt.Sprintf("%s/references/part-%03d.md", base, j),
				body: []byte(fmt.Sprintf("reference %d for %s\n", j, root.slug)),
			})
		}
		total += root.fileCount
	}
	if total != 250 || len(roots) != 11 {
		t.Fatalf("bundle fixture shape = %d files / %d roots, want 250 / 11", total, len(roots))
	}
	return buildTestZIP(t, entries)
}

func TestSkillsRemoteZIPCollection(t *testing.T) {
	entries := []testZipEntry{
		{name: "pack/skills/a/SKILL.md", body: []byte("A")},
		{name: "pack/skills/b/SKILL.md", body: []byte("B")},
		{name: "pack/skills/a/ref/source.md", body: []byte("notes")},
		{name: "pack/shared.md", body: []byte("shared")},
	}
	extract := func() map[string]string {
		t.Helper()
		pkg, err := (&skillsRemoteFetcher{}).ExtractZIP(buildTestZIP(t, entries), skillsapi.ZIPExtractOptions{Filename: "cinema.zip", Collection: true})
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, f := range pkg.Files {
			got[f.Path] = f.Content
		}
		return got
	}
	got := extract()
	if len(got) != 5 || got["shared.md"] != "shared" || got["skills/a/ref/source.md"] != "notes" ||
		!strings.Contains(got["SKILL.md"], "skills/a/SKILL.md") || !strings.Contains(got["SKILL.md"], "skills/b/SKILL.md") {
		t.Fatalf("unexpected collection: %v", got)
	}
	entries[0], entries[1] = entries[1], entries[0]
	if extract()["SKILL.md"] != got["SKILL.md"] {
		t.Fatal("collection index depends on ZIP entry order")
	}
	entries = append(entries, testZipEntry{name: "pack/SKILL.md", body: []byte("original")})
	if got := extract(); len(got) != 5 || got["SKILL.md"] != "original" {
		t.Fatalf("root overwritten: %v", got)
	}
}

func TestSkillsRemoteExtractZIPBundleSampleShape(t *testing.T) {
	fetcher := newSkillsRemoteFetcherWithClient(nil, "")

	for _, tc := range []struct {
		name    string
		wrapper string
	}{
		{name: "wrapped archive strips the common top-level root", wrapper: "AI-Studio-bundle-main"},
		{name: "unwrapped archive keeps canonical skills paths", wrapper: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			archive := buildSkillBundleArchive(t, tc.wrapper)
			pkgs, err := fetcher.ExtractZIPBundle(archive, "AI-Studio-bundle.zip", "")
			if err != nil {
				t.Fatalf("ExtractZIPBundle: %v", err)
			}
			if len(pkgs) != 11 {
				t.Fatalf("skill roots = %d, want 11", len(pkgs))
			}
			byPath := make(map[string]skillsapi.ZipBundlePackage, len(pkgs))
			totalFiles := 0
			for _, pkg := range pkgs {
				if pkg.Error != "" {
					t.Errorf("root %q unexpectedly invalid: %s", pkg.Path, pkg.Error)
				}
				if _, dup := byPath[pkg.Path]; dup {
					t.Errorf("duplicate root path %q", pkg.Path)
				}
				byPath[pkg.Path] = pkg
				totalFiles += len(pkg.Package.Files)
				if strings.HasPrefix(pkg.Path, "AI-Studio-bundle-main/") {
					t.Errorf("wrapper leaked into root path %q", pkg.Path)
				}
				if pkg.Path != "." && !strings.HasPrefix(pkg.Path, "skills/") {
					t.Errorf("root path %q is not under skills/", pkg.Path)
				}
				for i, f := range pkg.Package.Files {
					if strings.HasPrefix(f.Path, "skills/") || strings.HasPrefix(f.Path, tc.wrapper+"/") {
						t.Errorf("root %q file %q was not made relative to its root", pkg.Path, f.Path)
					}
					if i > 0 && pkg.Package.Files[i-1].Path >= f.Path {
						t.Errorf("root %q files not sorted at %d: %q then %q", pkg.Path, i, pkg.Package.Files[i-1].Path, f.Path)
					}
				}
			}
			if totalFiles != 250 {
				t.Fatalf("total files across roots = %d, want 250", totalFiles)
			}
			big, ok := byPath["skills/film-expert-bridge"]
			if !ok {
				t.Fatalf("missing big root skills/film-expert-bridge; got %v", sortedKeys(byPath))
			}
			if len(big.Package.Files) != 193 {
				t.Fatalf("big root files = %d, want 193", len(big.Package.Files))
			}
			if big.Package.Name != "Film Expert Bridge" || big.Package.Slug != "film-expert-bridge" || big.Package.Summary != "Deep film craft references" {
				t.Fatalf("big root metadata = %+v", big.Package)
			}
			if big.Package.Files[0].Path != "SKILL.md" || big.Package.Files[1].Path != "references/part-001.md" {
				t.Fatalf("big root files not rooted at SKILL.md: %q, %q", big.Package.Files[0].Path, big.Package.Files[1].Path)
			}
			for path, pkg := range byPath {
				if path == "skills/film-expert-bridge" {
					continue
				}
				if len(pkg.Package.Files) < 4 || len(pkg.Package.Files) > 15 {
					t.Errorf("small root %q files = %d, want 4..15", path, len(pkg.Package.Files))
				}
			}
		})
	}
}

func sortedKeys(m map[string]skillsapi.ZipBundlePackage) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func TestSkillsRemoteExtractZIPBundleRootLayouts(t *testing.T) {
	fetcher := newSkillsRemoteFetcherWithClient(nil, "")

	t.Run("archive root skill is reported as dot", func(t *testing.T) {
		archive := buildTestZIP(t, []testZipEntry{
			{name: "SKILL.md", body: []byte("---\nname: Root Skill\nslug: root-skill\n---\n# Root Skill\n")},
			{name: "notes.md", body: []byte("notes")},
		})
		pkgs, err := fetcher.ExtractZIPBundle(archive, "root-skill.zip", "")
		if err != nil {
			t.Fatalf("ExtractZIPBundle: %v", err)
		}
		if len(pkgs) != 1 || pkgs[0].Path != "." {
			t.Fatalf("roots = %v, want one root at %q", pkgs, ".")
		}
		if pkgs[0].Error != "" || pkgs[0].Package.Name != "Root Skill" || len(pkgs[0].Package.Files) != 2 {
			t.Fatalf("unexpected root package: %+v", pkgs[0])
		}
	})

	t.Run("nested directories each containing SKILL.md are roots", func(t *testing.T) {
		archive := buildTestZIP(t, []testZipEntry{
			{name: "alpha/SKILL.md", body: []byte("---\nname: Alpha\nslug: alpha\n---\n# Alpha\n")},
			{name: "alpha/a.md", body: []byte("a")},
			{name: "nested/deep/beta/SKILL.md", body: []byte("---\nname: Beta\nslug: beta\n---\n# Beta\n")},
			{name: "nested/deep/beta/b.md", body: []byte("b")},
			{name: "top/readme.md", body: []byte("not a skill")},
		})
		pkgs, err := fetcher.ExtractZIPBundle(archive, "nested.zip", "")
		if err != nil {
			t.Fatalf("ExtractZIPBundle: %v", err)
		}
		if len(pkgs) != 2 || pkgs[0].Path != "alpha" || pkgs[1].Path != "nested/deep/beta" {
			t.Fatalf("roots = %v, want alpha and nested/deep/beta", rootsOf(pkgs))
		}
		if pkgs[0].Error != "" || pkgs[1].Error != "" {
			t.Fatalf("nested roots unexpectedly invalid: %+v", pkgs)
		}
		if len(pkgs[0].Package.Files) != 2 || len(pkgs[1].Package.Files) != 2 {
			t.Fatalf("nested root file counts = %d/%d, want 2/2", len(pkgs[0].Package.Files), len(pkgs[1].Package.Files))
		}
	})

	t.Run("common wrapper around direct skill directories is stripped", func(t *testing.T) {
		archive := buildTestZIP(t, []testZipEntry{
			{name: "pack-main/alpha/SKILL.md", body: []byte("# Alpha\n")},
			{name: "pack-main/beta/SKILL.md", body: []byte("# Beta\n")},
		})
		pkgs, err := fetcher.ExtractZIPBundle(archive, "pack.zip", "")
		if err != nil {
			t.Fatalf("ExtractZIPBundle: %v", err)
		}
		if got := rootsOf(pkgs); len(got) != 2 || got[0] != "alpha" || got[1] != "beta" {
			t.Fatalf("roots = %v, want alpha and beta", got)
		}
	})

	t.Run("single wrapped skill reports the wrapper-stripped root", func(t *testing.T) {
		archive := buildTestZIP(t, []testZipEntry{
			{name: "my-skill/SKILL.md", body: []byte("---\nname: My Skill\n---\n# My Skill\n")},
			{name: "my-skill/ref.md", body: []byte("ref")},
		})
		pkgs, err := fetcher.ExtractZIPBundle(archive, "my-skill.zip", "")
		if err != nil {
			t.Fatalf("ExtractZIPBundle: %v", err)
		}
		if len(pkgs) != 1 || pkgs[0].Path != "." || pkgs[0].Package.Name != "My Skill" {
			t.Fatalf("single wrapped root = %+v, want path . and name My Skill", pkgs)
		}
	})

	t.Run("explicit path narrows the candidate roots", func(t *testing.T) {
		archive := buildTestZIP(t, []testZipEntry{
			{name: "bundle-main/skills/alpha/SKILL.md", body: []byte("# Alpha\n")},
			{name: "bundle-main/skills/alpha/a.md", body: []byte("a")},
			{name: "bundle-main/skills/beta/SKILL.md", body: []byte("# Beta\n")},
		})
		pkgs, err := fetcher.ExtractZIPBundle(archive, "bundle.zip", "skills/alpha")
		if err != nil {
			t.Fatalf("ExtractZIPBundle(skills/alpha): %v", err)
		}
		if got := rootsOf(pkgs); len(got) != 1 || got[0] != "skills/alpha" {
			t.Fatalf("roots under skills/alpha = %v, want [skills/alpha]", got)
		}
		pkgs, err = fetcher.ExtractZIPBundle(archive, "bundle.zip", "skills")
		if err != nil {
			t.Fatalf("ExtractZIPBundle(skills): %v", err)
		}
		if got := rootsOf(pkgs); len(got) != 2 || got[0] != "skills/alpha" || got[1] != "skills/beta" {
			t.Fatalf("roots under skills = %v, want [skills/alpha skills/beta]", got)
		}
		// A path that names the wrapper-inclusive location keeps full archive paths.
		pkgs, err = fetcher.ExtractZIPBundle(archive, "bundle.zip", "bundle-main/skills/beta")
		if err != nil {
			t.Fatalf("ExtractZIPBundle(bundle-main/skills/beta): %v", err)
		}
		if got := rootsOf(pkgs); len(got) != 1 || got[0] != "bundle-main/skills/beta" {
			t.Fatalf("wrapper-inclusive roots = %v, want [bundle-main/skills/beta]", got)
		}
	})
}

func rootsOf(pkgs []skillsapi.ZipBundlePackage) []string {
	out := make([]string, 0, len(pkgs))
	for _, p := range pkgs {
		out = append(out, p.Path)
	}
	return out
}

func TestSkillsRemoteExtractZIPBundlePerRootLimits(t *testing.T) {
	fetcher := newSkillsRemoteFetcherWithClient(nil, "")

	smallRoot := []testZipEntry{
		{name: "skills/small/SKILL.md", body: []byte("---\nname: Small Skill\nslug: small-skill\n---\n# Small\n")},
		{name: "skills/small/notes.md", body: []byte("small notes")},
	}

	findRoot := func(t *testing.T, pkgs []skillsapi.ZipBundlePackage, path string) skillsapi.ZipBundlePackage {
		t.Helper()
		for _, p := range pkgs {
			if p.Path == path {
				return p
			}
		}
		t.Fatalf("root %q missing from %v", path, rootsOf(pkgs))
		return skillsapi.ZipBundlePackage{}
	}

	t.Run("257-file root is invalid while the sibling root stays valid", func(t *testing.T) {
		entries := append([]testZipEntry{
			{name: "skills/too-many/SKILL.md", body: []byte("---\nname: Too Many\nslug: too-many\n---\n# Too Many\n")},
		}, smallRoot...)
		for i := 0; i < skillsapi.MaxFilesPerSkill; i++ { // plus SKILL.md = 257 text files
			entries = append(entries, testZipEntry{name: fmt.Sprintf("skills/too-many/docs/f%03d.md", i), body: []byte("x")})
		}
		pkgs, err := fetcher.ExtractZIPBundle(buildTestZIP(t, entries), "limits.zip", "")
		if err != nil {
			t.Fatalf("a per-root limit must not fail the archive: %v", err)
		}
		if len(pkgs) != 2 {
			t.Fatalf("roots = %d, want 2", len(pkgs))
		}
		tooMany := findRoot(t, pkgs, "skills/too-many")
		if tooMany.Error == "" || !strings.Contains(tooMany.Error, "256") {
			t.Fatalf("too-many error = %q, want mention of max 256", tooMany.Error)
		}
		if len(tooMany.Package.Files) != skillsapi.MaxFilesPerSkill+1 {
			t.Fatalf("too-many file count = %d, want %d for accurate preview", len(tooMany.Package.Files), skillsapi.MaxFilesPerSkill+1)
		}
		if tooMany.Package.Name != "Too Many" {
			t.Fatalf("invalid root metadata = %+v", tooMany.Package)
		}
		small := findRoot(t, pkgs, "skills/small")
		if small.Error != "" || len(small.Package.Files) != 2 {
			t.Fatalf("sibling root = %+v, want valid with 2 files", small)
		}
	})

	t.Run("256-file root is valid", func(t *testing.T) {
		entries := []testZipEntry{
			{name: "skills/exact/SKILL.md", body: []byte("---\nname: Exact\nslug: exact\n---\n# Exact\n")},
		}
		for i := 0; i < skillsapi.MaxFilesPerSkill-1; i++ {
			entries = append(entries, testZipEntry{name: fmt.Sprintf("skills/exact/docs/f%03d.md", i), body: []byte("x")})
		}
		pkgs, err := fetcher.ExtractZIPBundle(buildTestZIP(t, entries), "exact.zip", "")
		if err != nil {
			t.Fatalf("ExtractZIPBundle: %v", err)
		}
		if len(pkgs) != 1 || pkgs[0].Error != "" || len(pkgs[0].Package.Files) != skillsapi.MaxFilesPerSkill {
			t.Fatalf("256-file root = %+v, want valid with %d files", pkgs, skillsapi.MaxFilesPerSkill)
		}
	})

	t.Run("1 MiB per-file limit invalidates only that root", func(t *testing.T) {
		entries := []testZipEntry{
			{name: "skills/oversized/SKILL.md", body: []byte("---\nname: Oversized\nslug: oversized\n---\n# Oversized\n")},
			{name: "skills/oversized/references/huge.md", body: bytes.Repeat([]byte("a"), skillsapi.MaxFileBytes+1)},
		}
		entries = append(entries, smallRoot...)
		pkgs, err := fetcher.ExtractZIPBundle(buildTestZIP(t, entries), "oversized.zip", "")
		if err != nil {
			t.Fatalf("a per-file limit must not fail the archive: %v", err)
		}
		bad := findRoot(t, pkgs, "skills/oversized")
		if bad.Error == "" || !strings.Contains(bad.Error, "exceeds") || !strings.Contains(bad.Error, fmt.Sprintf("%d", skillsapi.MaxFileBytes)) {
			t.Fatalf("oversized root error = %q, want a 1 MiB file-limit error", bad.Error)
		}
		if small := findRoot(t, pkgs, "skills/small"); small.Error != "" || len(small.Package.Files) != 2 {
			t.Fatalf("sibling root = %+v, want valid", small)
		}
	})

	t.Run("8 MiB package limit invalidates only that root", func(t *testing.T) {
		entries := []testZipEntry{
			{name: "skills/heavy/SKILL.md", body: []byte("---\nname: Heavy\nslug: heavy\n---\n# Heavy\n")},
		}
		oneMiB := bytes.Repeat([]byte("b"), skillsapi.MaxFileBytes)
		for i := 0; i < 9; i++ { // 9 MiB total: every file fits, the package does not
			entries = append(entries, testZipEntry{name: fmt.Sprintf("skills/heavy/references/big-%02d.md", i), body: oneMiB})
		}
		entries = append(entries, smallRoot...)
		pkgs, err := fetcher.ExtractZIPBundle(buildTestZIP(t, entries), "heavy.zip", "")
		if err != nil {
			t.Fatalf("a per-root package-size limit must not fail the archive: %v", err)
		}
		heavy := findRoot(t, pkgs, "skills/heavy")
		if heavy.Error == "" || !strings.Contains(heavy.Error, fmt.Sprintf("%d", skillsapi.MaxTotalPackageBytes)) {
			t.Fatalf("heavy root error = %q, want an 8 MiB package-limit error", heavy.Error)
		}
		if small := findRoot(t, pkgs, "skills/small"); small.Error != "" {
			t.Fatalf("sibling root = %+v, want valid", small)
		}
	})

	t.Run("10 MiB archive cap rejects the whole archive", func(t *testing.T) {
		archive := buildOversizeStoredZIP(t)
		if _, err := fetcher.ExtractZIPBundle(archive, "huge.zip", ""); !errors.Is(err, skillsapi.ErrInvalidRequest) {
			t.Fatalf("expected ErrInvalidRequest for archive over 10 MiB, got %v", err)
		}
	})
}

func TestSkillsRemoteExtractZIPBundleRejectsArchiveViolations(t *testing.T) {
	fetcher := newSkillsRemoteFetcherWithClient(nil, "")
	okRoot := testZipEntry{name: "skills/ok/SKILL.md", body: []byte("---\nname: Ok\nslug: ok\n---\n# Ok\n")}

	cases := []struct {
		name    string
		entries []testZipEntry
	}{
		{
			name: "zip slip",
			entries: []testZipEntry{
				{name: "skills/ok/../../../evil.md", body: []byte("pwned")},
			},
		},
		{
			name: "symlink",
			entries: []testZipEntry{
				{name: "skills/ok/link.md", body: []byte("/etc/passwd"), mode: os.ModeSymlink | 0o777},
			},
		},
		{
			name: "backslash",
			entries: []testZipEntry{
				{name: `skills\ok\extra.md`, body: []byte("no")},
			},
		},
		{
			name: "NUL in path",
			entries: []testZipEntry{
				{name: "skills/ok/evil\x00.md", body: []byte("no")},
			},
		},
		{
			name: "control character in path",
			entries: []testZipEntry{
				{name: "skills/ok/evil\x01.md", body: []byte("no")},
			},
		},
		{
			name: "drive letter",
			entries: []testZipEntry{
				{name: "C:/skills/ok/SKILL.md", body: []byte("# Ok")},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			entries := append([]testZipEntry{okRoot}, tc.entries...)
			if _, err := fetcher.ExtractZIPBundle(buildTestZIP(t, entries), "unsafe.zip", ""); !errors.Is(err, skillsapi.ErrInvalidRequest) {
				t.Fatalf("%s: expected ErrInvalidRequest, got %v", tc.name, err)
			}
		})
	}

	t.Run("archive without SKILL.md root rejected", func(t *testing.T) {
		archive := buildTestZIP(t, []testZipEntry{
			{name: "skills/ok/readme.md", body: []byte("no entry file")},
		})
		if _, err := fetcher.ExtractZIPBundle(archive, "no-root.zip", ""); !errors.Is(err, skillsapi.ErrInvalidRequest) {
			t.Fatalf("expected ErrInvalidRequest for archive without a SKILL.md root, got %v", err)
		}
	})
}
