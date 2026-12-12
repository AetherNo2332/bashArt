package architecture

import (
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
	baseline := AppShrinkBaseline{Version: appShrinkBaselineVersion, Files: []string{"internal/app/keep.go"}}
	findings, err := CheckAppShrink(root, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Rule != appShrinkFileNewRule || findings[0].ID != appShrinkNewFileID {
		t.Fatalf("new app file not rejected: %+v", findings)
	}
	if !strings.Contains(findings[0].Detail, "internal/app/new.go") {
		t.Fatalf("new file must be named: %+v", findings[0])
	}
}

func TestAppShrinkIgnoresTestFiles(t *testing.T) {
	root := testBackend(t, map[string]string{
		"internal/app/keep.go":      "package app\nfunc Keep() {}\n",
		"internal/app/keep_test.go": "package app\nfunc TestKeep(t *testing.T) {}\n",
		"internal/app/new_test.go":  "package app\nfunc TestNew(t *testing.T) {}\n",
	})
	baseline := appShrinkBaselineFor(t, root)
	findings, err := CheckAppShrink(root, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("test files are not gated: %+v", findings)
	}
	warnings, err := CheckAppShrinkWarnings(root, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Fatalf("test files must not be reported either: %+v", warnings)
	}
}

func TestAppShrinkIgnoresFileSize(t *testing.T) {
	root := testBackend(t, map[string]string{"internal/app/grow.go": "package app\nfunc Grow() {}\n"})
	baseline := appShrinkBaselineFor(t, root)
	writeAppFile(t, root, "internal/app/grow.go", "package app\n\nfunc Grow() {}\nfunc Added() {}\nfunc Extra() {}\n")
	findings, err := CheckAppShrink(root, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("file size must not be gated: %+v", findings)
	}
	warnings, err := CheckAppShrinkWarnings(root, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Fatalf("file size must not be reported as a metric: %+v", warnings)
	}
}

func TestAppShrinkReportsStaleInventory(t *testing.T) {
	root := testBackend(t, map[string]string{"internal/app/keep.go": "package app\nfunc Keep() {}\n"})
	baseline := appShrinkBaselineFor(t, root)
	if err := os.Remove(filepath.Join(root, "internal/app/keep.go")); err != nil {
		t.Fatal(err)
	}
	findings, err := CheckAppShrink(root, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("a deleted file leaves stale inventory, which is advisory: %+v", findings)
	}
	warnings, err := CheckAppShrinkWarnings(root, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 || warnings[0].Rule != appShrinkStaleRule {
		t.Fatalf("deleted file must still be reported: %+v", warnings)
	}
}

func TestAppShrinkCompareRejectsNewInventoryEntries(t *testing.T) {
	previous := AppShrinkBaseline{Version: appShrinkBaselineVersion, Files: []string{"internal/app/a.go"}}
	for _, tc := range []struct {
		name    string
		current AppShrinkBaseline
		fail    bool
	}{
		{"unchanged", previous, false},
		{"deleted", AppShrinkBaseline{Version: appShrinkBaselineVersion}, false},
		{"new", AppShrinkBaseline{Version: appShrinkBaselineVersion, Files: []string{"internal/app/a.go", "internal/app/b.go"}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := CompareAppShrinkBaselines(previous, tc.current); (len(got) > 0) != tc.fail {
				t.Fatalf("findings: %+v", got)
			}
		})
	}
}

func TestDecodeAppShrinkBaselineAcceptsLegacyManifest(t *testing.T) {
	body := `{"version":1,"allowances":[
		{"id":"internal/app/a.go:lines","value":10,"reason":"r"},
		{"id":"internal/app/a.go:exported_decls","value":2,"reason":"r"},
		{"id":"internal/app/b.go:lines","value":4,"reason":"r"},
		{"id":"internal/app/b_test.go:lines","value":9,"reason":"r"}]}`
	baseline, err := DecodeAppShrinkBaseline([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if baseline.Version != appShrinkBaselineVersion || len(baseline.Files) != 2 {
		t.Fatalf("legacy manifest must collapse to a production file inventory: %+v", baseline)
	}
}

func TestDecodeAppShrinkBaselineRejectsInvalidRows(t *testing.T) {
	for _, body := range []string{
		`{"version":0}`,
		`{"version":2,"files":["internal/app/*.go"]}`,
		`{"version":2,"files":["internal/app/a.go","internal/app/a.go"]}`,
		`{"version":2,"files":["internal/app/testdata/a.go"]}`,
		`{"version":1,"allowances":[{"id":"internal/app/x.go:lines","value":0,"reason":"r"},{"id":"internal/app/x.go:lines","value":1,"reason":"r"}]}`,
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
	if baseline.Target == nil {
		t.Fatal("committed app shrink baseline must carry a decreasing target sentinel")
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
		t.Fatal("committed app tree does not match its inventory:\n" + FormatFindings(report.Findings))
	}
}

func appShrinkBaselineFor(t *testing.T, root string) AppShrinkBaseline {
	t.Helper()
	production, err := ScanAppShrink(root)
	if err != nil {
		t.Fatal(err)
	}
	return AppShrinkBaseline{Version: appShrinkBaselineVersion, Files: production}
}

func writeAppFile(t *testing.T, root, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(name)), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAppShrinkTargetRejectsCountAboveTarget(t *testing.T) {
	root := testBackend(t, map[string]string{
		"internal/app/a.go": "package app\n",
		"internal/app/b.go": "package app\n",
	})
	target := 1
	baseline := AppShrinkBaseline{
		Version: appShrinkBaselineVersion, Target: &target,
		Files: []string{"internal/app/a.go", "internal/app/b.go"},
	}
	report, err := CheckAppShrinkReport(root, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Findings) != 1 || report.Findings[0].Rule != appShrinkTargetRule ||
		report.Findings[0].Value != 2 || report.Findings[0].Limit != 1 {
		t.Fatalf("count above target must fail with actual/limit: %+v", report.Findings)
	}
	if len(report.Warnings) != 0 {
		t.Fatalf("count equal to none of the advisories expected: %+v", report.Warnings)
	}
}

func TestAppShrinkTargetAdvisoryWhenBelowTarget(t *testing.T) {
	root := testBackend(t, map[string]string{"internal/app/a.go": "package app\n"})
	target := 2
	baseline := AppShrinkBaseline{
		Version: appShrinkBaselineVersion, Target: &target,
		Files: []string{"internal/app/a.go"},
	}
	report, err := CheckAppShrinkReport(root, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Findings) != 0 {
		t.Fatalf("being below the target is not a failure: %+v", report.Findings)
	}
	if len(report.Warnings) != 1 || report.Warnings[0].Rule != appShrinkTargetLooseRule {
		t.Fatalf("loose target must be reported as advisory: %+v", report.Warnings)
	}
}

func TestCompareAppShrinkBaselinesTargetOnlyDecreases(t *testing.T) {
	two, one, three := 2, 1, 3
	previous := AppShrinkBaseline{Version: appShrinkBaselineVersion, Target: &two, Files: []string{"internal/app/a.go"}}
	for _, tc := range []struct {
		name     string
		previous AppShrinkBaseline
		current  AppShrinkBaseline
		fail     bool
	}{
		{"lower", previous, AppShrinkBaseline{Version: appShrinkBaselineVersion, Target: &one, Files: previous.Files}, false},
		{"same", previous, AppShrinkBaseline{Version: appShrinkBaselineVersion, Target: &two, Files: previous.Files}, false},
		{"raise", previous, AppShrinkBaseline{Version: appShrinkBaselineVersion, Target: &three, Files: previous.Files}, true},
		{"removed", previous, AppShrinkBaseline{Version: appShrinkBaselineVersion, Files: previous.Files}, true},
		{"first introduction", AppShrinkBaseline{Version: appShrinkBaselineVersion}, AppShrinkBaseline{Version: appShrinkBaselineVersion, Target: &three}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := CompareAppShrinkBaselines(tc.previous, tc.current)
			if (len(got) > 0) != tc.fail {
				t.Fatalf("findings: %+v", got)
			}
			if tc.fail && got[0].Rule != appShrinkTargetLoosenedRule {
				t.Fatalf("wrong rule: %+v", got)
			}
		})
	}
}

func TestDecodeAppShrinkBaselineTarget(t *testing.T) {
	baseline, err := DecodeAppShrinkBaseline([]byte(`{"version":2,"target":0,"files":[]}`))
	if err != nil || baseline.Target == nil || *baseline.Target != 0 {
		t.Fatalf("zero target must be accepted: %+v, %v", baseline, err)
	}
	legacy, err := DecodeAppShrinkBaseline([]byte(`{"version":2,"files":[]}`))
	if err != nil || legacy.Target != nil {
		t.Fatalf("missing target must stay backward compatible: %+v, %v", legacy, err)
	}
	for _, body := range []string{
		`{"version":2,"target":-1,"files":[]}`,
		`{"version":2,"target":1,"files":[]}`,
	} {
		if _, err := DecodeAppShrinkBaseline([]byte(body)); err == nil {
			t.Errorf("invalid app shrink target accepted: %s", body)
		}
	}
}
