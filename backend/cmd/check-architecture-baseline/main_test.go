package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"yingce/backend/internal/architecture"
)

func TestRejectsMissingBase(t *testing.T) {
	for _, base := range []string{"", "0000000000000000000000000000000000000000", "missing-revision-for-test"} {
		if run(base, false) == nil {
			t.Fatalf("accepted %q", base)
		}
	}
}

func TestAppShrinkRejectsNewFileAgainstBase(t *testing.T) {
	root := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		target := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init")
	git("config", "user.email", "fixture@example.invalid")
	git("config", "user.name", "Fixture")
	write("backend/go.mod", "module yingce/backend\n\ngo 1.25.0\n")
	write("backend/internal/architecture/baseline.json", `{"version":1,"allowances":[]}`)
	write("backend/internal/architecture/baseline-moves.json", `[]`)
	write("backend/internal/app/shrink.go", "package app\nfunc Keep() {}\n")
	appBaseline := `{"version":2,"files":["internal/app/shrink.go"]}`
	write("backend/internal/architecture/app_shrink_baseline.json", appBaseline)
	write("backend/internal/architecture/capability_dependency_baseline.json", `{"version":1,"allowances":[]}`)
	write("backend/internal/architecture/handler_service_ratchet.json", `{"version":1,"allowances":[]}`)
	writeEmptyCmdManifests(write)
	git("add", ".")
	git("commit", "-m", "base")
	base := git("rev-parse", "HEAD")
	before, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(before)
	if err := run(base, false); err != nil {
		t.Fatal(err)
	}
	write("backend/internal/app/added.go", "package app\nfunc Added() {}\n")
	if run(base, false) == nil {
		t.Fatal("a new app file passed the cross-revision check")
	}
}

func TestAppShrinkExistingFileGrowthIsIgnored(t *testing.T) {
	root := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		target := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init")
	git("config", "user.email", "fixture@example.invalid")
	git("config", "user.name", "Fixture")
	write("backend/go.mod", "module yingce/backend\n\ngo 1.25.0\n")
	write("backend/internal/architecture/baseline.json", `{"version":1,"allowances":[]}`)
	write("backend/internal/architecture/baseline-moves.json", `[]`)
	write("backend/internal/app/shrink.go", "package app\nfunc Keep() {}\n")
	appBaseline := `{"version":2,"files":["internal/app/shrink.go"]}`
	write("backend/internal/architecture/app_shrink_baseline.json", appBaseline)
	write("backend/internal/architecture/capability_dependency_baseline.json", `{"version":1,"allowances":[]}`)
	write("backend/internal/architecture/handler_service_ratchet.json", `{"version":1,"allowances":[]}`)
	writeEmptyCmdManifests(write)
	git("add", ".")
	git("commit", "-m", "base")
	base := git("rev-parse", "HEAD")
	before, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(before)
	write("backend/internal/app/shrink.go", "package app\nfunc Keep() {}\n\nfunc Added() {}\nfunc Extra() {}\n")
	if err := run(base, false); err != nil {
		t.Fatalf("existing-file size must not be gated, got: %v", err)
	}
}

func TestMoveScansBothGitRevisions(t *testing.T) {
	root := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		target := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init")
	git("config", "user.email", "fixture@example.invalid")
	git("config", "user.name", "Fixture")
	write("backend/go.mod", "module yingce/backend\n\ngo 1.25.0\n")
	write("backend/internal/architecture/app_shrink_baseline.json", `{"version":1,"allowances":[]}`)
	write("backend/internal/architecture/capability_dependency_baseline.json", `{"version":1,"allowances":[]}`)
	write("backend/internal/architecture/handler_service_ratchet.json", `{"version":1,"allowances":[]}`)
	writeEmptyCmdManifests(write)
	code := "package canvas\nfunc long() {\n" + strings.Repeat("// existing debt\n", 125) + "}\n"
	write("backend/internal/canvas/old.go", code)
	baseline := func(file string) string {
		return `{"version":1,"allowances":[{"id":"internal/canvas/` + file + `.go:func:long:lines","max":127,"reason":"existing"}]}`
	}
	write("backend/internal/architecture/baseline.json", baseline("old"))
	git("add", ".")
	git("commit", "-m", "base")
	base := git("rev-parse", "HEAD")
	if err := os.Rename(filepath.Join(root, "backend/internal/canvas/old.go"), filepath.Join(root, "backend/internal/canvas/new.go")); err != nil {
		t.Fatal(err)
	}
	write("backend/internal/architecture/baseline.json", baseline("new"))
	write("backend/internal/architecture/baseline-moves.json", `[{"from":"internal/canvas/old.go:func:long:lines","to":"internal/canvas/new.go:func:long:lines","reason":"extract"}]`)
	before, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(before)
	if err = run(base, false); err != nil {
		t.Fatal(err)
	}
	write("backend/internal/canvas/old.go", code)
	if run(base, false) == nil {
		t.Fatal("move accepted while old debt remains")
	}
}

type repoFixture struct {
	root  string
	write func(string, string)
	git   func(...string) string
}

// newRepoFixture builds a minimal backend repository with the required baseline
// files. It changes into the fixture because the command resolves the Git root
// and backend directory from the working directory.
func newRepoFixture(t *testing.T) *repoFixture {
	t.Helper()
	root := t.TempDir()
	f := &repoFixture{root: root}
	f.write = func(name, body string) {
		t.Helper()
		target := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	f.git = func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	f.git("init")
	f.git("config", "user.email", "fixture@example.invalid")
	f.git("config", "user.name", "Fixture")
	f.write("backend/go.mod", "module yingce/backend\n\ngo 1.25.0\n")
	f.write("backend/internal/architecture/baseline.json", `{"version":1,"allowances":[]}`)
	f.write("backend/internal/architecture/baseline-moves.json", `[]`)
	f.write("backend/internal/architecture/app_shrink_baseline.json", `{"version":2,"files":[]}`)
	f.write("backend/internal/architecture/capability_dependency_baseline.json", `{"version":1,"allowances":[]}`)
	f.write("backend/internal/architecture/handler_service_ratchet.json", `{"version":1,"allowances":[]}`)
	writeEmptyCmdManifests(f.write)
	before, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(before) })
	return f
}

func (f *repoFixture) commit() string {
	f.git("add", ".")
	f.git("commit", "-m", "base")
	return f.git("rev-parse", "HEAD")
}

func TestCapabilityDependencyRejectsUnlistedAndStaleEntries(t *testing.T) {
	f := newRepoFixture(t)
	baseline := `{"version":1,"allowances":[` +
		`{"id":"internal/task/legacy.go->yingce/backend/internal/canvas","reason":"existing"},` +
		`{"id":"internal/task/legacy.go->yingce/backend/internal/repository","reason":"existing"}]}`
	f.write("backend/internal/architecture/capability_dependency_baseline.json", baseline)
	f.write("backend/internal/task/legacy.go", "package task\nimport (\n_ \"yingce/backend/internal/canvas\"\n_ \"yingce/backend/internal/repository\"\n)\n")
	base := f.commit()
	if err := run(base, false); err != nil {
		t.Fatalf("reviewed baseline must pass: %v", err)
	}
	f.write("backend/internal/task/added.go", "package task\nimport _ \"yingce/backend/internal/platform\"\n")
	if err := run(base, false); err == nil {
		t.Fatal("new capability -> business_domain import passed the O3 gate")
	}
	if err := os.Remove(filepath.Join(f.root, "backend/internal/task/added.go")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(f.root, "backend/internal/task/legacy.go")); err != nil {
		t.Fatal(err)
	}
	if err := run(base, false); err == nil {
		t.Fatal("cleared O3 debt left a stale baseline entry")
	}
}

func TestCapabilityDependencyRejectsNewEntryAgainstBase(t *testing.T) {
	f := newRepoFixture(t)
	f.write("backend/internal/task/ok.go", "package task\n")
	base := f.commit()
	if err := run(base, false); err != nil {
		t.Fatalf("empty O3 baseline must pass: %v", err)
	}
	f.write("backend/internal/architecture/capability_dependency_baseline.json",
		`{"version":1,"allowances":[{"id":"internal/task/fake.go->yingce/backend/internal/repository","reason":"grow"}]}`)
	if err := run(base, false); err == nil {
		t.Fatal("new capability baseline entry passed the cross-revision check")
	}
}

func TestTargetSentinelsAreEnforcedAcrossRevisions(t *testing.T) {
	f := newRepoFixture(t)
	f.write("backend/internal/architecture/app_shrink_baseline.json",
		`{"version":2,"target":1,"files":["internal/app/shrink.go"]}`)
	f.write("backend/internal/app/shrink.go", "package app\n")
	o3Baseline := `{"version":1,"target":1,"allowances":[{"id":"internal/task/legacy.go->yingce/backend/internal/repository","reason":"existing"}]}`
	f.write("backend/internal/architecture/capability_dependency_baseline.json", o3Baseline)
	f.write("backend/internal/task/legacy.go", "package task\nimport _ \"yingce/backend/internal/repository\"\n")
	base := f.commit()
	if err := run(base, false); err != nil {
		t.Fatalf("targets at current counts must pass: %v", err)
	}
	f.write("backend/internal/architecture/app_shrink_baseline.json",
		`{"version":2,"target":2,"files":["internal/app/shrink.go"]}`)
	if err := run(base, false); err == nil {
		t.Fatal("raised app target passed the cross-revision check")
	}
	f.write("backend/internal/architecture/app_shrink_baseline.json",
		`{"version":2,"target":0,"files":["internal/app/shrink.go"]}`)
	if err := run(base, false); err == nil {
		t.Fatal("app count above the lowered target passed the check")
	}
	f.write("backend/internal/architecture/app_shrink_baseline.json",
		`{"version":2,"target":1,"files":["internal/app/shrink.go"]}`)
	f.write("backend/internal/architecture/capability_dependency_baseline.json",
		`{"version":1,"allowances":[{"id":"internal/task/legacy.go->yingce/backend/internal/repository","reason":"existing"}]}`)
	if err := run(base, false); err == nil {
		t.Fatal("removed O3 target passed the cross-revision check")
	}
}

func TestWriteCapabilityBaselineWritesOnlyO3File(t *testing.T) {
	f := newRepoFixture(t)
	f.write("backend/internal/task/legacy.go", "package task\nimport _ \"yingce/backend/internal/repository\"\n")
	sentinel := `{"version":1,"allowances":[]}`
	f.write("backend/internal/architecture/baseline.json", sentinel)
	if err := run("", true); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(f.root, "backend/internal/architecture/capability_dependency_baseline.json"))
	if err != nil {
		t.Fatal(err)
	}
	current, err := architecture.DecodeCapabilityDependencyBaseline(body)
	if err != nil {
		t.Fatalf("generated baseline is invalid: %v", err)
	}
	if len(current.Allowances) != 1 || current.Allowances[0].ID != "internal/task/legacy.go->yingce/backend/internal/repository" {
		t.Fatalf("generated baseline = %+v", current)
	}
	if current.Target == nil || *current.Target != 1 {
		t.Fatalf("generated target must come from the real scan: %+v", current)
	}
	baselineBody, err := os.ReadFile(filepath.Join(f.root, "backend/internal/architecture/baseline.json"))
	if err != nil || string(baselineBody) != sentinel {
		t.Fatalf("--write-capability-baseline touched baseline.json: %q, %v", baselineBody, err)
	}
}

func TestWriteCapabilityBaselineRefusesToRaiseTarget(t *testing.T) {
	f := newRepoFixture(t)
	f.write("backend/internal/task/legacy.go", "package task\nimport _ \"yingce/backend/internal/repository\"\n")
	f.write("backend/internal/architecture/capability_dependency_baseline.json",
		`{"version":1,"target":0,"allowances":[{"id":"internal/task/legacy.go->yingce/backend/internal/repository","reason":"existing"}]}`)
	if err := run("", true); err == nil {
		t.Fatal("generator raised the O3 target without refusing")
	}
}
