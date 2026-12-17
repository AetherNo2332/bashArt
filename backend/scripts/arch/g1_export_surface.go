package main

import (
	"fmt"
	"go/ast"
	"strings"
)

// isCapability reports whether rel lives under capability/. Some property
// gates (e.g. "api/ may not export functions") are capability-only; modules/*
// are business features whose subpackages are parts of one feature. Numeric
// export budgets are NOT gated by domain: they are advisory for every domain.
func isCapability(rel string) bool {
	return rel == "capability" || strings.HasPrefix(rel, "capability/")
}

// Numeric export limits are advisory observation thresholds, not admission
// hard gates (AGENTS.md §2.1, unified 2026-12-16). Exceeding one only emits
// `arch: observe` and asks review to explain how many invariants / capability
// axes are involved. The values are kept as review reference lines only.
const (
	maxAPISymbols      = 40 // advisory / 评审触发线，非准入硬门
	maxAPIInterfaces   = 12 // advisory / 评审触发线，非准入硬门
	maxSubSymbols      = 10 // advisory / 评审触发线，非准入硬门
	maxSubMethods      = 3  // advisory / 评审触发线，非准入硬门
	maxSubInterfaces   = 1  // advisory / 评审触发线，非准入硬门
	ruleExportSurface  = "G1"
	detailAPIBudget    = "api/ export count: symbols=%d (advisory %d), interfaces=%d (advisory %d) — review trigger, not an admission gate"
	detailAPIGorm      = "api/ must stay ORM-free: %s"
	detailAPIFunc      = "api/ may not export function %q: the contract surface is interfaces, DTOs, constants and error sentinels only"
	detailSubBudget    = "subpackage export count: symbols=%d (advisory %d), exported methods=%d (advisory %d), interfaces=%d (advisory %d) across every file of the subpackage root — review trigger, not an admission gate"
	detailSubManyNew   = "subpackage facade must expose exactly one constructor named New, found %d exported New* functions"
	detailSubExtraFunc = "subpackage facade may not export helper function %q: constructor New + value types + interfaces only"
	detailSubNoFacade  = "invariant subpackage has no %q facade file; every invariant subpackage owns exactly one <sub>.go"
	detailSubExtraDecl = "%q exports %q outside the %q facade: a subpackage may only export from its <sub>.go (constants stay allowed)"
	detailModuleCtor   = "module.go may not export a second constructor %q: the domain has exactly one New(deps api.Deps)"
)

// g1ExportSurface enforces the api/ whitelist (interfaces, DTO values,
// constants, error sentinels — no ORM) and the invariant-subpackage facade
// discipline.
//
// Hard property gates (all domains unless noted): ORM-free api, no exported
// functions in a capability api, exactly one <sub>.go facade, no exports from
// outside that facade (const/Err* excepted), exactly one New(deps) on the
// capability facade, and one module.New. These remain failing Findings.
//
// Numeric export limits (40/12/10/3/1) are advisory observation thresholds per
// AGENTS.md §2.1 (unified 2026-12-16): EVERY domain — capability and modules
// alike — only emits `arch: observe`, never a failing Finding. This is not a
// capability admission gate. Review must explain the number of invariants /
// capability axes when a reference line is crossed.
//
// Observation counts include EVERY non-test file of the subpackage root, not
// just <sub>.go: a package could otherwise move a fifth type into ports.go and
// keep the facade file looking narrow.
func g1ExportSurface(p *Project) []Finding {
	var out []Finding
	out = append(out, g1API(p)...)
	out = append(out, g1Subpackages(p)...)
	out = append(out, g1ModuleConstructors(p)...)
	return out
}

// observe emits a non-failing note. Numeric export limits are advisory for
// every domain; only the property checks are hard gates.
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
		// Numeric api counts are advisory for EVERY domain (capability and
		// modules alike, AGENTS.md §2.1): report for review, never fail.
		if symbols > maxAPISymbols || ifaces > maxAPIInterfaces {
			observe("api %s: %s", pkg.Rel,
				fmtStr(detailAPIBudget, symbols, maxAPISymbols, ifaces, maxAPIInterfaces))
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
		// Numeric subpackage counts are advisory for EVERY domain (capability
		// and modules alike, AGENTS.md §2.1): report for review, never fail.
		if symbols > maxSubSymbols || methods > maxSubMethods || ifaces > maxSubInterfaces {
			observe("subpackage %s: %s", pkg.Rel,
				fmtStr(detailSubBudget, symbols, maxSubSymbols, methods, maxSubMethods, ifaces, maxSubInterfaces))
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
