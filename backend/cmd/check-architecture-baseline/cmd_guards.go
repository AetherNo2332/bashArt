package main

import (
	"archive/tar"
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"yingce/backend/internal/architecture"
)

const (
	cmdBootstrapManifest   = "internal/architecture/cmd_bootstrap_shrink_baseline.json"
	cmdCompositionManifest = "internal/architecture/cmd_composition_ratchet.json"
	// Step18 explicitly authorized the bootstrap introduction. This immutable
	// source snapshot is only usable for bases preceding it in this history.
	cmdIntroductionRevision = "9dfaaf359f0ddc6996339f4c798c1c3189812b13"
)

func checkCmdBootstrapShrink(backend, base string) ([]architecture.Finding, error) {
	body, err := os.ReadFile(filepath.Join(backend, cmdBootstrapManifest))
	if err != nil {
		return nil, err
	}
	current, err := architecture.DecodeCmdBootstrapShrinkBaseline(body)
	if err != nil {
		return nil, fmt.Errorf("current cmd bootstrap manifest: %w", err)
	}
	previousBody, exists, err := readCmdBaseManifest(backend, base, cmdBootstrapManifest)
	if err != nil {
		return nil, err
	}
	var previous architecture.CmdBootstrapShrinkBaseline
	if exists {
		previous, err = architecture.DecodeCmdBootstrapShrinkBaseline(previousBody)
		if err != nil {
			return nil, fmt.Errorf("base cmd bootstrap manifest: %w", err)
		}
	} else {
		prior, cleanup, err := archiveCmdBaseSources(backend, base)
		if err != nil {
			return nil, err
		}
		defer cleanup()
		previous, err = architecture.ScanCmdBootstrapShrink(prior)
		if err != nil {
			return nil, fmt.Errorf("scan historical cmd bootstrap sources: %w", err)
		}
	}
	findings := architecture.CompareCmdBootstrapShrinkBaselines(previous, current)
	checked, err := architecture.CheckCmdBootstrapShrink(backend, current)
	if err != nil {
		return nil, err
	}
	return append(findings, checked...), nil
}

func checkCmdComposition(backend, base string) ([]architecture.Finding, error) {
	body, err := os.ReadFile(filepath.Join(backend, cmdCompositionManifest))
	if err != nil {
		return nil, err
	}
	current, err := architecture.DecodeCmdCompositionBaseline(body)
	if err != nil {
		return nil, fmt.Errorf("current cmd composition manifest: %w", err)
	}
	previousBody, exists, err := readCmdBaseManifest(backend, base, cmdCompositionManifest)
	if err != nil {
		return nil, err
	}
	var previous architecture.Baseline
	if exists {
		previous, err = architecture.DecodeCmdCompositionBaseline(previousBody)
		if err != nil {
			return nil, fmt.Errorf("base cmd composition manifest: %w", err)
		}
	} else {
		prior, cleanup, err := archiveCmdBaseSources(backend, base)
		if err != nil {
			return nil, err
		}
		defer cleanup()
		previous, err = scanCmdSourceBaseline(prior)
		if err != nil {
			return nil, fmt.Errorf("scan historical cmd composition sources: %w", err)
		}
	}
	findings := architecture.CompareCmdCompositionBaselines(previous, current)
	checked, err := architecture.CheckCmdComposition(backend, current)
	if err != nil {
		return nil, err
	}
	return append(findings, checked...), nil
}

// An absent manifest requires independent historical source evidence. Failed Git
// commands must never be interpreted as a missing historical file.
func readCmdBaseManifest(backend, base, rel string) ([]byte, bool, error) {
	if base == "" || strings.HasPrefix(base, "-") {
		return nil, false, fmt.Errorf("a trusted base commit is required")
	}
	root := filepath.Dir(backend)
	resolved, err := exec.Command("git", "-C", root, "rev-parse", "--verify", base+"^{commit}").CombinedOutput()
	if err != nil {
		return nil, false, fmt.Errorf("base commit unavailable %q: %w: %s", base, err, strings.TrimSpace(string(resolved)))
	}
	commit := strings.TrimSpace(string(resolved))
	repoPath := "backend/" + rel
	entry, err := exec.Command("git", "-C", root, "ls-tree", "-z", "--full-tree", commit, "--", repoPath).CombinedOutput()
	if err != nil {
		return nil, false, fmt.Errorf("base manifest tree unavailable %s: %w: %s", repoPath, err, strings.TrimSpace(string(entry)))
	}
	if len(entry) == 0 {
		return nil, false, nil
	}
	body, err := exec.Command("git", "-C", root, "show", commit+":"+repoPath).CombinedOutput()
	if err != nil {
		return nil, false, fmt.Errorf("base manifest unavailable %s: %w: %s", repoPath, err, strings.TrimSpace(string(body)))
	}
	return body, true, nil
}

func archiveCmdBaseSources(backend, base string) (string, func(), error) {
	root := filepath.Dir(backend)
	resolved, err := exec.Command("git", "-C", root, "rev-parse", "--verify", base+"^{commit}").CombinedOutput()
	if err != nil {
		return "", nil, fmt.Errorf("resolve cmd source base: %w: %s", err, resolved)
	}
	revision := strings.TrimSpace(string(resolved))
	if exec.Command("git", "-C", root, "merge-base", "--is-ancestor", cmdIntroductionRevision, "HEAD").Run() == nil &&
		exec.Command("git", "-C", root, "merge-base", "--is-ancestor", revision, cmdIntroductionRevision).Run() == nil {
		revision = cmdIntroductionRevision
	}
	archive, err := exec.Command("git", "-C", root, "archive", "--format=tar", revision, "--", "backend").Output()
	if err != nil {
		return "", nil, fmt.Errorf("archive cmd source base %s: %w", revision, err)
	}
	dir, err := os.MkdirTemp("", "cmd-source-baseline-*")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	if err := extractCmdSourceArchive(dir, archive); err != nil {
		cleanup()
		return "", nil, err
	}
	return filepath.Join(dir, "backend"), cleanup, nil
}

func extractCmdSourceArchive(dir string, archive []byte) error {
	reader := tar.NewReader(bytes.NewReader(archive))
	for {
		header, err := reader.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		name := filepath.FromSlash(header.Name)
		if !filepath.IsLocal(name) {
			return fmt.Errorf("invalid cmd source archive path %q", header.Name)
		}
		target := filepath.Join(dir, name)
		switch header.Typeflag {
		case tar.TypeXGlobalHeader, tar.TypeXHeader:
			continue
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0700); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
				return err
			}
			body, err := io.ReadAll(reader)
			if err != nil {
				return err
			}
			if err := os.WriteFile(target, body, 0600); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unsupported cmd source archive entry %q", header.Name)
		}
	}
}

func scanCmdSourceBaseline(backend string) (architecture.Baseline, error) {
	metrics, err := architecture.ScanCmdComposition(backend)
	if err != nil {
		return architecture.Baseline{}, err
	}
	all, err := architecture.Scan(backend)
	if err != nil {
		return architecture.Baseline{}, err
	}
	for _, metric := range all {
		if !strings.HasPrefix(metric.ID, "cmd/server/") {
			continue
		}
		switch metric.Rule {
		case "cmd_persistence_boundary", "cmd_mixed_domains":
			metrics = append(metrics, metric)
		case "untyped_protocol_map":
			if strings.HasPrefix(metric.ID, "cmd/server/bootstrap/") {
				metrics = append(metrics, metric)
			}
		}
	}
	baseline := architecture.Baseline{Version: 1}
	for _, metric := range metrics {
		baseline.Allowances = append(baseline.Allowances, architecture.Allowance{
			ID: metric.ID, Max: metric.Value, Reason: "reviewed historical source metric",
		})
	}
	return baseline, nil
}
