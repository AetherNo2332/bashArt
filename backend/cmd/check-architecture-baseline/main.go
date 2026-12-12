// Command check-architecture-baseline compares debt with an explicit Git base.
package main

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"yingce/backend/internal/architecture"
)

func main() {
	base := flag.String("base", "", "trusted Git base revision (required)")
	writeCapability := flag.Bool("write-capability-baseline", false, "regenerate capability_dependency_baseline.json from the current tree")
	writeHandlerRatchet := flag.Bool("write-handler-ratchet", false, "regenerate handler_service_ratchet.json from the current tree")
	flag.Parse()
	if *writeHandlerRatchet {
		if err := writeHandlerServiceRatchet(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if err := run(*base, *writeCapability); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(base string, writeCapability bool) error {
	if writeCapability {
		return writeCapabilityDependencyBaseline()
	}
	if base == "" || strings.Trim(base, "0") == "" || strings.HasPrefix(base, "-") {
		return fmt.Errorf("a nonzero trusted --base revision is required")
	}
	backend, err := backendRoot()
	if err != nil {
		return err
	}
	findings, err := checkStandardBaselines(backend, base)
	if err != nil {
		return err
	}
	appFindings, appWarnings, err := checkAppShrink(backend, base)
	if err != nil {
		return err
	}
	findings = append(findings, appFindings...)
	capabilityFindings, capabilityWarnings, err := checkCapabilityDependencies(backend, base)
	if err != nil {
		return err
	}
	findings = append(findings, capabilityFindings...)
	mediaFindings, err := checkMediaIngestCeilings(backend, base)
	if err != nil {
		return err
	}
	findings = append(findings, mediaFindings...)
	handlerFindings, err := checkHandlerServiceRatchet(backend, base)
	if err != nil {
		return err
	}
	findings = append(findings, handlerFindings...)
	cmdBootstrapFindings, err := checkCmdBootstrapShrink(backend, base)
	if err != nil {
		return err
	}
	findings = append(findings, cmdBootstrapFindings...)
	cmdCompositionFindings, err := checkCmdComposition(backend, base)
	if err != nil {
		return err
	}
	findings = append(findings, cmdCompositionFindings...)
	allWarnings := append(appWarnings, capabilityWarnings...)
	return reportFindings(findings, allWarnings)

}

// checkStandardBaselines compares the size/complexity baseline with the
// explicit base, verifies declared moves, and runs the workspace scan.
func checkStandardBaselines(backend, base string) ([]architecture.Finding, error) {
	previous, err := exec.Command("git", "show", base+":backend/internal/architecture/baseline.json").Output()
	if err != nil {
		return nil, fmt.Errorf("base baseline unavailable: %s", base)
	}
	old, err := architecture.DecodeBaseline(previous)
	if err != nil {
		return nil, err
	}
	body, err := os.ReadFile(filepath.Join(backend, "internal/architecture/baseline.json"))
	if err != nil {
		return nil, err
	}
	current, err := architecture.DecodeBaseline(body)
	if err != nil {
		return nil, err
	}
	body, err = os.ReadFile(filepath.Join(backend, "internal/architecture/baseline-moves.json"))
	if err != nil {
		return nil, err
	}
	var moves []architecture.BaselineMove
	if err = json.Unmarshal(body, &moves); err != nil {
		return nil, err
	}
	findings := architecture.CompareBaselines(old, current, moves)
	if len(moves) > 0 {
		before, scanErr := scanRevision(base)
		if scanErr != nil {
			return nil, scanErr
		}
		after, scanErr := architecture.Scan(backend)
		if scanErr != nil {
			return nil, scanErr
		}
		findings = architecture.CheckBaselineMoves(old, current, moves, before, after)
	}
	checked, err := architecture.Check(backend, current)
	if err != nil {
		return nil, err
	}
	return append(findings, checked...), nil
}

func reportFindings(findings, warnings []architecture.Finding) error {
	for _, f := range warnings {
		fmt.Fprintf(os.Stderr, "advisory %s rule=%s value=%d limit=%d: %s\n", f.ID, f.Rule, f.Value, f.Limit, f.Detail)
	}
	for _, f := range findings {
		fmt.Printf("%s rule=%s value=%d limit=%d: %s\n", f.ID, f.Rule, f.Value, f.Limit, f.Detail)
	}
	if len(findings) > 0 {
		return fmt.Errorf("architecture baseline rejected: %d findings", len(findings))
	}
	fmt.Println("Architecture baseline: unchanged or reduced; workspace scan passed")
	return nil
}

// checkAppShrink applies the app-only file-inventory gate against the explicit
// Git base. The gate is about whether a production file may live in
// internal/app at all, not about how large it is: line counts and exported
// declarations are never compared. New inventory entries stay hard failures;
// new test files and stale entries are advisory.
// A base without the manifest predates the rule; the first introduction is
// allowed once, after which additions are rejected.
func checkAppShrink(backend, base string) ([]architecture.Finding, []architecture.Finding, error) {
	appBody, err := os.ReadFile(filepath.Join(backend, "internal/architecture/app_shrink_baseline.json"))
	if err != nil {
		return nil, nil, err
	}
	currentApp, err := architecture.DecodeAppShrinkBaseline(appBody)
	if err != nil {
		return nil, nil, err
	}
	findings := []architecture.Finding{}
	previousAppBody, appErr := exec.Command("git", "show", base+":backend/internal/architecture/app_shrink_baseline.json").Output()
	if appErr == nil {
		previousApp, decodeErr := architecture.DecodeAppShrinkBaseline(previousAppBody)
		if decodeErr != nil {
			return nil, nil, decodeErr
		}
		findings = append(findings, architecture.CompareAppShrinkBaselines(previousApp, currentApp)...)
	} else if exec.Command("git", "cat-file", "-e", base+":backend/internal/architecture/app_shrink_baseline.json").Run() == nil {
		return nil, nil, fmt.Errorf("base app shrink baseline unavailable: %s", base)
	}
	report, err := architecture.CheckAppShrinkReport(backend, currentApp)
	if err != nil {
		return nil, nil, err
	}
	findings = append(findings, report.Findings...)
	return findings, report.Warnings, nil
}

// checkCapabilityDependencies applies the O3 ratchet. A base without the file
// predates the rule, so the first introduction only checks the current tree;
// after that, new entries, raised targets and removed targets fail, while
// removals and target reductions stay allowed.
func checkCapabilityDependencies(backend, base string) ([]architecture.Finding, []architecture.Finding, error) {
	body, err := os.ReadFile(filepath.Join(backend, "internal/architecture/capability_dependency_baseline.json"))
	if err != nil {
		return nil, nil, err
	}
	current, err := architecture.DecodeCapabilityDependencyBaseline(body)
	if err != nil {
		return nil, nil, err
	}
	findings := []architecture.Finding{}
	previousBody, showErr := exec.Command("git", "show", base+":backend/internal/architecture/capability_dependency_baseline.json").Output()
	if showErr == nil {
		previous, decodeErr := architecture.DecodeCapabilityDependencyBaseline(previousBody)
		if decodeErr != nil {
			return nil, nil, decodeErr
		}
		findings = append(findings, architecture.CompareCapabilityDependencyBaselines(previous, current)...)
	} else if exec.Command("git", "cat-file", "-e", base+":backend/internal/architecture/capability_dependency_baseline.json").Run() == nil {
		return nil, nil, fmt.Errorf("base capability dependency baseline unavailable: %s", base)
	}
	report, err := architecture.CheckCapabilityDependenciesReport(backend, current)
	if err != nil {
		return nil, nil, err
	}
	return append(findings, report.Findings...), report.Warnings, nil
}

// writeCapabilityDependencyBaseline regenerates only the O3 baseline. Reasons
// keep the original rule and target so reviewers can map each entry to the
// migration that must delete it. Agent and drama entries are rejected by the
// encoder, so the new roots stay at zero debt. The target is taken from the
// real scan and may never be raised: a generator that sees more debt than the
// committed target fails instead of silently loosening the gate.
func writeCapabilityDependencyBaseline() error {
	backend, err := backendRoot()
	if err != nil {
		return err
	}
	file := filepath.Join(backend, "internal/architecture/capability_dependency_baseline.json")
	findings, err := architecture.ScanCapabilityDependencies(backend)
	if err != nil {
		return err
	}
	target := len(findings)
	if previousBody, readErr := os.ReadFile(file); readErr == nil {
		previous, decodeErr := architecture.DecodeCapabilityDependencyBaseline(previousBody)
		if decodeErr != nil {
			return decodeErr
		}
		if previous.Target != nil && target > *previous.Target {
			return fmt.Errorf("refusing to raise O3 target from %d to %d; clear debt first", *previous.Target, target)
		}
	}
	baseline := architecture.CapabilityDependencyBaseline{
		Version:    1,
		Target:     &target,
		Allowances: make([]architecture.CapabilityDependencyAllowance, 0, len(findings)),
	}
	for _, finding := range findings {
		baseline.Allowances = append(baseline.Allowances, architecture.CapabilityDependencyAllowance{
			ID:     finding.ID,
			Reason: "pre-existing O3 debt before the capability guard: " + finding.Detail + "; clear with the owning package migration",
		})
	}
	body, err := architecture.EncodeCapabilityDependencyBaseline(baseline)
	if err != nil {
		return err
	}
	if err = os.WriteFile(file, body, 0o600); err != nil {
		return err
	}
	fmt.Printf("wrote %d capability dependency baseline entries (target %d)\n", len(baseline.Allowances), target)
	return nil
}

func checkHandlerServiceRatchet(backend, base string) ([]architecture.Finding, error) {
	const rel = "internal/architecture/handler_service_ratchet.json"
	body, err := os.ReadFile(filepath.Join(backend, rel))
	if err != nil {
		return nil, err
	}
	current, err := architecture.DecodeHandlerServiceRatchet(body)
	if err != nil {
		return nil, err
	}
	findings := []architecture.Finding{}
	previousBody, showErr := exec.Command("git", "show", base+":backend/"+rel).Output()
	if showErr == nil {
		previous, decodeErr := architecture.DecodeHandlerServiceRatchet(previousBody)
		if decodeErr != nil {
			return nil, decodeErr
		}
		findings = append(findings, architecture.CompareHandlerServiceRatchet(previous, current)...)
	} else if exec.Command("git", "cat-file", "-e", base+":backend/"+rel).Run() == nil {
		return nil, fmt.Errorf("base handler service ratchet unavailable: %s", base)
	}
	checked, err := architecture.CheckHandlerServiceRatchet(backend, current)
	if err != nil {
		return nil, err
	}
	return append(findings, checked...), nil
}

func writeHandlerServiceRatchet() error {
	backend, err := backendRoot()
	if err != nil {
		return err
	}
	findings, err := architecture.ScanHandlerServiceRatchet(backend)
	if err != nil {
		return err
	}
	ratchet := architecture.HandlerServiceRatchet{
		Version:    1,
		Allowances: make([]architecture.CapabilityDependencyAllowance, 0, len(findings)),
	}
	for _, finding := range findings {
		ratchet.Allowances = append(ratchet.Allowances, architecture.CapabilityDependencyAllowance{
			ID:     finding.ID,
			Reason: "pre-existing handler *service.Service parameter; replace with a narrow interface port",
		})
	}
	body, err := architecture.EncodeHandlerServiceRatchet(ratchet)
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(backend, "internal/architecture/handler_service_ratchet.json"), body, 0o600); err != nil {
		return err
	}
	fmt.Printf("wrote %d handler service ratchet entries\n", len(ratchet.Allowances))
	return nil
}

func backendRoot() (string, error) {
	root, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return "", fmt.Errorf("Git root unavailable")
	}
	return filepath.Join(strings.TrimSpace(string(root)), "backend"), nil
}

func scanRevision(base string) ([]architecture.Finding, error) {
	root, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return nil, fmt.Errorf("Git root unavailable")
	}
	// 调用方通常在 backend/ 下运行命令；archive 的 pathspec 必须相对仓库根。
	archive, err := exec.Command("git", "-C", strings.TrimSpace(string(root)), "archive", base, "backend").Output()
	if err != nil {
		return nil, fmt.Errorf("base sources unavailable")
	}
	dir, err := os.MkdirTemp("", "architecture-base-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	reader := tar.NewReader(bytes.NewReader(archive))
	for {
		h, e := reader.Next()
		if e == io.EOF {
			break
		}
		if e != nil {
			return nil, e
		}
		clean := filepath.Clean(filepath.FromSlash(h.Name))
		if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("unsafe archive path")
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		target := filepath.Join(dir, clean)
		if err = os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return nil, err
		}
		data, e := io.ReadAll(reader)
		if e != nil {
			return nil, e
		}
		if e = os.WriteFile(target, data, 0600); e != nil {
			return nil, e
		}
	}
	return architecture.Scan(filepath.Join(dir, "backend"))
}
