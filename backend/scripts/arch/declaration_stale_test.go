package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Fixtures for the declaration staleness executor (DEBT-DECL-01). The property
// is "the registered stale check still exists": the executor is worthless if a
// check can be deleted or renamed while the registry keeps claiming it runs.

// declStaleFixture builds a module from the live registry: every Go check gets
// its package and its test function, so the registry is satisfied by
// construction. The fixture therefore also pins the registry against itself —
// adding an entry without a check breaks the green case below.
func declStaleFixture(t *testing.T) map[string]string {
	t.Helper()
	files := map[string]string{}
	for _, c := range declarationStaleChecks {
		if c.Pkg == "" {
			continue
		}
		key := c.Pkg + "/stale_test.go"
		body, ok := files[key]
		if !ok {
			body = "package x\n\nimport \"testing\"\n\n"
		}
		// Two checks may guard different declaration lists in the same package
		// (e.g. capability DTO contracts and a vocab artifact); accumulate
		// their test functions instead of overwriting the earlier one.
		files[key] = body + "func " + c.Test + "(t *testing.T) {}\n"
	}
	return files
}

func TestDeclStale_RedsOnDeletedOrRenamedCheckAndGoesGreenWhenRestored(t *testing.T) {
	if len(declarationStaleChecks) == 0 {
		t.Fatal("the declaration staleness registry is empty: the executor would be a no-op")
	}
	files := declStaleFixture(t)
	if len(files) == 0 {
		t.Fatal("the registry holds no Go check: nothing can be proven to run")
	}
	wantClean(t, declarationCheckFindings(fixture(t, files)))

	// Delete one stale check's package: the registered check is gone.
	deleted := firstGoCheck(t)
	delete(files, deleted.Pkg+"/stale_test.go")
	got := declarationCheckFindings(fixture(t, files))
	wantFinding(t, got, "no longer exists")
	wantFinding(t, got, deleted.Pkg)

	// Keep the package but rename the test: the check is still gone for the
	// executor, so a rename must be red too.
	files = declStaleFixture(t)
	files[deleted.Pkg+"/stale_test.go"] = "package x\n\nimport \"testing\"\n\nfunc TestRenamed(t *testing.T) {}\n"
	got = declarationCheckFindings(fixture(t, files))
	wantFinding(t, got, "no longer declared")
	wantFinding(t, got, deleted.Test)

	// Restore the check: the registry is green again.
	files = declStaleFixture(t)
	wantClean(t, declarationCheckFindings(fixture(t, files)))
}

// TestDeclStale_RegistryMatchesTheRepository proves the registry still describes
// this module: every Go entry names a real package and a real test function, and
// every command entry names a directory that exists. This is the guard that
// makes DEBT-DECL-01 visible — a stale check cannot be removed while the
// registry keeps advertising it.
func TestDeclStale_RegistryMatchesTheRepository(t *testing.T) {
	moduleDir := moduleRootOfThisTest(t)
	p, err := Load(os.DirFS(moduleDir), "")
	if err != nil {
		t.Fatalf("load the module: %v", err)
	}
	wantClean(t, declarationCheckFindings(p))

	for _, c := range declarationStaleChecks {
		if c.Pkg != "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(moduleDir, c.Dir)); err != nil {
			t.Errorf("command check %q points at %q, which does not exist: %v", c.Name, c.Dir, err)
		}
		if len(c.Args) == 0 {
			t.Errorf("command check %q has no argv: it would run nothing", c.Name)
		}
	}
}

// TestDeclStale_CommandChecksDoNotClaimAGoPackage keeps the two entry kinds
// apart: a Go check without a test name would run every test in its package,
// and a command check with a package would be validated twice.
func TestDeclStale_CommandChecksDoNotClaimAGoPackage(t *testing.T) {
	for _, c := range declarationStaleChecks {
		switch {
		case c.Name == "":
			t.Errorf("check %q has no name: reports would not say which list it protects", c.Label())
		case c.Pkg != "" && c.Test == "":
			t.Errorf("go check %q has no test name: it would run the whole package", c.Pkg)
		case c.Pkg == "" && len(c.Args) == 0:
			t.Errorf("command check %q has no argv", c.Name)
		case c.Pkg != "" && len(c.Args) != 0:
			t.Errorf("go check %q also carries an argv: one check, one command shape", c.Name)
		}
		args, _ := c.Command()
		if len(args) == 0 {
			t.Errorf("check %q resolves to an empty command", c.Name)
		}
	}
}

// firstGoCheck returns the first Go entry of the registry.
func firstGoCheck(t *testing.T) declarationStaleCheck {
	t.Helper()
	for _, c := range declarationStaleChecks {
		if c.Pkg != "" {
			return c
		}
	}
	t.Fatal("the registry holds no Go check")
	return declarationStaleCheck{}
}

// moduleRootOfThisTest resolves the backend module root from this test file's
// own path, so the test does not depend on the working directory.
func moduleRootOfThisTest(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot resolve this test file's path")
	}
	moduleDir := filepath.Dir(filepath.Dir(filepath.Dir(file)))
	if _, err := os.Stat(filepath.Join(moduleDir, "go.mod")); err != nil {
		t.Fatalf("module root %q holds no go.mod: %v", moduleDir, err)
	}
	return moduleDir
}

// TestDeclStale_FindingsNameTheRule keeps the report readable: the executor's
// findings must carry the registered id, otherwise the sweep table and the
// findings disagree about which guard failed.
func TestDeclStale_FindingsNameTheRule(t *testing.T) {
	files := map[string]string{}
	got := declarationCheckFindings(fixture(t, files))
	if len(got) == 0 {
		t.Fatal("an empty module must not satisfy the registry")
	}
	for _, f := range got {
		if f.Rule != ruleDeclStale {
			t.Errorf("finding %v does not name %q", f, ruleDeclStale)
		}
		if !strings.HasPrefix(f.Path, "modules/") && !strings.HasPrefix(f.Path, "capability/") && !strings.HasPrefix(f.Path, "scripts/") {
			t.Errorf("finding %v does not name the missing package", f)
		}
	}
}
