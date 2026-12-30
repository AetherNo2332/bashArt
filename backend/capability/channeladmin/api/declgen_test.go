// Package api_test holds the channeladmin capability contract declaration
// stale check. The generated web/src/capabilities/channeladmin/generated/contracts.ts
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

// channeladminContractsEnv switches the test from byte comparison to write-back:
// UPDATE_CHANNELADMIN_CONTRACTS=1 go test ./capability/channeladmin/api -run ^TestChannelAdminContractsArtifactCurrent$
const channeladminContractsEnv = "UPDATE_CHANNELADMIN_CONTRACTS"

// channeladminConfig resolves the channeladmin capability layout for the generator.
func channeladminConfig(t *testing.T) tsdeclgen.Config {
	t.Helper()
	return tsdeclgen.Config{
		ModuleRoot: moduleRootOfThisTest(t),
		APIPkg:     "capability/channeladmin/api",
		SurfaceDir: "capability/channeladmin/surface/http",
		OutputFile: "../web/src/capabilities/channeladmin/generated/contracts.ts",
	}
}

// TestChannelAdminContractsArtifactCurrent rebuilds the channeladmin TS
// contracts artifact from the api/ structs and compares it with the committed
// artifact. The shared core keeps the generation rules; this test only resolves
// the module layout, reads the environment, writes the artifact or reports the
// first differing line.
func TestChannelAdminContractsArtifactCurrent(t *testing.T) {
	cfg := channeladminConfig(t)

	want, err := tsdeclgen.Generate(cfg)
	if err != nil {
		t.Fatalf("generate channeladmin contracts: %v", err)
	}
	path := tsdeclgen.ArtifactPath(cfg)

	if os.Getenv(channeladminContractsEnv) == "1" {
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
		t.Fatalf("read contracts artifact (run %s=1 go test ./capability/channeladmin/api -run ^TestChannelAdminContractsArtifactCurrent$): %v", channeladminContractsEnv, err)
	}
	if bytes.Equal(got, want) {
		return
	}
	t.Fatalf("channeladmin contracts artifact stale: %s; run %s=1 go test ./capability/channeladmin/api -run ^TestChannelAdminContractsArtifactCurrent$",
		tsdeclgen.DiffSummary(got, want), channeladminContractsEnv)
}

// TestChannelAdminContractsMappingShapes pins the generated wire shapes for the
// channeladmin contract: the read query DTO is fully optional, the model write
// DTO carries only editable fields, the model row projects the server-managed
// version facts, the shared status receipt keeps its api alias name, the closed
// operation vocabulary renders as a literal union plus const array, and the
// analytics success rates stay nullable. The credential seam, media seam and
// read-time projection seams never reach the artifact.
func TestChannelAdminContractsMappingShapes(t *testing.T) {
	cfg := channeladminConfig(t)
	artifact, err := tsdeclgen.Generate(cfg)
	if err != nil {
		t.Fatalf("generate channeladmin contracts: %v", err)
	}
	got := string(artifact)

	for _, present := range []string{
		// D1: the call-log query DTO, every field optional.
		"export interface CallLogQuery {",
		"  user_id?: string",
		"  channel_id?: string",
		"  model?: string",
		"  capability?: string",
		"  status?: string",
		"  operation?: CallLogOperation",
		"  keyword?: string",
		"  from?: string",
		"  to?: string",
		"  page?: number",
		"  page_size?: number",
		// D4: the editable model write DTO and the aggregate model row projection.
		"export interface ChannelModelWrite {",
		"export interface ChannelModelRow {",
		"  price_version: number",
		"  price_currency: string",
		"  capability_version: number",
		"  catalog_model_key?: string",
		"  reference_video_billing?: string",
		// D3: shared status receipt, alias name kept on the wire.
		"export interface OperationStatusResult {",
		"  status: string",
		// D5: closed operation vocabulary as a literal union and const array.
		"export type CallLogOperation = 'create' | 'poll' | 'agent' | 'text'",
		"export const CALL_LOG_OPERATIONS = ['create', 'poll', 'agent', 'text'] as const",
		// D4: analytics success rates are nullable (nil = no requests).
		"  success_rate: number | null",
		// The log row references the closed operation vocabulary.
		"  operation?: CallLogOperation",
	} {
		if !strings.Contains(got, present) {
			t.Fatalf("artifact is missing %s:\n%s", present, got)
		}
	}
	for _, forbidden := range []string{
		"export interface ChannelCredentials {",
		"export interface LogMediaRef {",
		"export interface CallLogMedia {",
		"export interface CallLogMediaMeta {",
		"export interface BillingOrderProjection {",
		"export interface TaskCallLogFacts {",
		"export interface ModelNameProjection {",
		"any",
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
