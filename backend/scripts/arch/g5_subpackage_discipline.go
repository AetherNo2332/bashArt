package main

import (
	"go/ast"
	"io/fs"
	"path"
	"strings"
)

const (
	ruleSubDiscipline = "G5"

	detailBlacklistDir      = "forbidden directory %q: the target skeleton is api/ + facade.go + module.go + flat invariant subpackages + store/ + surface/, never a technical-layer or shared bucket"
	detailFacadeBranch      = "facade.go may hold aliases, constants, embeddings and one-line forwarding only; %s is banned"
	detailFacadeField       = "facade.go declares a named struct field %q: aggregated exports use embedding (no named fields) so the facade cannot grow state"
	detailFacadeSib         = "%q imports sibling package %q: a subpackage facade validates Deps and forwards only; sibling capabilities move into internal/ (facade edge) or Deps (port edge)"
	detailExtraExport       = "%q exports function %q: only <sub>.go may export functions in an invariant subpackage (everything else is internal/)"
	detailSiblingField      = "struct %q field %q holds the named sibling type %q: neither edge may store a sibling instance in a field"
	detailDepsSibling       = "Deps field %q uses sibling type %q: declare the narrow port locally (port edge) or use the pure value directly (facade edge)"
	detailIOPort            = "%q is a sibling capability reached from internal/: internal/ may only import stdlib, foundation/, this domain's api/ and its own subtree (facade edges need an explicit DAG entry)"
	detailAssertSib         = "type assertion to sibling concrete type %q: runtime penetration is banned in both edge models"
	detailTxToken           = "transaction token %q outside store/: only store/ (or an explicit Atomic/Tx port) owns Begin/Commit/Rollback/Transaction"
	detailORMToken          = "ORM handle %q outside store/: row-level neutrality is a store/-only privilege"
	detailPrint             = "%s.%s outside surface/ and store/: logging goes through an injected Log port with the fixed key set"
	detailEnvRead           = "%s.%s inside a capability/domain package: configuration arrives through Deps/policysettings, never from the process environment"
	detailSQLInInternal     = "internal/ imports database/sql: only store/ owns SQL; internal logic receives values through Deps"
	detailSQLOutsideAdapter = "non-adapter package imports database/sql: only surface/ owns the driver; store and domain code reach it through foundation/sqldb and the injected tx.DB port"
	detailHTTPInInternal    = "internal/ may not import net/http (%q): the only egress is the injected Fetch port with neutral request/response types"
	detailTestIO            = "subpackage test uses %q: subpackage tests run on fake Deps only (no DB, HTTP, sockets or filesystem)"
	detailTestSkip          = "t.Skip in a subpackage test: skipped invariants are not allowed; register a debt entry instead"
	detailNoSubTest         = "invariant subpackage %q has no %q test: every subpackage proves its invariant with a fake-Deps test"
)

// ioRoster is the explicit IO capability roster from §7.1. A sibling on this
// list is always reached through a Deps port.
func ioRoster() map[string]bool {
	return map[string]bool{
		"store": true, "billing": true, "assets": true, "task": true,
		"generation": true, "audit": true, "eventbus": true,
		"policysettings": true, "identity": true, "db": true, "sql": true,
	}
}

func blacklistedDir() map[string]bool {
	return map[string]bool{
		"domain": true, "application": true, "adapters": true, "ports": true,
		"shared": true, "common": true, "pkg": true, "utils": true,
	}
}

// g5SubpackageDiscipline enforces S1..S6 and the §7.1 facade-edge/port-edge
// decision procedure.
func g5SubpackageDiscipline(p *Project) []Finding {
	var out []Finding
	out = append(out, g5BlacklistDirs(p)...)
	out = append(out, g5MissingSubTests(p)...)

	for _, pkg := range p.Packages {
		if DomainRoot(pkg.Rel) == "" {
			continue
		}
		for _, sf := range pkg.Files {
			if sf.Name == "facade.go" {
				out = append(out, g5FacadePurity(sf)...)
			}
			if InvariantSub(pkg.Rel) {
				out = append(out, g5SubFacade(p, pkg, sf)...)
			}
			if isSubpackageRootFile(sf.Rel) || isInternalFile(sf.Rel) {
				out = append(out, g5StructFields(p, sf)...)
			}
			if isInternalFile(sf.Rel) {
				out = append(out, g5InternalImports(p, sf)...)
			}
			if ClassOf(pkg.Rel) == ClassCapability || ClassOf(pkg.Rel) == ClassModules {
				out = append(out, g5TxAndLogging(pkg, sf)...)
				out = append(out, g5EnvReads(pkg, sf)...)
				out = append(out, g5SQLOutsideAdapter(pkg, sf)...)
			}
		}
		for _, sf := range pkg.Tests {
			if isSubpackageTest(sf.Rel) {
				out = append(out, g5TestConstraints(sf)...)
			}
		}
	}
	return out
}

// g5MissingSubTests requires <sub>_test.go next to every <sub>.go facade.
func g5MissingSubTests(p *Project) []Finding {
	var out []Finding
	for _, pkg := range p.Packages {
		if !InvariantSub(pkg.Rel) || !isCapability(pkg.Rel) {
			continue
		}
		sub := Entry(pkg.Rel)
		want := sub + "_test.go"
		found := false
		for _, sf := range pkg.Tests {
			if sf.Name == want {
				found = true
				break
			}
		}
		if !found {
			out = append(out, Finding{Rule: ruleSubDiscipline, Path: pkg.Rel, Detail: fmtStr(detailNoSubTest, pkg.Rel, want)})
		}
	}
	return out
}

func isSubpackageRootFile(rel string) bool {
	if !InvariantSub(path.Dir(rel)) {
		return false
	}
	return !strings.HasSuffix(rel, "_test.go")
}

func isInternalFile(rel string) bool {
	dir := path.Dir(rel)
	if DomainRoot(dir) == "" {
		return false
	}
	for _, segment := range strings.Split(dir, "/") {
		if segment == "internal" {
			return !strings.HasSuffix(rel, "_test.go")
		}
	}
	return false
}

// isSubpackageTest covers both the invariant subpackage root and everything
// under its internal/.
func isSubpackageTest(rel string) bool {
	dir := path.Dir(rel)
	if InvariantSub(dir) {
		return true
	}
	if DomainRoot(dir) == "" {
		return false
	}
	rest := strings.TrimPrefix(dir, DomainRoot(dir))
	return strings.Contains(rest, "/internal")
}

// g5BlacklistDirs rejects technical-layer and shared buckets anywhere under
// capability/ or modules/.
func g5BlacklistDirs(p *Project) []Finding {
	var out []Finding
	for _, top := range []Class{ClassCapability, ClassModules} {
		root := string(top)
		start := path.Join(p.Root, root)
		err := fs.WalkDir(p.FS, start, func(full string, d fs.DirEntry, err error) error {
			if err != nil || !d.IsDir() {
				return nil
			}
			rel := strings.TrimPrefix(strings.TrimPrefix(full, p.Root), "/")
			if rel == root {
				return nil
			}
			if blacklistedDir()[d.Name()] {
				out = append(out, Finding{Rule: ruleSubDiscipline, Path: rel + "/", Detail: fmtStr(detailBlacklistDir, d.Name())})
				return fs.SkipDir
			}
			return nil
		})
		if err != nil {
			continue
		}
	}
	return out
}

// g5FacadePurity keeps facade.go branch-free and state-free.
func g5FacadePurity(sf *SourceFile) []Finding {
	var out []Finding
	ast.Inspect(sf.AST, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.IfStmt:
			out = append(out, Finding{Rule: ruleSubDiscipline, Path: sf.Rel, Line: lineOf(sf, n), Detail: fmtStr(detailFacadeBranch, "if")})
		case *ast.SwitchStmt:
			out = append(out, Finding{Rule: ruleSubDiscipline, Path: sf.Rel, Line: lineOf(sf, n), Detail: fmtStr(detailFacadeBranch, "switch")})
		case *ast.TypeSwitchStmt:
			out = append(out, Finding{Rule: ruleSubDiscipline, Path: sf.Rel, Line: lineOf(sf, n), Detail: fmtStr(detailFacadeBranch, "type switch")})
		case *ast.ForStmt:
			out = append(out, Finding{Rule: ruleSubDiscipline, Path: sf.Rel, Line: lineOf(sf, n), Detail: fmtStr(detailFacadeBranch, "for")})
		case *ast.RangeStmt:
			out = append(out, Finding{Rule: ruleSubDiscipline, Path: sf.Rel, Line: lineOf(sf, n), Detail: fmtStr(detailFacadeBranch, "range")})
		case *ast.AssignStmt:
			out = append(out, Finding{Rule: ruleSubDiscipline, Path: sf.Rel, Line: lineOf(sf, n), Detail: fmtStr(detailFacadeBranch, "assignment")})
		case *ast.StructType:
			for _, f := range n.Fields.List {
				if len(f.Names) > 0 {
					out = append(out, Finding{Rule: ruleSubDiscipline, Path: sf.Rel, Line: lineOf(sf, f), Detail: fmtStr(detailFacadeField, f.Names[0].Name)})
				}
			}
		}
		return true
	})
	return out
}

// g5SubFacade covers the subpackage facade edge rules (G1 owns the budgets).
func g5SubFacade(p *Project, pkg *Package, sf *SourceFile) []Finding {
	var out []Finding
	sub := Entry(pkg.Rel)
	facade := sub + ".go"
	if sf.Name == facade {
		// Capability facades import no sibling: sibling work lives in internal/
		// (facade edge) or Deps (port edge). A business feature's subpackages
		// (view→node, read→view, write→node) legitimately compose each other
		// along a declared DAG — that is one feature, not two capability axes.
		if !isCapability(pkg.Rel) {
			return out
		}
		for _, imp := range imports(sf) {
			rel, ok := p.RelOfImport(imp.Path)
			if !ok {
				continue
			}
			if sibling, isSib := sameDomainSibling(pkg.Rel, rel); isSib {
				out = append(out, Finding{Rule: ruleSubDiscipline, Path: sf.Rel, Line: imp.Line,
					Detail: fmtStr(detailFacadeSib, sf.Name, sibling)})
			}
		}
		return out
	}
	for _, d := range sf.AST.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Recv != nil || !isExported(fd.Name.Name) {
			continue
		}
		out = append(out, Finding{Rule: ruleSubDiscipline, Path: sf.Rel, Line: lineOf(sf, fd),
			Detail: fmtStr(detailExtraExport, sf.Name, fd.Name.Name)})
	}
	return out
}

// g5StructFields rejects sibling instances (and composite containers of them) in
// any struct of the subpackage root or its internal packages.
func g5StructFields(p *Project, sf *SourceFile) []Finding {
	var out []Finding
	alias := aliasPath(sf)
	for name, st := range structTypes(sf) {
		for _, f := range st.Fields.List {
			fieldName := ""
			if len(f.Names) > 0 {
				fieldName = f.Names[0].Name
			} else {
				fieldName = "(embedded)"
			}
			for _, ref := range selectorPaths(f.Type, alias) {
				rel, inModule := p.RelOfImport(ref.importPath)
				if !inModule {
					continue
				}
				if _, isSib := sameDomainSibling(sf.Dir, rel); !isSib {
					continue
				}
				if name == "Deps" {
					out = append(out, Finding{Rule: ruleSubDiscipline, Path: sf.Rel, Line: lineOf(sf, f),
						Detail: fmtStr(detailDepsSibling, fieldName, ref.importPath+"."+ref.typeName)})
					continue
				}
				out = append(out, Finding{Rule: ruleSubDiscipline, Path: sf.Rel, Line: lineOf(sf, f),
					Detail: fmtStr(detailSiblingField, name, fieldName, ref.importPath+"."+ref.typeName)})
			}
		}
	}
	return out
}

type typeRef struct {
	importPath string
	typeName   string
}

// selectorPaths unwraps stars, slices, arrays, maps, channels, generics and
// function types and returns every qualified type reference it contains.
func selectorPaths(expr ast.Expr, alias map[string]string) []typeRef {
	if expr == nil {
		return nil
	}
	switch t := expr.(type) {
	case *ast.StarExpr:
		return selectorPaths(t.X, alias)
	case *ast.ParenExpr:
		return selectorPaths(t.X, alias)
	case *ast.ArrayType:
		return selectorPaths(t.Elt, alias)
	case *ast.Ellipsis:
		return selectorPaths(t.Elt, alias)
	case *ast.MapType:
		return append(selectorPaths(t.Key, alias), selectorPaths(t.Value, alias)...)
	case *ast.ChanType:
		return selectorPaths(t.Value, alias)
	case *ast.FuncType:
		var out []typeRef
		if t.Params != nil {
			for _, f := range t.Params.List {
				out = append(out, selectorPaths(f.Type, alias)...)
			}
		}
		if t.Results != nil {
			for _, f := range t.Results.List {
				out = append(out, selectorPaths(f.Type, alias)...)
			}
		}
		return out
	case *ast.IndexExpr:
		return append(selectorPaths(t.X, alias), selectorPaths(t.Index, alias)...)
	case *ast.IndexListExpr:
		out := selectorPaths(t.X, alias)
		for _, idx := range t.Indices {
			out = append(out, selectorPaths(idx, alias)...)
		}
		return out
	case *ast.SelectorExpr:
		id, ok := t.X.(*ast.Ident)
		if !ok {
			return nil
		}
		importPath := alias[id.Name]
		if importPath == "" {
			return nil
		}
		return []typeRef{{importPath: importPath, typeName: t.Sel.Name}}
	}
	return nil
}

// g5InternalImports enforces the internal/ import allowlist and the SQL ban.
func g5InternalImports(p *Project, sf *SourceFile) []Finding {
	var out []Finding
	dag := p.DAG()
	domain := path.Base(DomainRoot(sf.Rel))
	from := Entry(sf.Rel)
	for _, imp := range imports(sf) {
		switch {
		case imp.Path == "database/sql":
			out = append(out, Finding{Rule: ruleSubDiscipline, Path: sf.Rel, Line: imp.Line, Detail: detailSQLInInternal})
			continue
		case imp.Path == "net/http", strings.HasPrefix(imp.Path, "net/http/"):
			out = append(out, Finding{Rule: ruleSubDiscipline, Path: sf.Rel, Line: imp.Line,
				Detail: fmtStr(detailHTTPInInternal, imp.Path)})
			continue
		}
		rel, ok := p.RelOfImport(imp.Path)
		if !ok {
			continue
		}
		reason := internalImportViolation(sf.Rel, rel)
		if reason == "" {
			continue
		}
		if _, isIO := p.rosterSibling(sf, imp); isIO {
			// The IO capability roster owns this edge (G5-IO-ROSTER): a roster
			// package is reached through an injected Deps port, and a registered
			// DAG facade edge does not authorize it. G5 does not report it twice.
			continue
		}
		if reason == "sibling" && dag[domain+" "+from+" "+Entry(rel)] {
			continue
		}
		out = append(out, Finding{Rule: ruleSubDiscipline, Path: sf.Rel, Line: imp.Line,
			Detail: fmtStr(detailIOPort, imp.Path)})
	}
	forEachCall(sf, func(call *ast.CallExpr, importPath, name string, _ bool) {
		if importPath != "net/http" {
			return
		}
		switch name {
		case "ListenAndServe", "ListenAndServeTLS", "Serve", "NewServeMux", "HandleFunc", "Handle":
			out = append(out, Finding{Rule: ruleSubDiscipline, Path: sf.Rel, Line: lineOf(sf, call),
				Detail: fmtStr(detailHTTPInInternal, "http."+name)})
		}
	})
	alias := aliasPath(sf)
	ast.Inspect(sf.AST, func(n ast.Node) bool {
		ta, ok := n.(*ast.TypeAssertExpr)
		if !ok || ta.Type == nil {
			return true
		}
		for _, ref := range selectorPaths(ta.Type, alias) {
			rel, inModule := p.RelOfImport(ref.importPath)
			if !inModule {
				continue
			}
			if _, isSib := sameDomainSibling(sf.Dir, rel); isSib {
				out = append(out, Finding{Rule: ruleSubDiscipline, Path: sf.Rel, Line: lineOf(sf, ta),
					Detail: fmtStr(detailAssertSib, ref.importPath+"."+ref.typeName)})
			}
		}
		return true
	})
	return out
}

// g5SQLOutsideAdapter bans database/sql in capability/module production files
// outside the surface/ adapter directory. The store/ transition exemption is
// GONE (2026-12-21): all store production files now use foundation/sqldb's
// NullString/NullFloat64/ErrNoRows wrappers, so store/ is scanned like any
// other capability/module package. surface/ still owns HTTP and driver wiring
// and keeps its exemption. Subpackage roots, facades, module/api, internal/ and
// store/ reach the database only through foundation/sqldb and the injected
// tx.DB port, so a driver-level error such as sql.ErrNoRows never leaks into an
// invariant layer.
func g5SQLOutsideAdapter(pkg *Package, sf *SourceFile) []Finding {
	var out []Finding
	if InSurface(sf.Rel) {
		return out
	}
	for _, imp := range imports(sf) {
		if imp.Path == "database/sql" {
			out = append(out, Finding{Rule: ruleSubDiscipline, Path: sf.Rel, Line: imp.Line,
				Detail: detailSQLOutsideAdapter})
		}
	}
	return out
}

// internalImportViolation is the internal/ DAG: stdlib, foundation/, migrations,
// this domain's api/ and its own subtree only.
func internalImportViolation(importerRel, importedRel string) string {
	if ClassOf(importedRel) == ClassFoundation || ClassOf(importedRel) == ClassMigrations {
		return ""
	}
	domain := DomainRoot(importerRel)
	if domain == "" {
		return "outside"
	}
	if importedRel == domain+"/api" || strings.HasPrefix(importedRel, domain+"/api/") {
		return ""
	}
	if strings.HasPrefix(importedRel, domain+"/") {
		rest := strings.TrimPrefix(importedRel, domain+"/")
		first := rest
		if i := strings.IndexByte(rest, '/'); i >= 0 {
			first = rest[:i]
		}
		ownSub := Entry(importerRel)
		if first == ownSub {
			return ""
		}
		return "sibling"
	}
	return "sibling"
}

// g5TxAndLogging bans transaction tokens and direct printing outside the
// adapter layers. It unwraps chained receivers, so t.deps.DB.Begin() is caught.
func g5TxAndLogging(pkg *Package, sf *SourceFile) []Finding {
	var out []Finding
	exempt := InStore(sf.Rel) || InSurface(sf.Rel) || ClassOf(pkg.Rel) == ClassAssembly
	forEachCall(sf, func(call *ast.CallExpr, importPath, name string, chained bool) {
		switch name {
		case "Begin", "Commit", "Rollback", "Transaction":
			// Capability code may never reach a transaction token (bare or
			// chained) outside store/ — a chained t.deps.DB.Tx.Begin() is the
			// exact shape the guard was hardened to catch. A business module,
			// however, orchestrates one unit of work through its declared Store
			// port (store.Commit(ctx, tx)): that is the "store owns the
			// transaction" design, not a raw handle escape.
			if isCapability(pkg.Rel) && !InStore(sf.Rel) && ClassOf(pkg.Rel) != ClassAssembly {
				out = append(out, Finding{Rule: ruleSubDiscipline, Path: sf.Rel, Line: lineOf(sf, call),
					Detail: fmtStr(detailTxToken, name)})
			}
			return
		}
		if chained || importPath == "" {
			return
		}
		if !exempt && (importPath == "fmt" || importPath == "log") {
			switch name {
			case "Print", "Printf", "Println", "Fatal", "Fatalf", "Fatalln", "Panic", "Panicf", "Panicln":
				out = append(out, Finding{Rule: ruleSubDiscipline, Path: sf.Rel, Line: lineOf(sf, call),
					Detail: fmtStr(detailPrint, importPath, name)})
			}
		}
	})
	forEachSelector(sf, func(sel *ast.SelectorExpr, importPath string) {
		if importPath != "" && strings.Contains(importPath, "gorm") {
			out = append(out, Finding{Rule: ruleSubDiscipline, Path: sf.Rel, Line: lineOf(sf, sel),
				Detail: fmtStr(detailORMToken, importPath+"."+sel.Sel.Name)})
		}
	})
	return out
}

// g5EnvReads bans process-level configuration reads inside capabilities.
func g5EnvReads(pkg *Package, sf *SourceFile) []Finding {
	var out []Finding
	forEachSelector(sf, func(sel *ast.SelectorExpr, importPath string) {
		name := sel.Sel.Name
		switch {
		case importPath == "os" && (name == "Getenv" || name == "Setenv" || name == "ReadFile" || name == "WriteFile" || name == "ReadDir"):
			out = append(out, Finding{Rule: ruleSubDiscipline, Path: sf.Rel, Line: lineOf(sf, sel),
				Detail: fmtStr(detailEnvRead, "os", name)})
		case importPath == "flag" || strings.Contains(importPath, "viper"):
			out = append(out, Finding{Rule: ruleSubDiscipline, Path: sf.Rel, Line: lineOf(sf, sel),
				Detail: fmtStr(detailEnvRead, importPath, name)})
		}
	})
	return out
}

// g5TestConstraints keeps subpackage tests on fake Deps.
func g5TestConstraints(sf *SourceFile) []Finding {
	var out []Finding
	for _, imp := range imports(sf) {
		switch {
		case imp.Path == "database/sql":
			out = append(out, Finding{Rule: ruleSubDiscipline, Path: sf.Rel, Line: imp.Line, Detail: fmtStr(detailTestIO, "database/sql")})
		case strings.HasSuffix(imp.Path, "httptest"), imp.Path == "net/http", strings.HasPrefix(imp.Path, "net/http/"):
			out = append(out, Finding{Rule: ruleSubDiscipline, Path: sf.Rel, Line: imp.Line, Detail: fmtStr(detailTestIO, imp.Path)})
		case imp.Path == "net":
			out = append(out, Finding{Rule: ruleSubDiscipline, Path: sf.Rel, Line: imp.Line, Detail: fmtStr(detailTestIO, "net")})
		}
	}
	forEachCall(sf, func(call *ast.CallExpr, importPath, name string, chained bool) {
		switch {
		case importPath == "database/sql" && (name == "Open" || name == "OpenDB"):
			out = append(out, Finding{Rule: ruleSubDiscipline, Path: sf.Rel, Line: lineOf(sf, call), Detail: fmtStr(detailTestIO, "sql."+name)})
		case importPath == "net":
			out = append(out, Finding{Rule: ruleSubDiscipline, Path: sf.Rel, Line: lineOf(sf, call), Detail: fmtStr(detailTestIO, "net."+name)})
		case !chained && importPath == "" && (name == "Skip" || name == "Skipf" || name == "SkipNow"):
			out = append(out, Finding{Rule: ruleSubDiscipline, Path: sf.Rel, Line: lineOf(sf, call), Detail: detailTestSkip})
		}
	})
	return out
}

// sameDomainSibling reports whether rel is a package of the same domain that is
// neither the importer itself nor the api/ contract edge.
func sameDomainSibling(importerRel, rel string) (string, bool) {
	domain := DomainRoot(importerRel)
	if domain == "" || rel == "" || DomainRoot(rel) != domain {
		return "", false
	}
	if rel == importerRel || strings.HasPrefix(rel, importerRel+"/") {
		return "", false
	}
	if Entry(rel) == entryAPI {
		return "", false
	}
	return rel, true
}
