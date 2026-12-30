// Package api_test holds the logicalmodel capability contract declaration
// stale check. The generated web/src/capabilities/logicalmodel/generated/contracts.ts
// is a pure artifact of the backend api/ struct declarations; this test rebuilds
// it and compares byte-for-byte. Changing a wire DTO without regenerating the
// artifact is red.
package api_test

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"bashart/backend/scripts/tsdeclgen"
)

// logicalmodelContractsEnv switches the test from byte comparison to write-back:
// UPDATE_LOGICALMODEL_CONTRACTS=1 go test ./capability/logicalmodel/api -run ^TestLogicalmodelContractsArtifactCurrent$
const logicalmodelContractsEnv = "UPDATE_LOGICALMODEL_CONTRACTS"

// logicalmodelConfig resolves the logicalmodel capability layout for the generator.
func logicalmodelConfig(t *testing.T) tsdeclgen.Config {
	t.Helper()
	return tsdeclgen.Config{
		ModuleRoot: moduleRootOfThisTest(t),
		APIPkg:     "capability/logicalmodel/api",
		SurfaceDir: "capability/logicalmodel/surface/http",
		OutputFile: "../web/src/capabilities/logicalmodel/generated/contracts.ts",
	}
}

// TestLogicalmodelContractsArtifactCurrent rebuilds the logicalmodel TS
// contracts artifact from the api/ structs and compares it with the committed
// artifact. The shared core keeps the generation rules; this test only resolves
// the module layout, reads the environment, writes the artifact or reports the
// first differing line.
func TestLogicalmodelContractsArtifactCurrent(t *testing.T) {
	cfg := logicalmodelConfig(t)

	want, err := tsdeclgen.Generate(cfg)
	if err != nil {
		t.Fatalf("generate logicalmodel contracts: %v", err)
	}
	path := tsdeclgen.ArtifactPath(cfg)

	if os.Getenv(logicalmodelContractsEnv) == "1" {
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
		t.Fatalf("read contracts artifact (run %s=1 go test ./capability/logicalmodel/api -run ^TestLogicalmodelContractsArtifactCurrent$): %v", logicalmodelContractsEnv, err)
	}
	if bytes.Equal(got, want) {
		return
	}
	t.Fatalf("logicalmodel contracts artifact stale: %s; run %s=1 go test ./capability/logicalmodel/api -run ^TestLogicalmodelContractsArtifactCurrent$",
		tsdeclgen.DiffSummary(got, want), logicalmodelContractsEnv)
}

// TestLogicalmodelContractsMappingShapes pins the generator's closure and field
// mapping on the logicalmodel shapes: the intent input counts are integer
// records, the default seam row stays internal while its wire projections ride
// out, the shared status receipt and public detail DTO render their bare fields,
// and the request/response wrappers carry their snake_case fields. The internal
// seam ModelDefault, the GroupPolicy projection and the Store/Rule ports must
// not appear in the artifact.
func TestLogicalmodelContractsMappingShapes(t *testing.T) {
	cfg := logicalmodelConfig(t)
	artifact, err := tsdeclgen.Generate(cfg)
	if err != nil {
		t.Fatalf("generate logicalmodel contracts: %v", err)
	}
	got := string(artifact)

	for _, present := range []string{
		// Simulation intent: integer reference counts.
		"input?: Record<string, number>",
		// Wire projections of the internal default seam row.
		"model_id: string",
		"scope: string",
		"scope_id: string",
		"capability: string",
		"revision: number",
		"found: boolean",
		"revision?: number",
		// Shared write receipt.
		"status: string",
		// Public detail: model + optional revision + routes, no price SKU list.
		"model: LogicalModel",
		"revision?: Revision",
		"routes?: Route[]",
		// Publish revision body: raw JSON objects.
		"capability_spec: unknown",
		"default_options: unknown",
		// Channel grant wrappers.
		"channel_ids: string[]",
		// User write body drops the scope field.
		"expected_revision: number",
	} {
		if !strings.Contains(got, present) {
			t.Fatalf("artifact is missing %s:\n%s", present, got)
		}
	}
	for _, forbidden := range []string{
		"export interface ModelDefault {",
		"export interface GroupPolicy {",
		"export interface GroupRules {",
		"export interface Store {",
		"export interface DefaultStore {",
	} {
		if strings.Contains(got, forbidden) {
			t.Fatalf("artifact must not expose %s:\n%s", forbidden, got)
		}
	}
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
