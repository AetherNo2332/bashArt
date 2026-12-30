// Package tsdeclgen_test exercises the shared generation core through its
// exported API: Generate, Config and DiffSummary. Fixtures are minimal Go
// modules built under t.TempDir(); each case pins one promotion, mapping,
// conflict or follow-through rule.
package tsdeclgen_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"bashart/backend/scripts/tsdeclgen"
)

const testModulePath = "demo"

// testGoMod is the go.mod written into every fixture module.
const testGoMod = "module demo\n\ngo 1.26.0\n"

// writeFiles materializes the relative-path file map under root.
func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		abs := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatalf("create %s: %v", abs, err)
		}
		if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", abs, err)
		}
	}
}

// generateFixture builds a fixture module and runs the generator against it.
// files are module-relative path -> content; apiPkg and surfacePkg are
// module-relative directories.
func generateFixture(t *testing.T, files map[string]string, apiPkg, surfacePkg string) ([]byte, error) {
	t.Helper()
	root := t.TempDir()
	writeFiles(t, root, files)
	cfg := tsdeclgen.Config{
		ModuleRoot: root,
		APIPkg:     apiPkg,
		SurfaceDir: surfacePkg,
		OutputFile: "out.ts",
	}
	return tsdeclgen.Generate(cfg)
}

// handlerFile renders a surface handler that references the given api type
// names through a plain selector.
func handlerFile(names ...string) string {
	var b strings.Builder
	b.WriteString("package http\n\nimport (\n\t\"demo/capability/demo/api\"\n)\n\n")
	for _, n := range names {
		b.WriteString("var _ api." + n + "\n")
	}
	return b.String()
}

// defaultFiles returns the shared api/surface layout for a single-root fixture.
func defaultFiles(apiContract string, rootName string) map[string]string {
	return map[string]string{
		"go.mod":                          testGoMod,
		"capability/demo/api/contract.go": apiContract,
		"capability/demo/surface/http/handler.go": handlerFile(rootName),
	}
}

func TestEmbedAnonymousFlatten(t *testing.T) {
	contract := `package api

import "time"

type Runtime struct {
	LastGCAt *time.Time ` + "`json:\"last_gc_at,omitempty\"`" + `
}

type Build struct {
	Version string ` + "`json:\"version\"`" + `
}

type Process struct {
	Runtime Runtime ` + "`json:\"runtime\"`" + `
	Build   Build   ` + "`json:\"build\"`" + `
}

type Root struct {
	Process
	Status string ` + "`json:\"status\"`" + `
}
`
	got, err := generateFixture(t, defaultFiles(contract, "Root"), "capability/demo/api", "capability/demo/surface/http")
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	artifact := string(got)

	// Promoted fields appear in declaration order; their dep interfaces are
	// emitted before the root.
	runtimePos := strings.Index(artifact, "export interface Runtime {")
	buildPos := strings.Index(artifact, "export interface Build {")
	rootPos := strings.Index(artifact, "export interface Root {")
	if runtimePos < 0 || buildPos < 0 || rootPos < 0 {
		t.Fatalf("artifact missing expected interfaces:\n%s", artifact)
	}
	if !(runtimePos < buildPos && buildPos < rootPos) {
		t.Fatalf("dep topological order wrong:\n%s", artifact)
	}

	for _, want := range []string{
		"export interface Runtime {",
		"  last_gc_at?: string",
		"export interface Build {",
		"  version: string",
		"export interface Root {",
		"  runtime: Runtime",
		"  build: Build",
		"  status: string",
	} {
		if !strings.Contains(artifact, want) {
			t.Fatalf("artifact missing %q:\n%s", want, artifact)
		}
	}
	// The embedded Process itself is not a dependency and must not be emitted.
	if strings.Contains(artifact, "export interface Process {") {
		t.Fatalf("embedded struct must not be emitted:\n%s", artifact)
	}
}

func TestEmbedAnonymousPointerFlatten(t *testing.T) {
	contract := `package api

type Base struct {
	Label string ` + "`json:\"label\"`" + `
}

type Root struct {
	*Base
	Name string ` + "`json:\"name\"`" + `
}
`
	got, err := generateFixture(t, defaultFiles(contract, "Root"), "capability/demo/api", "capability/demo/surface/http")
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	artifact := string(got)
	for _, want := range []string{
		"  label: string",
		"  name: string",
	} {
		if !strings.Contains(artifact, want) {
			t.Fatalf("artifact missing %q:\n%s", want, artifact)
		}
	}
	if strings.Contains(artifact, "export interface Base {") {
		t.Fatalf("pointer-embedded Base must not be emitted:\n%s", artifact)
	}
}

func TestEmbedTaggedNested(t *testing.T) {
	contract := `package api

type Nested struct {
	Value string ` + "`json:\"value\"`" + `
}

type TaggedRoot struct {
	Base Nested ` + "`json:\"base\"`" + `
}

type TaggedOptRoot struct {
	*Nested ` + "`json:\"base,omitempty\"`" + `
}

type TaggedNullRoot struct {
	*Nested ` + "`json:\"base\"`" + `
}
`
	files := defaultFiles(contract, "TaggedRoot")
	files["capability/demo/surface/http/handler.go"] = handlerFile("TaggedRoot", "TaggedOptRoot", "TaggedNullRoot")
	got, err := generateFixture(t, files, "capability/demo/api", "capability/demo/surface/http")
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	artifact := string(got)

	nestedPos := strings.Index(artifact, "export interface Nested {")
	if nestedPos < 0 {
		t.Fatalf("Nested dependency missing:\n%s", artifact)
	}
	for _, want := range []string{
		"  base: Nested",
		"  base?: Nested",
		"  base: Nested | null",
	} {
		if !strings.Contains(artifact, want) {
			t.Fatalf("artifact missing %q:\n%s", want, artifact)
		}
	}
}

func TestEmbedSkippedAndUnexported(t *testing.T) {
	contract := `package api

type Hidden struct {
	Secret string ` + "`json:\"secret\"`" + `
}

type Inner struct {
	private string
}

type Root struct {
	Hidden ` + "`json:\"-\"`" + `
	Inner
	Name string ` + "`json:\"name\"`" + `
}
`
	got, err := generateFixture(t, defaultFiles(contract, "Root"), "capability/demo/api", "capability/demo/surface/http")
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	artifact := string(got)
	if !strings.Contains(artifact, "  name: string") {
		t.Fatalf("artifact missing name:\n%s", artifact)
	}
	for _, forbidden := range []string{"secret", "private", "Hidden", "Inner"} {
		if strings.Contains(artifact, forbidden) {
			t.Fatalf("artifact must not expose %q:\n%s", forbidden, artifact)
		}
	}
}

func TestConflictOuterShadowsEmbedded(t *testing.T) {
	contract := `package api

type Base struct {
	Name string ` + "`json:\"name\"`" + `
}

type Root struct {
	Base
	Name string ` + "`json:\"name\"`" + `
}
`
	got, err := generateFixture(t, defaultFiles(contract, "Root"), "capability/demo/api", "capability/demo/surface/http")
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	artifact := string(got)
	rootBlock := artifact[strings.Index(artifact, "export interface Root {"):]
	if strings.Count(rootBlock, "name: string") != 1 {
		t.Fatalf("outer shadow must keep one name field:\n%s", rootBlock)
	}
}

func TestConflictSameDepthBothTaggedFailsClosed(t *testing.T) {
	contract := `package api

type A struct {
	First string ` + "`json:\"name\"`" + `
}

type B struct {
	Other string ` + "`json:\"name\"`" + `
}

type Root struct {
	A
	B
}
`
	_, err := generateFixture(t, defaultFiles(contract, "Root"), "capability/demo/api", "capability/demo/surface/http")
	if err == nil {
		t.Fatal("ambiguous embedded fields must fail closed")
	}
	if !strings.Contains(err.Error(), "ambiguous") || !strings.Contains(err.Error(), "name") {
		t.Fatalf("error must name the conflicting json field: %v", err)
	}
}

func TestUnsupportedEmbedFailsClosed(t *testing.T) {
	cases := map[string]string{
		"named string": `package api

type Status string

type Root struct {
	Status
}
`,
		"interface": `package api

type Reader interface {
	Read() string
}

type Root struct {
	Reader
}
`,
	}
	for name, contract := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := generateFixture(t, defaultFiles(contract, "Root"), "capability/demo/api", "capability/demo/surface/http")
			if err == nil {
				t.Fatal("non-struct embed must fail closed")
			}
			if !strings.Contains(err.Error(), "is not a struct") {
				t.Fatalf("error must describe the non-struct embed: %v", err)
			}
		})
	}
}

func TestNamedBasicTypes(t *testing.T) {
	contract := `package api

import "demo/foundation/demo/kind"

type Status string
type Flag bool
type Count int

type Root struct {
	Status Status ` + "`json:\"status\"`" + `
	Flag   Flag   ` + "`json:\"flag\"`" + `
	Count  Count  ` + "`json:\"count\"`" + `
	Cross  kind.Kind ` + "`json:\"cross\"`" + `
}
`
	files := defaultFiles(contract, "Root")
	files["foundation/demo/kind/kind.go"] = "package kind\n\ntype Kind string\n"
	got, err := generateFixture(t, files, "capability/demo/api", "capability/demo/surface/http")
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	artifact := string(got)
	for _, want := range []string{
		"  status: string",
		"  flag: boolean",
		"  count: number",
		"  cross: string",
	} {
		if !strings.Contains(artifact, want) {
			t.Fatalf("artifact missing %q:\n%s", want, artifact)
		}
	}
	for _, forbidden := range []string{"export interface Status", "export interface Flag", "export interface Count", "export interface Kind"} {
		if strings.Contains(artifact, forbidden) {
			t.Fatalf("named basic type must not produce an interface %q:\n%s", forbidden, artifact)
		}
	}
}

func TestUnsupportedBasicUnderlyingFailsClosed(t *testing.T) {
	contract := `package api

type Bytes []byte

type Root struct {
	Value Bytes ` + "`json:\"value\"`" + `
}
`
	_, err := generateFixture(t, defaultFiles(contract, "Root"), "capability/demo/api", "capability/demo/surface/http")
	if err == nil {
		t.Fatal("unsupported basic underlying must fail closed")
	}
}

func TestRegressionMissingTagFailsClosed(t *testing.T) {
	// A tagged struct carrying one untagged exported field must fail closed; a
	// struct whose exported fields are all untagged is an internal seam and is
	// excluded silently (see TestSeamStructExcluded).
	contract := `package api

	type Tagged struct {
		Name   string ` + "`json:\"name\"`" + `
		Hidden string
	}

	type Root struct {
		Inner Tagged ` + "`json:\"inner\"`" + `
	}
`
	_, err := generateFixture(t, defaultFiles(contract, "Root"), "capability/demo/api", "capability/demo/surface/http")
	if err == nil {
		t.Fatal("missing json tag must fail closed")
	}
}

func TestRegressionSkippedFieldAndPointerTiers(t *testing.T) {
	contract := `package api

type Root struct {
	Hidden string ` + "`json:\"-\"`" + `
	Opt    *string ` + "`json:\"opt,omitempty\"`" + `
	Null   *string ` + "`json:\"null\"`" + `
	Plain  string  ` + "`json:\"plain\"`" + `
}
`
	got, err := generateFixture(t, defaultFiles(contract, "Root"), "capability/demo/api", "capability/demo/surface/http")
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	artifact := string(got)
	for _, want := range []string{
		"  opt?: string",
		"  null: string | null",
		"  plain: string",
	} {
		if !strings.Contains(artifact, want) {
			t.Fatalf("artifact missing %q:\n%s", want, artifact)
		}
	}
	if strings.Contains(artifact, "hidden") {
		t.Fatalf("json:\"-\" field must be skipped:\n%s", artifact)
	}
}

func TestRegressionMapAndRawMessage(t *testing.T) {
	contract := `package api

import "encoding/json"

type Root struct {
	Counters map[string]int64 ` + "`json:\"counters\"`" + `
	Raw      json.RawMessage ` + "`json:\"raw\"`" + `
}
`
	got, err := generateFixture(t, defaultFiles(contract, "Root"), "capability/demo/api", "capability/demo/surface/http")
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	artifact := string(got)
	for _, want := range []string{
		"  counters: Record<string, number>",
		"  raw: unknown",
	} {
		if !strings.Contains(artifact, want) {
			t.Fatalf("artifact missing %q:\n%s", want, artifact)
		}
	}
}

func TestRegressionAliasFollow(t *testing.T) {
	contract := `package api

import "demo/foundation/demo/auditmodel"

type EntryAlias = auditmodel.Entry

type Root struct {
	Entry EntryAlias ` + "`json:\"entry\"`" + `
}
`
	files := defaultFiles(contract, "Root")
	files["foundation/demo/auditmodel/auditmodel.go"] = `package auditmodel

type Entry struct {
	ID string ` + "`json:\"id\"`" + `
}
`
	got, err := generateFixture(t, files, "capability/demo/api", "capability/demo/surface/http")
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	artifact := string(got)
	if !strings.Contains(artifact, "  entry: EntryAlias") {
		t.Fatalf("artifact missing alias-kept field:\n%s", artifact)
	}
	if !strings.Contains(artifact, "export interface EntryAlias {") {
		t.Fatalf("alias interface must keep the api-side alias name:\n%s", artifact)
	}
}

// TestAliasToOtherDomainAPIStructFollowsTarget pins the X13 alias shape: an api
// package aliases a big struct declared in ANOTHER domain's api/ package
// (`type SharedAlias = otherapi.BigStruct`). The artifact must materialize the
// alias name with the target's fields, never emit the target's own name, and
// keep an alias to a zero-tag seam struct out of the artifact entirely.
func TestAliasToOtherDomainAPIStructFollowsTarget(t *testing.T) {
	files := map[string]string{
		"go.mod": testGoMod,
		"capability/other/api/contract.go": `package api

type BigStruct struct {
	ID       string ` + "`json:\"id\"`" + `
	Title    string ` + "`json:\"title\"`" + `
	Amount   int64  ` + "`json:\"amount\"`" + `
	Status   string ` + "`json:\"status\"`" + `
	Owner    string ` + "`json:\"owner\"`" + `
	Revision int64  ` + "`json:\"revision\"`" + `
}

// SeamEntry has no json tags: an internal seam type, not a wire DTO.
type SeamEntry struct {
	OrderID string
	Amount  int64
}
`,
		"capability/demo/api/contract.go": `package api

import otherapi "demo/capability/other/api"

type SharedAlias = otherapi.BigStruct

type SeamAlias = otherapi.SeamEntry

type Root struct {
	Shared SharedAlias ` + "`json:\"shared\"`" + `
}
`,
		"capability/demo/surface/http/handler.go": handlerFile("Root", "SeamAlias"),
	}
	got, err := generateFixture(t, files, "capability/demo/api", "capability/demo/surface/http")
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	artifact := string(got)
	for _, want := range []string{
		"export interface SharedAlias {",
		"  id: string",
		"  title: string",
		"  amount: number",
		"  status: string",
		"  owner: string",
		"  revision: number",
		"  shared: SharedAlias",
	} {
		if !strings.Contains(artifact, want) {
			t.Fatalf("artifact missing %q:\n%s", want, artifact)
		}
	}
	for _, forbidden := range []string{
		"export interface BigStruct {",
		"SeamAlias",
		"SeamEntry",
	} {
		if strings.Contains(artifact, forbidden) {
			t.Fatalf("artifact must not contain %q:\n%s", forbidden, artifact)
		}
	}
}

func TestInterfaceFollowThrough(t *testing.T) {
	contract := `package api

import "context"
import "time"

type Runtime struct {
	LastGCAt *time.Time ` + "`json:\"last_gc_at,omitempty\"`" + `
}

type Snapshot struct {
	Process ProcessSnapshot ` + "`json:\"process\"`" + `
}

type ProcessSnapshot struct {
	Runtime Runtime ` + "`json:\"runtime\"`" + `
}

type Reader interface {
	Snapshot(ctx context.Context) (Snapshot, error)
	Process() ProcessSnapshot
}

type Advanced interface {
	Reader
}
`
	// The surface only references the Advanced interface; no direct api.Snapshot
	// selector appears in the handler.
	handler := `package http

import (
	"demo/capability/demo/api"
)

type Ports struct {
	Reader api.Advanced
}
`
	files := map[string]string{
		"go.mod":                          testGoMod,
		"capability/demo/api/contract.go": contract,
		"capability/demo/surface/http/handler.go": handler,
	}
	got, err := generateFixture(t, files, "capability/demo/api", "capability/demo/surface/http")
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	artifact := string(got)
	for _, want := range []string{
		"export interface Snapshot {",
		"  process: ProcessSnapshot",
		"export interface ProcessSnapshot {",
		"  runtime: Runtime",
		"export interface Runtime {",
	} {
		if !strings.Contains(artifact, want) {
			t.Fatalf("artifact missing interface-followed root %q:\n%s", want, artifact)
		}
	}
	for _, forbidden := range []string{"export interface Reader", "export interface Advanced"} {
		if strings.Contains(artifact, forbidden) {
			t.Fatalf("interface itself must not be emitted:\n%s", artifact)
		}
	}
}

func TestInterfaceUnsupportedSignatureFailsClosed(t *testing.T) {
	contract := `package api

type Reader interface {
	Feed(chan int)
}

type Root struct {
	Name string ` + "`json:\"name\"`" + `
}
`
	files := defaultFiles(contract, "Root")
	files["capability/demo/surface/http/handler.go"] = handlerFile("Reader", "Root")
	_, err := generateFixture(t, files, "capability/demo/api", "capability/demo/surface/http")
	if err == nil {
		t.Fatal("unsupported interface signature must fail closed")
	}
	if !strings.Contains(err.Error(), "unsupported interface signature type") {
		t.Fatalf("error must describe the unsupported signature: %v", err)
	}
}

func TestArtifactDeterministicAndFormatted(t *testing.T) {
	contract := `package api

type Nested struct {
	Value string ` + "`json:\"value\"`" + `
}

type Root struct {
	Base Nested ` + "`json:\"base\"`" + `
	Tags []string ` + "`json:\"tags\"`" + `
}
`
	files := defaultFiles(contract, "Root")
	first, err := generateFixture(t, files, "capability/demo/api", "capability/demo/surface/http")
	if err != nil {
		t.Fatalf("generate first: %v", err)
	}
	second, err := generateFixture(t, files, "capability/demo/api", "capability/demo/surface/http")
	if err != nil {
		t.Fatalf("generate second: %v", err)
	}
	if !bytes.Equal(first, second) {
		t.Fatalf("two runs differ:\nfirst:\n%s\nsecond:\n%s", first, second)
	}

	artifact := string(first)
	if !strings.HasPrefix(artifact, "// Code generated by tsdeclgen; DO NOT EDIT.\n") {
		t.Fatalf("missing generated header:\n%s", artifact)
	}
	body := strings.TrimPrefix(artifact, "// Code generated by tsdeclgen; DO NOT EDIT.\n")
	for _, line := range strings.Split(body, "\n") {
		if strings.Contains(line, ";") {
			t.Fatalf("artifact must not use semicolons:\n%s", artifact)
		}
	}
	if !strings.HasSuffix(artifact, "\n") || strings.HasSuffix(artifact, "\n\n") {
		t.Fatalf("artifact must end with a single newline:\n%q", artifact)
	}
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, "  ") && !strings.HasPrefix(line, "    ") {
			continue
		}
		if strings.TrimSpace(line) != "" && !strings.HasPrefix(line, "export ") && line != "}" {
			t.Fatalf("unexpected indentation on line %q:\n%s", line, artifact)
		}
	}
}

func TestSeamStructExcluded(t *testing.T) {
	contract := `package api

import "context"

type SeamRef struct {
	ResourceID string
	Kind       string
}

type Reader interface {
	Resolve(ctx context.Context) (SeamRef, error)
}

type Root struct {
	Name string ` + "`json:\"name\"`" + `
}
`
	files := defaultFiles(contract, "Root")
	files["capability/demo/surface/http/handler.go"] = handlerFile("Root", "Reader")
	got, err := generateFixture(t, files, "capability/demo/api", "capability/demo/surface/http")
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	artifact := string(got)
	if !strings.Contains(artifact, "  name: string") {
		t.Fatalf("wire root missing:\n%s", artifact)
	}
	for _, forbidden := range []string{"SeamRef", "ResourceID", "Kind"} {
		if strings.Contains(artifact, forbidden) {
			t.Fatalf("internal seam must not appear in artifact %q:\n%s", forbidden, artifact)
		}
	}
}

// TestSeamStructFieldReferenceFailsClosed pins the H-FOLLOW-20 rule: a wire
// DTO field whose type resolves to an internal seam struct (excluded from the
// artifact) is refused instead of leaving a dangling TS reference behind.
func TestSeamStructFieldReferenceFailsClosed(t *testing.T) {
	contract := `package api

type Expiry struct {
	Seconds int64
	Reason  string
}

type Root struct {
	Name   string  ` + "`json:\"name\"`" + `
	Expiry *Expiry ` + "`json:\"expiry,omitempty\"`" + `
}
`
	_, err := generateFixture(t, defaultFiles(contract, "Root"), "capability/demo/api", "capability/demo/surface/http")
	if err == nil {
		t.Fatalf("expected a wire DTO field referencing a seam struct to fail closed")
	}
	if !strings.Contains(err.Error(), "internal seam struct") || !strings.Contains(err.Error(), "Expiry") {
		t.Fatalf("unexpected error: %v", err)
	}
}

// TestSeamStructAliasFieldReferenceFailsClosed covers the alias hop: the field
// keeps the alias name while the concrete target is a seam struct.
func TestSeamStructAliasFieldReferenceFailsClosed(t *testing.T) {
	contract := `package api

type Expiry struct {
	Seconds int64
	Reason  string
}

type ApprovalExpiry = Expiry

type Root struct {
	Name   string         ` + "`json:\"name\"`" + `
	Expiry ApprovalExpiry ` + "`json:\"expiry\"`" + `
}
`
	_, err := generateFixture(t, defaultFiles(contract, "Root"), "capability/demo/api", "capability/demo/surface/http")
	if err == nil {
		t.Fatalf("expected a wire DTO field referencing a seam struct through an alias to fail closed")
	}
	if !strings.Contains(err.Error(), "internal seam struct") || !strings.Contains(err.Error(), "ApprovalExpiry") {
		t.Fatalf("unexpected error: %v", err)
	}
}

// TestMarkedSeamStructExcluded pins the declared seam marker: a tagged struct
// whose doc comment carries the seam: marker is an internal seam even though it
// carries json tags, so it is skipped as a root instead of materialized.
func TestMarkedSeamStructExcluded(t *testing.T) {
	contract := `package api

// seam: demo / 标记 seam 接线视图，不出 wire
type MarkedSeam struct {
	Secret string ` + "`json:\"secret\"`" + `
}

type Root struct {
	Name string ` + "`json:\"name\"`" + `
}
`
	files := defaultFiles(contract, "Root")
	files["capability/demo/surface/http/handler.go"] = handlerFile("Root", "MarkedSeam")
	got, err := generateFixture(t, files, "capability/demo/api", "capability/demo/surface/http")
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	artifact := string(got)
	if !strings.Contains(artifact, "  name: string") {
		t.Fatalf("wire root missing:\n%s", artifact)
	}
	for _, forbidden := range []string{"MarkedSeam", "secret"} {
		if strings.Contains(artifact, forbidden) {
			t.Fatalf("marked seam must not appear in artifact %q:\n%s", forbidden, artifact)
		}
	}
}

// TestMarkedSeamStructFieldReferenceFailsClosed pins that a wire DTO field
// pointing at a marker-declared seam struct is refused, like a shape seam.
func TestMarkedSeamStructFieldReferenceFailsClosed(t *testing.T) {
	contract := `package api

// seam: demo / 标记 seam，不出 wire
type MarkedSeam struct {
	Secret string ` + "`json:\"secret\"`" + `
}

type Root struct {
	Name string       ` + "`json:\"name\"`" + `
	Seam *MarkedSeam ` + "`json:\"seam,omitempty\"`" + `
}
`
	_, err := generateFixture(t, defaultFiles(contract, "Root"), "capability/demo/api", "capability/demo/surface/http")
	if err == nil {
		t.Fatalf("expected a marked seam field reference to fail closed")
	}
	if !strings.Contains(err.Error(), "internal seam struct") || !strings.Contains(err.Error(), "MarkedSeam") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestEnumUnionAndConstArray(t *testing.T) {
	contract := `package api

// tsdeclgen:enum render a TS literal union and const array.
type CallLogOperation string

const (
	OperationCreate CallLogOperation = "create"
	OperationPoll   CallLogOperation = "poll"
	OperationAgent  CallLogOperation = "agent"
	OperationText   CallLogOperation = "text"
)

type Root struct {
	Operation CallLogOperation ` + "`json:\"operation\"`" + `
}
`
	got, err := generateFixture(t, defaultFiles(contract, "Root"), "capability/demo/api", "capability/demo/surface/http")
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	artifact := string(got)
	for _, want := range []string{
		"  operation: CallLogOperation",
		"export type CallLogOperation = 'create' | 'poll' | 'agent' | 'text'",
		"export const CALL_LOG_OPERATIONS = ['create', 'poll', 'agent', 'text'] as const",
	} {
		if !strings.Contains(artifact, want) {
			t.Fatalf("artifact missing %q:\n%s", want, artifact)
		}
	}
}

// TestEnumUnreferencedStillEmitted pins the gated-enum root rule: a //
// tsdeclgen:enum named string type is materialized as a TS literal union plus
// const array even when no tagged wire struct or surface handler references it
// (interface signature / constant reference vocabulary), and it appears only
// once.
func TestEnumUnreferencedStillEmitted(t *testing.T) {
	contract := `package api

// tsdeclgen:enum render a TS literal union and const array.
type ResultKind string

const (
	ResultKindMatched      ResultKind = "matched"
	ResultKindMissingOrder ResultKind = "missing_order"
)

type Root struct {
	Name string ` + "`json:\"name\"`" + `
}
`
	got, err := generateFixture(t, defaultFiles(contract, "Root"), "capability/demo/api", "capability/demo/surface/http")
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	artifact := string(got)
	for _, want := range []string{
		"export interface Root {",
		"export type ResultKind = 'matched' | 'missing_order'",
		"export const RESULT_KIND_OPERATIONS = ['matched', 'missing_order'] as const",
	} {
		if !strings.Contains(artifact, want) {
			t.Fatalf("artifact missing %q:\n%s", want, artifact)
		}
	}
	if strings.Count(artifact, "export type ResultKind =") != 1 {
		t.Fatalf("unreferenced gated enum must be emitted once:\n%s", artifact)
	}
}

// TestEnumReferencedAndAutoAddedDeduped pins that a gated enum already reached
// through a tagged wire struct is not duplicated when also collected as a root.
func TestEnumReferencedAndAutoAddedDeduped(t *testing.T) {
	contract := `package api

// tsdeclgen:enum render a TS literal union and const array.
type CallLogOperation string

const (
	OperationCreate CallLogOperation = "create"
	OperationPoll   CallLogOperation = "poll"
)

type Root struct {
	Operation CallLogOperation ` + "`json:\"operation\"`" + `
}
`
	got, err := generateFixture(t, defaultFiles(contract, "Root"), "capability/demo/api", "capability/demo/surface/http")
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	artifact := string(got)
	if strings.Count(artifact, "export type CallLogOperation =") != 1 {
		t.Fatalf("gated enum must not be duplicated:\n%s", artifact)
	}
	if strings.Count(artifact, "export const CALL_LOG_OPERATIONS") != 1 {
		t.Fatalf("gated enum const array must not be duplicated:\n%s", artifact)
	}
}

// TestUnreferencedUndirectedTypeSkipped keeps the legacy rule: a defined string
// type without the tsdeclgen:enum directive is never added as a root, even when
// it carries constants and the surface references only the wire struct.
func TestUnreferencedUndirectedTypeSkipped(t *testing.T) {
	contract := `package api

type Status string

const StatusHealthy Status = "healthy"

type Root struct {
	Name string ` + "`json:\"name\"`" + `
}
`
	got, err := generateFixture(t, defaultFiles(contract, "Root"), "capability/demo/api", "capability/demo/surface/http")
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	artifact := string(got)
	for _, forbidden := range []string{"export type Status =", "STATUS_OPERATIONS"} {
		if strings.Contains(artifact, forbidden) {
			t.Fatalf("artifact must not render undirected type %q:\n%s", forbidden, artifact)
		}
	}
}

// TestEnumDirectiveRequired keeps the legacy byte-stable mapping: a defined
// string type with a const block but no tsdeclgen:enum directive still renders
// as the plain string scalar, so pre-existing artifacts are unchanged.
func TestEnumDirectiveRequired(t *testing.T) {
	contract := `package api

type Status string

const (
	StatusHealthy Status = "healthy"
	StatusDegraded Status = "degraded"
)

type Root struct {
	Status Status ` + "`json:\"status\"`" + `
}
`
	got, err := generateFixture(t, defaultFiles(contract, "Root"), "capability/demo/api", "capability/demo/surface/http")
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	artifact := string(got)
	for _, want := range []string{
		"  status: string",
	} {
		if !strings.Contains(artifact, want) {
			t.Fatalf("artifact missing %q:\n%s", want, artifact)
		}
	}
	for _, forbidden := range []string{
		"export type Status =",
		"STATUS_OPERATIONS",
	} {
		if strings.Contains(artifact, forbidden) {
			t.Fatalf("artifact must not render enum for undirected type %q:\n%s", forbidden, artifact)
		}
	}
}
