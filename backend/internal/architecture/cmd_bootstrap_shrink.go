package architecture

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const (
	cmdBootstrapShrinkDir       = "cmd/server/bootstrap"
	cmdBootstrapShrinkVersion   = 1
	cmdBootstrapShrinkFileRule  = "cmd_bootstrap_shrink_file_new"
	cmdBootstrapShrinkLinesRule = "cmd_bootstrap_shrink_lines"
	cmdBootstrapShrinkStaleRule = "cmd_bootstrap_shrink_stale"
	cmdBootstrapShrinkStepRule  = "cmd_bootstrap_shrink_step_new"
	// The ratchet continues below these terminal caps; reaching the target never
	// grants permission to restore previously removed files or lines.
	CmdBootstrapShrinkFileCap = 20
	CmdBootstrapShrinkLineCap = 2500
)

var cmdBootstrapStepFile = regexp.MustCompile(`^step[0-9]+(_|\.)`)

// CmdBootstrapShrinkBaseline freezes the recursive production inventory and its
// total physical lines. Paths are backend-relative; blank and comment lines count.
type CmdBootstrapShrinkBaseline struct {
	Version    int                  `json:"version"`
	Files      []string             `json:"files"`
	TotalLines int                  `json:"total_lines"`
	Renames    []CmdBootstrapRename `json:"renames,omitempty"`
}

// CmdBootstrapRename records a reviewed, one-revision path migration. The old
// path must already be absent from the current inventory and the target must be
// a domain name (never another step-numbered file).
type CmdBootstrapRename struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// TargetsMet reports the terminal milestone without relaxing either ratchet.
func (b CmdBootstrapShrinkBaseline) TargetsMet() bool {
	return len(b.Files) <= CmdBootstrapShrinkFileCap && b.TotalLines <= CmdBootstrapShrinkLineCap
}

func DecodeCmdBootstrapShrinkBaseline(body []byte) (CmdBootstrapShrinkBaseline, error) {
	var baseline CmdBootstrapShrinkBaseline
	if err := json.Unmarshal(body, &baseline); err != nil {
		return baseline, err
	}
	if err := validateCmdBootstrapShrinkBaseline(baseline); err != nil {
		return CmdBootstrapShrinkBaseline{}, err
	}
	sort.Strings(baseline.Files)
	return baseline, nil
}

func validateCmdBootstrapShrinkBaseline(b CmdBootstrapShrinkBaseline) error {
	if b.Version != cmdBootstrapShrinkVersion || b.TotalLines < 0 || (len(b.Files) == 0 && b.TotalLines != 0) {
		return fmt.Errorf("invalid cmd bootstrap shrink version or total_lines")
	}
	seen := make(map[string]bool, len(b.Files))
	for _, file := range b.Files {
		if !validCmdBootstrapPath(file) {
			return fmt.Errorf("invalid cmd bootstrap shrink file %q", file)
		}
		if seen[file] {
			return fmt.Errorf("duplicate cmd bootstrap shrink file %q", file)
		}
		seen[file] = true
	}
	return validateCmdBootstrapRenames(b.Renames)
}

func validCmdBootstrapPath(file string) bool {
	if !strings.HasPrefix(file, cmdBootstrapShrinkDir+"/") || !strings.HasSuffix(file, ".go") ||
		strings.HasSuffix(file, "_test.go") || strings.ContainsAny(file, `\\:*?[`) || path.Clean(file) != file {
		return false
	}
	for _, part := range strings.Split(strings.TrimPrefix(file, cmdBootstrapShrinkDir+"/"), "/") {
		if cmdBootstrapExcludedDir(part) {
			return false
		}
	}
	return true
}

func validateCmdBootstrapRenames(renames []CmdBootstrapRename) error {
	froms, tos := make(map[string]bool, len(renames)), make(map[string]bool, len(renames))
	for _, rename := range renames {
		if !validCmdBootstrapPath(rename.From) || !validCmdBootstrapPath(rename.To) || rename.From == rename.To {
			return fmt.Errorf("invalid cmd bootstrap rename %q -> %q", rename.From, rename.To)
		}
		if cmdBootstrapStepFile.MatchString(path.Base(rename.To)) {
			return fmt.Errorf("cmd bootstrap rename target must not be step-numbered: %q", rename.To)
		}
		if froms[rename.From] || tos[rename.To] {
			return fmt.Errorf("duplicate cmd bootstrap rename %q -> %q", rename.From, rename.To)
		}
		froms[rename.From], tos[rename.To] = true, true
	}
	for from := range froms {
		if tos[from] {
			return fmt.Errorf("chained cmd bootstrap rename source %q", from)
		}
	}
	for to := range tos {
		if froms[to] {
			return fmt.Errorf("chained cmd bootstrap rename target %q", to)
		}
	}
	return nil
}

func cmdBootstrapExcludedDir(name string) bool {
	return name == "testdata" || name == "third_party" || name == "node_modules" || strings.HasPrefix(name, ".")
}

// ScanCmdBootstrapShrink includes nested packages and all build-tag variants.
// Test files and fixture/vendor-like directories follow the architecture scanner.
func ScanCmdBootstrapShrink(backendRoot string) (CmdBootstrapShrinkBaseline, error) {
	baseline := CmdBootstrapShrinkBaseline{Version: cmdBootstrapShrinkVersion, Files: []string{}}
	dir := filepath.Join(backendRoot, filepath.FromSlash(cmdBootstrapShrinkDir))
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return baseline, nil
	}
	err := filepath.WalkDir(dir, func(file string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if file != dir && cmdBootstrapExcludedDir(entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			return nil
		}
		// A symlink must not hide production code outside the reviewed tree.
		if !entry.Type().IsRegular() {
			return fmt.Errorf("non-regular bootstrap production file %q", file)
		}
		body, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(backendRoot, file)
		if err != nil {
			return err
		}
		baseline.Files = append(baseline.Files, filepath.ToSlash(rel))
		baseline.TotalLines += cmdBootstrapPhysicalLines(body)
		return nil
	})
	sort.Strings(baseline.Files)
	return baseline, err
}

func cmdBootstrapPhysicalLines(body []byte) int {
	if len(body) == 0 {
		return 0
	}
	lines := bytes.Count(body, []byte{'\n'})
	if body[len(body)-1] != '\n' {
		lines++
	}
	return lines
}

// CheckCmdBootstrapShrink rejects growth and stale inventories/totals. Requiring
// exact current evidence makes each deletion or reduction reclaim its allowance.
func CheckCmdBootstrapShrink(backendRoot string, baseline CmdBootstrapShrinkBaseline) ([]Finding, error) {
	if err := validateCmdBootstrapShrinkBaseline(baseline); err != nil {
		return nil, err
	}
	current, err := ScanCmdBootstrapShrink(backendRoot)
	if err != nil {
		return nil, err
	}
	out := CompareCmdBootstrapShrinkBaselines(baseline, current)
	known := make(map[string]bool, len(current.Files))
	for _, file := range current.Files {
		known[file] = true
	}
	stale := missingFiles(baseline.Files, known)
	if len(stale) > 0 {
		out = append(out, Finding{ID: cmdBootstrapShrinkDir + ":stale", Rule: cmdBootstrapShrinkStaleRule,
			Value: len(stale), Detail: "remove deleted bootstrap inventory entries: " + strings.Join(stale, ", ")})
	}
	if current.TotalLines < baseline.TotalLines {
		out = append(out, Finding{ID: cmdBootstrapShrinkDir + ":total_lines:stale", Rule: cmdBootstrapShrinkStaleRule,
			Value: baseline.TotalLines, Limit: current.TotalLines, Detail: "lower total_lines to the current production total"})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// CompareCmdBootstrapShrinkBaselines prevents code and baseline growth in the
// same revision. The caller decodes both manifests before comparing, and allows
// initial introduction only when the trusted base predates this manifest.
func CompareCmdBootstrapShrinkBaselines(previous, current CmdBootstrapShrinkBaseline) []Finding {
	out := []Finding{}
	for _, b := range []CmdBootstrapShrinkBaseline{previous, current} {
		if err := validateCmdBootstrapShrinkBaseline(b); err != nil {
			return []Finding{{ID: cmdBootstrapShrinkDir + ":baseline", Rule: cmdBootstrapShrinkStaleRule, Detail: err.Error()}}
		}
	}
	previousFiles := make(map[string]bool, len(previous.Files))
	for _, file := range previous.Files {
		previousFiles[file] = true
	}
	currentFiles := make(map[string]bool, len(current.Files))
	for _, file := range current.Files {
		currentFiles[file] = true
	}
	// Renames are one-shot evidence: a pair already recorded by the previous
	// baseline is history and grants nothing here. Only pairs new to this
	// revision are validated and may justify a new path.
	previousRenames := make(map[[2]string]bool, len(previous.Renames))
	for _, rename := range previous.Renames {
		previousRenames[[2]string{rename.From, rename.To}] = true
	}
	renameTargets := make(map[string]bool, len(current.Renames))
	for _, rename := range current.Renames {
		if previousRenames[[2]string{rename.From, rename.To}] {
			continue
		}
		valid := previousFiles[rename.From] && !currentFiles[rename.From] && !previousFiles[rename.To] && currentFiles[rename.To]
		if !valid {
			out = append(out, Finding{ID: cmdBootstrapShrinkDir + ":rename", Rule: cmdBootstrapShrinkStaleRule,
				Detail: fmt.Sprintf("invalid bootstrap rename %q -> %q; old path must exist and be deleted, target must be new", rename.From, rename.To)})
			continue
		}
		renameTargets[rename.To] = true
	}
	for _, file := range missingFiles(current.Files, previousFiles) {
		if renameTargets[file] {
			continue
		}
		out = append(out, Finding{ID: file, Rule: cmdBootstrapShrinkFileRule, Value: 1,
			Detail: "new bootstrap production file; inventory may only shrink"})
		if cmdBootstrapStepFile.MatchString(path.Base(file)) {
			out = append(out, Finding{ID: file + ":step", Rule: cmdBootstrapShrinkStepRule, Value: 1,
				Detail: "new step-numbered bootstrap file; use the owning domain package"})
		}
	}
	if current.TotalLines > previous.TotalLines {
		out = append(out, Finding{ID: cmdBootstrapShrinkDir + ":total_lines", Rule: cmdBootstrapShrinkLinesRule,
			Value: current.TotalLines, Limit: previous.TotalLines, Detail: "bootstrap total production lines may only decrease"})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
