package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"strings"
)

// Idempotency-key / fingerprint hash advisory (codegraph research, 2026-12-21).
// This is a METHOD HINT, not an admission gate: like the alignment advisory it
// never returns a Finding and never changes the exit code. It scans
// capability/modules production code for a bare `crypto/sha256` Sum256/New
// call that appears in a key / fingerprint / idempotency context and asks the
// reviewer whether the derivation should converge on foundation/id.HashHex
// (the length-prefixed single owner).
//
// Deliberately NOT a hard rule: bare sha256 is legitimate in many domain-
// private semantics (PKCE challenges, session ids, ETags, HMAC inputs) and
// assembly/content-addressable keys are a valid derivation. Hard-judging any
// of those would be a false positive. foundation/id is the owner and is exempt.

// runIdemHashAdvisory emits the non-failing observe notes for the hash scan.
func runIdemHashAdvisory(p *Project, scope string) {
	for _, note := range idemHashNotes(p, scope) {
		observe("idem-hash-advisory: %s", note)
	}
}

// idemHashNotes returns the advisory notes (pure, so tests can assert on them
// without stdout redirection). It never fails and stays silent when there is
// no bare hash call in a key-like context.
func idemHashNotes(p *Project, scope string) []string {
	var notes []string
	for _, pkg := range p.Packages {
		cls := ClassOf(pkg.Rel)
		if cls != ClassCapability && cls != ClassModules {
			continue
		}
		// foundation/id is the single owner; belt-and-braces skip even though
		// foundation/ is already outside the scan range.
		if strings.HasPrefix(pkg.Rel, "foundation/id") {
			continue
		}
		for _, sf := range pkg.Files { // production files only
			if scope != "" && !strings.HasPrefix(sf.Rel, strings.Trim(scope, "/")) {
				continue
			}
			type hashCall struct {
				name string
				line int
			}
			var hits []hashCall
			forEachCall(sf, func(call *ast.CallExpr, importPath, name string, chained bool) {
				if chained || importPath != "crypto/sha256" {
					return
				}
				if name == "Sum256" || name == "New" {
					hits = append(hits, hashCall{name: "sha256." + name, line: lineOf(sf, call)})
				}
			})
			if len(hits) == 0 || !mentionsKeyContext(sf) {
				continue
			}
			lines := make([]string, 0, len(hits))
			for _, h := range hits {
				lines = append(lines, itoa(h.line))
			}
			notes = append(notes, fmt.Sprintf("%s: bare %s call(s) at line %s in key/fingerprint/idempotency context: review whether to converge on foundation/id.HashHex (length-prefixed, single owner)",
				sf.Rel, hits[0].name, strings.Join(lines, ",")))
		}
	}
	return notes
}

// mentionsKeyContext reports whether an identifier or string literal in the
// file names a key/fingerprint/idempotency concept. It is intentionally broad:
// an advisory false positive only costs a review, never a build failure.
func mentionsKeyContext(sf *SourceFile) bool {
	found := false
	ast.Inspect(sf.AST, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.Ident:
			if containsAny(strings.ToLower(v.Name), "idempot", "fingerprint", "key") {
				found = true
				return false
			}
		case *ast.BasicLit:
			if v.Kind == token.STRING {
				if s, ok := unquoteGoString(v.Value); ok && containsAny(strings.ToLower(s), "idempot", "fingerprint", "key") {
					found = true
					return false
				}
			}
		}
		return !found
	})
	return found
}
