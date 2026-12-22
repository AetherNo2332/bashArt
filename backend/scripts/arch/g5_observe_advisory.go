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
// hard judgements: a file that carries more than one capability axis, a
// subpackage facade that holds state of its own, a domain root with more than
// api/ + facade.go + module.go, a same-domain edge that was never declared in
// the shared adjacency table.
//
// Two hard limits apply to this channel:
//   - it never produces a Finding and never changes the exit code;
//   - it never judges by a number of lines, files, symbols, exports,
//     interfaces or methods. The criterion is always a property (an axis
//     boundary, a named state field, a reference-connected component, an
//     undeclared edge) and every note carries the migration signal needed to
//     plan the next batch.
//
// Placement is NOT a criterion (ruling of 2026-12-22): whether a rule sits in
// internal/ or in the subpackage root says nothing about its axis. "One axis,
// one file" is judged by AXIS OWNERSHIP — which capability vocabulary the
// declarations of the file belong to — never by where the file lives.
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
	notes = append(notes, observeSubFacadeAxes(p)...)
	notes = append(notes, observeModuleAxes(p)...)
	notes = append(notes, observeMultiAxisFiles(p)...)
	notes = append(notes, observeDomainRootFiles(p)...)
	notes = append(notes, observeFileAxisOwnership(p)...)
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

// observeSubFacadeAxes reports an invariant subpackage whose <sub>.go facade
// carries more than one capability axis, or holds named state of its own.
//
// Two independent properties, neither of them about placement:
//   - axis ownership: the facade may only serve the ONE axis of its
//     subpackage — a second axis belongs to another file;
//   - surface purity: the facade may only validate Deps and forward, so
//     holding named state of its own is a property failure on its own.
//
// Whether the facade lives in the subpackage root or in internal/ is NOT a
// criterion: the ruling of 2026-12-22 settled that placement never says
// anything about the axis.
func observeSubFacadeAxes(p *Project) []observeNote {
	var out []observeNote
	for _, pkg := range p.Packages {
		if !InvariantSub(pkg.Rel) {
			continue
		}
		sub := Entry(pkg.Rel)
		facade := findFile(pkg.Files, pkg.Rel+"/"+sub+".go")
		if facade == nil || isGeneratedSource(facade) {
			continue
		}
		idx := buildPackageVocabulary(pkg)
		rep := attributeFileAxes(idx, facade)
		fields := facadeHandleFields(facade)
		if len(rep.carried) < 2 && len(fields) == 0 {
			continue
		}
		parts := []string{}
		if len(rep.carried) >= 2 {
			parts = append(parts, fmt.Sprintf("the facade carries %d capability axes (%s)", len(rep.carried), describeAxes(rep, idx)))
		}
		if len(fields) > 0 {
			parts = append(parts, fmt.Sprintf("the facade holds named state of its own (%s) — a facade is a surface, not a state holder",
				strings.Join(fields, ", ")))
		}
		out = append(out, observeNote{
			rule: obsSubFacade,
			path: facade.Rel,
			text: fmt.Sprintf("candidate (候选): %s (invariant axis: %q; criterion: axis ownership and surface purity — where the facade lives (internal/ or the subpackage root) is NOT the criterion)",
				strings.Join(parts, "; "), sub),
		})
	}
	return out
}

// observeModuleAxes reports a domain-root module.go that carries more than
// one capability axis.
//
// The criterion is axis ownership: a domain root constructs and forwards the
// axes of its subpackages, so its own file may only carry the one axis it
// owns. How the forwarding is written (a branch, a loop) is NOT a criterion
// — that would judge the shape of the code instead of its axis.
func observeModuleAxes(p *Project) []observeNote {
	var out []observeNote
	for _, pkg := range p.Packages {
		domain := DomainRoot(pkg.Rel)
		if domain == "" || pkg.Rel != domain {
			continue
		}
		for _, sf := range pkg.Files {
			if sf.Name != "module.go" || isGeneratedSource(sf) {
				continue
			}
			idx := buildPackageVocabulary(pkg)
			rep := attributeFileAxes(idx, sf)
			if len(rep.carried) < 2 {
				continue
			}
			out = append(out, observeNote{
				rule: obsModulePurity,
				path: sf.Rel,
				text: fmt.Sprintf("candidate (候选): the domain root module.go carries %d capability axes (%s) — the domain root constructs and forwards; each axis belongs to the subpackage that owns it (domain: %s; criterion: axis ownership, NOT placement and NOT the shape of the forwarding code)",
					len(rep.carried), describeAxes(rep, idx), domain),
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
				text: fmt.Sprintf("candidate (候选): the exported types of this file split into %d mutually non-referencing components %s (criterion: reference connectivity inside one file — this is an AXIS criterion, not a placement one; the constructor's own dependency statement and handle are the scaffolding of one axis and are not counted) — either split the file along the axes or state that the types share one invariant",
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
				text: fmt.Sprintf("candidate (候选): a domain root holds api/ + facade.go + module.go + flat invariant subpackages + store/ + surface/ only — move this file into the subpackage that owns the invariant (domain: %s)",
					domain),
			})
		}
	}
	return out
}

// observeFileAxisOwnership reports a production file that carries more than
// one capability axis.
//
// The criterion is AXIS OWNERSHIP, never placement: "one axis, one file" says
// that the declarations of one file speak one language. Where the file sits
// (subpackage root, internal/, or a sibling file) says nothing about that —
// a second file in a subpackage root is a legitimate shape (a capability
// facade forces one file, a business domain does not), and a rule that lives
// in internal/ is judged by the same axis criterion.
//
// A generated artifact is skipped: it is a copy of a declared truth, not a
// hand-owned axis.
func observeFileAxisOwnership(p *Project) []observeNote {
	var out []observeNote
	for _, pkg := range p.Packages {
		if !axisScopedPackage(pkg.Rel) {
			continue
		}
		idx := buildPackageVocabulary(pkg)
		for _, sf := range pkg.Files { // production files only
			if isGeneratedSource(sf) {
				continue
			}
			if isSubpackageFacade(pkg, sf) {
				continue // the facade is judged by G5-OBS-SUB-FACADE
			}
			rep := attributeFileAxes(idx, sf)
			if len(rep.carried) < 2 {
				continue
			}
			out = append(out, observeNote{
				rule: obsSecondFacade,
				path: sf.Rel,
				text: fmt.Sprintf("candidate (候选): this file carries %d capability axes (%s) — one file, one axis: either pull the declarations of the second axis into the file that owns that axis, or split the file along the axis boundary (criterion: axis ownership, NOT placement — putting the code in internal/ or in the subpackage root is not a violation by itself)",
					len(rep.carried), describeAxes(rep, idx)),
			})
		}
	}
	return out
}

// axisScopedPackage reports whether a package is inside the domain tree where
// the axis criterion applies: every package under a domain root except the
// adapter layers (api/, store/, surface/) and the domain root itself (whose
// module.go is judged by G5-OBS-MODULE-PURITY).
func axisScopedPackage(rel string) bool {
	domain := DomainRoot(rel)
	if domain == "" || rel == domain {
		return false
	}
	switch Entry(rel) {
	case "api", "store", "surface":
		return false
	}
	return true
}

// isSubpackageFacade reports whether the file is the <sub>.go facade of an
// invariant subpackage root.
func isSubpackageFacade(pkg *Package, sf *SourceFile) bool {
	if !InvariantSub(pkg.Rel) {
		return false
	}
	return sf.Name == Entry(pkg.Rel)+".go"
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
					text: fmt.Sprintf("candidate (候选): same-domain edge %s -> %s is not declared in scripts/arch/dag.txt: declare the facade edge there, or turn it into a Deps port edge (domain: %s)",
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
							text: fmt.Sprintf("candidate (候选): %q is a second same-domain adjacency table: scripts/arch/dag.txt is the single source of truth for the facade edges — delete the copy or make it read the registry",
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

// ---------------------------------------------------------------------------
// Axis attribution (2026-12-22).
//
// "One axis, one file" is a property of the DECLARATIONS, never of the file
// layout. The model below answers one question per file: which capability
// vocabularies do the declarations of this file belong to?
//
// A vocabulary is the language one axis speaks:
//   - value vocabulary: the named scalar types that carry their own value set
//     (a const block of that type). The parallel members of one union
//     (Domain / Kind / Control / ...) are ONE vocabulary, never several —
//     that is what keeps a parallel enum from being read as many axes;
//   - record vocabulary: the remaining type declarations of the file.
//
// One file owns at most one vocabulary of each kind, so a file that owns both
// carries two axes. A declaration that reaches more than one vocabulary at
// once is a CROSS-AXIS DECLARATION: evidence about the file, not a verdict by
// itself. Reaching a SIBLING file's vocabulary is orchestration
// (AGENTS.md §3.1: order and compensation are the domain's job), so only the
// vocabularies the file itself owns count towards the verdict; the sibling
// ones are listed so the reviewer sees what the file reaches.
const (
	axisValueVocabulary  = "值域声明轴 (value vocabulary)"
	axisRecordVocabulary = "记录轴 (record vocabulary)"
)

// axisID identifies one capability vocabulary: the file that owns it and the
// kind of vocabulary it is.
type axisID struct {
	owner string // file that declares the vocabulary
	kind  string // axisValueVocabulary | axisRecordVocabulary
}

// label names a vocabulary for the reader: the kind alone for a vocabulary
// the file owns, the owner file plus the kind for a sibling vocabulary.
func (a axisID) label(owned bool) string {
	if owned {
		return a.kind
	}
	return a.owner + " / " + a.kind
}

// axisSymbol is one representative symbol of a vocabulary.
type axisSymbol struct {
	name string
	rel  string
	line int
}

func (s axisSymbol) String() string { return s.name + "(" + s.rel + ":" + itoa(s.line) + ")" }

// crossAxisDecl is a declaration that reaches more than one vocabulary.
type crossAxisDecl struct {
	name string
	rel  string
	line int
	axes []axisID
}

// packageVocabulary indexes the capability vocabularies of one package: the
// vocabulary every package-local type belongs to and the symbols that spell
// each vocabulary out.
type packageVocabulary struct {
	axisOf   map[string]axisID
	symbols  map[axisID][]axisSymbol
	varTypes map[string][]string
}

// buildPackageVocabulary indexes the vocabularies of one package. A
// generated artifact is skipped: it is a copy of a declared truth, never a
// hand-owned axis.
func buildPackageVocabulary(pkg *Package) *packageVocabulary {
	idx := &packageVocabulary{axisOf: map[string]axisID{}, symbols: map[axisID][]axisSymbol{}, varTypes: map[string][]string{}}
	for _, sf := range pkg.Files {
		if isGeneratedSource(sf) {
			continue
		}
		values := ownValueTypes(sf)
		for _, decl := range typeDeclarations(sf) {
			kind := axisRecordVocabulary
			if values[decl.name] {
				kind = axisValueVocabulary
			}
			axis := axisID{owner: sf.Rel, kind: kind}
			if _, seen := idx.axisOf[decl.name]; !seen {
				idx.axisOf[decl.name] = axis
			}
			idx.symbols[axis] = append(idx.symbols[axis], axisSymbol{name: decl.name, rel: sf.Rel, line: decl.line})
		}
		for name, types := range varTypeNames(sf) {
			idx.varTypes[name] = append(idx.varTypes[name], types...)
		}
	}
	return idx
}

// fileAxisReport is the axis attribution of one file.
type fileAxisReport struct {
	carried []axisID                // vocabularies this file owns and reaches
	symbols map[axisID][]axisSymbol // representative symbols per owned vocabulary
	cross   []crossAxisDecl         // declarations that reach more than one vocabulary
	reached map[axisID]bool         // sibling vocabularies the file reaches
}

// attributeFileAxes attributes the declarations of one file to the
// capability vocabularies they belong to.
func attributeFileAxes(idx *packageVocabulary, sf *SourceFile) fileAxisReport {
	rep := fileAxisReport{symbols: map[axisID][]axisSymbol{}, reached: map[axisID]bool{}}
	owned := map[axisID]bool{}
	for _, decl := range typeDeclarations(sf) {
		owned[idx.axisOf[decl.name]] = true
	}
	touched := map[axisID]bool{}
	for _, decl := range typeDeclarations(sf) {
		axis := idx.axisOf[decl.name]
		touched[axis] = true
		rep.symbols[axis] = append(rep.symbols[axis], axisSymbol{name: decl.name, rel: sf.Rel, line: decl.line})
	}
	for _, fd := range funcDeclarations(sf) {
		refs := referencedTypeNames(fd)
		for name := range refs {
			for _, typeName := range idx.varTypes[name] {
				refs[typeName] = true
			}
		}
		axes := map[axisID]bool{}
		for name := range refs {
			if axis, ok := idx.axisOf[name]; ok {
				axes[axis] = true
			}
		}
		if len(axes) == 0 {
			continue
		}
		ordered := sortedAxes(axes)
		if len(ordered) == 1 {
			axis := ordered[0]
			if owned[axis] {
				touched[axis] = true
				if isExported(fd.Name.Name) {
					rep.symbols[axis] = append(rep.symbols[axis], axisSymbol{name: fd.Name.Name, rel: sf.Rel, line: sf.Fset.Position(fd.Pos()).Line})
				}
				continue
			}
			rep.reached[axis] = true
			continue
		}
		rep.cross = append(rep.cross, crossAxisDecl{name: fd.Name.Name, rel: sf.Rel, line: sf.Fset.Position(fd.Pos()).Line, axes: ordered})
		for _, axis := range ordered {
			if owned[axis] {
				touched[axis] = true
			} else {
				rep.reached[axis] = true
			}
		}
	}
	rep.carried = sortedAxes(touched)
	sort.Slice(rep.cross, func(i, j int) bool { return rep.cross[i].line < rep.cross[j].line })
	return rep
}

// describeAxes spells out the axis attribution of a file: the vocabularies
// it carries with their representative symbols, the declarations that cross
// an axis boundary and the sibling vocabularies it reaches.
func describeAxes(rep fileAxisReport, idx *packageVocabulary) string {
	parts := []string{}
	for _, axis := range rep.carried {
		parts = append(parts, fmt.Sprintf("%s: %s", axis.label(true), strings.Join(symbolStrings(rep.symbols[axis]), ", ")))
	}
	if len(rep.cross) > 0 {
		items := []string{}
		for _, c := range rep.cross {
			names := []string{}
			for _, axis := range c.axes {
				names = append(names, axis.label(false))
			}
			items = append(items, fmt.Sprintf("%s(%s:%d) -> %s", c.name, c.rel, c.line, strings.Join(names, " + ")))
		}
		parts = append(parts, "cross-axis declarations (a declaration that reaches more than one vocabulary at once): "+strings.Join(items, "; "))
	}
	if len(rep.reached) > 0 {
		items := []string{}
		for _, axis := range sortedAxes(rep.reached) {
			items = append(items, fmt.Sprintf("%s: %s", axis.label(false), strings.Join(symbolStrings(idx.symbols[axis]), ", ")))
		}
		parts = append(parts, "sibling vocabularies reached: "+strings.Join(items, "; "))
	}
	return strings.Join(parts, " | ")
}

// symbolStrings renders the representative symbols of a vocabulary.
func symbolStrings(symbols []axisSymbol) []string {
	out := make([]string, 0, len(symbols))
	for _, s := range symbols {
		out = append(out, s.String())
	}
	return out
}

// sortedAxes orders a set of vocabularies by owner file and kind.
func sortedAxes(set map[axisID]bool) []axisID {
	out := make([]axisID, 0, len(set))
	for axis := range set {
		out = append(out, axis)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].owner != out[j].owner {
			return out[i].owner < out[j].owner
		}
		return out[i].kind < out[j].kind
	})
	return out
}

// typeDeclaration is one type declaration of a file.
type typeDeclaration struct {
	name string
	line int
}

// typeDeclarations lists the type declarations of a file.
func typeDeclarations(sf *SourceFile) []typeDeclaration {
	var out []typeDeclaration
	for _, d := range sf.AST.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.TYPE {
			continue
		}
		for _, spec := range gd.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok {
				continue
			}
			out = append(out, typeDeclaration{name: ts.Name.Name, line: sf.Fset.Position(ts.Pos()).Line})
		}
	}
	return out
}

// varTypeNames lists the package-local variables of a file with the type
// names their declaration mentions. A rule that walks a package-level table
// speaks the vocabulary of that table, so the table's types belong to the
// rule's axis.
func varTypeNames(sf *SourceFile) map[string][]string {
	out := map[string][]string{}
	for _, d := range sf.AST.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.VAR {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok || vs.Type == nil {
				continue
			}
			types := typeNamesInExpr(vs.Type)
			for _, name := range vs.Names {
				out[name.Name] = append(out[name.Name], types...)
			}
		}
	}
	return out
}

// typeNamesInExpr lists the type names a type expression mentions.
func typeNamesInExpr(expr ast.Expr) []string {
	var out []string
	ast.Inspect(expr, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Ident:
			out = append(out, n.Name)
		case *ast.SelectorExpr:
			return false
		}
		return true
	})
	return out
}

// funcDeclarations lists the function and method declarations of a file.
func funcDeclarations(sf *SourceFile) []*ast.FuncDecl {
	var out []*ast.FuncDecl
	for _, d := range sf.AST.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok {
			continue
		}
		out = append(out, fd)
	}
	return out
}

// ownValueTypes lists the named scalar types of a file that carry their own
// value set — a const block of the same file declares a value of that type.
// Those types form ONE vocabulary: the parallel members of a union are never
// read as several axes.
func ownValueTypes(sf *SourceFile) map[string]bool {
	scalars := namedScalarTypes(sf)
	out := map[string]bool{}
	for _, d := range sf.AST.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok || vs.Type == nil {
				continue
			}
			id, ok := vs.Type.(*ast.Ident)
			if !ok || !scalars[id.Name] {
				continue
			}
			out[id.Name] = true
		}
	}
	return out
}

// namedScalarTypes lists the named types of a file whose underlying type is
// a builtin scalar.
func namedScalarTypes(sf *SourceFile) map[string]bool {
	out := map[string]bool{}
	for _, d := range sf.AST.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.TYPE {
			continue
		}
		for _, spec := range gd.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok || ts.Assign.IsValid() {
				continue
			}
			id, ok := ts.Type.(*ast.Ident)
			if !ok || !isBuiltinScalar(id.Name) {
				continue
			}
			out[ts.Name.Name] = true
		}
	}
	return out
}

// isBuiltinScalar reports whether a name is a builtin scalar type.
func isBuiltinScalar(name string) bool {
	switch name {
	case "string", "bool", "int", "int8", "int16", "int32", "int64",
		"uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
		"float32", "float64", "byte", "rune", "complex64", "complex128":
		return true
	}
	return false
}

// referencedTypeNames lists the type names a declaration reaches: its
// receiver, its parameter and result types and the type names its body
// mentions. A selector field (pkg.Type) and a struct literal key are not
// type references.
func referencedTypeNames(fd *ast.FuncDecl) map[string]bool {
	idents := map[string]bool{}
	sels := map[string]bool{}
	keys := map[string]bool{}
	collect := func(expr ast.Expr) {
		ast.Inspect(expr, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.Ident:
				idents[n.Name] = true
			case *ast.SelectorExpr:
				sels[n.Sel.Name] = true
			}
			return true
		})
	}
	if fd.Recv != nil {
		for _, f := range fd.Recv.List {
			collect(f.Type)
		}
	}
	if fd.Type.Params != nil {
		for _, f := range fd.Type.Params.List {
			collect(f.Type)
		}
	}
	if fd.Type.Results != nil {
		for _, f := range fd.Type.Results.List {
			collect(f.Type)
		}
	}
	if fd.Body != nil {
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.Ident:
				idents[n.Name] = true
			case *ast.SelectorExpr:
				sels[n.Sel.Name] = true
			case *ast.KeyValueExpr:
				if id, ok := n.Key.(*ast.Ident); ok {
					keys[id.Name] = true
				}
			}
			return true
		})
	}
	out := map[string]bool{}
	for name := range idents {
		if sels[name] || keys[name] {
			continue
		}
		out[name] = true
	}
	return out
}

// isGeneratedSource reports whether a file is a generated artifact: it
// carries the generated marker or its name declares itself generated.
func isGeneratedSource(sf *SourceFile) bool {
	return isGeneratedFileName(sf.Name) || hasGeneratedMarker(sf)
}
