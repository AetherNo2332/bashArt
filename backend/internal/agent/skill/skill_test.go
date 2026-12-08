package skill

import (
	"errors"
	"strings"
	"testing"
)

func TestSkillRequireVersionFailsClosed(t *testing.T) {
	if err := RequireVersion("v1", "hash", "v1", "hash"); err != nil {
		t.Fatalf("matching version rejected: %v", err)
	}
	for _, item := range []struct {
		id   string
		hash string
	}{
		{id: "v2", hash: "hash"},
		{id: "v1", hash: "other"},
		{id: "", hash: ""},
	} {
		if err := RequireVersion("v1", "hash", item.id, item.hash); !errors.Is(err, ErrVersionChanged) {
			t.Fatalf("version %q/%q = %v, want ErrVersionChanged", item.id, item.hash, err)
		}
	}
	if !(Version{VersionID: "v1", ContentHash: "hash"}).Matches("v1", "hash") {
		t.Fatal("frozen version should match itself")
	}
}

func TestSkillBuildSnapshotFreezesVersionAndTextFiles(t *testing.T) {
	version := Version{SkillID: "skill-1", VersionID: "ver-1", Version: "v1", ContentHash: "hash-1"}
	files := []PackageFile{
		{Path: "SKILL.md", SHA256: "entry", Size: 10},
		{Path: "references/a.md", SHA256: "a", Size: 2},
		{Path: "scripts/run.sh", SHA256: "bin", Size: 3},
	}
	snapshot, err := BuildSnapshot(version, "导演", "写分镜", files)
	if err != nil {
		t.Fatalf("BuildSnapshot() failed: %v", err)
	}
	if snapshot.VersionID != "ver-1" || snapshot.Hash != "hash-1" || snapshot.NativeName == "" {
		t.Fatalf("identity not frozen: %+v", snapshot)
	}
	if _, ok := snapshot.Files["references/a.md"]; !ok {
		t.Fatal("text reference missing")
	}
	if _, ok := snapshot.Files["scripts/run.sh"]; ok {
		t.Fatal("executable file exposed as skill text")
	}
	if len(snapshot.NativeFiles) != 2 {
		t.Fatalf("native files = %+v", snapshot.NativeFiles)
	}
	if _, err := BuildSnapshot(Version{SkillID: "missing"}, "x", "", []PackageFile{{Path: "a.md"}}); !errors.Is(err, ErrMissingEntry) {
		t.Fatalf("missing entry = %v", err)
	}
}

func TestSkillReadPathAndPage(t *testing.T) {
	for _, value := range []string{"../SKILL.md", "references/../../secret", "/etc/passwd", "C:/secret", ".git/config", ""} {
		if _, err := NormalizeReadPath(value); err == nil {
			t.Fatalf("path %q accepted", value)
		}
	}
	path, err := NormalizeReadPath(`references\a.md`)
	if err != nil || path != "references/a.md" {
		t.Fatalf("normalized path = %q, %v", path, err)
	}
	page, err := ReadPage("abcdef", 2, 2)
	if err != nil || page.Content != "cd" || !page.HasMore || page.TotalRunes != 6 {
		t.Fatalf("page = %+v, %v", page, err)
	}
	if _, err := ReadPage("abc", -1, 1); err == nil {
		t.Fatal("negative offset accepted")
	}
	if _, err := ReadPage("abc", 0, ReadMaxRunes+1); err == nil {
		t.Fatal("oversized limit accepted")
	}
}

func TestSkillNormalizeEntryReplacesFrontmatter(t *testing.T) {
	entry, err := NormalizeEntry("skill-abc", "显示名", "描述", "---\nname: old\n---\n# Body\n")
	if err != nil {
		t.Fatalf("NormalizeEntry() failed: %v", err)
	}
	if !strings.HasPrefix(entry, "---\nname: \"skill-abc\"\n") || !strings.HasSuffix(entry, "# Body\n") {
		t.Fatalf("entry = %q", entry)
	}
	if strings.Contains(entry, "name: old") {
		t.Fatal("old frontmatter survived")
	}
	digest, size, err := EntryDigest("skill-abc", "显示名", "描述", "body")
	if err != nil || digest == "" || size == 0 {
		t.Fatalf("digest = %q/%d/%v", digest, size, err)
	}
}
