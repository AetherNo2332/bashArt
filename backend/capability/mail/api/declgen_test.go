// Package api_test holds the mail capability contract declaration stale
// check. The generated web/src/capabilities/mail/generated/contracts.ts is a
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

// mailContractsEnv switches the test from byte comparison to write-back:
// UPDATE_MAIL_CONTRACTS=1 go test ./capability/mail/api -run ^TestMailContractsArtifactCurrent$
const mailContractsEnv = "UPDATE_MAIL_CONTRACTS"

// mailConfig resolves the mail capability layout for the generator.
func mailConfig(t *testing.T) tsdeclgen.Config {
	t.Helper()
	return tsdeclgen.Config{
		ModuleRoot: moduleRootOfThisTest(t),
		APIPkg:     "capability/mail/api",
		SurfaceDir: "capability/mail/surface/http",
		OutputFile: "../web/src/capabilities/mail/generated/contracts.ts",
	}
}

// TestMailContractsArtifactCurrent rebuilds the mail TS contracts artifact
// from the api/ structs and compares it with the committed artifact. The
// shared core keeps the generation rules; this test only resolves the module
// layout, reads the environment, writes the artifact or reports the first
// differing line.
func TestMailContractsArtifactCurrent(t *testing.T) {
	cfg := mailConfig(t)

	want, err := tsdeclgen.Generate(cfg)
	if err != nil {
		t.Fatalf("generate mail contracts: %v", err)
	}
	path := tsdeclgen.ArtifactPath(cfg)

	if os.Getenv(mailContractsEnv) == "1" {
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
		t.Fatalf("read contracts artifact (run %s=1 go test ./capability/mail/api -run ^TestMailContractsArtifactCurrent$): %v", mailContractsEnv, err)
	}
	if bytes.Equal(got, want) {
		return
	}
	t.Fatalf("mail contracts artifact stale: %s; run %s=1 go test ./capability/mail/api -run ^TestMailContractsArtifactCurrent$",
		tsdeclgen.DiffSummary(got, want), mailContractsEnv)
}

// TestMailContractsMappingShapes pins the generator's optional / map / nested
// branches on the mail shapes, and that the excluded internal seam types never
// reach the artifact.
func TestMailContractsMappingShapes(t *testing.T) {
	cfg := mailConfig(t)
	want, err := tsdeclgen.Generate(cfg)
	if err != nil {
		t.Fatalf("generate mail contracts: %v", err)
	}
	artifact := string(want)

	for _, present := range []string{
		"export interface AdminConfig {",
		"export interface AdminConfigRequest {",
		"export interface EmailLog {",
		"export interface EmailLogPage {",
		"export interface EmailLogQuery {",
		"export interface SendTestEmailInput {",
		"export interface SendTestEmailResult {",
		"keyword?: string",
		"purpose?: string",
		"status?: string",
		"from?: string",
		"to?: string",
		"page?: number",
		"page_size?: number",
		"logs: EmailLog[]",
		"last_24h: Record<string, number>",
		"duration_ms: number",
		"smtp_host: string",
		"created_at: string",
		"has_password: boolean",
		"revision: number",
		"recipient: string",
		"sent: boolean",
	} {
		if !strings.Contains(artifact, present) {
			t.Fatalf("artifact is missing %s:\n%s", present, artifact)
		}
	}
	for _, forbidden := range []string{
		"export interface ConfigRow",
		"export interface Mail",
	} {
		if strings.Contains(artifact, forbidden) {
			t.Fatalf("artifact must not expose the excluded seam %s:\n%s", forbidden, artifact)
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
