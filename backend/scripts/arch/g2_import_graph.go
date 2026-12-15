package main

import (
	"strings"
)

const (
	ruleImportGraph = "G2"

	detailFoundationPure    = "foundation/ is pure: it may not import %q (capability/modules/assembly/cmd or DB/Redis drivers)"
	detailCapabilityMod     = "capability/ may not import %q: capability packages never depend on modules/"
	detailBelowTop          = "%s is below assembly/ and cmd/: %q is not reachable from here"
	detailCrossEdge         = "cross-domain edge %q -> %q is illegal: the only legal cross-domain import is the other package's api/ (%q)"
	detailImplEdge          = "implementation edge %q -> %q is illegal: store/ and surface/ are wired by assembly/, not reached from domain code"
	detailAPIEdge           = "api/ contract package %q may not import %q: the contract surface imports stdlib, foundation/ and its own api subtree only"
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
				detail := edgeViolation(p, pkg.Rel, imp.Path)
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
func edgeViolation(p *Project, importerRel, importPath string) string {
	importerClass := ClassOf(importerRel)

	importedRel, inModule := p.RelOfImport(importPath)
	if !inModule {
		if importerClass == ClassFoundation {
			lower := strings.ToLower(importPath)
			for _, bad := range []string{"gorm.io", "go-redis", "redis", "database/sql"} {
				if strings.Contains(lower, bad) {
					return fmtStr(detailFoundationPure, importPath)
				}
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
		// The api/ contract package sees stdlib, foundation/ and its own api subtree.
		if Entry(importerRel) == "api" {
			if importedClass == ClassFoundation {
				return internalLeak(importerRel, importedRel)
			}
			ownAPI := importerDomain + "/api"
			if importedRel == ownAPI || strings.HasPrefix(importedRel, ownAPI+"/") {
				return internalLeak(importerRel, importedRel)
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
