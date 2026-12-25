package main

import (
	"fmt"
	"go/ast"
	"go/types"
	"sort"
	"strings"
)

// Contract-shape advisory (adapter/contract alignment audit, 2026-12-25).
//
// This is a METHOD HINT, not an admission gate: like the other advisories it
// never returns a Finding and never changes the exit code. It surfaces the
// cross-end contract smells that make adapters thick:
//
//  1. exported DTO fields in capability/modules api/ that carry no explicit
//     json tag (the wire shape silently follows the Go identifier's casing);
//  2. raw JSON text fields (*JSON string) exposed by api/ instead of a typed
//     value parsed at the domain boundary;
//  3. big.Int money fields in api/ while the storage columns are BIGINT and
//     the wire carries JSON numbers;
//  4. the same struct shape redeclared in two or more api/ packages (the
//     second copy is what forces assembly/ to hand-copy field by field).
//
// Deliberately advisory: the stock already has many offenders and the cleanup
// is sequenced behind the contract ruling (AGENTS.md §3.4). Once the debt is
// paid the same predicates become hard rules with fixtures.

// ruleContractShapeAdvisory is the observe-channel id for the contract-shape scan.
const ruleContractShapeAdvisory = "contract-shape-advisory"

// minDuplicateShapeFields keeps coincidental tiny structs (ID-only pairs) out
// of the duplicate-shape report; an advisory false positive still costs review.
const minDuplicateShapeFields = 5

// runContractShapeAdvisory emits the non-failing observe notes for the scan.
func runContractShapeAdvisory(p *Project, scope string) {
	for _, note := range contractShapeNotes(p, scope) {
		observe("%s: %s", ruleContractShapeAdvisory, note)
	}
}

// contractShapeNotes returns the advisory notes (pure, so tests can assert on
// them without stdout redirection).
func contractShapeNotes(p *Project, scope string) []string {
	prefix := strings.Trim(scope, "/")
	inScope := func(rel string) bool {
		return prefix == "" || strings.HasPrefix(rel, prefix)
	}

	var notes []string
	type shapeDecl struct {
		pkg    string
		name   string
		where  string
		fields int
	}
	shapes := map[string][]shapeDecl{}

	for _, pkg := range p.Packages {
		cls := ClassOf(pkg.Rel)
		if cls != ClassCapability && cls != ClassModules {
			continue
		}
		if !InAPI(pkg.Rel) || strings.Contains(pkg.Rel, "/contracttest") {
			continue
		}
		for _, sf := range pkg.Files { // production files only
			if sf.Name == "deps.go" || !inScope(sf.Rel) {
				continue
			}
			alias := aliasPath(sf)
			untaggedCount, fieldCount := 0, 0
			var untaggedSamples, jsonSamples, bigSamples []string
			for _, d := range sf.AST.Decls {
				gd, ok := d.(*ast.GenDecl)
				if !ok {
					continue
				}
				for _, spec := range gd.Specs {
					ts, ok := spec.(*ast.TypeSpec)
					if !ok || !isExported(ts.Name.Name) || ts.Assign.IsValid() {
						continue
					}
					st, ok := ts.Type.(*ast.StructType)
					if !ok {
						continue
					}
					var shape []string
					exportedFields := 0
					for _, f := range st.Fields.List {
						if len(f.Names) == 0 {
							continue // embedded field, not a wire field by itself
						}
						typeStr := types.ExprString(f.Type)
						tagged := f.Tag != nil && strings.Contains(f.Tag.Value, `json:"`)
						for _, n := range f.Names {
							if !isExported(n.Name) {
								continue
							}
							exportedFields++
							fieldCount++
							label := ts.Name.Name + "." + n.Name
							if !tagged {
								untaggedCount++
								if len(untaggedSamples) < 3 {
									untaggedSamples = append(untaggedSamples, label)
								}
							}
							if (typeStr == "string" || typeStr == "*string") && strings.Contains(strings.ToUpper(n.Name), "JSON") {
								if len(jsonSamples) < 3 {
									jsonSamples = append(jsonSamples, label)
								}
							}
							if isBigIntExpr(f.Type, alias) {
								if len(bigSamples) < 3 {
									bigSamples = append(bigSamples, label)
								}
							}
							shape = append(shape, n.Name+":"+typeStr)
						}
					}
					if exportedFields >= minDuplicateShapeFields {
						sort.Strings(shape)
						key := strings.Join(shape, ",")
						shapes[key] = append(shapes[key], shapeDecl{
							pkg:    pkg.Rel,
							name:   ts.Name.Name,
							where:  sf.Rel + ":" + itoa(lineOf(sf, ts)),
							fields: exportedFields,
						})
					}
				}
			}

			switch {
			case untaggedCount > 0:
				notes = append(notes, fmt.Sprintf(
					"%s: %d/%d exported DTO fields lack an explicit json tag (wire casing follows the Go name; e.g. %s): declare snake_case json tags so the wire shape is part of the contract",
					sf.Rel, untaggedCount, fieldCount, strings.Join(untaggedSamples, ", ")))
			}
			if len(jsonSamples) > 0 {
				notes = append(notes, fmt.Sprintf(
					"%s: raw JSON text field(s) %s in api DTO: parse/serialize at the domain boundary and expose a typed value",
					sf.Rel, strings.Join(jsonSamples, ", ")))
			}
			if len(bigSamples) > 0 {
				notes = append(notes, fmt.Sprintf(
					"%s: big.Int field(s) %s in api DTO: storage is BIGINT and wire is a JSON number; review money type alignment",
					sf.Rel, strings.Join(bigSamples, ", ")))
			}
		}
	}

	// Same struct shape in two or more api packages: the second declaration is
	// what turns assembly/ into a field-by-field copy adapter.
	keys := make([]string, 0, len(shapes))
	for k := range shapes {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		decls := shapes[k]
		pkgs := map[string]bool{}
		for _, d := range decls {
			pkgs[d.pkg] = true
		}
		if len(pkgs) < 2 {
			continue
		}
		sites := make([]string, 0, len(decls))
		seen := map[string]bool{}
		for _, d := range decls {
			if seen[d.pkg] {
				continue
			}
			seen[d.pkg] = true
			sites = append(sites, d.pkg+"."+d.name)
		}
		sort.Strings(sites)
		notes = append(notes, fmt.Sprintf(
			"duplicate api DTO shape (%d fields, first at %s) declared as %s: converge on one foundation/ or owning api/ type and alias it; do not hand-copy fields in assembly/",
			decls[0].fields, decls[0].where, strings.Join(sites, ", ")))
	}
	return notes
}

// isBigIntExpr reports whether expr names math/big.Int through the file's
// import alias (pointer or value).
func isBigIntExpr(expr ast.Expr, alias map[string]string) bool {
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Int" {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	return alias[id.Name] == "math/big"
}
