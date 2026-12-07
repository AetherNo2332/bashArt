package architecture

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppShrinkRejectsNewFile(t *testing.T) {
	root := testBackend(t, map[string]string{
		"internal/app/keep.go": "package app\nfunc Keep() {}\n",
		"internal/app/new.go":  "package app\n",
	})
	baseline := appShrinkBaselineFor(t, root, "internal/app/keep.go")
	findings, err := CheckAppShrink(root, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Rule != appShrinkFileNewRule || findings[0].ID != "internal/app:file:new" {
		t.Fatalf("new app file not rejected: %+v", findings)
	}
	if !strings.Contains(findings[0].Detail, "internal/app/new.go") {
		t.Fatalf("new file must be named: %+v", findings[0])
	}
}

func TestAppShrinkWarnsOnNewTestFile(t *testing.T) {
	root := testBackend(t, map[string]string{
		"internal/app/keep.go":      "package app\nfunc Keep() {}\n",
		"internal/app/keep_test.go": "package app\nfunc TestKeep(t *testing.T) {}\n",
	})
	baseline := appShrinkBaselineFor(t, root, "internal/app/keep.go")
	findings, err := CheckAppShrink(root, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("a new app test file is advisory, not a hard failure: %+v", findings)
	}
	warnings, err := CheckAppShrinkWarnings(root, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 || warnings[0].Rule != appShrinkFileNewRule || warnings[0].ID != "internal/app:test:file:new" {
		t.Fatalf("new app test file must still be reported: %+v", warnings)
	}
}

func TestAppShrinkWarnsOnLineGrowth(t *testing.T) {
	root := testBackend(t, map[string]string{"internal/app/grow.go": "package app\nfunc Grow() {}\n"})
	baseline := appShrinkBaselineFor(t, root, "internal/app/grow.go")
	writeAppFile(t, root, "internal/app/grow.go", "package app\n\nfunc Grow() {}\n")
	findings, err := CheckAppShrink(root, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("line growth is advisory, not a hard failure: %+v", findings)
	}
	warnings, err := CheckAppShrinkWarnings(root, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 || warnings[0].Rule != appShrinkLinesRule || warnings[0].ID != "internal/app/grow.go:lines" {
		t.Fatalf("line growth must still be reported: %+v", warnings)
	}
}

func TestAppShrinkWarnsOnExportGrowth(t *testing.T) {
	root := testBackend(t, map[string]string{"internal/app/exports.go": "package app\nfunc Existing() {}\n"})
	baseline := appShrinkBaselineFor(t, root, "internal/app/exports.go")
	writeAppFile(t, root, "internal/app/exports.go", "package app\nfunc Existing() {}\nfunc Added() {}\n")
	findings, err := CheckAppShrink(root, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("export growth is advisory, not a hard failure: %+v", findings)
	}
	warnings, err := CheckAppShrinkWarnings(root, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if !hasID(warnings, "internal/app/exports.go:exported_decls") {
		t.Fatalf("exported declaration growth must still be reported: %+v", warnings)
	}
}

func TestAppShrinkCountsMethodsTypesVarsAndConsts(t *testing.T) {
	root := testBackend(t, map[string]string{"internal/app/exports.go": `package app
type Exported struct{}
type hidden struct{}
func (Exported) Method() {}
func (hidden) method() {}
var ExportedVar int
var hiddenVar int
const (
	ExportedA = 1
	hiddenB = 2
)
`})
	metrics, err := ScanAppShrink(root)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, metric := range metrics {
		got[metric.ID] = metric.Value
	}
	if got["internal/app/exports.go:exported_decls"] != 4 {
		t.Fatalf("exported declaration count = %d, want 4: %+v", got["internal/app/exports.go:exported_decls"], metrics)
	}
}

func TestAppShrinkTestFilesHaveLinesButNoExportMetric(t *testing.T) {
	root := testBackend(t, map[string]string{"internal/app/keep_test.go": "package app\nfunc TestKeep(t *testing.T) {}\n"})
	metrics, err := ScanAppShrink(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(metrics) != 1 || metrics[0].ID != "internal/app/keep_test.go:lines" {
		t.Fatalf("test files must be frozen by lines only: %+v", metrics)
	}
}

func TestAppShrinkWarnsWhenAllowanceIsStale(t *testing.T) {
	root := testBackend(t, map[string]string{"internal/app/shrink.go": "package app\n\nfunc Shrink() {}\n"})
	baseline := appShrinkBaselineFor(t, root, "internal/app/shrink.go")
	writeAppFile(t, root, "internal/app/shrink.go", "package app\nfunc Shrink() {}\n")
	findings, err := CheckAppShrink(root, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("a stale allowance is advisory, not a hard failure: %+v", findings)
	}
	warnings, err := CheckAppShrinkWarnings(root, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 || warnings[0].Rule != "stale_baseline" || warnings[0].ID != "internal/app/shrink.go:lines" {
		t.Fatalf("stale allowance must still be reported: %+v", warnings)
	}
}

func TestAppShrinkAllowsLoweredBaselineAfterDeletion(t *testing.T) {
	root := testBackend(t, map[string]string{"internal/app/shrink.go": "package app\n\nfunc Shrink() {}\n"})
	baseline := appShrinkBaselineFor(t, root, "internal/app/shrink.go")
	writeAppFile(t, root, "internal/app/shrink.go", "package app\nfunc Shrink() {}\n")
	lowerAppShrinkAllowance(&baseline, "internal/app/shrink.go:lines", 2)
	findings, err := CheckAppShrink(root, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("legal deletion with lowered baseline must pass: %+v", findings)
	}
}

func TestAppShrinkRequiresRemovingAllowanceForDeletedFile(t *testing.T) {
	root := testBackend(t, map[string]string{"internal/app/keep.go": "package app\nfunc Keep() {}\n"})
	baseline := appShrinkBaselineFor(t, root, "internal/app/keep.go")
	if err := os.Remove(filepath.Join(root, "internal/app/keep.go")); err != nil {
		t.Fatal(err)
	}
	findings, err := CheckAppShrink(root, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("a deleted file leaves stale allowances, which are advisory: %+v", findings)
	}
	warnings, err := CheckAppShrinkWarnings(root, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 2 || !hasRule(warnings, "stale_baseline") {
		t.Fatalf("deleted file allowances must still be reported: %+v", warnings)
	}
}

func TestAppShrinkCompareRejectsNewAndIncreasedAllowances(t *testing.T) {
	previous := AppShrinkBaseline{Version: 1, Allowances: []AppShrinkAllowance{{ID: "internal/app/a.go:lines", Value: 10, Reason: "existing"}}}
	for _, tc := range []struct {
		name    string
		current AppShrinkBaseline
		fail    bool
	}{
		{"unchanged", previous, false},
		{"deleted", AppShrinkBaseline{Version: 1}, false},
		{"lowered", AppShrinkBaseline{Version: 1, Allowances: []AppShrinkAllowance{{ID: "internal/app/a.go:lines", Value: 9, Reason: "shrink"}}}, false},
		{"increased", AppShrinkBaseline{Version: 1, Allowances: []AppShrinkAllowance{{ID: "internal/app/a.go:lines", Value: 11, Reason: "grow"}}}, true},
		{"new", AppShrinkBaseline{Version: 1, Allowances: []AppShrinkAllowance{{ID: "internal/app/a.go:lines", Value: 10, Reason: "existing"}, {ID: "internal/app/b.go:lines", Value: 1, Reason: "new"}}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := CompareAppShrinkBaselines(previous, tc.current); (len(got) > 0) != tc.fail {
				t.Fatalf("findings: %+v", got)
			}
		})
	}
}

func TestDecodeAppShrinkBaselineRejectsInvalidRows(t *testing.T) {
	for _, body := range []string{
		`{"version":0}`,
		`{"version":1,"allowances":[{"id":"internal/app/*.go:lines","value":1,"reason":"r"}]}`,
		`{"version":1,"allowances":[{"id":"internal/app/x.go:lines","value":0,"reason":"r"}]}`,
		`{"version":1,"allowances":[{"id":"internal/app/x.go:lines","value":1,"reason":" "}]}`,
		`{"version":1,"allowances":[{"id":"internal/app/x.go:lines","value":1,"reason":"r"},{"id":"internal/app/x.go:lines","value":1,"reason":"r"}]}`,
		`{"version":1,"allowances":[{"id":"internal/app/x_test.go:exported_decls","value":1,"reason":"r"}]}`,
	} {
		if _, err := DecodeAppShrinkBaseline([]byte(body)); err == nil {
			t.Errorf("invalid app shrink baseline accepted: %s", body)
		}
	}
}

func TestAppShrinkBaselineMatchesHEAD(t *testing.T) {
	body, err := os.ReadFile("app_shrink_baseline.json")
	if err != nil {
		t.Fatal(err)
	}
	baseline, err := DecodeAppShrinkBaseline(body)
	if err != nil {
		t.Fatal(err)
	}
	root, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		t.Fatalf("git root: %v", err)
	}
	archive, err := exec.Command("git", "-C", strings.TrimSpace(string(root)), "archive", "HEAD", "backend").Output()
	if err != nil {
		t.Fatalf("git archive HEAD: %v", err)
	}
	dir := t.TempDir()
	if err := extractTar(archive, dir); err != nil {
		t.Fatal(err)
	}
	report, err := CheckAppShrinkReport(filepath.Join(dir, "backend"), baseline)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Warnings) > 0 {
		t.Logf("app shrink advisories:\n%s", FormatFindings(report.Warnings))
	}
	if len(report.Findings) > 0 {
		t.Fatal("committed app tree does not match its baseline:\n" + FormatFindings(report.Findings))
	}
}

func appShrinkBaselineFor(t *testing.T, root string, files ...string) AppShrinkBaseline {
	t.Helper()
	metrics, err := ScanAppShrink(root)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{}
	for _, file := range files {
		want[file] = true
	}
	baseline := AppShrinkBaseline{Version: 1}
	for _, metric := range metrics {
		file, _, _, _ := parseAppShrinkID(metric.ID)
		if want[file] {
			baseline.Allowances = append(baseline.Allowances, AppShrinkAllowance{ID: metric.ID, Value: metric.Value, Reason: "fixture"})
		}
	}
	return baseline
}

func writeAppFile(t *testing.T, root, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(name)), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func lowerAppShrinkAllowance(baseline *AppShrinkBaseline, id string, value int) {
	for i := range baseline.Allowances {
		if baseline.Allowances[i].ID == id {
			baseline.Allowances[i].Value = value
		}
	}
}

func TestAppShrinkBaselineIsCanonicalJSON(t *testing.T) {
	body, err := os.ReadFile("app_shrink_baseline.json")
	if err != nil {
		t.Fatal(err)
	}
	var baseline AppShrinkBaseline
	if err := json.Unmarshal(body, &baseline); err != nil {
		t.Fatal(err)
	}
	if len(baseline.Allowances) < 100 {
		t.Fatalf("app shrink baseline unexpectedly small: %d", len(baseline.Allowances))
	}
}
