package main

import (
	"go/ast"
	"go/token"
	"strings"
)

// Reskin guards (gap 3 of the architecture audit). The existing dialect
// guards are symbol-name/path allowlists: they catch sqltext.Rebind calls and
// comparisons against sqldb.Postgres / sqltext.SQLite constants. A copy of the
// rebind algorithm under a different name, a hand-typed "postgres" string
// comparison, or a high-level package writing a raw $n placeholder all bypass
// those symbol checks. These guards close that gap by inspecting the *shape*
// of the code rather than the names it uses. They are pure static analysis:
// no production code is changed, and the current tree is clean under them.
const (
	ruleDialectString = "G5-dialect-string"
	ruleDialectRawN   = "G5-dialect-rawn"
	ruleRebindReskin  = "G5-rebind-reskin"

	detailDialectString = "hand-typed dialect string %q compared in a store: dialect choices must go through sqldb.DialectOf and the sqldb codecs; a literal %q is a second (renamed) dialect implementation the constant-based G5-dialect cannot see"
	detailDialectRawN   = "raw %s placeholder in a production SQL literal: statements use '?' and are rebound once inside foundation/sqldb; a literal %s bypasses that single rebind sink"
	detailRebindReskin  = "hand-rolled placeholder rebinding (%s): rewriting '?' to '$'+ordinal belongs only in foundation/sqltext.Rebind; a local copy under any name must call the sqldb handle with '?' instead"
)

// g5DialectStringCompare catches dialect decisions made by comparing against a
// hand-typed string literal ("postgres" / "sqlite") instead of the sanctioned
// sqldb.Postgres / sqltext.SQLite constants checked by g5DialectBranch.
// Scoped to store/ production files, matching G5-dialect, and honours the
// same //arch:allow-dialect-branch: escape.
func g5DialectStringCompare(p *Project) []Finding {
	var out []Finding
	for _, pkg := range p.Packages {
		if ClassOf(pkg.Rel) != ClassCapability && ClassOf(pkg.Rel) != ClassModules {
			continue
		}
		for _, sf := range pkg.Files {
			if !InStore(sf.Rel) {
				continue
			}
			out = append(out, scanDialectStringLiterals(sf)...)
		}
	}
	return out
}

func scanDialectStringLiterals(sf *SourceFile) []Finding {
	var out []Finding
	consts := packageStringConstsForFile(sf)
	ast.Inspect(sf.AST, func(n ast.Node) bool {
		bin, ok := n.(*ast.BinaryExpr)
		if !ok || (bin.Op != token.EQL && bin.Op != token.NEQ) {
			return true
		}
		for _, operand := range []ast.Expr{bin.X, bin.Y} {
			value, ok := dialectStringLiteral(operand, consts)
			if !ok {
				continue
			}
			if branchAnnotated(sf, bin) {
				return true
			}
			out = append(out, Finding{Rule: ruleDialectString, Path: sf.Rel, Line: lineOf(sf, bin),
				Detail: fmtStr(detailDialectString, value, value)})
			return true
		}
		return true
	})
	return out
}

// dialectStringLiteral reports a constant string equal to a supported dialect
// name. Both inline literals and file-local string constants are folded.
func dialectStringLiteral(expr ast.Expr, consts map[string]string) (string, bool) {
	value, ok := evalConstString(unparenExpr(expr), consts)
	if !ok {
		return "", false
	}
	lower := strings.ToLower(strings.TrimSpace(value))
	switch lower {
	case "postgres", "postgresql", "pgx", "sqlite", "sqlite3":
		return value, true
	}
	return "", false
}

// g5RawDollarPlaceholder catches raw $n placeholders written into SQL string
// literals by capability/modules production code. The single rebind sink is
// foundation/sqldb (Exec/Query rebind '?' internally); a literal $n in a higher
// layer is a second, unchecked placeholder dialect.
func g5RawDollarPlaceholder(p *Project) []Finding {
	var out []Finding
	for _, pkg := range p.Packages {
		if ClassOf(pkg.Rel) != ClassCapability && ClassOf(pkg.Rel) != ClassModules {
			continue
		}
		for _, sf := range pkg.Files {
			out = append(out, scanRawDollarLiterals(sf)...)
		}
	}
	return out
}

func scanRawDollarLiterals(sf *SourceFile) []Finding {
	var out []Finding
	consts := packageStringConstsForFile(sf)
	walkConstStrings(sf.AST, consts, func(value string, pos token.Pos, singleLiteral bool) {
		ordinal, ok := firstDollarOrdinal(value)
		if !ok {
			return
		}
		// Only SQL-looking literals are flagged: a bcrypt hash "$2a$10$..." or
		// a regexp replacement "$1$2" is not a placeholder rebinding.
		if !containsAny(strings.ToUpper(value), "SELECT", "INSERT", "UPDATE", "DELETE", "MERGE", "VALUES", "RETURNING", "CONFLICT", "ON CONFLICT") {
			return
		}
		line := sf.Fset.Position(pos).Line
		if lineAnnotated(sf, line) {
			return
		}
		_ = singleLiteral
		out = append(out, Finding{Rule: ruleDialectRawN, Path: sf.Rel, Line: line,
			Detail: fmtStr(detailDialectRawN, ordinal, ordinal)})
	})
	return out
}

// firstDollarOrdinal returns the first "$<digits>" found in s. A '$' followed
// by a non-digit (bcrypt "$2a$10$" is "$2" though) — the caller's SQL-keyword
// gate keeps those out, so this is intentionally a simple lexical scan.
func firstDollarOrdinal(s string) (string, bool) {
	for i := 0; i < len(s); i++ {
		if s[i] != '$' || i+1 >= len(s) {
			continue
		}
		j := i + 1
		for j < len(s) && s[j] >= '0' && s[j] <= '9' {
			j++
		}
		if j > i+1 {
			return s[i:j], true
		}
	}
	return "", false
}

// g5RebindReskin catches a copy of Rebind written under a different name: a
// production function that both emits a '$' byte/string and formats an integer
// ordinal (strconv.Itoa / strconv.FormatInt). foundation/sqltext owns this
// shape; no other production file may reproduce it.
func g5RebindReskin(p *Project) []Finding {
	var out []Finding
	for _, pkg := range p.Packages {
		switch ClassOf(pkg.Rel) {
		case ClassCapability, ClassModules, ClassFoundation:
		default:
			continue
		}
		// foundation/sqltext is the single sanctioned Rebind implementation;
		// foundation/sqldb is its caller. Both stay exempt.
		if pkg.Rel == "foundation/sqltext" || pkg.Rel == "foundation/sqldb" {
			continue
		}
		for _, sf := range pkg.Files {
			out = append(out, scanRebindShape(sf)...)
		}
	}
	return out
}

func scanRebindShape(sf *SourceFile) []Finding {
	var out []Finding
	alias := aliasPath(sf)
	formatters := qualifiersForImport(alias, "strconv")
	for _, d := range sf.AST.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Body == nil {
			continue
		}
		emits := ""
		formats := ""
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.BasicLit:
				if emits == "" && isDollarEmit(node) {
					emits = node.Value
				}
			case *ast.CallExpr:
				if formats != "" {
					return true
				}
				sel, ok := node.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				id, ok := sel.X.(*ast.Ident)
				if !ok || !formatters[id.Name] {
					return true
				}
				if sel.Sel.Name == "Itoa" || sel.Sel.Name == "FormatInt" || sel.Sel.Name == "FormatUint" {
					formats = "strconv." + sel.Sel.Name
				}
			}
			return true
		})
		if emits != "" && formats != "" {
			out = append(out, Finding{Rule: ruleRebindReskin, Path: sf.Rel, Line: lineOf(sf, fd),
				Detail: fmtStr(detailRebindReskin, formats+" + "+emits)})
		}
	}
	return out
}

func isDollarEmit(lit *ast.BasicLit) bool {
	switch lit.Kind {
	case token.CHAR:
		return lit.Value == "'$'"
	case token.STRING:
		value, ok := unquoteGoString(lit.Value)
		return ok && value == "$"
	}
	return false
}
