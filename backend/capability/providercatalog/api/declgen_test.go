// Package api_test holds the providercatalog capability contract declaration
// stale check. The generated web/src/capabilities/providercatalog/generated/contracts.ts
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

// providercatalogContractsEnv switches the test from byte comparison to write-back:
// UPDATE_PROVIDERCATALOG_CONTRACTS=1 go test ./capability/providercatalog/api -run ^TestProviderCatalogContractsArtifactCurrent$
const providercatalogContractsEnv = "UPDATE_PROVIDERCATALOG_CONTRACTS"

// providercatalogConfig resolves the providercatalog capability layout for the generator.
func providercatalogConfig(t *testing.T) tsdeclgen.Config {
	t.Helper()
	return tsdeclgen.Config{
		ModuleRoot: moduleRootOfThisTest(t),
		APIPkg:     "capability/providercatalog/api",
		SurfaceDir: "capability/providercatalog/surface/http",
		OutputFile: "../web/src/capabilities/providercatalog/generated/contracts.ts",
	}
}

// TestProviderCatalogContractsArtifactCurrent rebuilds the providercatalog TS
// contracts artifact from the api/ structs and compares it with the committed
// artifact. The shared core keeps the generation rules; this test only resolves
// the module layout, reads the environment, writes the artifact or reports the
// first differing line.
func TestProviderCatalogContractsArtifactCurrent(t *testing.T) {
	cfg := providercatalogConfig(t)

	want, err := tsdeclgen.Generate(cfg)
	if err != nil {
		t.Fatalf("generate providercatalog contracts: %v", err)
	}
	path := tsdeclgen.ArtifactPath(cfg)

	if os.Getenv(providercatalogContractsEnv) == "1" {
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
		t.Fatalf("read contracts artifact (run %s=1 go test ./capability/providercatalog/api -run ^TestProviderCatalogContractsArtifactCurrent$): %v", providercatalogContractsEnv, err)
	}
	if bytes.Equal(got, want) {
		return
	}
	t.Fatalf("providercatalog contracts artifact stale: %s; run %s=1 go test ./capability/providercatalog/api -run ^TestProviderCatalogContractsArtifactCurrent$",
		tsdeclgen.DiffSummary(got, want), providercatalogContractsEnv)
}

// TestProviderCatalogContractsMappingShapes pins the generated wire shapes for
// the providercatalog contract: the shared selector alias is followed into
// foundation/pricing with raw-JSON attributes mapped to Record<string, unknown>,
// non-omitempty pointers stay nullable, and request/response DTOs carry their
// snake_case fields.
func TestProviderCatalogContractsMappingShapes(t *testing.T) {
	cfg := providercatalogConfig(t)
	artifact, err := tsdeclgen.Generate(cfg)
	if err != nil {
		t.Fatalf("generate providercatalog contracts: %v", err)
	}
	got := string(artifact)

	for _, present := range []string{
		"export interface PriceTierSelector {",
		"resolution?: string",
		"video_seconds?: number",
		"provider_model_key?: string",
		"billing_mode?: string",
		"reference_video?: boolean",
		"reference_seconds?: number",
		"attributes?: Record<string, unknown>",
		"selector: PriceTierSelector",
		"cost_cache_write_microcredits: number",
		"markup_percent: number | null",
		"export interface VerifyRequest {",
		"api_key: string",
		"export interface InstallRequest {",
		"export interface InstallResult {",
	} {
		if !strings.Contains(got, present) {
			t.Fatalf("artifact is missing %s:\n%s", present, got)
		}
	}
	for _, forbidden := range []string{
		"any",
		"selector: Record<string, unknown>",
		"export interface CatalogSnapshot",
		"export interface CostMicrocredits",
		"export interface CatalogRequest",
		"export interface CatalogResponse",
		"export interface ChannelPriceTier",
		"export interface ChannelInstallModel",
		"export interface ChannelInstallRequest",
		"export interface ChannelInstallResult",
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