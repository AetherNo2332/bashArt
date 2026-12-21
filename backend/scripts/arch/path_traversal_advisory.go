package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"strings"
)

// Path-traversal advisory (codegraph research, 2026-12-21). This is a METHOD
// HINT, not an admission gate: it never returns a Finding and never changes the
// exit code. It scans capability/modules production code plus cmd/server/infra
// for hand-written path-traversal checks (`strings.Contains(key, "..")` and
// friends) and asks the reviewer whether to use the single shared helper
// validateObjectKey in cmd/server/infra/objectkey.go.
//
// The helper file itself is exempt (it owns the one canonical check), so the
// advisory fires only as a regression guard against a second, drifting check.

// runPathTraversalAdvisory emits the non-failing observe notes for the scan.
func runPathTraversalAdvisory(p *Project, scope string) {
	for _, note := range pathTraversalNotes(p, scope) {
		observe("path-traversal-advisory: %s", note)
	}
}

// pathTraversalNotes returns advisory notes (pure, testable without stdout capture).
func pathTraversalNotes(p *Project, scope string) []string {
	var notes []string
	for _, pkg := range p.Packages {
		cls := ClassOf(pkg.Rel)
		inScope := cls == ClassCapability || cls == ClassModules ||
			strings.HasPrefix(pkg.Rel, "cmd/server/infra")
		if !inScope {
			continue
		}
		for _, sf := range pkg.Files { // production files only
			if scope != "" && !strings.HasPrefix(sf.Rel, strings.Trim(scope, "/")) {
				continue
			}
			// The single canonical helper owns the traversal check; never observe it.
			if sf.Rel == "cmd/server/infra/objectkey.go" {
				continue
			}
			var lines []int
			forEachCall(sf, func(call *ast.CallExpr, importPath, name string, chained bool) {
				if chained || importPath != "strings" {
					return
				}
				switch name {
				case "Contains", "HasPrefix", "HasSuffix", "Index", "Split":
				default:
					return
				}
				for _, arg := range call.Args {
					if hasDotDotLiteral(arg) {
						lines = append(lines, lineOf(sf, call))
						return
					}
				}
			})
			ast.Inspect(sf.AST, func(n ast.Node) bool {
				be, ok := n.(*ast.BinaryExpr)
				if !ok || (be.Op != token.EQL && be.Op != token.NEQ) {
					return true
				}
				if hasDotDotLiteral(be.X) || hasDotDotLiteral(be.Y) {
					lines = append(lines, lineOf(sf, be))
				}
				return true
			})
			if len(lines) == 0 {
				continue
			}
			seen := map[int]bool{}
			uniq := make([]string, 0, len(lines))
			for _, ln := range lines {
				if !seen[ln] {
					seen[ln] = true
					uniq = append(uniq, itoa(ln))
				}
			}
			notes = append(notes, fmt.Sprintf("%s: hand-written path-traversal check at line %s: review whether to use validateObjectKey in cmd/server/infra/objectkey.go as the single helper",
				sf.Rel, strings.Join(uniq, ",")))
		}
	}
	return notes
}

func hasDotDotLiteral(expr ast.Expr) bool {
	if lit, ok := expr.(*ast.BasicLit); ok && lit.Kind == token.STRING {
		if s, ok := unquoteGoString(lit.Value); ok && s == ".." {
			return true
		}
	}
	return false
}
