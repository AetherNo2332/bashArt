package main

import (
	"fmt"
	"go/ast"
	"strings"
)

// isCapability reports whether rel lives under capability/. Capability
// packages are reusable capability axes and keep the strict facade shape;
// modules/* are business features (a feature's subpackages are parts of one
// feature) and are exempt from capability-only shape constraints.
func isCapability(rel string) bool {
	return rel == "capability" || strings.HasPrefix(rel, "capability/")
}

const (
	maxAPISymbols      = 40
	maxAPIInterfaces   = 12
	maxSubSymbols      = 10
	maxSubMethods      = 3
	maxSubInterfaces   = 1
	ruleExportSurface  = "G1"
	detailAPIBudget    = "api/ export budget exceeded: symbols=%d (max 40), interfaces=%d (max 12)"
	detailAPIGorm      = "api/ must stay ORM-free: %s"
	detailAPIFunc      = "api/ may not export function %q: the contract surface is interfaces, DTOs, constants and error sentinels only"
	detailSubBudget    = "subpackage export budget exceeded: symbols=%d (max 10), exported methods=%d (max 3), interfaces=%d (max 1) across every file of the subpackage root"
	detailSubManyNew   = "subpackage facade must expose exactly one constructor named New, found %d exported New* functions"
	detailSubExtraFunc = "subpackage facade may not export helper function %q: constructor New + <=3 methods + value types + <=1 interface only"
	detailSubNoFacade  = "invariant subpackage has no %q facade file; every invariant subpackage owns exactly one <sub>.go"
	detailSubExtraDecl = "%q exports %q outside the %q facade: a subpackage may only export from its <sub>.go (constants stay allowed)"
	detailModuleCtor   = "module.go may not export a second constructor %q: the domain has exactly one New(deps api.Deps)"
)

// g1ExportSurface enforces the api/ whitelist (interfaces, DTO values,
// constants, error sentinels — no ORM) and the capability subpackage facade
// discipline.
//
// Scope rule (business modules vs capability packages): capability/* are
// reusable capability axes and keep the strict facade budget; modules/* are
// business features whose subpackages are parts of one feature, so the numeric
// export budget and the "exactly one New" shape do not apply there — the
// property checks (ORM-free api, no exported functions in api, one module.New)
// still do. Numeric budgets are observation thresholds per AGENTS.md §2.1:
// they are reported as `arch: observe` notes, never as failing findings.
//
// The subpackage budget is counted over EVERY non-test file of the subpackage
// root, not just <sub>.go: a package could otherwise move its fifth interface
// into ports.go and keep the facade file looking narrow.
func g1ExportSurface(p *Project) []Finding {
	var out []Finding
	out = append(out, g1API(p)...)
	out = append(out, g1Subpackages(p)...)
	out = append(out, g1ModuleConstructors(p)...)
	return out
}

// observe emits a non-failing note. Numeric budgets are advisory; only the
// property checks above are hard gates.
func observe(format string, args ...any) {
	fmt.Printf("arch: observe: "+format+"\n", args...)
}

func g1API(p *Project) []Finding {
	var out []Finding
	for _, pkg := range p.Packages {
		if Entry(pkg.Rel) != entryAPI || DomainRoot(pkg.Rel) == "" {
			continue
		}
		if strings.Contains(pkg.Rel, "/contracttest") {
			continue
		}
		symbols := 0
		ifaces := 0
		for _, sf := range pkg.Files {
			symbols += len(exportedDecls(sf))
			ifaces += len(exportedInterfaces(sf))
			out = append(out, apiORMFindings(sf)...)
			// Exporting functions from api/ is only a capability concern:
			// a business module's contract may expose pure constructors /
			// reason readers (NewCursor, ReasonOf, ...) that carry no IO.
			if isCapability(pkg.Rel) {
				for _, d := range exportedDecls(sf) {
					if d.kind == declFunc {
						out = append(out, Finding{Rule: ruleExportSurface, Path: sf.Rel, Line: lineOf(sf, d.node),
							Detail: fmtStr(detailAPIFunc, d.name)})
					}
				}
			}
		}
		// A capability's contract surface keeps the numeric hard gate; a
		// business module's api budget is an observation threshold
		// (AGENTS.md §2.1) — report for review, never fail on the count.
		if symbols > maxAPISymbols || ifaces > maxAPIInterfaces {
			if isCapability(pkg.Rel) {
				line := 0
				if len(pkg.Files) > 0 {
					line = lineOf(pkg.Files[0], pkg.Files[0].AST)
				}
				out = append(out, Finding{Rule: ruleExportSurface, Path: pkg.Rel, Line: line,
					Detail: fmtStr(detailAPIBudget, symbols, ifaces)})
			} else {
				observe("api %s: symbols=%d (advisory %d), interfaces=%d (advisory %d)",
					pkg.Rel, symbols, maxAPISymbols, ifaces, maxAPIInterfaces)
			}
		}
	}
	return out
}

func g1Subpackages(p *Project) []Finding {
	var out []Finding
	for _, pkg := range p.Packages {
		if !InvariantSub(pkg.Rel) {
			continue
		}
		sub := Entry(pkg.Rel)
		facade := pkg.Rel + "/" + sub + ".go"
		pf := findFile(pkg.Files, facade)
		if pf == nil {
			out = append(out, Finding{Rule: ruleExportSurface, Path: pkg.Rel, Detail: fmtStr(detailSubNoFacade, sub)})
			continue
		}

		symbols, methods, ifaces := 0, 0, 0
		for _, sf := range pkg.Files {
			symbols += len(exportedDecls(sf))
			methods += len(exportedMethods(sf))
			ifaces += len(exportedInterfaces(sf))
			if sf.Rel == facade || !isCapability(pkg.Rel) {
				continue
			}
			// A business feature's subpackage may spread its exports across
			// files (e.g. node.go + declarations.go); only capability facades
			// force everything through <sub>.go.
			out = append(out, nonFacadeExports(sf, sub)...)
		}
		// Capability subpackages keep the numeric hard gate; business feature
		// subpackages observe it only (AGENTS.md §2.1).
		if symbols > maxSubSymbols || methods > maxSubMethods || ifaces > maxSubInterfaces {
			if isCapability(pkg.Rel) {
				out = append(out, Finding{Rule: ruleExportSurface, Path: pkg.Rel, Line: lineOf(pf, pf.AST),
					Detail: fmtStr(detailSubBudget, symbols, methods, ifaces)})
			} else {
				observe("subpackage %s: symbols=%d (advisory %d), methods=%d (advisory %d), interfaces=%d (advisory %d)",
					pkg.Rel, symbols, maxSubSymbols, methods, maxSubMethods, ifaces, maxSubInterfaces)
			}
		}

		// "exactly one New on the facade" is a capability-only shape: a
		// business node/view package is a pure value / assembly unit with no
		// constructor at all, which is the intended shape there.
		if !isCapability(pkg.Rel) {
			continue
		}
		constructors := 0
		for _, sf := range pkg.Files {
			for _, d := range exportedDecls(sf) {
				if d.kind != declFunc || !strings.HasPrefix(d.name, "New") {
					continue
				}
				constructors++
				if d.name != "New" || sf.Rel != facade {
					out = append(out, Finding{Rule: ruleExportSurface, Path: sf.Rel, Line: lineOf(sf, d.node),
						Detail: fmtStr(detailSubExtraFunc, d.name)})
				}
			}
		}
		if constructors != 1 {
			out = append(out, Finding{Rule: ruleExportSurface, Path: facade, Line: lineOf(pf, pf.AST),
				Detail: fmtStr(detailSubManyNew, constructors)})
		}
	}
	return out
}

// nonFacadeExports rejects type/interface/function/method exports outside
// <sub>.go; exported constants and error sentinels stay allowed there.
func nonFacadeExports(sf *SourceFile, sub string) []Finding {
	var out []Finding
	for _, d := range exportedDecls(sf) {
		switch d.kind {
		case declConst:
			continue
		case declVar:
			if strings.HasPrefix(d.name, "Err") {
				continue
			}
		}
		out = append(out, Finding{Rule: ruleExportSurface, Path: sf.Rel, Line: lineOf(sf, d.node),
			Detail: fmtStr(detailSubExtraDecl, sf.Name, d.name, sub)})
	}
	for _, d := range sf.AST.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Recv == nil || !isExported(fd.Name.Name) {
			continue
		}
		out = append(out, Finding{Rule: ruleExportSurface, Path: sf.Rel, Line: lineOf(sf, fd),
			Detail: fmtStr(detailSubExtraDecl, sf.Name, fd.Name.Name, sub)})
	}
	return out
}

// g1ModuleConstructors keeps exactly one constructor at the domain root.
func g1ModuleConstructors(p *Project) []Finding {
	var out []Finding
	for _, pkg := range p.Packages {
		domain := DomainRoot(pkg.Rel)
		if domain == "" || pkg.Rel != domain {
			continue
		}
		for _, sf := range pkg.Files {
			if sf.Name != "module.go" {
				continue
			}
			for _, d := range exportedDecls(sf) {
				if d.kind == declFunc && strings.HasPrefix(d.name, "New") && d.name != "New" {
					out = append(out, Finding{Rule: ruleExportSurface, Path: sf.Rel, Line: lineOf(sf, d.node),
						Detail: fmtStr(detailModuleCtor, d.name)})
				}
			}
		}
	}
	return out
}

// apiORMFindings rejects ORM leakage in the contract surface.
func apiORMFindings(sf *SourceFile) []Finding {
	var out []Finding
	for _, d := range sf.AST.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range gd.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok {
				continue
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok {
				continue
			}
			for _, f := range st.Fields.List {
				if f.Tag == nil {
					continue
				}
				if strings.Contains(strings.ToLower(f.Tag.Value), "gorm:") {
					out = append(out, Finding{Rule: ruleExportSurface, Path: sf.Rel, Line: lineOf(sf, f),
						Detail: fmtStr(detailAPIGorm, "gorm struct tag on "+ts.Name.Name)})
				}
			}
		}
	}
	forEachSelector(sf, func(sel *ast.SelectorExpr, importPath string) {
		qual := importPath
		if qual == "" {
			if id, ok := sel.X.(*ast.Ident); ok {
				qual = id.Name
			}
		}
		lower := strings.ToLower(qual)
		selName := strings.ToLower(sel.Sel.Name)
		if strings.Contains(lower, "gorm") || strings.Contains(lower, "repository") ||
			selName == "repository" || selName == "db" {
			out = append(out, Finding{Rule: ruleExportSurface, Path: sf.Rel, Line: lineOf(sf, sel),
				Detail: fmtStr(detailAPIGorm, qual+"."+sel.Sel.Name)})
		}
	})
	ast.Inspect(sf.AST, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok {
			return true
		}
		if strings.Contains(strings.ToLower(id.Name), "repository") {
			out = append(out, Finding{Rule: ruleExportSurface, Path: sf.Rel, Line: lineOf(sf, id),
				Detail: fmtStr(detailAPIGorm, "identifier "+id.Name)})
		}
		return true
	})
	return out
}

func findFile(files []*SourceFile, rel string) *SourceFile {
	for _, f := range files {
		if f.Rel == rel {
			return f
		}
	}
	return nil
}
