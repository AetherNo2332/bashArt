package architecture

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

const (
	appShrinkDir                = "internal/app"
	appShrinkBaselineVersion    = 2
	appShrinkFileNewRule        = "app_shrink_file_new"
	appShrinkStaleRule          = "app_shrink_stale"
	appShrinkTargetRule         = "app_shrink_target"
	appShrinkTargetLoosenedRule = "app_shrink_target_loosened"
	appShrinkTargetLooseRule    = "app_shrink_target_loose"
	appShrinkNewFileID          = appShrinkDir + ":file:new"
	appShrinkTargetID           = appShrinkDir + ":target"
)

// AppShrinkBaseline is the reviewed inventory of production Go files in
// internal/app. This is a file-inventory gate, not a size gate: line counts and
// exported declarations say nothing about whether code belongs in a domain
// package, and chasing them turns refactoring into a line-count exercise.
//
// The invariant is that the inventory may shrink and must not grow. Test files
// are ignored entirely: they follow their code out of app, and gating them
// would only teach people to avoid writing tests.
//
// Target is an optional decreasing sentinel: when present, the current
// production file count must be <= Target. It can only be lowered (or removed
// only when the previous baseline had no target). Older baselines without the
// field keep the inventory-only behaviour, so historical Git revisions remain
// readable without a version bump.
type AppShrinkBaseline struct {
	Version int      `json:"version"`
	Target  *int     `json:"target,omitempty"`
	Files   []string `json:"files"`
}

// DecodeAppShrinkBaseline accepts the current file inventory and the legacy
// per-file line/export manifest. Legacy numeric values are discarded; only the
// file set is carried forward.
func DecodeAppShrinkBaseline(body []byte) (AppShrinkBaseline, error) {
	var raw struct {
		Version    int      `json:"version"`
		Target     *int     `json:"target,omitempty"`
		Files      []string `json:"files"`
		Allowances []struct {
			ID string `json:"id"`
		} `json:"allowances"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return AppShrinkBaseline{}, err
	}
	baseline := AppShrinkBaseline{Version: appShrinkBaselineVersion}
	switch raw.Version {
	case appShrinkBaselineVersion:
		baseline.Files = raw.Files
	case 1:
		seenIDs := make(map[string]bool, len(raw.Allowances))
		for _, row := range raw.Allowances {
			if seenIDs[row.ID] {
				return AppShrinkBaseline{}, fmt.Errorf("duplicate legacy app shrink allowance %q", row.ID)
			}
			seenIDs[row.ID] = true
			file, ok := legacyAppShrinkFile(row.ID)
			if !ok {
				return AppShrinkBaseline{}, fmt.Errorf("invalid legacy app shrink allowance %q", row.ID)
			}
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			baseline.Files = append(baseline.Files, file)
		}
	default:
		return AppShrinkBaseline{}, fmt.Errorf("app shrink baseline version %d is unsupported", raw.Version)
	}
	seen := make(map[string]bool, len(baseline.Files))
	files := make([]string, 0, len(baseline.Files))
	for _, file := range baseline.Files {
		if err := validateAppShrinkFile(file); err != nil {
			return AppShrinkBaseline{}, err
		}
		if seen[file] {
			if raw.Version == 1 {
				continue
			}
			return AppShrinkBaseline{}, fmt.Errorf("duplicate app shrink file %q", file)
		}
		seen[file] = true
		files = append(files, file)
	}
	baseline.Files = files
	sort.Strings(baseline.Files)
	if err := validateTargetSentinel(raw.Target, len(baseline.Files), "app shrink"); err != nil {
		return AppShrinkBaseline{}, err
	}
	baseline.Target = raw.Target
	return baseline, nil
}

func legacyAppShrinkFile(id string) (string, bool) {
	for _, suffix := range []string{":lines", ":exported_decls"} {
		if !strings.HasSuffix(id, suffix) {
			continue
		}
		file := strings.TrimSuffix(id, suffix)
		if suffix == ":exported_decls" && strings.HasSuffix(file, "_test.go") {
			return "", false
		}
		if validateAppShrinkFile(file) == nil {
			return file, true
		}
	}
	return "", false
}

func validateAppShrinkFile(file string) error {
	if !strings.HasPrefix(file, appShrinkDir+"/") || !strings.HasSuffix(file, ".go") ||
		strings.ContainsAny(file, `\\*?[`) || strings.Contains(file, "..") || path.IsAbs(file) || path.Clean(file) != file {
		return fmt.Errorf("invalid app shrink file %q", file)
	}
	dir := path.Dir(strings.TrimPrefix(file, appShrinkDir+"/"))
	for _, part := range strings.Split(dir, "/") {
		if part == "." {
			continue
		}
		if part == "testdata" || part == "third_party" || strings.HasPrefix(part, ".") {
			return fmt.Errorf("app shrink file %q is in an excluded directory", file)
		}
	}
	return nil
}

// ScanAppShrink lists the production Go files currently in internal/app.
// Test files are skipped: they are not part of the gate.
func ScanAppShrink(backendRoot string) ([]string, error) {
	production := []string{}
	dir := filepath.Join(backendRoot, filepath.FromSlash(appShrinkDir))
	if _, statErr := os.Stat(dir); os.IsNotExist(statErr) {
		return production, nil
	}
	err := filepath.WalkDir(dir, func(file string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if file != dir && (entry.Name() == "testdata" || entry.Name() == "third_party" ||
				strings.HasPrefix(entry.Name(), ".") || entry.Name() == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(entry.Name(), ".go") {
			return nil
		}
		rel, relErr := filepath.Rel(backendRoot, file)
		if relErr != nil {
			return relErr
		}
		rel = filepath.ToSlash(rel)
		if strings.HasSuffix(rel, "_test.go") {
			return nil
		}
		production = append(production, rel)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(production)
	return production, nil
}

// AppShrinkReport separates the hard rules from the advisory ones.
//
// Hard: internal/app must not gain a production Go file, and the count must
// stay at or below the target sentinel. A stale inventory entry, or a target
// above the real count, is only a nudge that the baseline can be tightened.
type AppShrinkReport struct {
	Findings []Finding
	Warnings []Finding
}

// CheckAppShrink returns only the hard findings.
func CheckAppShrink(backendRoot string, baseline AppShrinkBaseline) ([]Finding, error) {
	report, err := CheckAppShrinkReport(backendRoot, baseline)
	if err != nil {
		return nil, err
	}
	return report.Findings, nil
}

// CheckAppShrinkWarnings returns the advisory findings only.
func CheckAppShrinkWarnings(backendRoot string, baseline AppShrinkBaseline) ([]Finding, error) {
	report, err := CheckAppShrinkReport(backendRoot, baseline)
	if err != nil {
		return nil, err
	}
	return report.Warnings, nil
}

// CheckAppShrinkReport scans internal/app once and classifies the result.
func CheckAppShrinkReport(backendRoot string, baseline AppShrinkBaseline) (AppShrinkReport, error) {
	production, err := ScanAppShrink(backendRoot)
	if err != nil {
		return AppShrinkReport{}, err
	}
	known := make(map[string]bool, len(baseline.Files))
	for _, file := range baseline.Files {
		known[file] = true
	}
	current := make(map[string]bool, len(production))
	for _, file := range production {
		current[file] = true
	}

	findings := []Finding{}
	warnings := []Finding{}
	newFiles := missingFiles(production, known)
	if len(newFiles) > 0 {
		findings = append(findings, Finding{
			ID: appShrinkNewFileID, Rule: appShrinkFileNewRule, Value: len(newFiles),
			Detail: "new app production files: " + strings.Join(newFiles, ", ") +
				"; add code to its owning domain package and compose it from cmd/server",
		})
	}
	stale := []string{}
	for _, file := range baseline.Files {
		if !current[file] {
			stale = append(stale, file)
		}
	}
	if len(stale) > 0 {
		sort.Strings(stale)
		warnings = append(warnings, Finding{
			ID: appShrinkDir + ":stale", Rule: appShrinkStaleRule, Value: len(stale),
			Detail: "app shrink inventory lists files that no longer exist; remove them (advisory): " + strings.Join(stale, ", "),
		})
	}
	if target := baseline.Target; target != nil {
		if len(production) > *target {
			findings = append(findings, Finding{
				ID: appShrinkTargetID, Rule: appShrinkTargetRule,
				Value: len(production), Limit: *target,
				Detail: "app production files exceed the shrink target; move files to domain packages or lower the debt before raising the target",
			})
		} else if len(production) < *target {
			warnings = append(warnings, Finding{
				ID: appShrinkTargetID, Rule: appShrinkTargetLooseRule,
				Value: len(production), Limit: *target,
				Detail: "app shrink target is above the current file count; lower the target to lock in the reduction (advisory)",
			})
		}
	}
	sort.Slice(findings, func(i, j int) bool { return findings[i].ID < findings[j].ID })
	sort.Slice(warnings, func(i, j int) bool { return warnings[i].ID < warnings[j].ID })
	return AppShrinkReport{Findings: findings, Warnings: warnings}, nil
}

func missingFiles(files []string, known map[string]bool) []string {
	out := []string{}
	for _, file := range files {
		if !known[file] {
			out = append(out, file)
		}
	}
	sort.Strings(out)
	return out
}

// CompareAppShrinkBaselines rejects any new inventory entry and any raised or
// removed target. Removing files and lowering the target is the point of the
// gate; adding either would let app grow permanently.
func CompareAppShrinkBaselines(previous, current AppShrinkBaseline) []Finding {
	old := make(map[string]bool, len(previous.Files))
	for _, file := range previous.Files {
		old[file] = true
	}
	out := []Finding{}
	for _, file := range current.Files {
		if !old[file] {
			out = append(out, Finding{
				ID: file, Rule: appShrinkFileNewRule, Value: 1,
				Detail: "new app shrink inventory entry; app files may only be removed",
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	switch {
	case previous.Target == nil:
		// First introduction of the sentinel is a new commitment, not a loosening.
	case current.Target == nil:
		out = append(out, Finding{
			ID: appShrinkTargetID, Rule: appShrinkTargetLoosenedRule,
			Limit:  *previous.Target,
			Detail: "removing the app shrink target would let the file count grow again; lower it instead",
		})
	case *current.Target > *previous.Target:
		out = append(out, Finding{
			ID: appShrinkTargetID, Rule: appShrinkTargetLoosenedRule,
			Value: *current.Target, Limit: *previous.Target,
			Detail: "app shrink target may only decrease",
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
