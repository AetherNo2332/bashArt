// Package api_test holds the policysettings capability contract declaration
// stale check. The generated web/src/capabilities/policysettings/generated/contracts.ts
// is a pure artifact of the backend api/ declarations; this test rebuilds it
// and compares it byte-for-byte. Changing a closed vocabulary or wire shape
// without regenerating the artifact is red.
package api_test

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"bashart/backend/scripts/tsdeclgen"
)

// policysettingsContractsEnv switches the test from byte comparison to
// write-back:
// UPDATE_POLICYSETTINGS_CONTRACTS=1 go test ./capability/policysettings/api -run ^TestPolicysettingsContractsArtifactCurrent$
const policysettingsContractsEnv = "UPDATE_POLICYSETTINGS_CONTRACTS"

// policysettingsConfig resolves the policysettings capability layout for the
// generator.
func policysettingsConfig(t *testing.T) tsdeclgen.Config {
	t.Helper()
	return tsdeclgen.Config{
		ModuleRoot: moduleRootOfThisTest(t),
		APIPkg:     "capability/policysettings/api",
		SurfaceDir: "capability/policysettings/surface/http",
		OutputFile: "../web/src/capabilities/policysettings/generated/contracts.ts",
	}
}

// TestPolicysettingsContractsArtifactCurrent rebuilds the policysettings TS
// contracts artifact from the api declarations and compares it with the
// committed artifact. The shared core keeps the generation rules; this test
// only resolves the module layout, reads the environment, writes the artifact
// or reports the first differing line.
func TestPolicysettingsContractsArtifactCurrent(t *testing.T) {
	cfg := policysettingsConfig(t)

	want, err := tsdeclgen.Generate(cfg)
	if err != nil {
		t.Fatalf("generate policysettings contracts: %v", err)
	}
	path := tsdeclgen.ArtifactPath(cfg)

	if os.Getenv(policysettingsContractsEnv) == "1" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("create generated artifact directory: %v", err)
		}
		if err := os.WriteFile(path, want, 0o644); err != nil {
			t.Fatalf("write contracts artifact: %v", err)
		}
		t.Logf("regenerated %s", path)
		return
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read contracts artifact (run %s=1 go test ./capability/policysettings/api -run ^TestPolicysettingsContractsArtifactCurrent$): %v", policysettingsContractsEnv, err)
	}
	if bytes.Equal(got, want) {
		return
	}
	t.Fatalf("policysettings contracts artifact stale: %s; run %s=1 go test ./capability/policysettings/api -run ^TestPolicysettingsContractsArtifactCurrent$",
		tsdeclgen.DiffSummary(got, want), policysettingsContractsEnv)
}

// TestPolicysettingsContractsMappingShapes pins the generated surface: only the
// tagged HTTP wire DTOs reach the artifact. The untagged internal command,
// port seam, persisted-row struct and Store interface stay seam projections
// and must not be materialized.
func TestPolicysettingsContractsMappingShapes(t *testing.T) {
	cfg := policysettingsConfig(t)
	artifact, err := tsdeclgen.Generate(cfg)
	if err != nil {
		t.Fatalf("generate policysettings contracts: %v", err)
	}
	got := string(artifact)

	for _, present := range []string{
		"export interface Setting {",
		"export interface PolicysettingsSnapshot {",
		"export interface KeyDescriptor {",
		"export interface PublicAppearance {",
		"export interface AppearanceUpdateAnnouncement {",
		"export interface AppearanceUpdateRelease {",
		"export interface AppearanceUpdateBlock {",
		"export interface MaskedPlatformStorageConfig {",
		"export interface PlatformStorageConfigInput {",
	} {
		if !strings.Contains(got, present) {
			t.Fatalf("artifact is missing %s:\n%s", present, got)
		}
	}
	for _, forbidden := range []string{
		"export interface Store {",
		"export interface Deps {",
		"export interface KeySpec {",
		"export interface RegistrationPolicy {",
		"export interface LinuxDOConfig {",
		"export interface LinuxDOConnection {",
		"export interface Values {",
		"export interface RowRemover {",
		"export interface CredentialCodec {",
		"export interface PlatformStorageConfig {",
		"export interface PlatformStorageRuntime {",
		"export interface ProviderCredentials {",
	} {
		if strings.Contains(got, forbidden) {
			t.Fatalf("artifact must not expose %s:\n%s", forbidden, got)
		}
	}
}

// ---------------------------------------------------------------------------
// Closed string vocabulary artifact (storage driver / CDN auth mode / S3
// preset / drawing engine). The api and policy const blocks marked
// "tsdeclgen:vocab: <key>" are the single source of truth;
// web/src/capabilities/policysettings/generated/vocab.ts is a pure artifact of
// them. The generator parses the const blocks by doc marker
// (not by constant name), extracts the exact string literals in declaration
// order, and the stale check compares the artifact byte-for-byte.
// ---------------------------------------------------------------------------

// policysettingsVocabEnv switches the vocab check from byte comparison to
// write-back:
// UPDATE_POLICYSETTINGS_VOCAB=1 go test ./capability/policysettings/api -run ^TestPolicysettingsVocabArtifactCurrent$
const policysettingsVocabEnv = "UPDATE_POLICYSETTINGS_VOCAB"

// vocabArtifactRelPath is the artifact relative to the module root (backend/).
const vocabArtifactRelPath = "../web/src/capabilities/policysettings/generated/vocab.ts"

// vocabGroup binds a const-block doc marker to its artifact export name.
type vocabGroup struct {
	marker string
	key    string
}

// vocabGroups keeps the artifact group order aligned with the contract.go const
// block declaration order.
var vocabGroups = []vocabGroup{
	{marker: "tsdeclgen:vocab: platformStorageDrivers", key: "platformStorageDrivers"},
	{marker: "tsdeclgen:vocab: cdnAuthModes", key: "cdnAuthModes"},
	{marker: "tsdeclgen:vocab: s3Presets", key: "s3Presets"},
	{marker: "tsdeclgen:vocab: drawingEngines", key: "drawingEngines"},
}

type vocabEntry struct {
	Key   string
	Value []string
}

// loadVocabSources parses every non-test Go file in the api package directory
// and in the sibling policy package directory.
func loadVocabSources(t *testing.T) []*ast.File {
	t.Helper()
	dirs := []string{".", filepath.Join("..", "policy")}
	fset := token.NewFileSet()
	var files []*ast.File
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read vocabulary source directory %s: %v", dir, err)
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
				continue
			}
			filePath := filepath.Join(dir, e.Name())
			file, err := parser.ParseFile(fset, filePath, nil, parser.ParseComments)
			if err != nil {
				t.Fatalf("parse %s: %v", filePath, err)
			}
			files = append(files, file)
		}
	}
	if len(files) == 0 {
		t.Fatal("vocab source directories have no parseable source files")
	}
	return files
}

// collectVocabGroup extracts the string literals of the const block carrying the
// marker, in declaration order. A non-string literal, an empty literal or a
// duplicated value fails closed.
func collectVocabGroup(t *testing.T, files []*ast.File, group vocabGroup) []string {
	t.Helper()
	var block *ast.GenDecl
	for _, f := range files {
		for _, decl := range f.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.CONST || gd.Doc == nil {
				continue
			}
			if !strings.Contains(gd.Doc.Text(), group.marker) {
				continue
			}
			if block != nil {
				t.Fatalf("marker %q matches more than one const block", group.marker)
			}
			block = gd
		}
	}
	if block == nil {
		t.Fatalf("no const block carries marker %q", group.marker)
	}
	seen := map[string]bool{}
	var values []string
	for _, spec := range block.Specs {
		vs, ok := spec.(*ast.ValueSpec)
		if !ok {
			t.Fatalf("const block %q holds a non-ValueSpec declaration", group.marker)
		}
		if len(vs.Names) != len(vs.Values) {
			t.Fatalf("const block %q has a constant without an explicit value", group.marker)
		}
		for i, name := range vs.Names {
			lit, ok := vs.Values[i].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				t.Fatalf("constant %s in block %q is not a string literal", name.Name, group.marker)
			}
			value, err := strconv.Unquote(lit.Value)
			if err != nil {
				t.Fatalf("constant %s literal is not a valid Go string: %v", name.Name, err)
			}
			if value == "" {
				t.Fatalf("constant %s in block %q has an empty literal", name.Name, group.marker)
			}
			if seen[value] {
				t.Fatalf("duplicated vocabulary literal %q in block %q", value, group.marker)
			}
			seen[value] = true
			values = append(values, value)
		}
	}
	if len(values) == 0 {
		t.Fatalf("const block %q carries no constants", group.marker)
	}
	return values
}

// buildVocabArtifact derives the vocabulary entries from the marked api const
// blocks. The generator holds no constant-name list; the marker picks the block
// and every literal in it is emitted.
func buildVocabArtifact(t *testing.T) []vocabEntry {
	t.Helper()
	files := loadVocabSources(t)
	entries := make([]vocabEntry, 0, len(vocabGroups))
	for _, group := range vocabGroups {
		entries = append(entries, vocabEntry{
			Key:   group.key,
			Value: collectVocabGroup(t, files, group),
		})
	}
	return entries
}

// marshalVocabArtifact renders the entries as a byte-stable TS module: one
// `export const <key> = [...] as const` per group, single-quoted literals,
// declaration order preserved, one trailing newline, no timestamp or
// environment information.
func marshalVocabArtifact(t *testing.T, entries []vocabEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	buf.WriteString("// Code generated by policysettings declgen; DO NOT EDIT.\n")
	for _, e := range entries {
		literals := make([]string, len(e.Value))
		for i, v := range e.Value {
			if strings.ContainsAny(v, `'\\`) {
				t.Fatalf("vocab literal %q carries a quote/backslash the renderer does not escape", v)
			}
			literals[i] = "'" + v + "'"
		}
		fmt.Fprintf(&buf, "export const %s = [%s] as const\n", e.Key, strings.Join(literals, ", "))
	}
	return buf.Bytes()
}

// TestPolicysettingsVocabArtifactCurrent rebuilds the vocabulary artifact from
// the marked api const blocks and compares it with the committed artifact.
// Drifting the backend closed strings without regenerating the artifact is red.
func TestPolicysettingsVocabArtifactCurrent(t *testing.T) {
	want := marshalVocabArtifact(t, buildVocabArtifact(t))
	path := filepath.Clean(filepath.Join(moduleRootOfThisTest(t), vocabArtifactRelPath))

	if os.Getenv(policysettingsVocabEnv) == "1" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("create vocab artifact directory: %v", err)
		}
		if err := os.WriteFile(path, want, 0o644); err != nil {
			t.Fatalf("write vocab artifact: %v", err)
		}
		t.Logf("regenerated %s", path)
		return
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read vocab artifact (run %s=1 go test ./capability/policysettings/api -run ^TestPolicysettingsVocabArtifactCurrent$): %v", policysettingsVocabEnv, err)
	}
	if bytes.Equal(got, want) {
		return
	}
	t.Fatalf("policysettings vocab artifact stale: %s; run %s=1 go test ./capability/policysettings/api -run ^TestPolicysettingsVocabArtifactCurrent$",
		tsdeclgen.DiffSummary(got, want), policysettingsVocabEnv)
}

// moduleRootOfThisTest walks up from this test file until it finds go.mod, so
// the test does not depend on the working directory.
func moduleRootOfThisTest(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot resolve this test file path")
	}
	dir := filepath.Dir(file)
	for i := 0; i < 8; i++ {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		dir = filepath.Dir(dir)
	}
	t.Fatalf("no go.mod found above %s", file)
	return ""
}
