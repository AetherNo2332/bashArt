package architecture

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

const (
	appShrinkDir           = "internal/app"
	appShrinkFileNewRule   = "app_shrink_file_new"
	appShrinkLinesRule     = "app_shrink_file_lines"
	appShrinkExportsRule   = "app_shrink_exported_decls"
	appShrinkLinesSuffix   = ":lines"
	appShrinkExportsSuffix = ":exported_decls"
)

// AppShrinkAllowance freezes one app metric at a reviewed value. The app
// package is being emptied into domain packages and cmd/server; every file
// metric may only stay the same or decrease.
type AppShrinkAllowance struct {
	ID     string `json:"id"`
	Value  int    `json:"value"`
	Reason string `json:"reason"`
}

type AppShrinkBaseline struct {
	Version    int                  `json:"version"`
	Allowances []AppShrinkAllowance `json:"allowances"`
}

// DecodeAppShrinkBaseline validates the app-only ratchet manifest. Test files
// are registered for line count but deliberately have no exported-declaration
// metric: Go's TestXxx convention makes exported test helpers ambiguous, while
// any line growth is still caught by the line metric.
func DecodeAppShrinkBaseline(body []byte) (AppShrinkBaseline, error) {
	var baseline AppShrinkBaseline
	if err := json.Unmarshal(body, &baseline); err != nil {
		return baseline, err
	}
	if baseline.Version != 1 {
		return baseline, fmt.Errorf("app shrink baseline version must be 1")
	}
	seen := make(map[string]bool)
	for _, row := range baseline.Allowances {
		rel, _, metric, ok := parseAppShrinkID(row.ID)
		if !ok || strings.ContainsAny(row.ID, "*?") || strings.TrimSpace(row.Reason) == "" || seen[row.ID] {
			return baseline, fmt.Errorf("invalid or duplicate app shrink allowance %q", row.ID)
		}
		if metric == "lines" && row.Value < 1 {
			return baseline, fmt.Errorf("app shrink line allowance %q must be positive", row.ID)
		}
		if metric == "exported_decls" && row.Value < 0 {
			return baseline, fmt.Errorf("app shrink exported declaration allowance %q must not be negative", row.ID)
		}
		if metric == "exported_decls" && strings.HasSuffix(rel, "_test.go") {
			return baseline, fmt.Errorf("test files do not have exported declaration allowances: %q", row.ID)
		}
		seen[row.ID] = true
	}
	return baseline, nil
}

func parseAppShrinkID(id string) (string, string, string, bool) {
	if !strings.HasPrefix(id, appShrinkDir+"/") {
		return "", "", "", false
	}
	rel, suffix, metric := "", "", ""
	switch {
	case strings.HasSuffix(id, appShrinkLinesSuffix):
		rel, suffix, metric = strings.TrimSuffix(id, appShrinkLinesSuffix), appShrinkLinesSuffix, "lines"
	case strings.HasSuffix(id, appShrinkExportsSuffix):
		rel, suffix, metric = strings.TrimSuffix(id, appShrinkExportsSuffix), appShrinkExportsSuffix, "exported_decls"
	default:
		return "", "", "", false
	}
	rel = strings.TrimPrefix(rel, appShrinkDir+"/")
	if rel == "" || strings.ContainsAny(rel, `\`) || strings.Contains(rel, "..") || path.IsAbs(rel) || !strings.HasSuffix(rel, ".go") {
		return "", "", "", false
	}
	if dir := path.Dir(rel); dir != "." {
		for _, part := range strings.Split(dir, "/") {
			if part == "testdata" || part == "third_party" || strings.HasPrefix(part, ".") {
				return "", "", "", false
			}
		}
	}
	file := path.Join(appShrinkDir, rel)
	if id != file+suffix {
		return "", "", "", false
	}
	return file, suffix, metric, true
}

// ScanAppShrink reports the current app metrics without applying a baseline.
// It includes _test.go files because tests are app growth too, but skips
// testdata and hidden directories like the production scanner.
func ScanAppShrink(backendRoot string) ([]Finding, error) {
	dir := filepath.Join(backendRoot, filepath.FromSlash(appShrinkDir))
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return nil, nil
	}
	out := []Finding{}
	err := filepath.WalkDir(dir, func(file string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if file != dir && (entry.Name() == "testdata" || entry.Name() == "third_party" || strings.HasPrefix(entry.Name(), ".") || entry.Name() == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(entry.Name(), ".go") {
			return nil
		}
		rel, err := filepath.Rel(backendRoot, file)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		body, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), file, body, 0)
		if err != nil {
			return err
		}
		out = append(out, Finding{
			ID: rel + appShrinkLinesSuffix, Rule: appShrinkLinesRule, Value: physicalLineCount(body),
			Detail: "app file lines exceed the frozen allowance; prefer moving additions to their owning domain package",
		})
		if !strings.HasSuffix(rel, "_test.go") {
			out = append(out, Finding{
				ID: rel + appShrinkExportsSuffix, Rule: appShrinkExportsRule, Value: exportedDeclCount(parsed),
				Detail: "app exported declarations exceed the frozen allowance; prefer moving APIs to their owning domain package",
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// AppShrinkReport separates the one hard rule from the advisory ones.
//
// Hard: internal/app must not gain production files. That is the actual
// anti-permanence gate; everything else is a nudge so contributors notice
// they are growing the layer that is being dismantled. A new _test.go is
// advisory because tests follow the code they cover and cannot move out
// before that code does.
type AppShrinkReport struct {
	Findings []Finding
	Warnings []Finding
}

// CheckAppShrink returns only the hard findings (new app files and unregistered
// metrics). Growth is advisory; use CheckAppShrinkReport for the full picture.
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
// Existing files may grow by a few lines without failing; the growth is
// reported so reviewers can ask whether it belongs in a domain package.
func CheckAppShrinkReport(backendRoot string, baseline AppShrinkBaseline) (AppShrinkReport, error) {
	metrics, err := ScanAppShrink(backendRoot)
	if err != nil {
		return AppShrinkReport{}, err
	}
	allowed := make(map[string]AppShrinkAllowance, len(baseline.Allowances))
	registered := make(map[string]bool, len(baseline.Allowances))
	for _, row := range baseline.Allowances {
		allowed[row.ID] = row
		if file, _, _, ok := parseAppShrinkID(row.ID); ok {
			registered[file] = true
		}
	}
	current := make(map[string]Finding, len(metrics))
	findings := []Finding{}
	warnings := []Finding{}
	newProdFiles := map[string]bool{}
	newTestFiles := map[string]bool{}
	for _, metric := range metrics {
		current[metric.ID] = metric
		file, _, _, ok := parseAppShrinkID(metric.ID)
		if !ok {
			return AppShrinkReport{}, fmt.Errorf("invalid app shrink metric %q", metric.ID)
		}
		if !registered[file] {
			if strings.HasSuffix(file, "_test.go") {
				newTestFiles[file] = true
			} else {
				newProdFiles[file] = true
			}
			continue
		}
		row, ok := allowed[metric.ID]
		if !ok {
			findings = append(findings, Finding{
				ID: metric.ID, Rule: metric.Rule, Value: metric.Value,
				Detail: "app metric is missing from the baseline; restore the reviewed HEAD allowance",
			})
			continue
		}
		if metric.Value > row.Value {
			metric.Limit = row.Value
			metric.Detail = fmt.Sprintf("%s grew from %d to %d; prefer moving the addition to its owning domain package (advisory)", metric.Detail, row.Value, metric.Value)
			warnings = append(warnings, metric)
		}
		if metric.Value < row.Value {
			warnings = append(warnings, Finding{
				ID: metric.ID, Rule: "stale_baseline", Value: metric.Value, Limit: row.Value,
				Detail: "app shrink allowance is above the current value; consider lowering it (advisory)",
			})
		}
	}
	if len(newProdFiles) > 0 {
		names := make([]string, 0, len(newProdFiles))
		for rel := range newProdFiles {
			names = append(names, rel)
		}
		sort.Strings(names)
		findings = append(findings, Finding{
			ID: appShrinkDir + ":file:new", Rule: appShrinkFileNewRule, Value: len(names),
			Detail: "new app production files: " + strings.Join(names, ", ") + "; add code to its owning domain package and compose it from cmd/server",
		})
	}
	if len(newTestFiles) > 0 {
		names := make([]string, 0, len(newTestFiles))
		for rel := range newTestFiles {
			names = append(names, rel)
		}
		sort.Strings(names)
		warnings = append(warnings, Finding{
			ID: appShrinkDir + ":test:file:new", Rule: appShrinkFileNewRule, Value: len(names),
			Detail: "new app test files: " + strings.Join(names, ", ") + "; tests should follow their code out of app (advisory)",
		})
	}
	for _, row := range baseline.Allowances {
		if _, ok := current[row.ID]; ok {
			continue
		}
		warnings = append(warnings, Finding{
			ID: row.ID, Rule: "stale_baseline", Limit: row.Value,
			Detail: "app file was deleted or shrunk away; remove its stale allowance (advisory)",
		})
	}
	sort.Slice(findings, func(i, j int) bool { return findings[i].ID < findings[j].ID })
	sort.Slice(warnings, func(i, j int) bool { return warnings[i].ID < warnings[j].ID })
	return AppShrinkReport{Findings: findings, Warnings: warnings}, nil
}

// CompareAppShrinkBaselines prevents a change from growing app code and its
// allowance together. Deletions and lower values are allowed; new rows are not.
func CompareAppShrinkBaselines(previous, current AppShrinkBaseline) []Finding {
	out := []Finding{}
	if previous.Version != 1 || current.Version != 1 {
		return []Finding{{ID: "app_shrink_baseline", Rule: "app_shrink_baseline_change", Detail: "both app shrink baseline versions must be 1", Value: 0, Limit: 1}}
	}
	old := make(map[string]AppShrinkAllowance, len(previous.Allowances))
	for _, row := range previous.Allowances {
		old[row.ID] = row
	}
	for _, row := range current.Allowances {
		before, ok := old[row.ID]
		if !ok || row.Value > before.Value {
			limit := 0
			if ok {
				limit = before.Value
			}
			out = append(out, Finding{
				ID: row.ID, Rule: "app_shrink_baseline_change", Value: row.Value, Limit: limit,
				Detail: "new or increased app shrink allowance",
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func physicalLineCount(body []byte) int {
	return len(strings.Split(strings.TrimSuffix(string(body), "\n"), "\n"))
}

func exportedDeclCount(file *ast.File) int {
	count := 0
	for _, decl := range file.Decls {
		switch typed := decl.(type) {
		case *ast.FuncDecl:
			if ast.IsExported(typed.Name.Name) {
				count++
			}
		case *ast.GenDecl:
			for _, spec := range typed.Specs {
				switch item := spec.(type) {
				case *ast.TypeSpec:
					if ast.IsExported(item.Name.Name) {
						count++
					}
				case *ast.ValueSpec:
					for _, name := range item.Names {
						if ast.IsExported(name.Name) {
							count++
						}
					}
				}
			}
		}
	}
	return count
}
