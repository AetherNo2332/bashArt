package main

import (
	"go/ast"
	"strings"
)

const (
	ruleDepsRefs  = "G3"
	detailDepsUse = "%q names %q.%q from api/deps.go: declared ports may only be referenced by assembly/, %s/module.go and %s/api/**"
)

// g3DepsRefs enforces R2: a package's self-declared ports in api/deps.go are
// implementation seams consumed only by the composition root and its own
// constructor. Any other reference re-couples the consumer to a provider.
func g3DepsRefs(p *Project) []Finding {
	var out []Finding

	// apiImportPath -> exported type names declared in api/deps.go.
	ports := map[string]map[string]bool{}
	for _, pkg := range p.Packages {
		if Entry(pkg.Rel) != entryAPI || DomainRoot(pkg.Rel) == "" {
			continue
		}
		names := map[string]bool{}
		for _, sf := range pkg.Files {
			if sf.Name != "deps.go" {
				continue
			}
			for _, d := range exportedDecls(sf) {
				if d.kind == declType {
					names[d.name] = true
				}
			}
		}
		if len(names) > 0 {
			ports[pkg.ImportPath] = names
		}
	}
	if len(ports) == 0 {
		return nil
	}

	for _, pkg := range p.Packages {
		domain := DomainRoot(pkg.Rel)
		if domain == "" {
			continue
		}
		// Capability packages expose their ports only to the composition root;
		// inside a business module the feature's own subpackages (read/write/
		// view) consume the domain's declared ports directly — that is a
		// within-feature dependency, not a re-coupling to a provider.
		strict := strings.HasPrefix(domain, "capability/")
		files := append(append([]*SourceFile{}, pkg.Files...), pkg.Tests...)
		for _, sf := range files {
			if !strict || allowedDepsConsumer(sf.Rel, domain) {
				continue
			}
			alias := aliasPath(sf)
			forEachSelector(sf, func(sel *ast.SelectorExpr, importPath string) {
				names, ok := ports[importPath]
				if !ok || !names[sel.Sel.Name] {
					return
				}
				qualifier := importPath
				if id, ok := sel.X.(*ast.Ident); ok {
					if path := alias[id.Name]; path != "" {
						qualifier = path
					}
				}
				out = append(out, Finding{
					Rule: ruleDepsRefs, Path: sf.Rel, Line: lineOf(sf, sel),
					Detail: fmtStr(detailDepsUse, sf.Rel, qualifier, sel.Sel.Name, domain, domain),
				})
			})
		}
	}
	return out
}

// allowedDepsConsumer lists the only places allowed to name api/deps.go ports:
// the composition root, the package's own module.go, and its api subtree
// (including api/contracttest).
func allowedDepsConsumer(fileRel, domain string) bool {
	if strings.HasPrefix(fileRel, "assembly/") || fileRel == "assembly" {
		return true
	}
	if fileRel == domain+"/module.go" {
		return true
	}
	return fileRel == domain+"/api" || strings.HasPrefix(fileRel, domain+"/api/")
}
