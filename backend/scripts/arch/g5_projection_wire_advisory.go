package main

import (
	"fmt"
	"go/ast"
	"sort"
	"strings"
)

// G5-PROJECTION-WIRE advisory (DEBT-ADMIN-PROJECTION-01, admin-rulings C5).
//
// A `*ToRow` function maps a domain value onto its persistence/read row. The
// ruling requires every projection to be covered by a round-trip or field
// mapping test (or an explicit "intentionally dropped + reason" note), so a
// new wire field cannot silently miss the projection. Checking "the test
// really asserts the mapping" is not statically decidable, so this guard only
// observes which `*ToRow` functions have no test reference at all. It is
// advisory: it never returns a Finding and never changes the exit code.
const (
	ruleProjectionWireAdvisory = "projection-wire-advisory"

	detailProjectionWireUncovered = "projection %s (%s:%s) has no *_test.go reference in package %s: add a round-trip / field-mapping test or note the intentionally dropped fields (DEBT-ADMIN-PROJECTION-01)"
)

// runProjectionWireAdvisory emits the non-failing observe notes for the scan.
func runProjectionWireAdvisory(p *Project, scope string) {
	for _, note := range projectionWireNotes(p, scope) {
		observe("%s: %s", ruleProjectionWireAdvisory, note)
	}
}

// isRowProjectionFunc matches the projection helpers the ruling names `*ToRow`:
// the stock code also spells them scan*Row, *FromRow and *RowWire, all of which
// map a domain value to or from its row / wire shape.
func isRowProjectionFunc(name string) bool {
	if strings.HasSuffix(name, "Rows") {
		return false
	}
	return strings.HasSuffix(name, "Row") || strings.Contains(name, "ToRow") || strings.Contains(name, "RowWire")
}

// projectionWireNotes returns the advisory notes (pure, so tests can assert on
// them without stdout redirection).
func projectionWireNotes(p *Project, scope string) []string {
	prefix := strings.Trim(scope, "/")
	inScope := func(rel string) bool {
		return prefix == "" || strings.HasPrefix(rel, prefix)
	}

	var notes []string
	for _, pkg := range p.Packages {
		cls := ClassOf(pkg.Rel)
		if cls != ClassCapability && cls != ClassModules {
			continue
		}
		mentioned := map[string]bool{}
		for _, tf := range pkg.Tests {
			ast.Inspect(tf.AST, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok {
					mentioned[id.Name] = true
				}
				return true
			})
		}
		for _, sf := range pkg.Files {
			if !inScope(sf.Rel) {
				continue
			}
			for _, d := range sf.AST.Decls {
				fd, ok := d.(*ast.FuncDecl)
				if !ok || fd.Recv != nil {
					continue
				}
				if !isRowProjectionFunc(fd.Name.Name) {
					continue
				}
				if mentioned[fd.Name.Name] {
					continue
				}
				notes = append(notes, fmt.Sprintf(detailProjectionWireUncovered,
					fd.Name.Name, sf.Rel, itoa(lineOf(sf, fd)), pkg.Rel))
			}
		}
	}
	sort.Strings(notes)
	return notes
}