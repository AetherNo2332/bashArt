package main

import (
	"fmt"
	"io/fs"
	"path"
	"strings"
)

// Production-file size health advisory (observe channel).
//
// This is a METHOD HINT, not an admission gate: like the other advisories it
// never returns a Finding and never changes the exit code. It reports hand-written
// production files whose physical line count crosses an observation threshold,
// so a reviewer can ask how many invariants / capability axes the file carries
// and whether it should be split along an axis boundary.
//
// The threshold is an observation trigger, not a size gate: a long file is
// never red on its own (AGENTS.md §2.1 judges by property, not by a number of
// lines). Generated artifacts and test fixtures are excluded: they are copies
// of a declared truth or test code, not a hand-owned production axis.

// bigFileReviewLines is the advisory line-count observation trigger. It lives
// in one place: the note builders below read it, no second threshold list.
const bigFileReviewLines = 800

// ruleBigFileAdvisory is the observe-channel id for the production-file size
// health check.
const ruleBigFileAdvisory = "big-file-advisory"

// scriptExts are the non-Go script extensions the size check walks under a
// scripts/ directory. Go scripts are covered by the Go production-file scan.
var bigFileScriptExts = map[string]bool{
	".sh": true, ".ps1": true, ".mjs": true, ".js": true, ".py": true, ".ts": true,
}

// runBigFileAdvisory emits the non-failing observe notes for the size scan.
func runBigFileAdvisory(p *Project, scope string) {
	for _, note := range bigFileNotes(p, scope) {
		observe("%s: %s", ruleBigFileAdvisory, note)
	}
}

// bigFileNotes returns the advisory notes (pure, so tests can assert on them
// without stdout redirection). It stays silent below the threshold.
func bigFileNotes(p *Project, scope string) []string {
	prefix := strings.Trim(scope, "/")
	inScope := func(rel string) bool {
		return prefix == "" || strings.HasPrefix(rel, prefix)
	}
	fullRel := func(rel string) string {
		if p.Root == "" {
			return rel
		}
		return path.Join(p.Root, rel)
	}

	var notes []string

	// Go production files: *.go that is not a *_test.go, not a generated
	// artifact, and not a contract-test fixture (test code next to the api/
	// contract, excluded from production size the same way the other arch
	// rules exclude contracttest).
	for _, pkg := range p.Packages {
		for _, sf := range pkg.Files { // production files only
			if sf.IsTest || isGeneratedSource(sf) {
				continue
			}
			if strings.Contains(sf.Rel, "/contracttest/") || inGeneratedDir(sf.Rel) {
				continue
			}
			if !inScope(sf.Rel) {
				continue
			}
			body, err := fs.ReadFile(p.FS, fullRel(sf.Rel))
			if err != nil {
				continue
			}
			if n := countSourceLines(body); n > bigFileReviewLines {
				notes = append(notes, bigFileNote(sf.Rel, n, "Go production file"))
			}
		}
	}

	// Non-Go repository scripts under a scripts/ directory. Go files there are
	// already covered by the production-file scan above.
	_ = fs.WalkDir(p.FS, fullRel("scripts"), func(rel string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel = strings.TrimPrefix(rel, p.Root)
		rel = strings.TrimPrefix(rel, "/")
		name := d.Name()
		if isTestScriptName(name) || !bigFileScriptExts[path.Ext(name)] {
			return nil
		}
		if !inScope(rel) {
			return nil
		}
		body, err := fs.ReadFile(p.FS, fullRel(rel))
		if err != nil {
			return nil
		}
		if n := countSourceLines(body); n > bigFileReviewLines {
			notes = append(notes, bigFileNote(rel, n, "repository script"))
		}
		return nil
	})

	return notes
}

// bigFileNote renders one size observation with path and line count, the two
// facts the reviewer needs.
func bigFileNote(rel string, lines int, kind string) string {
	return fmt.Sprintf("%s: %s (%d 行) 超过 %d 行观测线（advisory，不判红）：评审解释该文件承担了几条不变量 / 能力轴，必要时按轴拆分",
		rel, kind, lines, bigFileReviewLines)
}

// countSourceLines counts physical lines, matching the web guard's
// split(/\r?\n/).length: a trailing newline does not add an empty extra line.
func countSourceLines(body []byte) int {
	if len(body) == 0 {
		return 0
	}
	n := strings.Count(string(body), "\n")
	if body[len(body)-1] != '\n' {
		n++
	}
	return n
}

// inGeneratedDir reports whether rel lives under a generated/ directory
// segment (a declaration mirror that is a copy of a declared truth, not a
// hand-owned production axis).
func inGeneratedDir(rel string) bool {
	for _, segment := range strings.Split(rel, "/") {
		if segment == "generated" {
			return true
		}
	}
	return false
}

// isTestScriptName reports whether a script file name is a test/spec fixture
// and must stay out of the production size scan.
func isTestScriptName(name string) bool {	base := strings.ToLower(name)
	return strings.HasSuffix(base, ".test.ts") || strings.HasSuffix(base, ".test.mjs") ||
		strings.HasSuffix(base, ".spec.ts") || strings.HasSuffix(base, ".spec.mjs") ||
		strings.HasSuffix(base, ".test.js") || strings.HasSuffix(base, ".spec.js")
}
