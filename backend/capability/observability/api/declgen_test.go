// Package api_test holds the observability capability contract declaration
// stale check. The generated web/src/capabilities/observability/generated/contracts.ts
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

// observabilityContractsEnv switches the test from byte comparison to
// write-back:
// UPDATE_OBSERVABILITY_CONTRACTS=1 go test ./capability/observability/api -run ^TestObservabilityContractsArtifactCurrent$
const observabilityContractsEnv = "UPDATE_OBSERVABILITY_CONTRACTS"

// observabilityConfig resolves the observability capability layout for the generator.
func observabilityConfig(t *testing.T) tsdeclgen.Config {
	t.Helper()
	return tsdeclgen.Config{
		ModuleRoot: moduleRootOfThisTest(t),
		APIPkg:     "capability/observability/api",
		SurfaceDir: "capability/observability/surface/http",
		OutputFile: "../web/src/capabilities/observability/generated/contracts.ts",
	}
}

// TestObservabilityContractsArtifactCurrent rebuilds the observability TS
// contracts artifact from the api/ structs and compares it with the committed
// artifact. The shared core keeps the generation rules; this test only resolves
// the module layout, reads the environment, writes the artifact or reports the
// first differing line.
func TestObservabilityContractsArtifactCurrent(t *testing.T) {
	cfg := observabilityConfig(t)

	want, err := tsdeclgen.Generate(cfg)
	if err != nil {
		t.Fatalf("generate observability contracts: %v", err)
	}
	path := tsdeclgen.ArtifactPath(cfg)

	if os.Getenv(observabilityContractsEnv) == "1" {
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
		t.Fatalf("read contracts artifact (run %s=1 go test ./capability/observability/api -run ^TestObservabilityContractsArtifactCurrent$): %v", observabilityContractsEnv, err)
	}
	if bytes.Equal(got, want) {
		return
	}
	t.Fatalf("observability contracts artifact stale: %s; run %s=1 go test ./capability/observability/api -run ^TestObservabilityContractsArtifactCurrent$",
		tsdeclgen.DiffSummary(got, want), observabilityContractsEnv)
}

// TestObservabilityContractsMappingShapes pins the generator's embedding
// flattening, named-string mapping and optional/nullable branches on the
// observability shapes, and that the excluded seam types (probes, Deps, the
// SnapshotReader interface, the port payload structs and error sentinels) never
// reach the artifact. The Redis client pool is part of the wire, so its interface,
// its six counters and its json tag must all be present.
func TestObservabilityContractsMappingShapes(t *testing.T) {
	cfg := observabilityConfig(t)
	artifact, err := tsdeclgen.Generate(cfg)
	if err != nil {
		t.Fatalf("generate observability contracts: %v", err)
	}
	got := string(artifact)

	for _, present := range []string{
		"export interface ProcessRuntime {",
		"  last_gc_at?: string",
		"export interface BuildSummary {",
		"export interface DatabaseStats {",
		"  database_bytes: number",
		"export interface RedisStats {",
		"  keys: number",
		"  latency_ms: number",
		"export interface RedisPoolStats {",
		"  total_conns: number",
		"  idle_conns: number",
		"  pending_requests: number",
		"  hits: number",
		"  misses: number",
		"  timeouts: number",
		"  pool: RedisPoolStats",
		"export interface ProcessSnapshot {",
		"  collected_at: string",
		"  process: ProcessRuntime",
		"  build: BuildSummary",
		"export interface ObservabilitySnapshot {",
		"  status: string",
		"  database: DatabaseStats",
		"  redis: RedisStats",
		"  schema: SchemaStats",
		"export interface SchemaStats {",
		"  ready: boolean",
		"  pending: string[]",
	} {
		if !strings.Contains(got, present) {
			t.Fatalf("artifact is missing %s:\n%s", present, got)
		}
	}
	for _, forbidden := range []string{
		"export interface Status",
		"export interface Deps",
		"export interface SnapshotReader",
		"export interface DatabaseProbe",
		"export interface RedisProbe",
		"export interface RedisKeysReader",
		"export interface SchemaProbe",
		"export interface SchemaVersions",
		"  subsystems?: string[]",
	} {
		if strings.Contains(got, forbidden) {
			t.Fatalf("artifact must not expose the excluded seam %s:\n%s", forbidden, got)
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
