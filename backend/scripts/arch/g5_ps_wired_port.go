package main

import (
	"go/ast"
	"go/token"
	"sort"
	"strings"
)

// G5-PS-WIRED-PORT: a declared policy key must be catalogued AND wired.
//
// Ruling: docs/design/gen2/admin-rulings-2026-12-24.md C5 / B6 (DEBT-ADMIN-WIRING-01):
// every exported Key*/SettingKey* api constant is a policy key declaration. A
// key that only exists as a declaration (no KeySpec) can never be valid at
// runtime; a key that is catalogued but never read or injected is a dead
// switch: an administrator can flip it and the runtime ignores it. G5-PS-KEY-SOURCE
// already covers the KeySpec -> constant direction; this guard closes the
// constant -> catalogue -> consumer chain in the other direction.
//
// Catalogue entries are the assembly KeySpec{Key: ...} literals and the
// policysettings built-in KeySpec literals. A reference only counts as wiring
// when it sits outside those catalogue literals, outside const alias
// re-exports (facade `const X = api.X`), outside contracttest fixtures and
// outside tests.
const (
	rulePSWiredPort = "G5-PS-WIRED-PORT"

	detailPSKeyUncatalogued = "policy key %q (%s.%s) is declared in api/ but has no catalogue entry: register an assembly KeySpec{Key: ...} or a policysettings built-in KeySpec so the key exists at construction"
	detailPSKeyUnwired      = "policy key %q (%s.%s) is catalogued but never read or injected outside the catalogue literal: wire a consumer / assembly injection closure (or delete the declared key)"
)

func g5PSWiredPort(p *Project) []Finding {
	apiKeys := psAPIKeyConsts(p)
	byPkg := psKeyConstIndex(apiKeys)
	catalogued, cataloguePos := psWiredPortCatalogue(p)

	wired := map[string]bool{}
	for _, pkg := range p.Packages {
		if ClassOf(pkg.Rel) == ClassScripts {
			continue
		}
		if strings.Contains(pkg.Rel, "contracttest") {
			continue
		}
		for _, sf := range pkg.Files {
			forEachSelector(sf, func(sel *ast.SelectorExpr, importPath string) {
				if importPath == "" {
					return
				}
				rel, ok := p.RelOfImport(importPath)
				if !ok {
					return
				}
				key, ok := byPkg[rel][sel.Sel.Name]
				if !ok {
					return
				}
				if cataloguePos[sel.Pos()] {
					return
				}
				if psInConstValueSpec(sf, sel.Pos()) {
					return
				}
				wired[key] = true
			})
		}
	}

	vals := make([]string, 0, len(apiKeys))
	for v := range apiKeys {
		vals = append(vals, v)
	}
	sort.Strings(vals)

	var out []Finding
	for _, key := range vals {
		decls := apiKeys[key]
		if len(decls) == 0 {
			continue
		}
		sort.Slice(decls, func(i, j int) bool {
			if decls[i].file != decls[j].file {
				return decls[i].file < decls[j].file
			}
			return decls[i].line < decls[j].line
		})
		first := decls[0]
		if !catalogued[key] {
			out = append(out, Finding{Rule: rulePSWiredPort, Path: first.file, Line: first.line,
				Detail: fmtStr(detailPSKeyUncatalogued, key, first.pkg, first.name)})
			continue
		}
		if !wired[key] {
			out = append(out, Finding{Rule: rulePSWiredPort, Path: first.file, Line: first.line,
				Detail: fmtStr(detailPSKeyUnwired, key, first.pkg, first.name)})
		}
	}
	return out
}

// psWiredPortCatalogue returns every catalogued policy key value and the token
// positions of the KeySpec{Key: expr} value expressions that catalogue them.
func psWiredPortCatalogue(p *Project) (map[string]bool, map[token.Pos]bool) {
	keys := map[string]bool{}
	pos := map[token.Pos]bool{}
	for _, pkg := range p.Packages {
		inAssembly := pkg.Rel == "assembly" || strings.HasPrefix(pkg.Rel, "assembly/")
		inPolicySettings := pkg.Rel == "capability/policysettings"
		if !inAssembly && !inPolicySettings {
			continue
		}
		for _, sf := range pkg.Files {
			ast.Inspect(sf.AST, func(n ast.Node) bool {
				cl, ok := n.(*ast.CompositeLit)
				if !ok {
					return true
				}
				if psIsKeySpecType(cl.Type) {
					if v, at, ok := psWiredPortKeyValue(p, sf, pkg, cl); ok {
						keys[v] = true
						pos[at] = true
					}
					return false
				}
				if at, ok := cl.Type.(*ast.ArrayType); ok && psIsKeySpecType(at.Elt) {
					for _, elt := range cl.Elts {
						inner, ok := elt.(*ast.CompositeLit)
						if !ok {
							continue
						}
						if v, at, ok := psWiredPortKeyValue(p, sf, pkg, inner); ok {
							keys[v] = true
							pos[at] = true
						}
					}
					return false
				}
				return true
			})
		}
	}
	return keys, pos
}

func psWiredPortKeyValue(p *Project, sf *SourceFile, pkg *Package, cl *ast.CompositeLit) (string, token.Pos, bool) {
	for _, elt := range cl.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		id, ok := kv.Key.(*ast.Ident)
		if !ok || id.Name != "Key" {
			continue
		}
		v, ok := psResolveStringExpr(p, sf, pkg, kv.Value)
		if !ok || v == "" {
			return "", token.NoPos, false
		}
		return v, kv.Value.Pos(), true
	}
	return "", token.NoPos, false
}

func psInConstValueSpec(sf *SourceFile, pos token.Pos) bool {
	for _, d := range sf.AST.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for _, v := range vs.Values {
				if v.Pos() <= pos && pos < v.End() {
					return true
				}
			}
		}
	}
	return false
}