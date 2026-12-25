// Package api_test holds the feedback capability contract declaration stale
// check. The generated web/src/capabilities/feedback/generated/contracts.ts is a
// pure artifact of the backend api/ struct declarations; this test rebuilds it
// and compares byte-for-byte. Changing a wire DTO without regenerating the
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

// feedbackContractsEnv switches the test from byte comparison to write-back:
// UPDATE_FEEDBACK_CONTRACTS=1 go test ./capability/feedback/api -run ^TestFeedbackContractsArtifactCurrent$
const feedbackContractsEnv = "UPDATE_FEEDBACK_CONTRACTS"

// feedbackConfig resolves the feedback capability layout for the generator.
func feedbackConfig(t *testing.T) tsdeclgen.Config {
	t.Helper()
	return tsdeclgen.Config{
		ModuleRoot: moduleRootOfThisTest(t),
		APIPkg:     "capability/feedback/api",
		SurfaceDir: "capability/feedback/surface/http",
		OutputFile: "../web/src/capabilities/feedback/generated/contracts.ts",
	}
}

// TestFeedbackContractsArtifactCurrent rebuilds the feedback TS contracts
// artifact from the api/ structs and compares it with the committed artifact.
// The shared core keeps the generation rules; this test only resolves the module
// layout, reads the environment, writes the artifact or reports the first
// differing line.
func TestFeedbackContractsArtifactCurrent(t *testing.T) {
	cfg := feedbackConfig(t)

	want, err := tsdeclgen.Generate(cfg)
	if err != nil {
		t.Fatalf("generate feedback contracts: %v", err)
	}
	path := tsdeclgen.ArtifactPath(cfg)

	if os.Getenv(feedbackContractsEnv) == "1" {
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
		t.Fatalf("read contracts artifact (run %s=1 go test ./capability/feedback/api -run ^TestFeedbackContractsArtifactCurrent$): %v", feedbackContractsEnv, err)
	}
	if bytes.Equal(got, want) {
		return
	}
	t.Fatalf("feedback contracts artifact stale: %s; run %s=1 go test ./capability/feedback/api -run ^TestFeedbackContractsArtifactCurrent$",
		tsdeclgen.DiffSummary(got, want), feedbackContractsEnv)
}

// TestFeedbackContractsMappingShapes pins the generator's pointer / optional /
// nesting branches on the feedback shapes: a pointer with omitempty is an
// optional value (no `| null`), a pointer without omitempty is nullable, and a
// struct slice renders as a nested interface array.
func TestFeedbackContractsMappingShapes(t *testing.T) {
	cfg := feedbackConfig(t)
	want, err := tsdeclgen.Generate(cfg)
	if err != nil {
		t.Fatalf("generate feedback contracts: %v", err)
	}
	artifact := string(want)

	for _, present := range []string{
		"replied_at?: string",
		"handled_at?: string",
		"admin_note: string | null",
		"reply: string | null",
		"items: Feedback[]",
		"q?: string",
	} {
		if !strings.Contains(artifact, present) {
			t.Fatalf("artifact is missing %s:\n%s", present, artifact)
		}
	}
	for _, forbidden := range []string{
		"replied_at?: string | null",
		"handled_at?: string | null",
	} {
		if strings.Contains(artifact, forbidden) {
			t.Fatalf("artifact must not render %s (pointer+omitempty is optional, not nullable):\n%s", forbidden, artifact)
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
