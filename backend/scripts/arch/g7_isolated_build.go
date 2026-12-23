package main

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"sort"
	"strings"
	"time"
)

const (
	ruleIsolatedBuild = "G7"
	isolatedTimeout   = 15 * time.Minute
)

// g7IsolatedBuildReport is the in-process half of G7: it never runs commands
// during a normal guard sweep (that would make `go run ./scripts/arch` slow and
// recursive). The CLI runs the per-package build and race test when --isolated
// is passed, and still attributes failures to G7.
func g7IsolatedBuildReport(*Project) []Finding { return nil }

// isolatedTargets lists the package roots that must build on their own:
// foundation/*, capability/*, modules/*.
func isolatedTargets(fsys fs.FS, root string) ([]string, error) {
	var out []string
	for _, top := range []string{"foundation", "capability", "modules"} {
		dir := path.Join(root, top)
		entries, err := fs.ReadDir(fsys, dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			rel := path.Join(top, e.Name())
			sub, err := fs.ReadDir(fsys, path.Join(root, rel))
			if err != nil {
				continue
			}
			for _, f := range sub {
				if !f.IsDir() && strings.HasSuffix(f.Name(), ".go") && !strings.HasSuffix(f.Name(), "_test.go") {
					out = append(out, rel)
					break
				}
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

// scopedTargets keeps the targets that live under the scope prefix. The
// printed target count must describe what is really built, so the scope is
// applied before the count is printed.
func scopedTargets(targets []string, scope string) []string {
	prefix := strings.Trim(scope, "/")
	if prefix == "" {
		return targets
	}
	var out []string
	for _, rel := range targets {
		if strings.HasPrefix(rel, prefix) {
			out = append(out, rel)
		}
	}
	return out
}

// runIsolated executes `go build` then `go test -race` per target package.
func runIsolated(moduleDir string, targets []string, scope string, progress func(string)) []Finding {
	var out []Finding
	for _, rel := range targets {
		if scope != "" && !strings.HasPrefix(rel, strings.Trim(scope, "/")) {
			continue
		}
		for _, step := range [][]string{
			{"build", "./" + rel + "/..."},
			{"test", "-race", "-count=1", "-timeout=900s", "./" + rel + "/..."},
		} {
			ctx, cancel := context.WithTimeout(context.Background(), isolatedTimeout)
			cmd := exec.CommandContext(ctx, "go", step...)
			cmd.Dir = moduleDir
			combined, err := cmd.CombinedOutput()
			cancel()
			if err == nil {
				if progress != nil {
					progress(fmt.Sprintf("G7 %-16s %-6s ok", rel, step[0]))
				}
				continue
			}
			if progress != nil {
				progress(fmt.Sprintf("G7 %-16s %-6s FAIL", rel, step[0]))
			}
			out = append(out, Finding{
				Rule: ruleIsolatedBuild, Path: rel,
				Detail: fmt.Sprintf("go %s ./%s/... failed: %s", strings.Join(step, " "), rel, tail(combined, 4000)),
			})
		}
	}
	return out
}

// tail keeps the informative end of a compiler/test log.
func tail(b []byte, max int) string {
	s := strings.TrimSpace(string(b))
	if len(s) <= max {
		return s
	}
	return "…" + s[len(s)-max:]
}

func moduleDirFromCWD() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(path.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := path.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("no go.mod found above %s", dir)
		}
		dir = parent
	}
}
