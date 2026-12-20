package main

import (
	"go/ast"
	"go/token"
	"strings"
)

// Dialect-sink guards (research report §5.2 G-3..G-5). These harden the store
// migration: after the old per-store WrapSQL/sqlDB/sqlTx templates and the
// local dialect copy were deleted, business code must not reintroduce a local
// adapter, a direct Rebind call, or a hand-written dialect branch. The only
// sanctioned branch escape hatch is the mechanical per-branch annotation
// `//arch:allow-dialect-branch: <reason>`; there is no file-level exemption
// list and no baseline.
const (
	ruleLocalTemplate = "G5-template"
	ruleRebindCall    = "G5-rebind"
	ruleDialectBranch = "G5-dialect"

	detailLocalTemplate = "local adapter template %q redeclared outside foundation/sqldb: the wrapped DB/Tx handle belongs to the injected sqldb face; business code must not define a WrapSQL/sqlDB/sqlTx function, type or variable"
	detailRebindCall    = "direct sqltext.Rebind call: placeholder rebinding runs inside the injected foundation/sqldb handle; use sqltext.Placeholders for IN(...) lists and let sqldb Exec/Query rebind"
	detailDialectBranch = "store branches on dialect constant %s: boolean/time/lock predicates must go through sqldb.BoolArg/TimeAfter/TimeBefore/LockRow; a genuinely Postgres-only primitive needs a //arch:allow-dialect-branch: <reason> annotation on the branch"

	// allowDialectBranchMarker is the only mechanical annotation a dialect
	// branch may carry. The rule recognizes this comment alone; a missing
	// marker means the branch is rejected, and a marker on an unrelated line
	// does not exempt another branch.
	allowDialectBranchMarker = "arch:allow-dialect-branch:"
)

// localTemplateNames is the old per-store adapter vocabulary that must stay
// deleted from business code.
var localTemplateNames = map[string]bool{
	"WrapSQL": true,
	"sqlDB":   true,
	"sqlTx":   true,
}

// --- G5-template: no local adapter template redeclaration -------------------

// g5LocalTemplate bans a WrapSQL/sqlDB/sqlTx function, type or variable
// declaration in capability/ and modules/ production code, and in foundation
// packages other than foundation/sqldb (the one package that owns the wrapped
// *sql.DB / *sql.Tx handle). Test files are excluded: store fixtures keep
// their own local connection variables.
func g5LocalTemplate(p *Project) []Finding {
	var out []Finding
	for _, pkg := range p.Packages {
		switch ClassOf(pkg.Rel) {
		case ClassCapability, ClassModules, ClassFoundation:
		default:
			continue
		}
		if pkg.Rel == "foundation/sqldb" {
			continue
		}
		for _, sf := range pkg.Files { // production files only
			out = append(out, scanLocalTemplateNames(sf)...)
		}
	}
	return out
}

func scanLocalTemplateNames(sf *SourceFile) []Finding {
	var out []Finding
	for _, d := range sf.AST.Decls {
		switch decl := d.(type) {
		case *ast.FuncDecl:
			if localTemplateNames[decl.Name.Name] {
				out = append(out, Finding{Rule: ruleLocalTemplate, Path: sf.Rel, Line: lineOf(sf, decl),
					Detail: fmtStr(detailLocalTemplate, decl.Name.Name)})
			}
			if decl.Recv != nil {
				for _, field := range decl.Recv.List {
					if name := receiverTypeName(field.Type); localTemplateNames[name] {
						out = append(out, Finding{Rule: ruleLocalTemplate, Path: sf.Rel, Line: lineOf(sf, decl),
							Detail: fmtStr(detailLocalTemplate, name)})
					}
				}
			}
		case *ast.GenDecl:
			for _, spec := range decl.Specs {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					if localTemplateNames[s.Name.Name] {
						out = append(out, Finding{Rule: ruleLocalTemplate, Path: sf.Rel, Line: lineOf(sf, s),
							Detail: fmtStr(detailLocalTemplate, s.Name.Name)})
					}
				case *ast.ValueSpec:
					for _, n := range s.Names {
						if localTemplateNames[n.Name] {
							out = append(out, Finding{Rule: ruleLocalTemplate, Path: sf.Rel, Line: lineOf(sf, n),
								Detail: fmtStr(detailLocalTemplate, n.Name)})
						}
					}
				}
			}
		}
	}
	return out
}

// --- G5-rebind: no direct sqltext.Rebind in business code -------------------

// g5RebindCall rejects sqltext.Rebind calls in capability/ and modules/
// production code. The only legal Rebind landing points are foundation/sqldb
// (Exec/Query/Exec/Query) and migrations/; sqltext.Placeholders and the other
// pure text helpers remain available to pure query builders.
func g5RebindCall(p *Project) []Finding {
	var out []Finding
	for _, pkg := range p.Packages {
		if ClassOf(pkg.Rel) != ClassCapability && ClassOf(pkg.Rel) != ClassModules {
			continue
		}
		for _, sf := range pkg.Files { // production files only
			forEachCall(sf, func(call *ast.CallExpr, importPath, name string, _ bool) {
				if name != "Rebind" || importPath == "" {
					return
				}
				rel, inModule := p.RelOfImport(importPath)
				if !inModule || rel != "foundation/sqltext" {
					return
				}
				out = append(out, Finding{Rule: ruleRebindCall, Path: sf.Rel, Line: lineOf(sf, call),
					Detail: detailRebindCall})
			})
		}
	}
	return out
}

// --- G5-dialect: no hand-written dialect branch in stores ------------------

// g5DialectBranch rejects store production code that branches on a dialect
// constant, or that writes a raw FOR UPDATE clause. Boolean codec, time
// predicate and row-lock choices belong to the injected sqldb face
// (BoolArg/TimeAfter/TimeBefore/LockRow). A genuinely Postgres-only primitive
// (the D4 advisory-lock sites) is allowed only when the branch carries the
// mechanical allow-dialect-branch annotation; DialectOf passed as an argument
// to an sqldb API is not a branch and stays green.
func g5DialectBranch(p *Project) []Finding {
	var out []Finding
	for _, pkg := range p.Packages {
		if ClassOf(pkg.Rel) != ClassCapability && ClassOf(pkg.Rel) != ClassModules {
			continue
		}
		for _, sf := range pkg.Files { // production files only
			if !InStore(sf.Rel) {
				continue
			}
			out = append(out, scanDialectComparisons(p, sf)...)
			out = append(out, scanRawRowLocks(sf)...)
		}
	}
	return out
}

func scanDialectComparisons(p *Project, sf *SourceFile) []Finding {
	var out []Finding
	alias := aliasPath(sf)
	ast.Inspect(sf.AST, func(n ast.Node) bool {
		bin, ok := n.(*ast.BinaryExpr)
		if !ok || (bin.Op != token.EQL && bin.Op != token.NEQ) {
			return true
		}
		constName := dialectConstName(bin.X, alias, p)
		if constName == "" {
			constName = dialectConstName(bin.Y, alias, p)
		}
		if constName == "" {
			return true
		}
		if branchAnnotated(sf, bin) {
			return true
		}
		out = append(out, Finding{Rule: ruleDialectBranch, Path: sf.Rel, Line: lineOf(sf, bin),
			Detail: fmtStr(detailDialectBranch, constName)})
		return true
	})
	return out
}

// dialectConstName reports the selector name when expr is a dialect constant
// reached from foundation/sqldb or foundation/sqltext (e.g.
// sqldb.Postgres / sqltext.SQLite).
func dialectConstName(expr ast.Expr, alias map[string]string, p *Project) string {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	if sel.Sel.Name != "Postgres" && sel.Sel.Name != "SQLite" {
		return ""
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok {
		return ""
	}
	rel, inModule := p.RelOfImport(alias[id.Name])
	if !inModule {
		return ""
	}
	if rel == "foundation/sqldb" || rel == "foundation/sqltext" {
		return sel.Sel.Name
	}
	return ""
}

// scanRawRowLocks rejects FOR UPDATE written straight into a store statement.
// Row locking goes through sqldb.LockRow, which emits the clause only on
// Postgres and stays a no-op on SQLite.
func scanRawRowLocks(sf *SourceFile) []Finding {
	var out []Finding
	consts := packageStringConstsForFile(sf)
	walkConstStrings(sf.AST, consts, func(value string, pos token.Pos, _ bool) {
		if !strings.Contains(strings.ToUpper(value), "FOR UPDATE") {
			return
		}
		line := sf.Fset.Position(pos).Line
		if lineAnnotated(sf, line) {
			return
		}
		out = append(out, Finding{Rule: ruleDialectBranch, Path: sf.Rel, Line: line,
			Detail: "raw FOR UPDATE clause in store SQL: row locking goes through sqldb.LockRow (the sqldb face emits FOR UPDATE only on Postgres)"})
	})
	return out
}

// branchAnnotated reports whether the binary-expr branch is covered by the
// mechanical annotation: either a marker comment on the branch line or within
// the three lines above it, or the marker in the enclosing function's doc
// comment. There is no file-level exemption.
func branchAnnotated(sf *SourceFile, bin *ast.BinaryExpr) bool {
	line := lineOf(sf, bin)
	if lineAnnotated(sf, line) {
		return true
	}
	if fd := enclosingFunc(sf, bin.Pos()); fd != nil && fd.Doc != nil {
		for _, c := range fd.Doc.List {
			if strings.Contains(c.Text, allowDialectBranchMarker) {
				return true
			}
		}
	}
	return false
}

// lineAnnotated reports whether a marker comment sits on the given line or
// the three lines immediately above it.
func lineAnnotated(sf *SourceFile, line int) bool {
	for _, cg := range sf.AST.Comments {
		for _, c := range cg.List {
			l := sf.Fset.Position(c.Pos()).Line
			if l >= line-3 && l <= line && strings.Contains(c.Text, allowDialectBranchMarker) {
				return true
			}
		}
	}
	return false
}

func enclosingFunc(sf *SourceFile, pos token.Pos) *ast.FuncDecl {
	for _, d := range sf.AST.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok {
			continue
		}
		if fd.Pos() <= pos && pos <= fd.End() {
			return fd
		}
	}
	return nil
}

// packageStringConstsForFile folds this file's package-level string constants
// so raw SQL literals assembled from named consts can be inspected.
func packageStringConstsForFile(sf *SourceFile) map[string]string {
	// packageStringConsts works per package; a file-local pass is enough here:
	// only consts declared in this file participate in its own statements.
	consts := map[string]string{}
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
			for i, name := range vs.Names {
				if i >= len(vs.Values) || name.Name == "_" {
					continue
				}
				if value, ok := evalConstString(vs.Values[i], consts); ok {
					consts[name.Name] = value
				}
			}
		}
	}
	return consts
}
