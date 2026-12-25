// Package api_test holds the audit capability contract declaration stale
// check. The generated web/src/capabilities/audit/generated/contracts.ts is a
// pure artifact of the backend api/ struct declarations; this test rebuilds it
// and compares byte-for-byte. Changing a wire DTO without regenerating the
// artifact is red.
package api_test

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"bashart/backend/scripts/tsdeclgen"
)

// auditContractsEnv switches the test from byte comparison to write-back:
// UPDATE_AUDIT_CONTRACTS=1 go test ./capability/audit/api -run ^TestAuditContractsArtifactCurrent$
const auditContractsEnv = "UPDATE_AUDIT_CONTRACTS"

// TestAuditContractsArtifactCurrent rebuilds the audit TS contracts artifact
// from the api/ structs and compares it with the committed artifact. The
// shared core keeps the generation rules; this test only resolves the module
// layout, reads the environment, writes the artifact or reports the first
// differing line.
func TestAuditContractsArtifactCurrent(t *testing.T) {
	cfg := tsdeclgen.Config{
		ModuleRoot: moduleRootOfThisTest(t),
		APIPkg:     "capability/audit/api",
		SurfaceDir: "capability/audit/surface/http",
		OutputFile: "../web/src/capabilities/audit/generated/contracts.ts",
	}

	want, err := tsdeclgen.Generate(cfg)
	if err != nil {
		t.Fatalf("generate audit contracts: %v", err)
	}
	path := tsdeclgen.ArtifactPath(cfg)

	if os.Getenv(auditContractsEnv) == "1" {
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
		t.Fatalf("read contracts artifact (run %s=1 go test ./capability/audit/api -run ^TestAuditContractsArtifactCurrent$): %v", auditContractsEnv, err)
	}
	if bytes.Equal(got, want) {
		return
	}
	t.Fatalf("audit contracts artifact stale: %s; run %s=1 go test ./capability/audit/api -run ^TestAuditContractsArtifactCurrent$",
		tsdeclgen.DiffSummary(got, want), auditContractsEnv)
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
