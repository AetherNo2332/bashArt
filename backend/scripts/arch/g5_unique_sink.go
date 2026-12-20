package main

import (
	"go/ast"
	"go/token"
	"strings"
)

// Unique-violation sink guard (gap 4 of the architecture audit).
//
// foundation/sqltext owns the single uniqueness-violation predicate: it is the
// only place that introspects driver codes (pgconn SQLSTATE 23505 / modernc
// sqlite Code 2067,1555). foundation/sqldb re-exports it as a one-line codec
// facade on the sanctioned execution face; that re-export is not a second
// implementation in the §2.1 sense because it contains no rule of its own.
//
// This guard makes the single-source invariant executable without changing
// either public name (unifying the two names changes the foundation API and
// the identity/payment store call sites, which is a contract decision for the
// user). It rejects:
//   - any driver-code uniqueness marker outside foundation/sqltext, and
//   - any IsUniqueViolation that is not a pure delegation to foundation/sqltext.
const (
	ruleUniqueSink = "G5-unique-sink"

	detailUniqueDriverCode = "driver-code uniqueness marker %q outside foundation/sqltext: the unique-violation predicate has a single owner; call sqldb.IsUniqueViolation / sqltext.IsUniqueViolation instead of introspecting driver codes again"
	detailUniqueFacade     = "IsUniqueViolation outside foundation/sqltext must be a pure delegation to foundation/sqltext.IsUniqueViolation; a second predicate body reintroduces the rule the single-source guard removes"
)

var uniqueDriverMarkers = map[string]bool{
	"23505": true, // PostgreSQL SQLSTATE unique_violation
	"2067":  true, // modernc sqlite SQLITE_CONSTRAINT_UNIQUE
	"1555":  true, // modernc sqlite SQLITE_CONSTRAINT_PRIMARYKEY
}

func g5UniqueSink(p *Project) []Finding {
	var out []Finding
	sqltextPath := p.Module + "/foundation/sqltext"
	for _, pkg := range p.Packages {
		switch ClassOf(pkg.Rel) {
		case ClassFoundation, ClassCapability, ClassModules, ClassAssembly, ClassCmd, ClassMigrations:
		default:
			continue
		}
		// foundation/sqltext is the single sanctioned owner.
		if pkg.Rel == "foundation/sqltext" {
			continue
		}
		for _, sf := range pkg.Files {
			out = append(out, scanUniqueDriverMarkers(sf)...)
			out = append(out, scanUniqueFacade(p, sf, sqltextPath)...)
		}
	}
	return out
}

// scanUniqueDriverMarkers rejects the raw driver contracts of the uniqueness
// predicate anywhere except its owner. SQLState() is the pgconn interface;
// the numeric markers are the sqlite extended result codes.
func scanUniqueDriverMarkers(sf *SourceFile) []Finding {
	var out []Finding
	ast.Inspect(sf.AST, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.SelectorExpr:
			if node.Sel.Name == "SQLState" {
				out = append(out, Finding{Rule: ruleUniqueSink, Path: sf.Rel, Line: lineOf(sf, node),
					Detail: fmtStr(detailUniqueDriverCode, "SQLState()")})
			}
		case *ast.BasicLit:
			switch node.Kind {
			case token.STRING:
				if value, ok := unquoteGoString(node.Value); ok && uniqueDriverMarkers[value] {
					out = append(out, Finding{Rule: ruleUniqueSink, Path: sf.Rel, Line: lineOf(sf, node),
						Detail: fmtStr(detailUniqueDriverCode, value)})
				}
			case token.INT:
				v := strings.TrimSpace(node.Value)
				if v == "2067" || v == "1555" {
					out = append(out, Finding{Rule: ruleUniqueSink, Path: sf.Rel, Line: lineOf(sf, node),
						Detail: fmtStr(detailUniqueDriverCode, v)})
				}
			}
		}
		return true
	})
	return out
}

// scanUniqueFacade requires that any IsUniqueViolation declared outside
// foundation/sqltext is a pure delegation: a body with a single return whose
// expression is a call to <sqltext-alias>.IsUniqueViolation(...).
func scanUniqueFacade(p *Project, sf *SourceFile, sqltextPath string) []Finding {
	var out []Finding
	alias := aliasPath(sf)
	for _, d := range sf.AST.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Name.Name != "IsUniqueViolation" || fd.Body == nil {
			continue
		}
		if isPureUniqueDelegate(fd.Body, alias, p, sqltextPath) {
			continue
		}
		out = append(out, Finding{Rule: ruleUniqueSink, Path: sf.Rel, Line: lineOf(sf, fd),
			Detail: detailUniqueFacade})
	}
	return out
}

func isPureUniqueDelegate(body *ast.BlockStmt, alias map[string]string, p *Project, sqltextPath string) bool {
	if len(body.List) != 1 {
		return false
	}
	ret, ok := body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return false
	}
	call, ok := unparenExpr(ret.Results[0]).(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "IsUniqueViolation" {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	rel, inModule := p.RelOfImport(alias[id.Name])
	return inModule && rel == "foundation/sqltext"
}
