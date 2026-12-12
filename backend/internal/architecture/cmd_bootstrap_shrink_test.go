package architecture

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCmdBootstrapShrinkRecursiveProductionScan(t *testing.T) {
	root := testBackend(t, map[string]string{
		"cmd/server/bootstrap/a.go":                       "package bootstrap\r\n\r\n",
		"cmd/server/bootstrap/nested/b.go":                "//go:build windows\n\npackage nested",
		"cmd/server/bootstrap/empty.go":                   "",
		"cmd/server/bootstrap/new_test.go":                "ignored\n",
		"cmd/server/bootstrap/nested/testdata/fixture.go": "ignored\n",
		"cmd/server/bootstrap/third_party/vendor.go":      "ignored\n",
		"cmd/server/bootstrap/node_modules/module.go":     "ignored\n",
		"cmd/server/bootstrap/.hidden/hidden.go":          "ignored\n",
		"cmd/server/bootstrap/readme.md":                  "ignored\n",
		"cmd/server/bootstrap_other/out.go":               "ignored\n",
	})
	got := scanCmdBootstrapForTest(t, root)
	want := []string{"cmd/server/bootstrap/a.go", "cmd/server/bootstrap/empty.go", "cmd/server/bootstrap/nested/b.go"}
	if !reflect.DeepEqual(got.Files, want) || got.TotalLines != 5 {
		t.Fatalf("recursive inventory/physical lines: %+v, want %v / 5", got, want)
	}
	findings, err := CheckCmdBootstrapShrink(root, got)
	if err != nil || len(findings) != 0 {
		t.Fatalf("matching tree rejected: %+v, %v", findings, err)
	}
}

func TestCmdBootstrapShrinkRejectsAdditionsAndStepNames(t *testing.T) {
	root := testBackend(t, map[string]string{"cmd/server/bootstrap/keep.go": "package bootstrap\n"})
	baseline := scanCmdBootstrapForTest(t, root)
	for _, name := range []string{"new.go", "nested/step19_runtime.go"} {
		file := filepath.Join(root, "cmd/server/bootstrap", filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("package bootstrap\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	findings, err := CheckCmdBootstrapShrink(root, baseline)
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range []string{cmdBootstrapShrinkFileRule, cmdBootstrapShrinkStepRule, cmdBootstrapShrinkLinesRule} {
		if !hasRule(findings, rule) {
			t.Errorf("missing %s: %+v", rule, findings)
		}
	}
}

func TestCmdBootstrapShrinkDeletionAndLineReductionMustTightenBaseline(t *testing.T) {
	root := testBackend(t, map[string]string{
		"cmd/server/bootstrap/keep.go":       "package bootstrap\n\n",
		"cmd/server/bootstrap/step17_old.go": "package bootstrap\n",
	})
	baseline := scanCmdBootstrapForTest(t, root)
	if err := os.Remove(filepath.Join(root, "cmd/server/bootstrap/step17_old.go")); err != nil {
		t.Fatal(err)
	}
	findings, err := CheckCmdBootstrapShrink(root, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 2 || !hasRule(findings, cmdBootstrapShrinkStaleRule) {
		t.Fatalf("deleted file and reclaimed lines must tighten baseline: %+v", findings)
	}
	tightened := scanCmdBootstrapForTest(t, root)
	if got := CompareCmdBootstrapShrinkBaselines(baseline, tightened); len(got) != 0 {
		t.Fatalf("tightening rejected: %+v", got)
	}
	if got, err := CheckCmdBootstrapShrink(root, tightened); err != nil || len(got) != 0 {
		t.Fatalf("tightened tree rejected: %+v, %v", got, err)
	}
	if got := CompareCmdBootstrapShrinkBaselines(tightened, baseline); !hasRule(got, cmdBootstrapShrinkFileRule) || !hasRule(got, cmdBootstrapShrinkLinesRule) {
		t.Fatalf("later revision restored reclaimed allowance: %+v", got)
	}
}

func TestCmdBootstrapShrinkRejectsLineGrowthWithoutNewFiles(t *testing.T) {
	root := testBackend(t, map[string]string{"cmd/server/bootstrap/keep.go": "package bootstrap\n"})
	baseline := scanCmdBootstrapForTest(t, root)
	writeAppFile(t, root, "cmd/server/bootstrap/keep.go", "package bootstrap\n// added line\n")
	findings, err := CheckCmdBootstrapShrink(root, baseline)
	if err != nil || len(findings) != 1 || !hasRule(findings, cmdBootstrapShrinkLinesRule) {
		t.Fatalf("same-file line growth escaped: %+v, %v", findings, err)
	}
	// Updating the manifest alongside the code cannot bypass the Git-base check.
	if got := CompareCmdBootstrapShrinkBaselines(baseline, scanCmdBootstrapForTest(t, root)); !hasRule(got, cmdBootstrapShrinkLinesRule) {
		t.Fatalf("increased baseline escaped comparison: %+v", got)
	}
	writeAppFile(t, root, "cmd/server/bootstrap/keep.go", "package bootstrap")
	if got, err := CheckCmdBootstrapShrink(root, baseline); err != nil || len(got) != 0 {
		t.Fatalf("terminal newline must not add a physical line: %+v, %v", got, err)
	}
	writeAppFile(t, root, "cmd/server/bootstrap/keep.go", "")
	if got, err := CheckCmdBootstrapShrink(root, baseline); err != nil || !hasRule(got, cmdBootstrapShrinkStaleRule) {
		t.Fatalf("line-only reduction must tighten baseline: %+v, %v", got, err)
	}
}

func TestCmdBootstrapShrinkCrossRevisionRatchet(t *testing.T) {
	previous := CmdBootstrapShrinkBaseline{Version: 1, Files: []string{"cmd/server/bootstrap/step17_old.go"}, TotalLines: 3000}
	for _, tc := range []struct {
		name    string
		current CmdBootstrapShrinkBaseline
		rule    string
	}{
		{"unchanged legacy step", previous, ""},
		{"deleted", CmdBootstrapShrinkBaseline{Version: 1, Files: []string{}}, ""},
		{"reduced", CmdBootstrapShrinkBaseline{Version: 1, Files: previous.Files, TotalLines: 2500}, ""},
		{"same count replacement", CmdBootstrapShrinkBaseline{Version: 1, Files: []string{"cmd/server/bootstrap/runtime.go"}, TotalLines: 2500}, cmdBootstrapShrinkFileRule},
		{"new step", CmdBootstrapShrinkBaseline{Version: 1, Files: []string{"cmd/server/bootstrap/step18_runtime.go"}, TotalLines: 2500}, cmdBootstrapShrinkStepRule},
		{"increased total", CmdBootstrapShrinkBaseline{Version: 1, Files: previous.Files, TotalLines: 3001}, cmdBootstrapShrinkLinesRule},
		{"invalid version", CmdBootstrapShrinkBaseline{Version: 2}, cmdBootstrapShrinkStaleRule},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := CompareCmdBootstrapShrinkBaselines(previous, tc.current)
			if tc.rule == "" && len(got) != 0 || tc.rule != "" && !hasRule(got, tc.rule) {
				t.Fatalf("cross-revision ratchet: %+v, want rule %q", got, tc.rule)
			}
		})
	}
	terminal := CmdBootstrapShrinkBaseline{Version: 1, Files: previous.Files, TotalLines: 2500}
	if !terminal.TargetsMet() {
		t.Fatal("terminal target boundary not recognized")
	}
	regrown := terminal
	regrown.TotalLines++
	if regrown.TargetsMet() || !hasRule(CompareCmdBootstrapShrinkBaselines(terminal, regrown), cmdBootstrapShrinkLinesRule) {
		t.Fatal("terminal line cap unlocked after target reached")
	}
	below := terminal
	below.TotalLines = 100
	if !hasRule(CompareCmdBootstrapShrinkBaselines(below, terminal), cmdBootstrapShrinkLinesRule) {
		t.Fatal("terminal target must not restore reclaimed lines")
	}
	terminal.Files = make([]string, CmdBootstrapShrinkFileCap+1)
	if terminal.TargetsMet() {
		t.Fatal("terminal file cap not enforced")
	}
}

func TestDecodeCmdBootstrapShrinkBaseline(t *testing.T) {
	for _, body := range []string{
		`{`, `{"version":0}`, `{"version":1,"total_lines":-1}`,
		`{"version":1,"files":[],"total_lines":1}`,
		`{"version":1,"files":["cmd/server/bootstrap/*.go"]}`,
		`{"version":1,"files":["cmd/server/bootstrap/a_test.go"]}`,
		`{"version":1,"files":["cmd/server/bootstrap/../escape.go"]}`,
		`{"version":1,"files":["cmd/server/bootstrap/nested/.cache/a.go"]}`,
		`{"version":1,"files":["cmd/server/bootstrap/node_modules/a.go"]}`,
		`{"version":1,"files":["cmd/server/bootstrap/a.go","cmd/server/bootstrap/a.go"]}`,
	} {
		if _, err := DecodeCmdBootstrapShrinkBaseline([]byte(body)); err == nil {
			t.Errorf("invalid baseline accepted: %s", body)
		}
	}
	b, err := DecodeCmdBootstrapShrinkBaseline([]byte(`{"version":1,"files":["cmd/server/bootstrap/b.go","cmd/server/bootstrap/a.go"],"total_lines":4}`))
	if err != nil || b.TotalLines != 4 || !reflect.DeepEqual(b.Files, []string{"cmd/server/bootstrap/a.go", "cmd/server/bootstrap/b.go"}) {
		t.Fatalf("valid baseline decode/sort: %+v, %v", b, err)
	}
}

func TestCmdBootstrapShrinkMissingDirectory(t *testing.T) {
	root := testBackend(t, map[string]string{})
	b := scanCmdBootstrapForTest(t, root)
	if len(b.Files) != 0 || b.TotalLines != 0 {
		t.Fatalf("missing bootstrap must be empty: %+v", b)
	}
	if findings, err := CheckCmdBootstrapShrink(root, b); err != nil || len(findings) != 0 {
		t.Fatalf("empty bootstrap rejected: %+v, %v", findings, err)
	}
}

// Like the app guard, compare the working manifest with committed source, so an
// uncommitted source reduction cannot prematurely ratchet the committed tree.
func TestCmdBootstrapShrinkBaselineMatchesHEAD(t *testing.T) {
	body, err := os.ReadFile("cmd_bootstrap_shrink_baseline.json")
	if err != nil {
		t.Fatal(err)
	}
	baseline, err := DecodeCmdBootstrapShrinkBaseline(body)
	if err != nil {
		t.Fatal(err)
	}
	findings, err := CheckCmdBootstrapShrink(cmdBootstrapRevisionForTest(t, "HEAD"), baseline)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) > 0 {
		t.Fatal("committed bootstrap tree does not match its baseline:\n" + FormatFindings(findings))
	}
}

// Opt-in trusted-revision generation; never refresh from an uncommitted tree.
// ARCH_CMD_BOOTSTRAP_SHRINK_REV=<sha> go test ./internal/architecture
//
//	-run '^TestWriteCmdBootstrapShrinkBaselineFromRevision$' -count=1
func TestWriteCmdBootstrapShrinkBaselineFromRevision(t *testing.T) {
	rev := strings.TrimSpace(os.Getenv("ARCH_CMD_BOOTSTRAP_SHRINK_REV"))
	if rev == "" {
		t.Skip("set ARCH_CMD_BOOTSTRAP_SHRINK_REV to a reviewed revision to generate the bootstrap baseline")
	}
	baseline := scanCmdBootstrapForTest(t, cmdBootstrapRevisionForTest(t, rev))
	body, err := json.MarshalIndent(baseline, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("cmd_bootstrap_shrink_baseline.json", append(body, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote %d production files / %d lines from %s", len(baseline.Files), baseline.TotalLines, rev)
}

func scanCmdBootstrapForTest(t *testing.T, root string) CmdBootstrapShrinkBaseline {
	t.Helper()
	baseline, err := ScanCmdBootstrapShrink(root)
	if err != nil {
		t.Fatal(err)
	}
	return baseline
}

func cmdBootstrapRevisionForTest(t *testing.T, rev string) string {
	t.Helper()
	if strings.Trim(rev, "0") == "" || strings.HasPrefix(rev, "-") {
		t.Fatalf("invalid revision %q", rev)
	}
	root, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		t.Fatalf("git root: %v", err)
	}
	archive, err := exec.Command("git", "-C", strings.TrimSpace(string(root)), "archive", rev, "backend").Output()
	if err != nil {
		t.Fatalf("git archive %s: %v", rev, err)
	}
	dir := t.TempDir()
	if err := extractTar(archive, dir); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "backend")
}

func TestCmdBootstrapShrinkRenameEvidence(t *testing.T) {
	const old = "cmd/server/bootstrap/step17_old.go"
	const next = "cmd/server/bootstrap/runtime.go"
	previous := CmdBootstrapShrinkBaseline{Version: 1, Files: []string{old}, TotalLines: 100}
	valid := CmdBootstrapShrinkBaseline{Version: 1, Files: []string{next}, TotalLines: 100, Renames: []CmdBootstrapRename{{From: old, To: next}}}
	if got := CompareCmdBootstrapShrinkBaselines(previous, valid); len(got) != 0 {
		t.Fatalf("valid rename rejected: %+v", got)
	}
	historical := CmdBootstrapShrinkBaseline{Version: 1, Files: []string{next}, TotalLines: 100, Renames: []CmdBootstrapRename{{From: old, To: next}}}
	if got := CompareCmdBootstrapShrinkBaselines(historical, historical); len(got) != 0 {
		t.Fatalf("historical rename revalidated: %+v", got)
	}
	replayed := CmdBootstrapShrinkBaseline{Version: 1, Files: []string{old}, TotalLines: 100, Renames: []CmdBootstrapRename{{From: old, To: next}}}
	if got := CompareCmdBootstrapShrinkBaselines(historical, replayed); !hasRule(got, cmdBootstrapShrinkFileRule) {
		t.Fatalf("replayed rename must not justify the old path: %+v", got)
	}
	for _, tc := range []struct {
		name    string
		current CmdBootstrapShrinkBaseline
		rule    string
	}{
		{"missing evidence", CmdBootstrapShrinkBaseline{Version: 1, Files: []string{next}, TotalLines: 100}, cmdBootstrapShrinkFileRule},
		{"source retained", CmdBootstrapShrinkBaseline{Version: 1, Files: []string{old, next}, TotalLines: 100, Renames: []CmdBootstrapRename{{From: old, To: next}}}, cmdBootstrapShrinkStaleRule},
		{"target existed", CmdBootstrapShrinkBaseline{Version: 1, Files: []string{next}, TotalLines: 100, Renames: []CmdBootstrapRename{{From: "cmd/server/bootstrap/keep.go", To: next}}}, cmdBootstrapShrinkStaleRule},
		{"step target", CmdBootstrapShrinkBaseline{Version: 1, Files: []string{"cmd/server/bootstrap/step18_runtime.go"}, TotalLines: 100, Renames: []CmdBootstrapRename{{From: old, To: "cmd/server/bootstrap/step18_runtime.go"}}}, cmdBootstrapShrinkStaleRule},
		{"duplicate", CmdBootstrapShrinkBaseline{Version: 1, Files: []string{next}, TotalLines: 100, Renames: []CmdBootstrapRename{{From: old, To: next}, {From: old, To: next}}}, cmdBootstrapShrinkStaleRule},
		{"line growth", CmdBootstrapShrinkBaseline{Version: 1, Files: []string{next}, TotalLines: 101, Renames: []CmdBootstrapRename{{From: old, To: next}}}, cmdBootstrapShrinkLinesRule},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := CompareCmdBootstrapShrinkBaselines(previous, tc.current)
			if !hasRule(got, tc.rule) {
				t.Fatalf("want %s, got %+v", tc.rule, got)
			}
		})
	}
}
