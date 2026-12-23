package main

import (
	"fmt"
	"go/ast"
	"sort"
	"strings"
)

// Consumer ↔ capability alignment advisory (AGENTS.md §3.3).
//
// This is a METHOD HINT, not an admission gate: it never returns Findings and
// never changes the exit code. It scans each consumer module's declared ports
// (modules/<d>/api/deps.go) and compares their method shapes with:
//
//  1. capability/<x> root Module methods — when every port method is present
//     with the same name and parameter/result counts, the capability Module
//     satisfies the port structurally (the canvas ↔ identity pattern): inject
//     it directly in assembly and pin it with a compile-time assertion instead
//     of writing a translation / projection / cache adapter;
//  2. capability/<x>/api contract interfaces — when a contract interface has
//     the same method shape, the consumer should align its port to that
//     capability contract. The whole api package is scanned, because the
//     contract is split per capability axis (one file per axis) and the scan
//     must not depend on a file name. Capability DTOs stay in capability/<x>/api
//     and are NOT moved into foundation/ (foundation holds business-neutral pure values
//     or lower-level shared contracts only); if the capability surface is
//     insufficient, extend the capability package's own api contract and
//     implementation instead. Keep a thin forwarding adapter in assembly only
//     as a last resort, and never copy capability rules into it.
//
// Anything unmatched stays silent: no noise for ports that genuinely need a
// capability-owned shape or have no capability counterpart yet.

type alignMethod struct {
	name    string
	params  int
	results int
}

func (m alignMethod) sameShape(o alignMethod) bool {
	return m.name == o.name && m.params == o.params && m.results == o.results
}

type alignPort struct {
	rel     string // modules/<d>/api
	pkgPath string // consumer api import path
	name    string
	methods []alignMethod
}

type alignContractIface struct {
	name    string
	methods []alignMethod
}

type alignCapability struct {
	domain        string // capability/<x>
	importPath    string
	moduleMethods map[string]alignMethod
	contracts     []alignContractIface
}

// runAlignmentAdvisory emits the non-failing observe notes for main.
func runAlignmentAdvisory(p *Project, scope string) {
	for _, note := range alignmentNotes(p, scope) {
		observe("capability alignment: %s", note)
	}
}

// alignmentNotes returns the advisory notes (pure, so tests can assert on
// them without stdout redirection). It never fails and returns nil when every
// port is unmatched.
func alignmentNotes(p *Project, scope string) []string {
	caps := collectCapabilities(p)
	if len(caps) == 0 {
		return nil
	}
	asserted := collectAlignmentAssertions(p)
	var notes []string
	for _, port := range collectConsumerPorts(p) {
		if scope != "" && !strings.HasPrefix(port.rel, strings.Trim(scope, "/")) {
			continue
		}
		if len(port.methods) == 0 {
			continue
		}
		var moduleHits, contractHits []string
		for _, c := range caps {
			if capabilityModuleSatisfies(c, port.methods) {
				key := port.pkgPath + "." + port.name + "=>" + c.importPath
				hint := fmt.Sprintf("%s.%s is structurally satisfied by %s.Module (%s): inject *%s.Module directly in assembly — no translation/projection/cache adapter",
					port.pkgPath, port.name, c.domain, methodNames(port.methods), shortDomain(c.domain))
				if asserted[key] {
					hint += " (compile-time assertion present)"
				} else {
					hint += fmt.Sprintf(" (add var _ %s.%s = (*%s.Module)(nil) in assembly/)",
						lastSegment(port.pkgPath), port.name, shortDomain(c.domain))
				}
				moduleHits = append(moduleHits, hint)
				continue
			}
			for _, iface := range c.contracts {
				if contractSatisfies(iface, port.methods) {
					contractHits = append(contractHits, fmt.Sprintf(
						"%s.%s has the same method shape as %s/api.%s (%s): align the consumer port to %s's contract first (capability packages are shared substrates; extend %s's own api contract and implementation when its surface is insufficient) — keep capability DTOs in %s/api, do NOT move assets/business DTOs into foundation; assembly only does thin DTO forwarding with no rule copy",
						port.pkgPath, port.name, c.domain, iface.name, methodNames(port.methods), c.domain, c.domain, c.domain))
					break
				}
			}
		}
		notes = append(notes, moduleHits...)
		notes = append(notes, contractHits...)
	}
	return notes
}

func collectCapabilities(p *Project) []alignCapability {
	var out []alignCapability
	for _, pkg := range p.Packages {
		domain := DomainRoot(pkg.Rel)
		if domain == "" || !strings.HasPrefix(domain, "capability/") || pkg.Rel != domain {
			continue
		}
		c := alignCapability{
			domain:        domain,
			importPath:    pkg.ImportPath,
			moduleMethods: map[string]alignMethod{},
		}
		for _, sf := range pkg.Files {
			for _, decl := range sf.AST.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Recv == nil || len(fn.Recv.List) == 0 {
					continue
				}
				if receiverTypeName(fn.Recv.List[0].Type) != "Module" || !isExported(fn.Name.Name) {
					continue
				}
				c.moduleMethods[fn.Name.Name] = methodFromFuncType(fn.Name.Name, fn.Type)
			}
		}
		c.contracts = collectContractInterfaces(p, domain)
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].domain < out[j].domain })
	return out
}

// isDependencyDeclFile reports whether a file is the dependency-declaration
// file of a package (api/deps.go). It declares the ports a package REQUIRES
// from the outside, not the contract it offers, so it is never read as the
// contract surface — on the consumer side the same convention selects the
// consumer's declared ports (see collectConsumerPorts).
func isDependencyDeclFile(name string) bool {
	return name == "deps.go"
}

// collectContractInterfaces collects every exported interface declared by the
// capability's api package, whatever file it lives in. The capability contract
// is split per capability axis (one file per axis), so scanning a fixed file
// name would silently miss every interface that moved to an axis file.
func collectContractInterfaces(p *Project, domain string) []alignContractIface {
	var out []alignContractIface
	for _, pkg := range p.Packages {
		if pkg.Rel != domain+"/api" {
			continue
		}
		for _, sf := range pkg.Files {
			if isDependencyDeclFile(sf.Name) {
				continue
			}
			for _, decl := range sf.AST.Decls {
				gd, ok := decl.(*ast.GenDecl)
				if !ok {
					continue
				}
				for _, spec := range gd.Specs {
					ts, ok := spec.(*ast.TypeSpec)
					if !ok || !isExported(ts.Name.Name) {
						continue
					}
					it, ok := ts.Type.(*ast.InterfaceType)
					if !ok {
						continue
					}
					methods := interfaceMethods(it)
					if len(methods) == 0 {
						continue
					}
					out = append(out, alignContractIface{name: ts.Name.Name, methods: methods})
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

func collectConsumerPorts(p *Project) []alignPort {
	var out []alignPort
	for _, pkg := range p.Packages {
		domain := DomainRoot(pkg.Rel)
		if domain == "" || !strings.HasPrefix(domain, "modules/") || pkg.Rel != domain+"/api" {
			continue
		}
		for _, sf := range pkg.Files {
			if !isDependencyDeclFile(sf.Name) {
				continue
			}
			for _, decl := range sf.AST.Decls {
				gd, ok := decl.(*ast.GenDecl)
				if !ok {
					continue
				}
				for _, spec := range gd.Specs {
					ts, ok := spec.(*ast.TypeSpec)
					if !ok || !isExported(ts.Name.Name) {
						continue
					}
					it, ok := ts.Type.(*ast.InterfaceType)
					if !ok {
						continue
					}
					methods := interfaceMethods(it)
					if len(methods) == 0 {
						continue
					}
					out = append(out, alignPort{
						rel:     pkg.Rel,
						pkgPath: pkg.ImportPath,
						name:    ts.Name.Name,
						methods: methods,
					})
				}
			}
		}
	}
	return out
}

// collectAlignmentAssertions records `var _ <consumerapi>.<Port> = (*<capability>.Module)(nil)`
// pins already present in assembly/.
func collectAlignmentAssertions(p *Project) map[string]bool {
	out := map[string]bool{}
	for _, pkg := range p.Packages {
		if !strings.HasPrefix(pkg.Rel, "assembly") {
			continue
		}
		for _, sf := range pkg.Files {
			alias := aliasPath(sf)
			for _, decl := range sf.AST.Decls {
				gd, ok := decl.(*ast.GenDecl)
				if !ok || gd.Tok.String() != "var" {
					continue
				}
				for _, spec := range gd.Specs {
					vs, ok := spec.(*ast.ValueSpec)
					if !ok || len(vs.Names) != 1 || vs.Names[0].Name != "_" || vs.Type == nil {
						continue
					}
					consumerSel, ok := vs.Type.(*ast.SelectorExpr)
					if !ok {
						continue
					}
					consumerID, ok := consumerSel.X.(*ast.Ident)
					if !ok {
						continue
					}
					consumerImport := alias[consumerID.Name]
					capImport := moduleLiteralImportFromValue(vs, alias)
					if consumerImport == "" || capImport == "" {
						continue
					}
					out[consumerImport+"."+consumerSel.Sel.Name+"=>"+capImport] = true
				}
			}
		}
	}
	return out
}

// moduleLiteralImportFromValue extracts the `<capability>` import path from
// `(*<capability>.Module)(nil)` / `<capability>.Module{}`.
func moduleLiteralImportFromValue(vs *ast.ValueSpec, alias map[string]string) string {
	if len(vs.Values) != 1 {
		return ""
	}
	var moduleSel *ast.SelectorExpr
	switch v := vs.Values[0].(type) {
	case *ast.CallExpr:
		if paren, ok := v.Fun.(*ast.ParenExpr); ok {
			if star, ok := paren.X.(*ast.StarExpr); ok {
				moduleSel, _ = star.X.(*ast.SelectorExpr)
			}
		} else {
			moduleSel, _ = v.Fun.(*ast.SelectorExpr)
		}
	}
	if moduleSel == nil || moduleSel.Sel.Name != "Module" {
		return ""
	}
	id, ok := moduleSel.X.(*ast.Ident)
	if !ok {
		return ""
	}
	return alias[id.Name]
}

func receiverTypeName(expr ast.Expr) string {
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}
	if id, ok := expr.(*ast.Ident); ok {
		return id.Name
	}
	if idx, ok := expr.(*ast.IndexExpr); ok {
		if id, ok := idx.X.(*ast.Ident); ok {
			return id.Name
		}
	}
	return ""
}

func interfaceMethods(it *ast.InterfaceType) []alignMethod {
	if it.Methods == nil {
		return nil
	}
	var out []alignMethod
	for _, field := range it.Methods.List {
		ft, ok := field.Type.(*ast.FuncType)
		if !ok || len(field.Names) == 0 {
			continue
		}
		out = append(out, methodFromFuncType(field.Names[0].Name, ft))
	}
	return out
}

func methodFromFuncType(name string, ft *ast.FuncType) alignMethod {
	return alignMethod{
		name:    name,
		params:  countFieldList(ft.Params),
		results: countFieldList(ft.Results),
	}
}

func countFieldList(fl *ast.FieldList) int {
	if fl == nil {
		return 0
	}
	n := 0
	for _, f := range fl.List {
		if len(f.Names) == 0 {
			n++
			continue
		}
		n += len(f.Names)
	}
	return n
}

func capabilityModuleSatisfies(c alignCapability, portMethods []alignMethod) bool {
	if len(c.moduleMethods) == 0 {
		return false
	}
	for _, m := range portMethods {
		cm, ok := c.moduleMethods[m.name]
		if !ok || !cm.sameShape(m) {
			return false
		}
	}
	return true
}

func contractSatisfies(iface alignContractIface, portMethods []alignMethod) bool {
	if len(iface.methods) < len(portMethods) {
		return false
	}
	byName := map[string]alignMethod{}
	for _, m := range iface.methods {
		byName[m.name] = m
	}
	for _, m := range portMethods {
		cm, ok := byName[m.name]
		if !ok || !cm.sameShape(m) {
			return false
		}
	}
	return true
}

func methodNames(ms []alignMethod) string {
	names := make([]string, 0, len(ms))
	for _, m := range ms {
		names = append(names, m.name)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

func shortDomain(domain string) string {
	if i := strings.LastIndexByte(domain, '/'); i >= 0 {
		return domain[i+1:]
	}
	return domain
}

func lastSegment(pkgPath string) string {
	if i := strings.LastIndexByte(pkgPath, '/'); i >= 0 {
		return pkgPath[i+1:]
	}
	return pkgPath
}
