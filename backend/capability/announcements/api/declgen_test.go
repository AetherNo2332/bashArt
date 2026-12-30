// Package api_test holds the announcements capability contract declaration
// stale check. The generated web/src/capabilities/announcements/generated/contracts.ts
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

// announcementsContractsEnv switches the test from byte comparison to write-back:
// UPDATE_ANNOUNCEMENTS_CONTRACTS=1 go test ./capability/announcements/api -run ^TestAnnouncementsContractsArtifactCurrent$
const announcementsContractsEnv = "UPDATE_ANNOUNCEMENTS_CONTRACTS"

// announcementsConfig resolves the announcements capability layout for the generator.
func announcementsConfig(t *testing.T) tsdeclgen.Config {
	t.Helper()
	return tsdeclgen.Config{
		ModuleRoot: moduleRootOfThisTest(t),
		APIPkg:     "capability/announcements/api",
		SurfaceDir: "capability/announcements/surface/http",
		OutputFile: "../web/src/capabilities/announcements/generated/contracts.ts",
	}
}

// TestAnnouncementsContractsArtifactCurrent rebuilds the announcements TS
// contracts artifact from the api/ structs and compares it with the committed
// artifact. The shared core keeps the generation rules; this test only resolves
// the module layout, reads the environment, writes the artifact or reports the
// first differing line.
func TestAnnouncementsContractsArtifactCurrent(t *testing.T) {
	cfg := announcementsConfig(t)

	want, err := tsdeclgen.Generate(cfg)
	if err != nil {
		t.Fatalf("generate announcements contracts: %v", err)
	}
	path := tsdeclgen.ArtifactPath(cfg)

	if os.Getenv(announcementsContractsEnv) == "1" {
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
		t.Fatalf("read contracts artifact (run %s=1 go test ./capability/announcements/api -run ^TestAnnouncementsContractsArtifactCurrent$): %v", announcementsContractsEnv, err)
	}
	if bytes.Equal(got, want) {
		return
	}
	t.Fatalf("announcements contracts artifact stale: %s; run %s=1 go test ./capability/announcements/api -run ^TestAnnouncementsContractsArtifactCurrent$",
		tsdeclgen.DiffSummary(got, want), announcementsContractsEnv)
}

// TestAnnouncementsContractsMappingShapes pins the generator's embedding
// flattening, pointer-nullable and optional branches on the announcements
// shapes: the feed item promotes the embedded announcement's optional fields,
// update inputs carry non-omitempty nullable pointers, and the new receipt and
// list DTOs render their bare fields.
func TestAnnouncementsContractsMappingShapes(t *testing.T) {
	cfg := announcementsConfig(t)
	artifact, err := tsdeclgen.Generate(cfg)
	if err != nil {
		t.Fatalf("generate announcements contracts: %v", err)
	}
	got := string(artifact)

	for _, present := range []string{
		// Feed item: promoted optional announcement fields plus own read mark.
		"read_at?: string",
		"image_resource_id?: string",
		"closed_at?: string",
		// Update input: non-omitempty pointers are nullable.
		"title: string | null",
		"pinned: boolean | null",
		"expected_revision: number",
		// Admin queries are all optional.
		"page?: number",
		"page_size?: number",
		"keyword?: string",
		"status?: string",
		// Banner inputs keep non-omitempty nullable time pointers.
		"starts_at: string | null",
		"ends_at: string | null",
		"font_size?: number",
		// New receipt / list DTOs.
		"announcement_ids: string[]",
		"marked_read: boolean",
		"items: BannerAnnouncement[]",
		"deleted: boolean",
	} {
		if !strings.Contains(got, present) {
			t.Fatalf("artifact is missing %s:\n%s", present, got)
		}
	}
	for _, forbidden := range []string{
		"read_at?: string | null",
		"closed_at?: string | null",
		"export interface ImageResource",
		"export interface ImageReference",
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
