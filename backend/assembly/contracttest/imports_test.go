package contracttest

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestFakeConsumer_ImportsOnlyCapabilityAPI makes the "api-only consumer" claim
// mechanical: every import in this package is either the standard library, a
// capability's api (or api/contracttest), or foundation/tx. A consumer that
// reaches into a store, module, assembly or another capability's internals
// fails this test and therefore cannot be cited as contract evidence.
func TestFakeConsumer_ImportsOnlyCapabilityAPI(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read package dir: %v", err)
	}
	fset := token.NewFileSet()
	checked := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Join(".", entry.Name()), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", entry.Name(), err)
		}
		for _, spec := range file.Imports {
			importPath := strings.Trim(spec.Path.Value, `"`)
			if !fakeConsumerImportAllowed(importPath) {
				t.Errorf("%s imports %q; fake consumers may only import capability api, foundation/tx, or the standard library", entry.Name(), importPath)
			}
			checked++
		}
	}
	if checked == 0 {
		t.Fatal("no imports were checked; the scan is not looking at this package")
	}
}

func fakeConsumerImportAllowed(importPath string) bool {
	first := importPath
	if i := strings.IndexByte(first, '/'); i >= 0 {
		first = first[:i]
	}
	if !strings.Contains(first, ".") {
		return true // standard library
	}
	if importPath == "bashart/backend/foundation/tx" {
		return true
	}
	const capPrefix = "bashart/backend/capability/"
	if !strings.HasPrefix(importPath, capPrefix) {
		return false
	}
	rest := strings.TrimPrefix(importPath, capPrefix)
	// importPath must be <capability>/api or <capability>/api/<child>.
	if rest == "api" || strings.HasSuffix(rest, "/api") || strings.Contains(rest, "/api/") {
		return true
	}
	return false
}
