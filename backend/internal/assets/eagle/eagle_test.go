package eagle

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeInfo struct {
	dir  bool
	size int64
}

func (info fakeInfo) IsDir() bool { return info.dir }
func (info fakeInfo) Size() int64 { return info.size }

type fakeEntry struct {
	name string
	dir  bool
}

func (entry fakeEntry) Name() string { return entry.name }
func (entry fakeEntry) IsDir() bool  { return entry.dir }

type fakeFS struct {
	files map[string][]byte
	dirs  map[string][]fakeEntry
}

func (fs fakeFS) Open(name string) (io.ReadCloser, error) {
	data, ok := fs.files[name]
	if !ok {
		return nil, os.ErrNotExist
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

func (fs fakeFS) Stat(name string) (FileInfo, error) {
	if data, ok := fs.files[name]; ok {
		return fakeInfo{size: int64(len(data))}, nil
	}
	if _, ok := fs.dirs[name]; ok {
		return fakeInfo{dir: true}, nil
	}
	return nil, os.ErrNotExist
}

func (fs fakeFS) ReadDir(name string) ([]DirEntry, error) {
	entries, ok := fs.dirs[name]
	if !ok {
		return nil, os.ErrNotExist
	}
	result := make([]DirEntry, 0, len(entries))
	for _, entry := range entries {
		result = append(result, entry)
	}
	return result, nil
}

func TestValidateBaseURL(t *testing.T) {
	for _, value := range []string{"", "http://localhost:41595", "http://127.0.0.1:41595/"} {
		if _, err := ValidateBaseURL(value); err != nil {
			t.Fatalf("ValidateBaseURL(%q) error = %v", value, err)
		}
	}
	invalid := []string{
		"https://127.0.0.1:41595",
		"http://192.168.1.2:41595",
		"http://127.0.0.1:8080",
		"http://127.0.0.1:41595/api",
		"http://127.0.0.1:41595?x=1",
		"http://user:pass@127.0.0.1:41595",
	}
	for _, value := range invalid {
		if _, err := ValidateBaseURL(value); err == nil {
			t.Fatalf("ValidateBaseURL(%q) error = nil, want rejection", value)
		}
	}
}

func TestIsMediaDataURL(t *testing.T) {
	for _, value := range []string{
		"data:image/png;base64,AAAA",
		"DATA:video/mp4;base64,AAAA",
		"data:audio/mpeg;base64,AAAA",
	} {
		if !IsMediaDataURL(value) {
			t.Fatalf("IsMediaDataURL(%q) = false", value)
		}
	}
	for _, value := range []string{"data:,", "data:text/plain;base64,AAAA", "https://example.com/a.png", ""} {
		if IsMediaDataURL(value) {
			t.Fatalf("IsMediaDataURL(%q) = true", value)
		}
	}
}

func TestOriginalPathInsideItemDirectory(t *testing.T) {
	library := filepath.Join(t.TempDir(), "library")
	itemDir := filepath.Join(library, "images", "abc.info")
	thumbnail := filepath.Join(itemDir, "cover_thumbnail.png")
	candidate := filepath.Join(itemDir, "cover.png")
	fs := fakeFS{files: map[string][]byte{candidate: []byte("png")}}
	path, err := OriginalPath(thumbnail, "abc", library, fs)
	if err != nil {
		t.Fatalf("OriginalPath() error = %v", err)
	}
	if path != candidate {
		t.Fatalf("OriginalPath() = %q, want %q", path, candidate)
	}
}

func TestOriginalPathRejectsEscapes(t *testing.T) {
	library := filepath.Join(t.TempDir(), "library")
	outside := filepath.Join(library, "images", "other.info", "cover.png")
	fs := fakeFS{files: map[string][]byte{outside: []byte("png")}}
	if _, err := OriginalPath(outside, "abc", library, fs); err == nil {
		t.Fatal("OriginalPath(outside item dir) error = nil")
	}
	if _, err := OriginalPath(outside, "abc", "relative/library", fs); err == nil {
		t.Fatal("OriginalPath(relative library) error = nil")
	}
}

func TestOriginalPathFallsBackToNonThumbnailEntry(t *testing.T) {
	library := filepath.Join(t.TempDir(), "library")
	itemDir := filepath.Join(library, "images", "abc.info")
	original := filepath.Join(itemDir, "original.jpg")
	thumbnail := filepath.Join(itemDir, "cover_thumbnail.png")
	fs := fakeFS{dirs: map[string][]fakeEntry{itemDir: {
		{name: "metadata.json"},
		{name: "cover_thumbnail.png"},
		{name: "original.jpg"},
	}}}
	path, err := OriginalPath(thumbnail, "abc", library, fs)
	if err != nil {
		t.Fatalf("OriginalPath() error = %v", err)
	}
	if path != original {
		t.Fatalf("OriginalPath() = %q, want %q", path, original)
	}
}

func TestFlattenFolders(t *testing.T) {
	folders := FlattenFolders([]Folder{{
		ID: "parent", Name: "Parent",
		Children: []Folder{{ID: "child", Name: "Child"}},
	}}, "")
	if len(folders) != 2 {
		t.Fatalf("FlattenFolders() = %#v", folders)
	}
	if folders[0].ParentID != "" || folders[1].ParentID != "parent" {
		t.Fatalf("FlattenFolders() parent IDs = %q, %q", folders[0].ParentID, folders[1].ParentID)
	}
	if folders[0].Children != nil {
		t.Fatal("FlattenFolders() kept nested children")
	}
}

func TestValidItemID(t *testing.T) {
	if !ValidItemID("abc-123") {
		t.Fatal("ValidItemID(abc-123) = false")
	}
	for _, value := range []string{"", " ", "../x", "a/b", "a?b"} {
		if ValidItemID(value) {
			t.Fatalf("ValidItemID(%q) = true", value)
		}
	}
	if !strings.Contains(DefaultBaseURL, "41595") {
		t.Fatalf("DefaultBaseURL = %q", DefaultBaseURL)
	}
}
