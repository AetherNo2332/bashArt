package main

import (
	"go/ast"
	"go/token"
	"path"
	"strings"
)

// G8-error-hygiene encodes three pure AST properties of production code:
//
//  1. error classification never inspects err.Error() with strings.Contains /
//     HasPrefix / HasSuffix / ToLower (nor a variable holding that text);
//  2. a sentinel comparison is errors.Is, never `err == Err*` / `err != Err*`;
//  3. when any domain's surface (capability/* OR modules/*) calls errclass.Code,
//     every Err* sentinel in that domain's api/errors.go is built through
//     errclass.* (a bare errors.New would leave errclass.Code returning "").
//
// Scope: capability/* and modules/* production files (test files and
// api/contracttest test scaffolding are excluded). The module shell
// (assembly/, cmd/, migrations/) is not domain logic and keeps its own driver
// error classification. Rule 3 is symmetric across capability and modules:
// modules do not call errclass.Code today, so widening the scope keeps the
// guard at zero findings while closing the "capability-only" loophole.

const (
	ruleErrorHygiene = "G8-error-hygiene"

	detailErrorText   = "%s is applied to error text in %s: classify errors with errors.Is or structured driver codes instead of parsing *.Error()"
	detailErrCompare  = "direct %s between err and Err* sentinel %s in %s: use errors.Is instead"
	detailErrclassVar = "var %s in api/errors.go is constructed with %s; capability %s surface calls errclass.Code, so every Err* sentinel must be constructed through errclass.*"
)

func g8ErrorHygiene(p *Project) []Finding {
	var out []Finding
	for _, sf := range g8Files(p) {
		alias := aliasPath(sf)
		stringsQualifiers := qualifiersForImport(alias, "strings")
		for _, d := range sf.AST.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			out = append(out, g8ErrorTextFindings(sf, fd, stringsQualifiers)...)
			out = append(out, g8SentinelCompareFindings(sf, fd)...)
		}
	}
	out = append(out, g8ErrclassFindings(p)...)
	return out
}

// g8Files returns production source files in capability/* and modules/*. The
// api/contracttest package is test scaffolding (R5), so it is treated like a
// _test.go file: contract tests may assert on error messages.
func g8Files(p *Project) []*SourceFile {
	var out []*SourceFile
	for _, pkg := range p.Packages {
		if ClassOf(pkg.Rel) != ClassCapability && ClassOf(pkg.Rel) != ClassModules {
			continue
		}
		for _, sf := range pkg.Files {
			if inContractTest(sf.Rel) {
				continue
			}
			out = append(out, sf)
		}
	}
	return out
}

func inContractTest(rel string) bool {
	domain := DomainRoot(rel)
	if domain == "" {
		return false
	}
	rest := strings.TrimPrefix(rel, domain)
	return rest == "/api/contracttest" || strings.HasPrefix(rest, "/api/contracttest/")
}

func qualifiersForImport(alias map[string]string, importPath string) map[string]bool {
	out := map[string]bool{}
	for name, path := range alias {
		if path == importPath {
			out[name] = true
		}
	}
	return out
}

// --- 1. no string matching on error text ----------------------------------

func g8ErrorTextFindings(sf *SourceFile, fd *ast.FuncDecl, stringsNames map[string]bool) []Finding {
	if len(stringsNames) == 0 {
		return nil
	}
	tainted := errorTextVars(fd.Body, stringsNames)
	var out []Finding
	seenLine := map[int]bool{}
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		id, ok := sel.X.(*ast.Ident)
		if !ok || !stringsNames[id.Name] {
			return true
		}
		switch sel.Sel.Name {
		case "Contains", "HasPrefix", "HasSuffix", "ToLower":
		default:
			return true
		}
		if len(call.Args) == 0 {
			return true
		}
		arg := call.Args[0]
		if !errorTextExpr(arg, stringsNames) && !taintedErrorText(arg, tainted, stringsNames) {
			return true
		}
		line := lineOf(sf, call)
		if seenLine[line] {
			return true
		}
		seenLine[line] = true
		out = append(out, Finding{Rule: ruleErrorHygiene, Path: sf.Rel, Line: line,
			Detail: fmtStr(detailErrorText, "strings."+sel.Sel.Name, fd.Name.Name)})
		return true
	})
	return out
}

// errorTextExpr reports whether expr is derived from a *.Error() call: the
// call itself, or strings.ToLower / TrimSpace / ... applied to one.
func errorTextExpr(expr ast.Expr, stringsNames map[string]bool) bool {
	switch e := expr.(type) {
	case *ast.ParenExpr:
		return errorTextExpr(e.X, stringsNames)
	case *ast.CallExpr:
		sel, ok := e.Fun.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		if sel.Sel.Name == "Error" && len(e.Args) == 0 {
			return true
		}
		if id, ok := sel.X.(*ast.Ident); ok && stringsNames[id.Name] && len(e.Args) == 1 {
			switch sel.Sel.Name {
			case "ToLower", "ToUpper", "TrimSpace", "TrimSuffix", "TrimPrefix":
				return errorTextExpr(e.Args[0], stringsNames)
			}
		}
	}
	return false
}

func taintedErrorText(expr ast.Expr, tainted map[string]bool, stringsNames map[string]bool) bool {
	switch e := expr.(type) {
	case *ast.ParenExpr:
		return taintedErrorText(e.X, tainted, stringsNames)
	case *ast.Ident:
		return tainted[e.Name]
	case *ast.CallExpr:
		sel, ok := e.Fun.(*ast.SelectorExpr)
		if !ok || len(e.Args) != 1 {
			return false
		}
		id, ok := sel.X.(*ast.Ident)
		if !ok || !stringsNames[id.Name] {
			return false
		}
		switch sel.Sel.Name {
		case "ToLower", "ToUpper", "TrimSpace", "TrimSuffix", "TrimPrefix":
			return taintedErrorText(e.Args[0], tainted, stringsNames)
		}
	}
	return false
}

// errorTextVars collects identifiers assigned err.Error() (or a derived value)
// inside one function, so `msg := err.Error(); strings.Contains(msg, ...)` is
// caught even though the forbidden call does not textually wrap .Error().
func errorTextVars(body *ast.BlockStmt, stringsNames map[string]bool) map[string]bool {
	tainted := map[string]bool{}
	for pass := 0; pass < 5; pass++ {
		changed := false
		ast.Inspect(body, func(n ast.Node) bool {
			switch s := n.(type) {
			case *ast.AssignStmt:
				for i, rhs := range s.Rhs {
					if !errorTextExpr(rhs, stringsNames) && !taintedErrorText(rhs, tainted, stringsNames) {
						continue
					}
					targets := s.Lhs
					if len(s.Lhs) == len(s.Rhs) {
						targets = []ast.Expr{s.Lhs[i]}
					}
					for _, lhs := range targets {
						id, ok := lhs.(*ast.Ident)
						if !ok || id.Name == "_" || tainted[id.Name] {
							continue
						}
						tainted[id.Name] = true
						changed = true
					}
				}
			case *ast.ValueSpec:
				for i, value := range s.Values {
					if !errorTextExpr(value, stringsNames) && !taintedErrorText(value, tainted, stringsNames) {
						continue
					}
					if i < len(s.Names) && s.Names[i].Name != "_" && !tainted[s.Names[i].Name] {
						tainted[s.Names[i].Name] = true
						changed = true
					}
				}
			}
			return true
		})
		if !changed {
			break
		}
	}
	return tainted
}

// --- 2. no direct err ==/!= Err* comparison --------------------------------

func g8SentinelCompareFindings(sf *SourceFile, fd *ast.FuncDecl) []Finding {
	var out []Finding
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		bin, ok := n.(*ast.BinaryExpr)
		if !ok || (bin.Op != token.EQL && bin.Op != token.NEQ) {
			return true
		}
		x, y := unparenExpr(bin.X), unparenExpr(bin.Y)
		var sentinel string
		switch {
		case isErrIdent(x):
			sentinel = errSentinelName(y)
		case isErrIdent(y):
			sentinel = errSentinelName(x)
		}
		if sentinel == "" {
			return true
		}
		out = append(out, Finding{Rule: ruleErrorHygiene, Path: sf.Rel, Line: lineOf(sf, bin),
			Detail: fmtStr(detailErrCompare, bin.Op.String(), sentinel, fd.Name.Name)})
		return true
	})
	return out
}

func unparenExpr(e ast.Expr) ast.Expr {
	for {
		p, ok := e.(*ast.ParenExpr)
		if !ok {
			return e
		}
		e = p.X
	}
}

func isErrIdent(e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == "err"
}

func errSentinelName(e ast.Expr) string {
	var name string
	switch x := e.(type) {
	case *ast.Ident:
		name = x.Name
	case *ast.SelectorExpr:
		name = x.Sel.Name
	default:
		return ""
	}
	if !isErrSentinelName(name) {
		return ""
	}
	return name
}

// isErrSentinelName matches Err* sentinels (ErrNotFound, ErrInvalidRequest...)
// while leaving identifiers such as "Error" or "errors" alone.
func isErrSentinelName(name string) bool {
	if !strings.HasPrefix(name, "Err") || len(name) < 4 {
		return false
	}
	c := name[3]
	return (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

// --- 3. errclass.Code callers need errclass.* sentinels --------------------

// g8ErrclassFindings applies rule 3 to every domain that owns a surface, not
// just capability/*. The domain is keyed by its full root ("capability/x" or
// "modules/x") and the errors.go path is derived from that root, so a module
// surface that adopts errclass.Code is held to the same sentinel discipline.
// Today no module surface calls errclass.Code, so widening the scope yields
// zero findings and changes no runtime behaviour.
func g8ErrclassFindings(p *Project) []Finding {
	errclassPath := p.Module + "/foundation/errclass"
	classified := map[string]bool{} // keyed by domain root, e.g. capability/billing
	for _, pkg := range p.Packages {
		c := ClassOf(pkg.Rel)
		if c != ClassCapability && c != ClassModules {
			continue
		}
		root := DomainRoot(pkg.Rel)
		if root == "" || classified[root] {
			continue
		}
		for _, sf := range pkg.Files {
			if inDomainSurface(sf.Rel) && fileCallsErrclassCode(sf, errclassPath) {
				classified[root] = true
				break
			}
		}
	}
	var out []Finding
	for _, pkg := range p.Packages {
		c := ClassOf(pkg.Rel)
		if c != ClassCapability && c != ClassModules {
			continue
		}
		root := DomainRoot(pkg.Rel)
		if !classified[root] {
			continue
		}
		for _, sf := range pkg.Files {
			if sf.Rel != root+"/api/errors.go" {
				continue
			}
			out = append(out, errclassSentinelFindings(sf, path.Base(root), errclassPath)...)
		}
	}
	return out
}

// fileCallsErrclassCode reports whether a surface file calls errclass.Code.
// ClassOf / Classify alone do not trigger the sentinel requirement.
func fileCallsErrclassCode(sf *SourceFile, errclassPath string) bool {
	alias := aliasPath(sf)
	found := false
	ast.Inspect(sf.AST, func(n ast.Node) bool {
		if found {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		id, ok := sel.X.(*ast.Ident)
		if !ok || alias[id.Name] != errclassPath || sel.Sel.Name != "Code" {
			return true
		}
		found = true
		return false
	})
	return found
}

// inDomainSurface reports whether rel is directly under <domain>/surface/...
// (not some unrelated directory that happens to contain a "surface" segment).
func inDomainSurface(rel string) bool {
	domain := DomainRoot(rel)
	if domain == "" {
		return false
	}
	return strings.HasPrefix(strings.TrimPrefix(rel, domain), "/surface/")
}

func errclassSentinelFindings(sf *SourceFile, capability, errclassPath string) []Finding {
	alias := aliasPath(sf)
	var out []Finding
	for _, d := range sf.AST.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.VAR {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, name := range vs.Names {
				if !strings.HasPrefix(name.Name, "Err") {
					continue
				}
				if i < len(vs.Values) && errclassConstructor(vs.Values[i], alias, errclassPath) {
					continue
				}
				out = append(out, Finding{Rule: ruleErrorHygiene, Path: sf.Rel, Line: lineOf(sf, name),
					Detail: fmtStr(detailErrclassVar, name.Name, constructorName(vs, i), capability)})
			}
		}
	}
	return out
}

func errclassConstructor(expr ast.Expr, alias map[string]string, errclassPath string) bool {
	expr = unparenExpr(expr)
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	return alias[id.Name] == errclassPath
}

func constructorName(vs *ast.ValueSpec, i int) string {
	if i >= len(vs.Values) {
		return "no initializer"
	}
	expr := unparenExpr(vs.Values[i])
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return "a non-call initializer"
	}
	switch fn := call.Fun.(type) {
	case *ast.SelectorExpr:
		if id, ok := fn.X.(*ast.Ident); ok {
			return id.Name + "." + fn.Sel.Name
		}
		return fn.Sel.Name
	case *ast.Ident:
		return fn.Name
	}
	return "a call expression"
}
