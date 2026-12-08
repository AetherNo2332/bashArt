package main

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"yingce/backend/internal/architecture"
)

const (
	s1MediaManifest = "backend/internal/architecture/media_ingest_baseline.json"
	s0MediaManifest = "backend/cmd/media-boundary-audit/ingest-baseline.json"
)

func checkMediaIngestCeilings(backend, base string) ([]architecture.Finding, error) {
	root := filepath.Dir(backend)
	// Prefer the S1 manifest. On introduction, the S0 snapshot is still a
	// trusted ceiling. A base predating both has only the workspace gate.
	cmd := exec.Command("git", "ls-tree", "--full-tree", "--name-only", base, "--", s1MediaManifest, s0MediaManifest)
	cmd.Dir = root
	tree, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("list media ingest ceilings at base %s: %w", base, err)
	}
	files := strings.Fields(string(tree))
	for _, file := range []string{s1MediaManifest, s0MediaManifest} {
		if !slices.Contains(files, file) {
			continue
		}
		cmd := exec.Command("git", "show", base+":"+file)
		cmd.Dir = root
		body, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("read media ingest ceilings at %s:%s: %w", base, file, err)
		}
		return architecture.CompareMediaIngestCeilings(body)
	}
	return nil, nil
}
