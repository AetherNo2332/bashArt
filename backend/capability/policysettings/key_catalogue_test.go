package policysettings

import (
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"

	"bashart/backend/capability/policysettings/api"
	"bashart/backend/capability/policysettings/api/contracttest"
)

// externallyInjectedKeySpecs restates the Slice-2 keys the composition root
// supplies through api.Deps.Keys instead of builtinKeySpecs(). The production
// definitions live in assembly/s2_settings.go, and assembly's
// TestSlice1_S2SettingsCatalogue proves that real graph seeds and validates
// them. This helper exists so the package tests can prove the second
// registration path covers every api.Key* that the built-in catalogue does not.
func externallyInjectedKeySpecs() []api.KeySpec {
	return []api.KeySpec{
		{Key: api.KeyWorkbenchImageEnabled, Kind: kindBool, Default: json.RawMessage(`false`)},
		{Key: api.KeyWorkbenchVideoEnabled, Kind: kindBool, Default: json.RawMessage(`false`)},
		{
			Key: api.KeyTaskExecutionTimeoutSeconds, Kind: kindInt,
			Validate: func(raw json.RawMessage) error {
				var n int64
				if err := json.Unmarshal(raw, &n); err != nil {
					return err
				}
				if n <= 0 {
					return errors.New("task.execution_timeout_seconds must be positive")
				}
				return nil
			},
		},
		{
			Key: api.KeyTaskMaxConcurrency, Kind: kindInt, Default: json.RawMessage(`8`),
			Validate: func(raw json.RawMessage) error {
				var n int64
				if err := json.Unmarshal(raw, &n); err != nil {
					return err
				}
				if n < 1 || n > 999 {
					return errors.New("task.max_concurrency must be in [1, 999]")
				}
				return nil
			},
		},
	}
}

type exportedKeyConstant struct {
	name  string
	value string
}

// exportedAPIKeyConstants parses the api package source instead of copying its
// Key* list: a new exported key constant that nobody registered must surface
// here as an uncovered key, not hide behind a hand-maintained mirror.
func exportedAPIKeyConstants(t *testing.T) []exportedKeyConstant {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller could not locate the test file")
	}
	apiDir := filepath.Join(filepath.Dir(thisFile), "api")
	entries, err := os.ReadDir(apiDir)
	if err != nil {
		t.Fatalf("read api source directory: %v", err)
	}
	fset := token.NewFileSet()
	var out []exportedKeyConstant
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Join(apiDir, name), nil, 0)
		if err != nil {
			t.Fatalf("parse api source %s: %v", name, err)
		}
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.CONST {
				continue
			}
			for _, spec := range gen.Specs {
				values, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for i, ident := range values.Names {
					if !ident.IsExported() || !strings.HasPrefix(ident.Name, "Key") {
						continue
					}
					if i >= len(values.Values) {
						t.Fatalf("api constant %s has no value literal; extend key coverage parsing", ident.Name)
					}
					lit, ok := values.Values[i].(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						t.Fatalf("api constant %s is not a string literal; extend key coverage parsing", ident.Name)
					}
					value, err := strconv.Unquote(lit.Value)
					if err != nil {
						t.Fatalf("api constant %s: %v", ident.Name, err)
					}
					out = append(out, exportedKeyConstant{name: ident.Name, value: value})
				}
			}
		}
	}
	if len(out) == 0 {
		t.Fatal("api source scan found no exported Key* constants; the scanner is broken")
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

// TestKeyCatalogue_EveryExportedKeyIsRegistered locks the coverage property for
// every exported api.Key* constant: each one is either in builtinKeySpecs() or
// supplied through Deps.Keys, and nothing is left unclassified in either
// direction. The Slice-2 keys really take the external path: a Module built
// without Deps.Keys rejects them, while one built with externallyInjectedKeySpecs
// accepts them.
func TestKeyCatalogue_EveryExportedKeyIsRegistered(t *testing.T) {
	apiKeys := exportedAPIKeyConstants(t)

	builtin, _ := newModule(t)

	injectedDeps := contracttest.NewMemory().Deps()
	injectedDeps.Keys = externallyInjectedKeySpecs()
	injected, err := New(injectedDeps)
	if err != nil {
		t.Fatalf("New with externally injected key specs: %v", err)
	}

	external := make(map[string]bool, len(externallyInjectedKeySpecs()))
	for _, spec := range externallyInjectedKeySpecs() {
		if external[spec.Key] {
			t.Fatalf("externally injected specs declare %q more than once", spec.Key)
		}
		external[spec.Key] = true
	}

	seen := make(map[string]string, len(apiKeys))
	for _, key := range apiKeys {
		if previous, dup := seen[key.value]; dup {
			t.Fatalf("api constants %s and %s share the value %q; key coverage is ambiguous", previous, key.name, key.value)
		}
		seen[key.value] = key.name

		_, isBuiltin := builtin.catalog.exact[key.value]
		_, isInjected := injected.catalog.exact[key.value]
		switch {
		case isBuiltin && external[key.value]:
			t.Fatalf("api %s (%q) is both in builtinKeySpecs() and in the externally injected specs", key.name, key.value)
		case !isBuiltin && !external[key.value]:
			t.Fatalf("api %s (%q) is covered by neither builtinKeySpecs() nor Deps.Keys injection; register it or remove the constant", key.name, key.value)
		case !isBuiltin:
			if !isInjected {
				t.Fatalf("externally injected api %s (%q) is missing after Deps.Keys registration", key.name, key.value)
			}
		case !isInjected:
			t.Fatalf("built-in api %s (%q) disappeared from a Module built with extra keys", key.name, key.value)
		}
	}

	// The external table may not grow stale specs that no api constant names,
	// and it may never shadow a built-in key.
	for key := range external {
		if _, ok := seen[key]; !ok {
			t.Fatalf("externally injected key %q is not an exported api.Key* constant", key)
		}
		if _, ok := builtin.catalog.exact[key]; ok {
			t.Fatalf("externally injected key %q would override a built-in key", key)
		}
	}

	// Every built-in exact key is either an exported api.Key* or the deliberately
	// internal system storage key: no built-in switch can exist without a constant
	// that this coverage test has classified.
	for key := range builtin.catalog.exact {
		if _, ok := seen[key]; ok {
			continue
		}
		if key == storageSystemKey {
			continue
		}
		t.Fatalf("built-in key %q is neither an exported api.Key* constant nor the internal system storage key", key)
	}
}
