package manifests

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

type declarationID struct {
	ID string `json:"id"`
}

// TestGeneratedDocumentsMatchDiskDeclarations is the stale-check for the
// generated function: the JSON files remain the only source of truth, and any
// hand edit or forgotten regeneration fails here. It also asserts that channel
// ids stay globally unique across the declaration set.
func TestGeneratedDocumentsMatchDiskDeclarations(t *testing.T) {
	files, err := filepath.Glob("*.json")
	if err != nil {
		t.Fatalf("glob declarations: %v", err)
	}
	if len(files) != 5 {
		t.Fatalf("declaration files = %d, want 5", len(files))
	}
	sort.Strings(files)

	got := Documents()
	if len(got) != len(files) {
		t.Fatalf("Documents count = %d, want %d", len(got), len(files))
	}
	seen := map[string]bool{}
	for i, file := range files {
		want, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		if !bytes.Equal(got[i], want) {
			t.Fatalf("Documents[%d] differs from %s: regenerate with go run ./capability/payment/manifests/gen", i, file)
		}
		var probe declarationID
		if err := json.Unmarshal(want, &probe); err != nil {
			t.Fatalf("decode %s: %v", file, err)
		}
		if probe.ID == "" {
			t.Fatalf("%s has empty id", file)
		}
		if seen[probe.ID] {
			t.Fatalf("duplicate channel id %q in %s", probe.ID, file)
		}
		seen[probe.ID] = true
	}
}
