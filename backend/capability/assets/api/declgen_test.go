// Package api_test holds the assets capability contract declaration stale
// check. The generated web/src/capabilities/assets/generated/contracts.ts is a
// pure artifact of the backend api/ declarations; this test rebuilds it and
// compares byte-for-byte. Changing a closed vocabulary or wire shape without
// regenerating the artifact is red.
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

// assetsContractsEnv switches the test from byte comparison to write-back:
// UPDATE_ASSETS_CONTRACTS=1 go test ./capability/assets/api -run ^TestAssetsContractsArtifactCurrent$
const assetsContractsEnv = "UPDATE_ASSETS_CONTRACTS"

// assetsConfig resolves the assets capability layout for the generator.
func assetsConfig(t *testing.T) tsdeclgen.Config {
	t.Helper()
	return tsdeclgen.Config{
		ModuleRoot: moduleRootOfThisTest(t),
		APIPkg:     "capability/assets/api",
		SurfaceDir: "capability/assets/surface/http",
		OutputFile: "../web/src/capabilities/assets/generated/contracts.ts",
	}
}

// TestAssetsContractsArtifactCurrent rebuilds the assets TS contracts artifact
// from the api declarations and compares it with the committed artifact. The
// shared core keeps the generation rules; this test only resolves the module
// layout, reads the environment, writes the artifact or reports the first
// differing line.
func TestAssetsContractsArtifactCurrent(t *testing.T) {
	cfg := assetsConfig(t)

	want, err := tsdeclgen.Generate(cfg)
	if err != nil {
		t.Fatalf("generate assets contracts: %v", err)
	}
	path := tsdeclgen.ArtifactPath(cfg)

	if os.Getenv(assetsContractsEnv) == "1" {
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
		t.Fatalf("read contracts artifact (run %s=1 go test ./capability/assets/api -run ^TestAssetsContractsArtifactCurrent$): %v", assetsContractsEnv, err)
	}
	if bytes.Equal(got, want) {
		return
	}
	t.Fatalf("assets contracts artifact stale: %s; run %s=1 go test ./capability/assets/api -run ^TestAssetsContractsArtifactCurrent$",
		tsdeclgen.DiffSummary(got, want), assetsContractsEnv)
}

// TestAssetsContractsMappingShapes pins the generated surface: only the tagged
// HTTP wire DTOs reach the artifact. The untagged internal command, port seam
// and persisted-row structs stay seam projections and must not be materialized.
func TestAssetsContractsMappingShapes(t *testing.T) {
	cfg := assetsConfig(t)
	artifact, err := tsdeclgen.Generate(cfg)
	if err != nil {
		t.Fatalf("generate assets contracts: %v", err)
	}
	got := string(artifact)

	for _, present := range []string{
		"export interface Resource {",
		"export interface QuotaStatus {",
		"export interface Reservation {",
		"export interface ResolvedURL {",
		"export interface ResourceScope {",
		"export interface ResourceOutcome {",
		"export interface DeleteResult {",
		"export interface TrashResult {",
		"export interface RestoreResult {",
		"export interface ResourceReference {",
		"export interface AssetFolderFilter {",
		"export interface AssetFolderPage {",
		"export interface Asset {",
		"export interface AssetVersion {",
		"export interface AssetRepresentation {",
		"export interface AssetFolder {",
		"export interface ProbeInfo {",
		"export interface StorageProbeResult {",
		"export interface AdminResourceFilter {",
		"export interface AdminResourceItem {",
		"export interface AdminResourcePage {",
		"export interface AdminStorageStats {",
		"export interface AdminResourceStat {",
		"export interface OffloadSummary {",
		"export interface DeletionSummary {",
		"export interface JobFilter {",
		"export interface OffloadJob {",
		"export interface OffloadJobPage {",
		"export interface DeletionJob {",
		"export interface DeletionJobPage {",
		"export interface UserOSSConfig {",
		"export interface UserOSSVersionMeta {",
		"export interface UserOSSSettingsView {",
		"export interface SaveUserOSSRequest {",
		"export interface UserOSSTestResult {",
		"export interface MigrationJob {",
		"export interface MigrationFilter {",
		"export interface MigrationPage {",
		"export interface AssetsPolicy {",
	} {
		if !strings.Contains(got, present) {
			t.Fatalf("artifact is missing %s:\n%s", present, got)
		}
	}
	for _, forbidden := range []string{
		"export interface UploadRequest {",
		"export interface ChunkRequest {",
		"export interface ChunkState {",
		"export interface UploadReserveRequest {",
		"export interface StorageLocation {",
		"export interface UpsertLocationRequest {",
		"export interface SalvageRequest {",
		"export interface SalvageResult {",
		"export interface UserOSSSetting {",
		"export interface AdminUserStorageUsage {",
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
