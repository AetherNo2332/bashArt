package main

import (
	"strings"
	"testing"
)

// Big-file advisory fixtures (observe channel: never a Finding, never an exit
// code change). Positive: a long production Go file and a long repository
// script must be observed; negative: short files, tests, generated artifacts
// and contract-test fixtures must stay silent.

// longGoBody returns a production Go file with n physical lines.
func longGoBody(lines int) string {
	return "package store\n\n" + strings.Repeat("const _ = 1\n", lines-2)
}

// longScriptBody returns a script body with n physical lines.
func longScriptBody(lines int) string {
	return strings.Repeat("echo line\n", lines)
}

func TestBigFileAdvisory_ObservesLongProductionGoAndScript(t *testing.T) {
	files := map[string]string{
		"capability/assets/store/store.go": longGoBody(802),
		"scripts/check.sh":                longScriptBody(801),
	}
	p := fixture(t, files)
	notes := bigFileNotes(p, "")
	if len(notes) != 2 {
		t.Fatalf("expected 2 notes, got %d: %v", len(notes), notes)
	}
	for _, note := range notes {
		if !strings.Contains(note, "超过 800 行观测线") {
			t.Fatalf("note missing threshold wording: %s", note)
		}
	}
	if !strings.Contains(notes[0], "capability/assets/store/store.go") ||
		!strings.Contains(notes[0], "802") {
		t.Fatalf("unexpected Go note: %s", notes[0])
	}
	if !strings.Contains(notes[1], "scripts/check.sh") ||
		!strings.Contains(notes[1], "801") {
		t.Fatalf("unexpected script note: %s", notes[1])
	}

	obs := captureObserve(t, func() { runBigFileAdvisory(p, "") })
	if !strings.Contains(obs, "arch: observe: big-file-advisory:") {
		t.Fatalf("expected observe output, got %q", obs)
	}
}

func TestBigFileAdvisory_SilentBelowThresholdAndExcludes(t *testing.T) {
	files := map[string]string{
		// Short production file: below the line.
		"capability/assets/store/store.go": "package store\n\nfunc Store() {}\n",
		// *_test.go: test fixture, excluded.
		"capability/assets/store/store_test.go": longGoBody(900),
		// Generated file by name: *_gen.go, excluded.
		"capability/assets/store/zz_values_gen.go": longGoBody(900),
		// File under a generated/ directory: excluded.
		"capability/assets/model/generated/registry.go": longGoBody(900),
		// Contract-test fixture: excluded.
		"capability/assets/api/contracttest/contracttest.go": longGoBody(900),
		// Short repository script.
		"scripts/check.sh": "echo hello\n",
		// Long script test fixture: excluded.
		"scripts/guard.test.mjs": longScriptBody(900),
	}
	p := fixture(t, files)
	if notes := bigFileNotes(p, ""); len(notes) != 0 {
		t.Fatalf("expected no notes for short / excluded files, got %v", notes)
	}
}

func TestBigFileAdvisory_NeverProducesFindings(t *testing.T) {
	files := map[string]string{
		"capability/assets/store/store.go": longGoBody(802),
		"scripts/check.sh":                 longScriptBody(801),
	}
	p := fixture(t, files)
	obs := captureObserve(t, func() { runBigFileAdvisory(p, "") })
	if !strings.Contains(obs, "big-file-advisory") {
		t.Fatalf("expected observe line, got %q", obs)
	}
	var findings []Finding
	for _, r := range rules() {
		findings = append(findings, r.Run(p)...)
	}
	if len(findings) != 0 {
		t.Fatalf("advisory must not create findings, got %d: %v", len(findings), findings)
	}
}

func TestCountSourceLines_CountsPhysicalLines(t *testing.T) {
	if got := countSourceLines(nil); got != 0 {
		t.Errorf("empty body: got %d, want 0", got)
	}
	if got := countSourceLines([]byte("a\nb\nc\n")); got != 3 {
		t.Errorf("trailing newline: got %d, want 3", got)
	}
	if got := countSourceLines([]byte("a\nb\nc")); got != 3 {
		t.Errorf("no trailing newline: got %d, want 3", got)
	}
}

func TestIsTestScriptName_DetectsTestAndSpecFixtures(t *testing.T) {
	for _, name := range []string{"guard.test.ts", "guard.test.mjs", "registry.spec.ts", "x.spec.js", "a.test.mjs"} {
		if !isTestScriptName(name) {
			t.Errorf("%q should be a test/spec fixture", name)
		}
	}
	for _, name := range []string{"guard.mjs", "gen-i18n.ts", "draw.py", "check.sh"} {
		if isTestScriptName(name) {
			t.Errorf("%q should not be a test/spec fixture", name)
		}
	}
}
