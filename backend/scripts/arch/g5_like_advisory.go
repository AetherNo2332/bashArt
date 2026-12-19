package main

import (
	"go/ast"
	"go/token"
	"strings"
)

// G-7 advisory (research report §5.2). This is a METHOD HINT, not an admission
// gate: like the alignment advisory it never returns a Finding and never
// changes the exit code. It scans store production SQL for:
//
//  1. dialect-specific LIKE keywords (ILIKE, NOCASE): Postgres LIKE is
//     case-sensitive while SQLite LIKE is ASCII case-insensitive, so a bare
//     LIKE does not match across dialects; cross-dialect search should use
//     lower(col) LIKE lower(?) and the keyword should be reviewed explicitly.
//  2. a LIKE clause whose statement does not appear to pair with
//     sqldb.EscapeLike, which lets a wildcard or underscore in the filter
//     escape the intended match.
//
// G-6 (migration boolean/time column layout) is deliberately not implemented
// here: it is a documentation/ledger hint, not a mechanical gate, and adding a
// failing path for it was out of scope for this pass.

// runLikeAdvisory emits the non-failing observe notes for the LIKE scan.
func runLikeAdvisory(p *Project, scope string) {
	for _, note := range likeAdvisoryNotes(p, scope) {
		observe("LIKE advisory: %s", note)
	}
}

func likeAdvisoryNotes(p *Project, scope string) []string {
	var notes []string
	for _, pkg := range p.Packages {
		if ClassOf(pkg.Rel) != ClassCapability && ClassOf(pkg.Rel) != ClassModules {
			continue
		}
		for _, sf := range pkg.Files { // production files only
			if !InStore(sf.Rel) {
				continue
			}
			if scope != "" && !strings.HasPrefix(sf.Rel, strings.Trim(scope, "/")) {
				continue
			}
			escaped := false
			forEachSelector(sf, func(sel *ast.SelectorExpr, _ string) {
				if sel.Sel.Name == "EscapeLike" {
					escaped = true
				}
			})

			consts := packageStringConstsForFile(sf)
			var likeKeyword, bareLike bool
			walkConstStrings(sf.AST, consts, func(value string, _ token.Pos, _ bool) {
				upper := strings.ToUpper(value)
				if strings.Contains(upper, "ILIKE") || strings.Contains(upper, "NOCASE") {
					likeKeyword = true
				}
				if strings.Contains(upper, " LIKE ") || strings.HasSuffix(upper, " LIKE") {
					if !escaped {
						bareLike = true
					}
				}
			})
			if likeKeyword {
				notes = append(notes, sf.Rel+": dialect-specific LIKE keyword (ILIKE/NOCASE) appears in store SQL: prefer lower(col) LIKE lower(?) for cross-dialect case-insensitive match and review the keyword explicitly")
			}
			if bareLike {
				notes = append(notes, sf.Rel+": LIKE clause does not appear to use sqldb.EscapeLike; wildcard/underscore characters in the filter could escape the intended match")
			}
		}
	}
	return notes
}
