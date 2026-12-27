package main

import (
	"go/ast"
	"strings"
)

const (
	ruleImportGraph = "G2"

	detailFoundationPure    = "foundation/ is pure: it may not import %q (capability/modules/assembly/cmd or DB/Redis drivers)"
	detailCapabilityMod     = "capability/ may not import %q: capability packages never depend on modules/"
	detailBelowTop          = "%s is below assembly/ and cmd/: %q is not reachable from here"
	detailCrossEdge         = "cross-domain edge %q -> %q is illegal: the only legal cross-domain import is the other package's api/ (%q)"
	detailImplEdge          = "implementation edge %q -> %q is illegal: store/ and surface/ are wired by assembly/, not reached from domain code"
	detailAPIEdge           = "api/ contract package %q may not import %q: the contract surface imports stdlib, foundation/, its own api subtree and another domain's api/ (contract edge) only"
	detailInternalLeak      = "package %q imports %q outside its internal/ subtree: Go internal/ is compiler-isolated and the guard rejects it too"
	detailDotImport         = "dot-import %q is banned: it hides where every name comes from (use an explicit alias)"
	detailAPIHidesPorts     = "api/ contract package %q may not import %q"
	detailMigrationsEdge    = "%q may not import %q"
	detailCmdScope          = "cmd/ %q may not import %q: the process shell reaches assembly/, foundation/, migrations/ and its own subtree only"
	detailAssemblyInversion = "assembly/ %q may not import %q: the composition root is the top of the graph, not a consumer of cmd/"
)

// g2ImportGraph enforces the three-edge discipline (contract / injection /
// implementation) as a static adjacency check over the module.
func g2ImportGraph(p *Project) []Finding {
	var out []Finding
	for _, pkg := range p.Packages {
		switch ClassOf(pkg.Rel) {
		case ClassScripts, ClassContracts, ClassMigrations:
			continue
		}
		files := append(append([]*SourceFile{}, pkg.Files...), pkg.Tests...)
		for _, sf := range files {
			for _, imp := range imports(sf) {
				if imp.Alias == "." {
					out = append(out, Finding{Rule: ruleImportGraph, Path: sf.Rel, Line: imp.Line,
						Detail: fmtStr(detailDotImport, imp.Path)})
					continue
				}
				detail := edgeViolation(p, pkg.Rel, imp.Path, sf.IsTest)
				if detail == "" {
					continue
				}
				out = append(out, Finding{Rule: ruleImportGraph, Path: sf.Rel, Line: imp.Line, Detail: detail})
			}
		}
	}
	return out
}

// edgeViolation returns a human-readable violation for one import edge, or "".
// isTest marks the importing file as a _test.go file: test-only tooling and
// fakes are not production dependency edges, so the production whitelist below
// does not police them.
func edgeViolation(p *Project, importerRel, importPath string, isTest bool) string {
	importerClass := ClassOf(importerRel)

	importedRel, inModule := p.RelOfImport(importPath)
	if !inModule {
		if importerClass == ClassFoundation {
			lower := strings.ToLower(importPath)
			for _, bad := range []string{"gorm.io", "go-redis", "redis"} {
				if strings.Contains(lower, bad) {
					return fmtStr(detailFoundationPure, importPath)
				}
			}
			// database/sql is whitelisted for foundation/sqldb only: it is the
			// standard-library execution face that implements the tx.DB/tx.Tx
			// ports. Every other foundation package stays driver-free.
			if strings.Contains(lower, "database/sql") && importerRel != "foundation/sqldb" {
				return fmtStr(detailFoundationPure, importPath)
			}
		}
		return ""
	}

	importedClass := ClassOf(importedRel)
	importerDomain := DomainRoot(importerRel)
	importedDomain := DomainRoot(importedRel)

	switch importerClass {
	case ClassFoundation:
		switch importedClass {
		case ClassCapability, ClassModules, ClassAssembly, ClassCmd:
			return fmtStr(detailFoundationPure, importPath)
		}
		return internalLeak(importerRel, importedRel)

	case ClassCmd:
		// cmd/ is the process shell: it may reach assembly/, foundation/, its own
		// subtree and migrations/ (the boot step applies the schema before the
		// graph is built), but never a capability implementation (that is
		// assembly's job).
		switch importedClass {
		case ClassAssembly, ClassFoundation, ClassCmd, ClassMigrations:
			return internalLeak(importerRel, importedRel)
		}
		return fmtStr(detailCmdScope, importerRel, importPath)

	case ClassAssembly:
		if importedClass == ClassCmd {
			return fmtStr(detailAssemblyInversion, importerRel, importPath)
		}
		return internalLeak(importerRel, importedRel)

	case ClassCapability, ClassModules:
		// The api/ contract package sees stdlib, foundation/, its own api subtree
		// and another domain's api/ subtree (the contract edge, AGENTS §3.3/§5:
		// a consumer port references the provider's api DTO directly instead of
		// keeping a second mirror copy).
		if Entry(importerRel) == "api" {
			if importedClass == ClassFoundation {
				return internalLeak(importerRel, importedRel)
			}
			ownAPI := importerDomain + "/api"
			if importedRel == ownAPI || strings.HasPrefix(importedRel, ownAPI+"/") {
				return internalLeak(importerRel, importedRel)
			}
			if Entry(importedRel) == "api" {
				if importerClass == ClassCapability && importedClass == ClassModules {
					return fmtStr(detailCapabilityMod, importPath)
				}
				return internalLeak(importerRel, importedRel)
			}
			// Test-only codegen tooling under scripts/ is a build-time helper,
			// not a production dependency edge: api/ _test.go files may import
			// it. Production api/ code still may not.
			if isTest && importedClass == ClassScripts {
				return ""
			}
			return fmtStr(detailAPIEdge, importerRel, importPath)
		}

		if importedClass == ClassFoundation || importedClass == ClassMigrations {
			return internalLeak(importerRel, importedRel)
		}

		switch importedClass {
		case ClassAssembly, ClassCmd:
			kind := "capability/"
			if importerClass == ClassModules {
				kind = "modules/"
			}
			return fmtStr(detailBelowTop, kind, importPath)
		}

		if importerClass == ClassCapability && importedClass == ClassModules {
			return fmtStr(detailCapabilityMod, importPath)
		}

		if importedDomain == "" {
			return fmtStr(detailBelowTop, "capability/ and modules/", importPath)
		}

		if importedDomain != importerDomain {
			suffix := strings.TrimPrefix(importedRel, importedDomain)
			suffix = strings.TrimPrefix(suffix, "/")
			if suffix != "api" && !strings.HasPrefix(suffix, "api/") {
				return fmtStr(detailCrossEdge, importerRel, importedRel, importedDomain+"/api")
			}
			return internalLeak(importerRel, importedRel)
		}

		// Same domain: domain root code never reaches store/ or surface/.
		entry := Entry(importedRel)
		importerEntry := Entry(importerRel)
		if entry == entryStore && importerEntry != entryStore && importerEntry != entrySurface {
			return fmtStr(detailImplEdge, importerRel, importedRel)
		}
		if entry == entrySurface && importerEntry != entrySurface {
			return fmtStr(detailImplEdge, importerRel, importedRel)
		}
		return internalLeak(importerRel, importedRel)
	}
	return ""
}

const (
	entryAPI     = "api"
	entryStore   = "store"
	entrySurface = "surface"
)

func internalLeak(importerRel, importedRel string) string {
	idx := strings.LastIndex(importedRel, "/internal")
	if idx < 0 {
		return ""
	}
	owner := importedRel[:idx]
	if importerRel == owner || strings.HasPrefix(importerRel, owner+"/") {
		return ""
	}
	return fmtStr(detailInternalLeak, importerRel, importedRel)
}

// --- G2-outbound -----------------------------------------------------------
//
// Hand-written URL validation is how the SSRF guard gets bypassed: parsing a
// URL and looking at .Scheme/.User/.Hostname() in a capability or module
// without ever calling foundation/outbound means the private/loopback/reserved
// address checks never run. A package that imports foundation/outbound is
// assumed to delegate its URL checking there. surface/http is excluded because
// it parses inbound request URLs, not outbound targets.

const (
	ruleOutbound = "G2-outbound"
	ruleRedact   = "G2-redact"

	detailOutbound = "%s calls url.%s and inspects .%s without importing foundation/outbound: outbound URL checks must go through foundation/outbound"
	detailRedact   = "regexp.%s pattern contains sensitive word %q: redaction must go through foundation/redact instead of a second hand-written word list"
)

var sensitiveRegexWords = []string{
	"bearer", "api_key", "client_secret", "secret_key", "api_secret", "session_token", "id_token", "password",
}

func g2Outbound(p *Project) []Finding {
	outboundPath := p.Module + "/foundation/outbound"
	var out []Finding
	for _, pkg := range p.Packages {
		if ClassOf(pkg.Rel) != ClassCapability && ClassOf(pkg.Rel) != ClassModules {
			continue
		}
		if packageImportsPath(pkg, outboundPath) {
			continue
		}
		for _, sf := range pkg.Files { // production files only
			if inHTTPSurface(sf.Rel) {
				continue
			}
			alias := aliasPath(sf)
			for _, d := range sf.AST.Decls {
				fd, ok := d.(*ast.FuncDecl)
				if !ok || fd.Body == nil {
					continue
				}
				parse, access, line := urlInspection(sf, fd.Body, alias)
				if parse == "" || access == "" {
					continue
				}
				// A URL builder rewrites the parsed *url.URL's fields and then
				// stringifies it; that is construction, not an SSRF/URL
				// validation decision, so it is not reported. A validator only
				// reads .Scheme/.User/.Hostname() to accept or reject.
				if urlConstruction(fd.Body, alias) {
					continue
				}
				out = append(out, Finding{Rule: ruleOutbound, Path: sf.Rel, Line: line,
					Detail: fmtStr(detailOutbound, fd.Name.Name, parse, access)})
			}
		}
	}
	return out
}

// urlConstruction reports the URL-builder shape: the value returned by
// net/url.Parse/ParseRequestURI is mutated field-by-field (Path, RawQuery,
// Fragment, ...) and then stringified (u.String()) or returned. A validator
// never rewrites and prints the parsed URL, so this pure AST shape separates
// "build a URL" (joinURL) from "check a URL" (validateBaseURL) without naming
// any file, package or function.
func urlConstruction(body *ast.BlockStmt, alias map[string]string) bool {
	parsed := map[string]bool{}
	ast.Inspect(body, func(n ast.Node) bool {
		switch s := n.(type) {
		case *ast.AssignStmt:
			for i, rhs := range s.Rhs {
				if !isURLParseCall(rhs, alias) {
					continue
				}
				target := 0
				if len(s.Lhs) == len(s.Rhs) {
					target = i
				}
				if target < len(s.Lhs) {
					if id, ok := s.Lhs[target].(*ast.Ident); ok && id.Name != "_" {
						parsed[id.Name] = true
					}
				}
			}
		case *ast.ValueSpec:
			for i, value := range s.Values {
				if !isURLParseCall(value, alias) {
					continue
				}
				if i < len(s.Names) && s.Names[i].Name != "_" {
					parsed[s.Names[i].Name] = true
				}
			}
		}
		return true
	})
	if len(parsed) == 0 {
		return false
	}
	mutated := map[string]bool{}
	stringified := map[string]bool{}
	ast.Inspect(body, func(n ast.Node) bool {
		switch s := n.(type) {
		case *ast.AssignStmt:
			for _, lhs := range s.Lhs {
				sel, ok := lhs.(*ast.SelectorExpr)
				if !ok {
					continue
				}
				if id, ok := sel.X.(*ast.Ident); ok && parsed[id.Name] {
					mutated[id.Name] = true
				}
			}
		case *ast.CallExpr:
			sel, ok := s.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "String" {
				return true
			}
			if id, ok := sel.X.(*ast.Ident); ok && parsed[id.Name] {
				stringified[id.Name] = true
			}
		case *ast.ReturnStmt:
			for _, result := range s.Results {
				if id, ok := result.(*ast.Ident); ok && parsed[id.Name] {
					stringified[id.Name] = true
				}
			}
		}
		return true
	})
	for name := range parsed {
		if mutated[name] && stringified[name] {
			return true
		}
	}
	return false
}

func isURLParseCall(expr ast.Expr, alias map[string]string) bool {
	call, ok := unparenExpr(expr).(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok || alias[id.Name] != "net/url" {
		return false
	}
	return sel.Sel.Name == "Parse" || sel.Sel.Name == "ParseRequestURI"
}

// urlInspection reports whether one function body both calls net/url.Parse or
// ParseRequestURI and reads .Scheme / .User / .Hostname().
func urlInspection(sf *SourceFile, body *ast.BlockStmt, alias map[string]string) (parse, access string, line int) {
	ast.Inspect(body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || parse != "" {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		id, ok := sel.X.(*ast.Ident)
		if !ok || alias[id.Name] != "net/url" {
			return true
		}
		if sel.Sel.Name == "Parse" || sel.Sel.Name == "ParseRequestURI" {
			parse = sel.Sel.Name
		}
		return true
	})
	if parse == "" {
		return "", "", 0
	}
	ast.Inspect(body, func(n ast.Node) bool {
		if access != "" {
			return false
		}
		switch node := n.(type) {
		case *ast.CallExpr:
			sel, ok := node.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Hostname" {
				return true
			}
			access, line = "Hostname()", lineOf(sf, sel)
			return false
		case *ast.SelectorExpr:
			switch node.Sel.Name {
			case "Scheme", "User":
				access, line = node.Sel.Name, lineOf(sf, node)
				return false
			}
		}
		return true
	})
	return parse, access, line
}

func inHTTPSurface(rel string) bool {
	domain := DomainRoot(rel)
	if domain == "" {
		return false
	}
	rest := strings.TrimPrefix(rel, domain)
	return rest == "/surface/http" || strings.HasPrefix(rest, "/surface/http/")
}

func packageImportsPath(pkg *Package, importPath string) bool {
	for _, sf := range pkg.Files {
		for _, imp := range imports(sf) {
			if imp.Path == importPath {
				return true
			}
		}
	}
	return false
}

// --- G2-redact -------------------------------------------------------------
//
// A second hand-written credential-word regex is how fields such as
// client_secret / secret_key / session_token / id_token get missed. Only
// regexp.Compile / regexp.MustCompile constant arguments are inspected: struct
// fields, log messages and ordinary string comparisons are not redaction
// rules and are deliberately left alone.

func g2Redact(p *Project) []Finding {
	var out []Finding
	for _, pkg := range p.Packages {
		if ClassOf(pkg.Rel) != ClassCapability && ClassOf(pkg.Rel) != ClassModules {
			continue
		}
		if strings.HasPrefix(pkg.Rel, "foundation/redact") {
			continue
		}
		consts := packageStringConsts(pkg)
		for _, sf := range pkg.Files { // production files only
			alias := aliasPath(sf)
			ast.Inspect(sf.AST, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				qualifier, ok := sel.X.(*ast.Ident)
				if !ok || alias[qualifier.Name] != "regexp" {
					return true
				}
				if sel.Sel.Name != "Compile" && sel.Sel.Name != "MustCompile" {
					return true
				}
				if len(call.Args) == 0 {
					return true
				}
				pattern, ok := evalConstString(call.Args[0], consts)
				if !ok {
					return true
				}
				lower := strings.ToLower(pattern)
				for _, word := range sensitiveRegexWords {
					if strings.Contains(lower, word) {
						out = append(out, Finding{Rule: ruleRedact, Path: sf.Rel, Line: lineOf(sf, call),
							Detail: fmtStr(detailRedact, sel.Sel.Name, word)})
						break
					}
				}
				return true
			})
		}
	}
	return out
}
