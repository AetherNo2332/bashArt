package logicalmodel

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// logicalmodel 是 capability 包，生产代码不得 import business_domain。
// DeriveImageOperation 已下沉到 internal/generation，这里按文件扫描防止回退。
func TestLogicalModelHasNoDomainImports(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	scanned := 0
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, parseErr := parser.ParseFile(token.NewFileSet(), filepath.Join(".", name), nil, parser.ImportsOnly)
		if parseErr != nil {
			t.Fatalf("parse %s: %v", name, parseErr)
		}
		scanned++
		for _, spec := range file.Imports {
			imported, unquoteErr := strconv.Unquote(spec.Path.Value)
			if unquoteErr != nil {
				t.Fatalf("unquote %s: %v", name, unquoteErr)
			}
			if imported == "yingce/backend/internal/creationplatform" {
				t.Errorf("%s imports business_domain package %s; use internal/generation", name, imported)
			}
		}
	}
	if scanned == 0 {
		t.Fatal("no production files scanned")
	}
}
