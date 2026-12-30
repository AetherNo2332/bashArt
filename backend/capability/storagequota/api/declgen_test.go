// Package api_test holds the storagequota capability contract declaration
// stale check. The generated web/src/capabilities/storage-quota/generated/contracts.ts
// is a pure artifact of the backend api/ declarations; this test rebuilds it
// and compares it byte-for-byte. Changing a closed vocabulary or wire shape
// without regenerating the artifact is red.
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

// storagequotaContractsEnv switches the test from byte comparison to write-back:
// UPDATE_STORAGEQUOTA_CONTRACTS=1 go test ./capability/storagequota/api -run ^TestStorageQuotaContractsArtifactCurrent$
const storagequotaContractsEnv = "UPDATE_STORAGEQUOTA_CONTRACTS"

// storagequotaConfig resolves the storagequota capability layout for the generator.
func storagequotaConfig(t *testing.T) tsdeclgen.Config {
	t.Helper()
	return tsdeclgen.Config{
		ModuleRoot: moduleRootOfThisTest(t),
		APIPkg:     "capability/storagequota/api",
		SurfaceDir: "capability/storagequota/surface/http",
		OutputFile: "../web/src/capabilities/storage-quota/generated/contracts.ts",
	}
}

// TestStorageQuotaContractsArtifactCurrent rebuilds the storagequota TS contracts
// artifact from the api declarations and compares it with the committed artifact.
// The shared core keeps the generation rules; this test only resolves the module
// layout, reads the environment, writes the artifact or reports the first
// differing line.
func TestStorageQuotaContractsArtifactCurrent(t *testing.T) {
	cfg := storagequotaConfig(t)

	want, err := tsdeclgen.Generate(cfg)
	if err != nil {
		t.Fatalf("generate storagequota contracts: %v", err)
	}
	path := tsdeclgen.ArtifactPath(cfg)

	if os.Getenv(storagequotaContractsEnv) == "1" {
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
		t.Fatalf("read contracts artifact (run %s=1 go test ./capability/storagequota/api -run ^TestStorageQuotaContractsArtifactCurrent$): %v", storagequotaContractsEnv, err)
	}
	if bytes.Equal(got, want) {
		return
	}
	t.Fatalf("storagequota contracts artifact stale: %s; run %s=1 go test ./capability/storagequota/api -run ^TestStorageQuotaContractsArtifactCurrent$",
		tsdeclgen.DiffSummary(got, want), storagequotaContractsEnv)
}

// TestStorageQuotaContractsMappingShapes pins the generated surface: only the tagged
// HTTP wire DTOs reach the artifact. The untagged internal command, port seam and
// persisted-row structs stay seam projections and must not be materialized.
func TestStorageQuotaContractsMappingShapes(t *testing.T) {
	cfg := storagequotaConfig(t)
	artifact, err := tsdeclgen.Generate(cfg)
	if err != nil {
		t.Fatalf("generate storagequota contracts: %v", err)
	}
	got := string(artifact)

	for _, present := range []string{
		"export interface StorageGrant {",
		"export interface QuotaStatus {",
		"export interface AdminStorageOverview {",
		"export interface PlanCapacity {",
		"export interface UserCapacityOverride {",
		"export interface StorageQuotaPolicy {",
	} {
		if !strings.Contains(got, present) {
			t.Fatalf("artifact is missing %s:\n%s", present, got)
		}
	}
	for _, forbidden := range []string{
		"export interface IssueGrantRequest {",
		"export interface Reservation {",
		"export interface UploadReserveRequest {",
		"export interface Deps {",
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
