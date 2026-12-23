package main

import (
	"go/ast"
	"go/token"
	"path"
	"regexp"
	"strings"
)

// Subpackage-level and file-level property guards.
//
// Every rule in this file judges a PROPERTY — who owns an invariant, which
// layer may touch a capability, where a statement may live, who owns a
// generated artifact — and never a count of lines, files, symbols, exports,
// interfaces or methods. Counts stay in the observe channel as migration
// surface statistics only (AGENTS.md §2.1, 2026-12-16 unify). There is no
// baseline and no exemption list: an offending shape is red until it is gone.
const (
	ruleIORoster = "G5-IO-ROSTER"
	ruleSubHTTP  = "G5-SUB-HTTP"
	ruleSQLSink  = "G5-SQL-SINK"
	ruleGenMark  = "G5-GEN-MARK"
)

const (
	detailIORosterImport = "%q is an IO capability on the §7.1 roster: internal/ must not import it — reach it through an injected Deps port (same domain) or through the other domain's api/ contract (cross domain); a registered DAG facade edge does not authorize an IO capability"
	detailSubHTTPImport  = "invariant subpackage root imports %q: the HTTP egress belongs to surface/ (or an injected Fetch port); the only net/http reference allowed in a subpackage root is the transport-neutral http.SameSite* value"
	detailSQLSink        = "SQL statement %q lives in %q: only store/ owns SQL statements — the invariant layer receives values through Deps and never carries a statement"
	detailGenMark        = "%q is named like a generated artifact but carries no %q marker: declare the generator, otherwise the file is a hand-maintained second copy of a generated truth"
)

// g5IORoster makes the IO capability roster (AGENTS.md §6, §7.1) a real
// judgment instead of a comment. A sibling package whose package name is on
// the roster is an IO capability: it is reached through an injected Deps port,
// never by import. The DAG registry (scripts/arch/dag.txt) may declare a
// facade edge between two pure siblings, but it can never buy an IO
// capability — that edge stays red.
func g5IORoster(p *Project) []Finding {
	var out []Finding
	for _, pkg := range p.Packages {
		if DomainRoot(pkg.Rel) == "" {
			continue
		}
		for _, sf := range pkg.Files {
			if !isInternalFile(sf.Rel) {
				continue
			}
			for _, imp := range imports(sf) {
				target, isIO := p.rosterSibling(sf, imp)
				if !isIO {
					continue
				}
				out = append(out, Finding{Rule: ruleIORoster, Path: sf.Rel, Line: imp.Line,
					Detail: fmtStr(detailIORosterImport, target)})
			}
		}
	}
	return out
}

// rosterSibling returns the imported sibling package when that package is an IO
// capability on the roster. The sibling test is the same one G5 uses for the
// internal/ import allowlist, so the two rules agree on what "sibling" means.
func (p *Project) rosterSibling(sf *SourceFile, imp importRef) (string, bool) {
	rel, ok := p.RelOfImport(imp.Path)
	if !ok {
		return "", false
	}
	if internalImportViolation(sf.Rel, rel) != "sibling" {
		return "", false
	}
	target := p.PackageByImport(imp.Path)
	if target == nil || !ioRoster()[target.Name] {
		return "", false
	}
	return imp.Path, true
}

// g5SubHTTP keeps the HTTP transport out of an invariant subpackage root.
// surface/ owns the egress; the invariant layer only ever sees the injected
// Fetch port. The one reference a subpackage root may keep is the
// transport-neutral cookie policy value (http.SameSite*), which is a value,
// not an IO capability — the exemption is decided from the file's own
// selectors, never from its name or path.
func g5SubHTTP(p *Project) []Finding {
	var out []Finding
	for _, pkg := range p.Packages {
		if !InvariantSub(pkg.Rel) {
			continue
		}
		for _, sf := range pkg.Files {
			if sf.IsTest || path.Dir(sf.Rel) != pkg.Rel {
				continue
			}
			for _, imp := range imports(sf) {
				if imp.Path != "net/http" {
					continue
				}
				if httpOnlySameSiteValue(sf, imp) {
					continue
				}
				out = append(out, Finding{Rule: ruleSubHTTP, Path: sf.Rel, Line: imp.Line,
					Detail: fmtStr(detailSubHTTPImport, imp.Path)})
			}
		}
	}
	return out
}

// httpOnlySameSiteValue reports whether the file touches net/http exclusively
// through the transport-neutral http.SameSite* values.
func httpOnlySameSiteValue(sf *SourceFile, imp importRef) bool {
	if imp.Alias == "_" || imp.Alias == "." {
		return false
	}
	seen := false
	onlySameSite := true
	forEachSelector(sf, func(sel *ast.SelectorExpr, importPath string) {
		if importPath != imp.Path {
			return
		}
		seen = true
		if !strings.HasPrefix(sel.Sel.Name, "SameSite") {
			onlySameSite = false
		}
	})
	return seen && onlySameSite
}

// sqlStatementPatterns are the statement shapes that make a string literal
// "a SQL statement" rather than prose. They are matched against the literal
// value, so a comment or an identifier that merely contains the words never
// matches.
var sqlStatementPatterns = []struct {
	name string
	re   *regexp.Regexp
}{
	{"INSERT INTO", regexp.MustCompile(`(?i)\bINSERT\s+INTO\s+[A-Za-z_]`)},
	{"DELETE FROM", regexp.MustCompile(`(?i)\bDELETE\s+FROM\s+[A-Za-z_]`)},
	{"UPDATE ... SET", regexp.MustCompile(`(?i)\bUPDATE\s+[A-Za-z_][A-Za-z0-9_."]*\s+SET\s+[A-Za-z_$#]`)},
	{"SELECT ... FROM", regexp.MustCompile(`(?i)\bSELECT\s+(?:DISTINCT\s+)?[A-Za-z_][A-Za-z0-9_]*(?:\([^()]*\))?(?:\s*,\s*[A-Za-z_][A-Za-z0-9_]*(?:\([^()]*\))?)*\s+FROM\s+[A-Za-z_]`)},
}

// sqlStatementOf reports the statement shape of a string literal, or "".
func sqlStatementOf(value string) (string, bool) {
	for _, p := range sqlStatementPatterns {
		if p.re.MatchString(value) {
			return p.name, true
		}
	}
	return "", false
}

// g5SQLSink keeps SQL statement literals inside store/. The invariant layer
// receives values through Deps; only the store adapter owns statements.
// Out of scope by design: test files, migrations/ (the schema owner),
// store/ and surface/ (the adapter layers) and generator tool directories.
func g5SQLSink(p *Project) []Finding {
	var out []Finding
	for _, pkg := range p.Packages {
		for _, sf := range pkg.Files {
			if sf.IsTest || !sqlSinkScope(sf.Rel) {
				continue
			}
			consts := packageStringConstsForFile(sf)
			walkConstStrings(sf.AST, consts, func(value string, pos token.Pos, _ bool) {
				stmt, ok := sqlStatementOf(value)
				if !ok {
					return
				}
				out = append(out, Finding{Rule: ruleSQLSink, Path: sf.Rel, Line: sf.Fset.Position(pos).Line,
					Detail: fmtStr(detailSQLSink, stmt, sf.Rel)})
			})
		}
	}
	return out
}

// sqlSinkScope reports whether a production file may not own SQL statements.
func sqlSinkScope(rel string) bool {
	if InStore(rel) || InSurface(rel) {
		return false
	}
	if ClassOf(rel) == ClassMigrations {
		return false
	}
	return !isGeneratorToolPath(rel)
}

// isGeneratorToolPath reports whether rel belongs to a code generator (a gen/
// tool directory or a generated artifact), which owns its own output shape.
func isGeneratorToolPath(rel string) bool {
	for _, segment := range strings.Split(rel, "/") {
		if segment == "gen" {
			return true
		}
	}
	base := path.Base(rel)
	return isGeneratedFileName(base)
}

// generatedMarker is the canonical Go generated-file marker (cmd/go).
var generatedMarker = regexp.MustCompile(`(?m)^// Code generated .* DO NOT EDIT\.$`)

// isGeneratedFileName reports whether a file name declares itself a generated
// artifact (generated.go / *_gen.go / zz_generated*.go).
func isGeneratedFileName(name string) bool {
	return name == "generated.go" ||
		strings.HasSuffix(name, "_gen.go") ||
		strings.HasPrefix(name, "zz_generated")
}

// g5GenMark requires a generated artifact to declare its generator. A file
// that only LOOKS generated without the marker is a hand-maintained second
// copy of a generated truth — the exact shape the declaration-ledger rules
// ban.
func g5GenMark(p *Project) []Finding {
	var out []Finding
	for _, pkg := range p.Packages {
		for _, sf := range pkg.Files {
			if !isGeneratedFileName(sf.Name) {
				continue
			}
			if hasGeneratedMarker(sf) {
				continue
			}
			out = append(out, Finding{Rule: ruleGenMark, Path: sf.Rel,
				Detail: fmtStr(detailGenMark, sf.Name, "// Code generated ... DO NOT EDIT.")})
		}
	}
	return out
}

// hasGeneratedMarker reports whether the file carries the generated marker
// before its package clause.
func hasGeneratedMarker(sf *SourceFile) bool {
	pkgPos := sf.AST.Package
	for _, cg := range sf.AST.Comments {
		if cg.Pos() > pkgPos {
			continue
		}
		for _, c := range cg.List {
			if generatedMarker.MatchString(c.Text) {
				return true
			}
		}
	}
	return false
}
