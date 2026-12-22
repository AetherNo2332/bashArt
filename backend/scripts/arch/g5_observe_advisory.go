package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"path"
	"sort"
	"strings"
)

// Subpackage / file-level OBSERVE channel (2026-12-22).
//
// These checks measure the migration surface of the rules that are not yet
// hard judgements: a subpackage facade that still carries a branch, a domain
// root with more than api/ + facade.go + module.go, a file that mixes two
// capability axes, a same-domain edge that was never declared in the shared
// adjacency table.
//
// Two hard limits apply to this channel:
//   - it never produces a Finding and never changes the exit code;
//   - it never judges by a number of lines, files, symbols, exports,
//     interfaces or methods. The criterion is always a property (a branch, a
//     second declaration site, a reference-connected component, an undeclared
//     edge) and every note carries the migration signal needed to plan the
//     next batch.
//
// Every note is prefixed with its observation ID so a reviewer can grep one
// class of migration signal at a time.
const (
	obsSubFacade    = "G5-OBS-SUB-FACADE"
	obsModulePurity = "G5-OBS-MODULE-PURITY"
	obsMultiAxis    = "G5-OBS-MULTI-AXIS"
	obsDomainFiles  = "G5-OBS-DOMAIN-FILES"
	obsSecondFacade = "G5-OBS-SECOND-FACADE"
	obsDagSource    = "G5-OBS-DAG-SOURCE"
)

// observeNote is one migration signal: the rule id, the file it was found in
// and the text that names the property and the next move.
type observeNote struct {
	rule string
	path string
	text string
}

func (n observeNote) String() string {
	return n.rule + ": " + n.path + ": " + n.text
}

// runSubpackageObserveAdvisory emits the non-failing observe notes.
func runSubpackageObserveAdvisory(p *Project, scope string) {
	for _, note := range subpackageObserveNotes(p, scope) {
		observe("%s", note)
	}
}

// subpackageObserveNotes returns the observe notes (pure, so tests can assert
// on them without stdout redirection).
func subpackageObserveNotes(p *Project, scope string) []string {
	prefix := strings.Trim(scope, "/")
	var notes []observeNote
	notes = append(notes, observeSubFacadePurity(p)...)
	notes = append(notes, observeModulePurity(p)...)
	notes = append(notes, observeMultiAxisFiles(p)...)
	notes = append(notes, observeDomainRootFiles(p)...)
	notes = append(notes, observeSecondFacadeFiles(p)...)
	notes = append(notes, observeDagSource(p)...)

	sort.SliceStable(notes, func(i, j int) bool {
		if notes[i].rule != notes[j].rule {
			return notes[i].rule < notes[j].rule
		}
		if notes[i].path != notes[j].path {
			return notes[i].path < notes[j].path
		}
		return notes[i].text < notes[j].text
	})

	out := make([]string, 0, len(notes))
	for _, n := range notes {
		if prefix != "" && !strings.HasPrefix(n.path, prefix) && !strings.HasPrefix(prefix, n.path) {
			continue
		}
		out = append(out, n.String())
	}
	return out
}

// observeSubFacadePurity reports an invariant subpackage whose <sub>.go facade
// still carries a branch or a named state field. The facade may only
// validate Deps and forward.
func observeSubFacadePurity(p *Project) []observeNote {
	var out []observeNote
	for _, pkg := range p.Packages {
		if !InvariantSub(pkg.Rel) {
			continue
		}
		sub := Entry(pkg.Rel)
		facade := findFile(pkg.Files, pkg.Rel+"/"+sub+".go")
		if facade == nil {
			continue
		}
		kinds := branchKinds(facade.AST)
		fields := facadeHandleFields(facade)
		if len(kinds) == 0 && len(fields) == 0 {
			continue
		}
		shape := ""
		if len(kinds) > 0 {
			shape += "branch(" + strings.Join(kinds, ",") + ")"
		}
		if len(fields) > 0 {
			if shape != "" {
				shape += " and "
			}
			shape += "named state field(s) " + strings.Join(fields, ",")
		}
		out = append(out, observeNote{
			rule: obsSubFacade,
			path: facade.Rel,
			text: fmt.Sprintf("the <sub>.go facade may only validate Deps and forward, but it holds %s (invariant axis: %q; %s)",
				shape, sub, internalMigrationHint(p, pkg.Rel)),
		})
	}
	return out
}

// observeModulePurity reports a domain-root module.go whose methods (other
// than New) still carry a branch. The domain root constructs and forwards.
func observeModulePurity(p *Project) []observeNote {
	var out []observeNote
	for _, pkg := range p.Packages {
		domain := DomainRoot(pkg.Rel)
		if domain == "" || pkg.Rel != domain {
			continue
		}
		for _, sf := range pkg.Files {
			if sf.Name != "module.go" {
				continue
			}
			branching := []string{}
			for _, d := range sf.AST.Decls {
				fd, ok := d.(*ast.FuncDecl)
				if !ok || fd.Name.Name == "New" {
					continue
				}
				kinds := branchKinds(fd.Body)
				if len(kinds) == 0 {
					continue
				}
				branching = append(branching, fmt.Sprintf("%s branch(%s)", fd.Name.Name, strings.Join(kinds, ",")))
			}
			if len(branching) == 0 {
				continue
			}
			sort.Strings(branching)
			out = append(out, observeNote{
				rule: obsModulePurity,
				path: sf.Rel,
				text: fmt.Sprintf("%s: the domain root only constructs and forwards — the rule belongs to the invariant subpackage that owns it (domain: %s)",
					strings.Join(branching, ", "), domain),
			})
		}
	}
	return out
}

// observeMultiAxisFiles reports a file whose exported types fall apart into
// two or more reference-connected components: a candidate for "one file, two
// capability axes". The criterion is reference connectivity between the
// exported types of that one file, so a candidate still needs a human to say
// whether the axes really differ.
func observeMultiAxisFiles(p *Project) []observeNote {
	var out []observeNote
	for _, pkg := range p.Packages {
		class := ClassOf(pkg.Rel)
		if class != ClassCapability && class != ClassModules {
			continue
		}
		for _, sf := range pkg.Files { // production files only
			if isDomainRootFacadeOrModule(sf) {
				continue
			}
			components := exportedTypeComponents(sf)
			components = dropScaffoldingComponents(components, scaffoldingTypes(sf))
			if len(components) < 2 {
				continue
			}
			groups := make([]string, 0, len(components))
			for _, c := range components {
				groups = append(groups, "["+strings.Join(c, "+")+"]")
			}
			out = append(out, observeNote{
				rule: obsMultiAxis,
				path: sf.Rel,
				text: fmt.Sprintf("candidate: the exported types of this file split into %d mutually non-referencing components %s (criterion: reference connectivity inside one file; the constructor's own dependency statement and handle are the scaffolding of one axis and are not counted) — either split the file along the axes or state that the types share one invariant",
					len(components), strings.Join(groups, " ")),
			})
		}
	}
	return out
}

// observeDomainRootFiles reports a domain root that holds files beyond
// api/ + facade.go + module.go.
func observeDomainRootFiles(p *Project) []observeNote {
	var out []observeNote
	for _, pkg := range p.Packages {
		domain := DomainRoot(pkg.Rel)
		if domain == "" || pkg.Rel != domain {
			continue
		}
		for _, sf := range pkg.Files { // production files only
			if sf.Name == "facade.go" || sf.Name == "module.go" {
				continue
			}
			out = append(out, observeNote{
				rule: obsDomainFiles,
				path: sf.Rel,
				text: fmt.Sprintf("a domain root holds api/ + facade.go + module.go + flat invariant subpackages + store/ + surface/ only — move this file into the subpackage that owns the invariant (domain: %s)",
					domain),
			})
		}
	}
	return out
}

// observeSecondFacadeFiles reports a second declaration site in an invariant
// subpackage root: a file other than <sub>.go that declares a type, an
// interface or a function. An unexported declaration is still a
// responsibility, so it counts here.
func observeSecondFacadeFiles(p *Project) []observeNote {
	var out []observeNote
	for _, pkg := range p.Packages {
		if !InvariantSub(pkg.Rel) {
			continue
		}
		sub := Entry(pkg.Rel)
		for _, sf := range pkg.Files { // production files only
			if sf.Name == sub+".go" {
				continue
			}
			if !hasTypeOrFuncDecl(sf) {
				continue
			}
			out = append(out, observeNote{
				rule: obsSecondFacade,
				path: sf.Rel,
				text: fmt.Sprintf("a subpackage root owns exactly one facade file (%s.go); this file declares types/functions of its own — move them into %s/internal/ or merge them into the facade (invariant axis: %q)",
					sub, pkg.Rel, sub),
			})
		}
	}
	return out
}

// observeDagSource reports same-domain edges that the shared adjacency table
// (scripts/arch/dag.txt) does not declare, plus any second adjacency table
// declared inside a package.
func observeDagSource(p *Project) []observeNote {
	var out []observeNote
	dag := p.DAG()
	for _, pkg := range p.Packages {
		if !InvariantSub(pkg.Rel) {
			continue
		}
		domain := path.Base(DomainRoot(pkg.Rel))
		from := Entry(pkg.Rel)
		for _, sf := range pkg.Files { // production files only
			if path.Dir(sf.Rel) != pkg.Rel {
				continue
			}
			for _, imp := range imports(sf) {
				rel, ok := p.RelOfImport(imp.Path)
				if !ok {
					continue
				}
				if internalImportViolation(sf.Rel, rel) != "sibling" {
					continue
				}
				if DomainRoot(rel) != DomainRoot(pkg.Rel) {
					// A cross-domain edge to the other domain's api/ is a legal
					// contract edge; the same-domain registry does not own it.
					continue
				}
				to := path.Base(rel)
				if dag[domain+" "+from+" "+to] {
					continue
				}
				out = append(out, observeNote{
					rule: obsDagSource,
					path: sf.Rel,
					text: fmt.Sprintf("same-domain edge %s -> %s is not declared in scripts/arch/dag.txt: declare the facade edge there, or turn it into a Deps port edge (domain: %s)",
						sf.Rel, rel, domain),
				})
			}
		}
	}
	out = append(out, observeSecondAdjacencyTables(p)...)
	return out
}

// observeSecondAdjacencyTables reports package-local import tables: a second
// copy of the same-domain adjacency truth that scripts/arch/dag.txt already
// owns.
func observeSecondAdjacencyTables(p *Project) []observeNote {
	var out []observeNote
	for _, pkg := range p.Packages {
		class := ClassOf(pkg.Rel)
		if class != ClassCapability && class != ClassModules {
			continue
		}
		files := append(append([]*SourceFile{}, pkg.Files...), pkg.Tests...)
		for _, sf := range files {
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
						if !isAdjacencyTableName(name.Name) {
							continue
						}
						if !isAdjacencyTable(vs, i) {
							continue
						}
						out = append(out, observeNote{
							rule: obsDagSource,
							path: sf.Rel,
							text: fmt.Sprintf("%q is a second same-domain adjacency table: scripts/arch/dag.txt is the single source of truth for the facade edges — delete the copy or make it read the registry",
								name.Name),
						})
					}
				}
			}
		}
	}
	return out
}

// isAdjacencyTableName reports whether a package-level variable name reads as
// an import / adjacency table.
func isAdjacencyTableName(name string) bool {
	lower := strings.ToLower(name)
	for _, needle := range []string{"whitelist", "allowlist", "importallow", "imports", "dag", "edges", "adjacency"} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

// isAdjacencyTable reports whether the value spec declares a same-domain
// adjacency table: a map from a package name to the set of packages it may
// reach. The values are membership sets (bool, a set map or a set slice);
// a map of import paths to prose reasons is a forbidden-import list, not an
// adjacency table.
func isAdjacencyTable(vs *ast.ValueSpec, index int) bool {
	var mapType *ast.MapType
	if vs.Type != nil {
		mt, ok := vs.Type.(*ast.MapType)
		if !ok {
			return false
		}
		mapType = mt
	} else {
		if index >= len(vs.Values) {
			return false
		}
		lit, ok := vs.Values[index].(*ast.CompositeLit)
		if !ok {
			return false
		}
		mt, ok := lit.Type.(*ast.MapType)
		if !ok {
			return false
		}
		mapType = mt
	}
	if key, ok := mapType.Key.(*ast.Ident); !ok || key.Name != "string" {
		return false
	}
	switch value := mapType.Value.(type) {
	case *ast.Ident:
		return value.Name == "bool"
	case *ast.MapType, *ast.ArrayType:
		return true
	}
	return false
}

// isDomainRootFacadeOrModule reports whether the file is a domain-root
// facade.go or module.go, whose alias/forwarding role is by design.
func isDomainRootFacadeOrModule(sf *SourceFile) bool {
	domain := DomainRoot(sf.Rel)
	if domain == "" || path.Dir(sf.Rel) != domain {
		return false
	}
	return sf.Name == "facade.go" || sf.Name == "module.go"
}

// internalMigrationHint names the next move for a subpackage: whether an
// internal/ seam already exists to receive the rule.
func internalMigrationHint(p *Project, pkgRel string) string {
	if hasInternalPackage(p, pkgRel) {
		return "internal/ already exists — move the rule into it"
	}
	return "no internal/ yet — create <sub>/internal/ and move the rule there"
}

// hasInternalPackage reports whether a subpackage already owns an internal/
// seam.
func hasInternalPackage(p *Project, pkgRel string) bool {
	return p.HasPackageUnder(pkgRel + "/internal")
}

// branchKinds lists the branch constructs an AST node contains.
func branchKinds(node ast.Node) []string {
	if node == nil {
		return nil
	}
	seen := map[string]bool{}
	var order []string
	ast.Inspect(node, func(n ast.Node) bool {
		var kind string
		switch n.(type) {
		case *ast.IfStmt:
			kind = "if"
		case *ast.SwitchStmt:
			kind = "switch"
		case *ast.TypeSwitchStmt:
			kind = "type-switch"
		case *ast.ForStmt:
			kind = "for"
		case *ast.RangeStmt:
			kind = "range"
		}
		if kind != "" && !seen[kind] {
			seen[kind] = true
			order = append(order, kind)
		}
		return true
	})
	return order
}

// facadeHandleFields lists the named fields of the handle type the file's own
// constructor returns (New(deps Deps) (*T, error) -> T). Those are the
// facade's own state; the DTO and dependency-statement fields are values the
// facade passes through, not state it holds.
func facadeHandleFields(sf *SourceFile) []string {
	handle := ""
	for _, d := range sf.AST.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Recv != nil || fd.Name.Name != "New" || fd.Type.Results == nil {
			continue
		}
		for _, field := range fd.Type.Results.List {
			if name := baseTypeName(field.Type); name != "" {
				handle = name
				break
			}
		}
	}
	if handle == "" {
		return nil
	}
	var out []string
	for name, st := range structTypes(sf) {
		if name != handle {
			continue
		}
		for _, f := range st.Fields.List {
			for _, n := range f.Names {
				out = append(out, handle+"."+n.Name)
			}
		}
	}
	sort.Strings(out)
	return out
}

// hasTypeOrFuncDecl reports whether a file declares a type, an interface or a
// function — exported or not.
func hasTypeOrFuncDecl(sf *SourceFile) bool {
	for _, d := range sf.AST.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			return true
		case *ast.GenDecl:
			if d.Tok == token.TYPE {
				return true
			}
		}
	}
	return false
}

// scaffoldingTypes returns the types that play the dependency-statement and
// the handle role of the file's own constructor (New(deps Deps) (*T, error)).
// Those two types are the scaffolding of ONE axis, not a second axis, so the
// multi-axis candidate check does not count them.
func scaffoldingTypes(sf *SourceFile) map[string]bool {
	out := map[string]bool{}
	for _, d := range sf.AST.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Recv != nil || fd.Name.Name != "New" || fd.Type.Params == nil {
			continue
		}
		for _, field := range fd.Type.Params.List {
			if len(field.Names) == 0 {
				continue
			}
			if name := baseTypeName(field.Type); name != "" {
				out[name] = true
			}
		}
		if fd.Type.Results == nil {
			continue
		}
		for _, field := range fd.Type.Results.List {
			if name := baseTypeName(field.Type); name != "" {
				out[name] = true
			}
		}
	}
	return out
}

// baseTypeName returns the declared type name of an expression, unwrapping a
// pointer.
func baseTypeName(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.StarExpr:
		return baseTypeName(t.X)
	}
	return ""
}

// dropScaffoldingComponents removes the components that hold only the
// scaffolding types of the file's own constructor.
func dropScaffoldingComponents(components [][]string, scaffolding map[string]bool) [][]string {
	out := make([][]string, 0, len(components))
	for _, c := range components {
		axis := false
		for _, name := range c {
			if !scaffolding[name] {
				axis = true
				break
			}
		}
		if axis {
			out = append(out, c)
		}
	}
	return out
}

// exportedTypeComponents groups the exported types of one file into
// reference-connected components: two types share a component when one of
// them references the other. Types that reference nothing form their own
// component.
func exportedTypeComponents(sf *SourceFile) [][]string {
	names := []string{}
	byName := map[string]ast.Node{}
	for _, d := range sf.AST.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.TYPE {
			continue
		}
		for _, spec := range gd.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok || !isExported(ts.Name.Name) {
				continue
			}
			names = append(names, ts.Name.Name)
			byName[ts.Name.Name] = ts
		}
	}
	if len(names) < 2 {
		return nil
	}
	parent := map[string]string{}
	var find func(string) string
	find = func(x string) string {
		if parent[x] != x {
			parent[x] = find(parent[x])
		}
		return parent[x]
	}
	union := func(a, b string) {
		ra, rb := find(a), find(b)
		if ra != rb {
			parent[ra] = rb
		}
	}
	for _, n := range names {
		parent[n] = n
	}
	for _, n := range names {
		ast.Inspect(byName[n], func(node ast.Node) bool {
			id, ok := node.(*ast.Ident)
			if !ok {
				return true
			}
			if _, isType := byName[id.Name]; !isType || id.Name == n {
				return true
			}
			union(n, id.Name)
			return true
		})
	}
	groups := map[string][]string{}
	for _, n := range names {
		root := find(n)
		groups[root] = append(groups[root], n)
	}
	out := make([][]string, 0, len(groups))
	for _, g := range groups {
		sort.Strings(g)
		out = append(out, g)
	}
	sort.Slice(out, func(i, j int) bool { return out[i][0] < out[j][0] })
	return out
}
