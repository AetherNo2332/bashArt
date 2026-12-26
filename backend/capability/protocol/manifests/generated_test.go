package manifests

import (
	"bytes"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// TestGeneratedDocumentsMatchDiskDeclarations is the stale-check for the
// generated function: the JSON files remain the only source of truth, and any
// hand edit or forgotten regeneration fails here.
func TestGeneratedDocumentsMatchDiskDeclarations(t *testing.T) {
	files, err := filepath.Glob("*.json")
	if err != nil {
		t.Fatalf("glob declarations: %v", err)
	}
	if len(files) != 16 {
		t.Fatalf("declaration files = %d, want 16", len(files))
	}
	sort.Strings(files)

	got := Documents()
	if len(got) != len(files) {
		t.Fatalf("Documents count = %d, want %d", len(got), len(files))
	}
	for i, file := range files {
		want, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		if !bytes.Equal(got[i], want) {
			t.Fatalf("Documents[%d] differs from %s: regenerate with go run ./capability/protocol/manifests/gen", i, file)
		}
	}
}
