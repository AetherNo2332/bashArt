package main

import (
	"go/ast"
	"go/token"
	"io/fs"
	"path"
	"strings"
)

// G5-AUDIT-VOCAB: audit entry vocabulary guard (ruling X3,
// docs/design/gen2/admin-rulings-2026-12-24.md §1).
//
// An audit write site must reference a constant for the closed vocabulary of
// an audit entry — TargetType, Result, Action and the metadata keys — instead
// of a bare string literal. The vocabulary constants live in
// foundation/audit (the single source); a capability may also declare its own
// Action / TargetType constants in its api/ package and reference those.
//
// The scan only inspects audit Entry composite literals (foundation/audit.Entry
// or the capability/audit/api alias): read-side Filter literals, parameters
// passed to a helper, and metadata maps built outside the literal are out of
// reach of this v1. Test files and api/contracttest scaffolding are excluded.
//
// Stock bare literals are frozen in scripts/arch/audit-vocab-legacy.txt (one
// lane per field); any new bare literal is red.

const (
	ruleAuditVocab       = "G5-AUDIT-VOCAB"
	auditVocabLegacyFile = "scripts/arch/audit-vocab-legacy.txt"

	auditVocabFoundationDir = "foundation/audit"
	auditVocabAPIDir        = "capability/audit/api"
)

// auditVocabClosedFields are the Entry fields whose closed vocabulary must be a
// constant reference, never a bare literal.
var auditVocabClosedFields = map[string]bool{
	"Action":     true,
	"TargetType": true,
	"Result":     true,
}

const (
	detailAuditVocabBareField = "bare audit vocabulary literal %q in entry field %s: reference the foundation/audit constant or a constant declared in this capability's api/ instead of a string literal"
	detailAuditVocabBareKey   = "bare audit metadata-key literal %q: reference the foundation/audit Metadata* constant or a constant declared in this capability's api/ instead of a string literal"
)

// g5AuditVocabLegacy reads the freeze ledger: each line is
// "<file> <Field> <literal>" for a closed vocabulary field, or
// "<file> Metadata <key>" for a metadata map key.
func g5AuditVocabLegacy(p *Project) map[string]bool {
	out := map[string]bool{}
	body, err := fs.ReadFile(p.FS, path.Join(p.Root, auditVocabLegacyFile))
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(body), "\n") {
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		out[line] = true
	}
	return out
}

// g5AuditVocabFoundationValues indexes every exported string constant value
// declared by foundation/audit: these are the closed vocabulary a write site
// may reference by value through the audit api alias.
func g5AuditVocabFoundationValues(p *Project) map[string]bool {
	out := map[string]bool{}
	pkg := p.Package(auditVocabFoundationDir)
	if pkg == nil {
		return out
	}
	for name, value := range packageStringConsts(pkg) {
		if isExported(name) {
			out[value] = true
		}
	}
	return out
}

// auditEntryComposite reports whether the literal builds an audit Entry.
func auditEntryComposite(p *Project, sf *SourceFile, cl *ast.CompositeLit) bool {
	switch t := cl.Type.(type) {
	case *ast.Ident:
		return t.Name == "Entry"
	case *ast.SelectorExpr:
		if t.Sel.Name != "Entry" {
			return false
		}
		id, ok := t.X.(*ast.Ident)
		if !ok {
			return false
		}
		rel, ok := p.RelOfImport(aliasPath(sf)[id.Name])
		return ok && (rel == auditVocabFoundationDir || rel == auditVocabAPIDir)
	}
	return false
}

// auditVocabConstReference reports whether expr names a package-level string
// constant (same package or an imported package), so it is a constant reference
// rather than a bare literal or a runtime value.
func auditVocabConstReference(p *Project, sf *SourceFile, pkg *Package, expr ast.Expr) bool {
	switch e := unparenExpr(expr).(type) {
	case *ast.Ident:
		if pkg != nil {
			if _, ok := packageStringConsts(pkg)[e.Name]; ok {
				return true
			}
		}
	case *ast.SelectorExpr:
		id, ok := e.X.(*ast.Ident)
		if !ok {
			return false
		}
		target := p.PackageByImport(aliasPath(sf)[id.Name])
		if target == nil {
			return false
		}
		_, ok = packageStringConsts(target)[e.Sel.Name]
		return ok
	}
	return false
}

// g5AuditVocab is the rule entry point.
func g5AuditVocab(p *Project) []Finding {
	var out []Finding
	legacy := g5AuditVocabLegacy(p)
	foundation := g5AuditVocabFoundationValues(p)

	for _, pkg := range p.Packages {
		if ClassOf(pkg.Rel) == ClassScripts {
			continue
		}
		for _, sf := range pkg.Files {
			if sf.IsTest || strings.Contains(sf.Rel, "/api/contracttest/") {
				continue
			}
			ast.Inspect(sf.AST, func(n ast.Node) bool {
				cl, ok := n.(*ast.CompositeLit)
				if !ok {
					return true
				}
				if !auditEntryComposite(p, sf, cl) {
					return true
				}
				for _, elt := range cl.Elts {
					kv, ok := elt.(*ast.KeyValueExpr)
					if !ok {
						continue
					}
					field, ok := kv.Key.(*ast.Ident)
					if !ok {
						continue
					}
					switch {
					case auditVocabClosedFields[field.Name]:
						if lit, ok := unparenExpr(kv.Value).(*ast.BasicLit); ok && lit.Kind == token.STRING {
							value, _ := unquoteGoString(lit.Value)
							if foundation[value] || legacy[sf.Rel+" "+field.Name+" "+value] {
								continue
							}
							if auditVocabConstReference(p, sf, pkg, kv.Value) {
								continue
							}
							out = append(out, Finding{Rule: ruleAuditVocab, Path: sf.Rel, Line: lineOf(sf, kv),
								Detail: fmtStr(detailAuditVocabBareField, value, field.Name)})
							continue
						}
						if auditVocabConstReference(p, sf, pkg, kv.Value) {
							continue
						}
					case field.Name == "Metadata":
						mp, ok := kv.Value.(*ast.CompositeLit)
						if !ok {
							continue
						}
						for _, mkv := range mp.Elts {
							mkey, ok := mkv.(*ast.KeyValueExpr)
							if !ok {
								continue
							}
							lit, ok := mkey.Key.(*ast.BasicLit)
							if !ok || lit.Kind != token.STRING {
								continue
							}
							key, _ := unquoteGoString(lit.Value)
							if foundation[key] || legacy[sf.Rel+" Metadata "+key] {
								continue
							}
							out = append(out, Finding{Rule: ruleAuditVocab, Path: sf.Rel, Line: lineOf(sf, mkv),
								Detail: fmtStr(detailAuditVocabBareKey, key)})
						}
					}
				}
				return true
			})
		}
	}
	return out
}
