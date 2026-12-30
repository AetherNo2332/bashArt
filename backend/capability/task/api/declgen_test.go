// Package api_test holds the task capability contract declaration stale check.
// The generated web/src/capabilities/task/generated/contracts.ts is a pure
// artifact of the backend api/ declarations; this test rebuilds it and compares
// it byte-for-byte. Changing a closed vocabulary or wire shape without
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

// taskContractsEnv switches the test from byte comparison to write-back:
// UPDATE_TASK_CONTRACTS=1 go test ./capability/task/api -run ^TestTaskContractsArtifactCurrent$
const taskContractsEnv = "UPDATE_TASK_CONTRACTS"

// taskConfig resolves the task capability layout for the generator.
func taskConfig(t *testing.T) tsdeclgen.Config {
	t.Helper()
	return tsdeclgen.Config{
		ModuleRoot: moduleRootOfThisTest(t),
		APIPkg:     "capability/task/api",
		SurfaceDir: "capability/task/surface/http",
		OutputFile: "../web/src/capabilities/task/generated/contracts.ts",
	}
}

// TestTaskContractsArtifactCurrent rebuilds the task TS contracts artifact from
// the api declarations and compares it with the committed artifact. The shared
// core keeps the generation rules; this test only resolves the module layout,
// reads the environment, writes the artifact or reports the first differing line.
func TestTaskContractsArtifactCurrent(t *testing.T) {
	cfg := taskConfig(t)

	want, err := tsdeclgen.Generate(cfg)
	if err != nil {
		t.Fatalf("generate task contracts: %v", err)
	}
	path := tsdeclgen.ArtifactPath(cfg)

	if os.Getenv(taskContractsEnv) == "1" {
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
		t.Fatalf("read contracts artifact (run %s=1 go test ./capability/task/api -run ^TestTaskContractsArtifactCurrent$): %v", taskContractsEnv, err)
	}
	if bytes.Equal(got, want) {
		return
	}
	t.Fatalf("task contracts artifact stale: %s; run %s=1 go test ./capability/task/api -run ^TestTaskContractsArtifactCurrent$",
		tsdeclgen.DiffSummary(got, want), taskContractsEnv)
}

// TestTaskContractsMappingShapes pins the generated surface: only the tagged
// HTTP wire DTOs reach the artifact. The untagged internal command, port seam
// and persisted-row structs stay seam projections and must not be materialized.
func TestTaskContractsMappingShapes(t *testing.T) {
	cfg := taskConfig(t)
	artifact, err := tsdeclgen.Generate(cfg)
	if err != nil {
		t.Fatalf("generate task contracts: %v", err)
	}
	got := string(artifact)

	for _, present := range []string{
		"export interface TaskListPage {",
		"export interface TaskListItem {",
		"export interface TaskSnapshot {",
		"export interface Execution {",
		"export interface Billing {",
		"export interface TaskResource {",
		"export interface Action {",
		"export interface TaskLogPage {",
		"export interface TaskLogEntry {",
		"export interface ProviderQuery {",
		"export interface Handle {",
		"export interface RetryAuthorization {",
		"export interface AdminTaskCounts {",
		"export interface TaskPolicy {",
		"export interface MediaRecoveryRequest {",
		"export interface MediaRecoverByURLRequest {",
		"export interface MediaQueryUpstreamRequest {",
		"export interface MediaRecoveryBatchRequest {",
		"export interface MediaRecoveryResult {",
		"export interface MediaRecoverURLResult {",
		"export interface MediaQueryUpstreamResult {",
		"export interface MediaRecoveryReceipt {",
		"export interface MediaRecoveryBatchResult {",
	} {
		if !strings.Contains(got, present) {
			t.Fatalf("artifact is missing %s:\n%s", present, got)
		}
	}
	for _, forbidden := range []string{
		"export interface Draft {",
		"export interface Order {",
		"export interface Prepared {",
		"export interface ExecutionTask {",
		"export interface Completion {",
		"export interface Claim {",
		"export interface AdminTaskQuery {",
		"export interface AdminQueueQuery {",
		"export interface RecoveryRecord {",
		"export interface TaskSalvageRequest {",
		"export interface SalvageResult {",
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
