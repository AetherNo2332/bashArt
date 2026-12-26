// Package tsdeclgen generates byte-stable TypeScript contract interfaces from
// backend api/ struct declarations. It is the shared generation core for the
// cross-end DTO declaration chain (docs/design/gen2/adapter-contract-alignment
// §9): each capability api/ package owns a thin declgen test that calls
// Generate and either writes the artifact to disk or compares it byte-for-byte.
//
// The core uses only the Go standard library (go/ast, go/parser, go/token):
// no go/types, no third-party modules, no init() functions, no package-level
// mutable state.
package tsdeclgen

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

// Config selects the api package whose wire DTOs are generated.
type Config struct {
	// ModuleRoot is the absolute path to the backend Go module root (the
	// directory holding go.mod).
	ModuleRoot string
	// APIPkg is the module-relative directory of the api package, e.g.
	// "capability/audit/api".
	APIPkg string
	// SurfaceDir is the module-relative directory holding the HTTP handlers
	// that serialize the api types, e.g. "capability/audit/surface/http".
	// The generated set is reverse-derived from the api.<Ident> selectors
	// referenced there; no second hand-written type whitelist is kept here.
	SurfaceDir string
	// OutputFile is the destination artifact, resolved against ModuleRoot
	// (it may contain "..", e.g. "../web/src/...").
	OutputFile string
}

// declKind classifies a top-level type declaration the generator follows.
type declKind int

const (
	declOther declKind = iota
	declStruct
	declAlias
	declBasic
	declInterface
)

// interfaceMethod is one method declared on an api interface.
type interfaceMethod struct {
	name    string
	params  []ast.Expr
	results []ast.Expr
}

// typeDecl is one parsed top-level type declaration in a package.
type typeDecl struct {
	name         string
	kind         declKind
	structType   *ast.StructType
	aliasExpr    ast.Expr
	ifaceMethods []interfaceMethod
	embeddedRefs []ast.Expr
}

// pkgModel is the parsed view of one Go package directory.
type pkgModel struct {
	dir     string
	imports map[string]string // qualifier -> import path
	decls   map[string]*typeDecl
	order   []string // exported type names in file/declaration order
}

// resolvedField is one rendered TS field of a generated interface.
type resolvedField struct {
	tsName   string
	tsType   string
	optional bool
	nullable bool
}

// resolvedStruct is one generated interface.
type resolvedStruct struct {
	key    string // qualified identity: dir/name
	name   string
	fields []resolvedField
}

// generator holds the per-run state. It is never shared between runs.
type generator struct {
	cfg     Config
	modPath string
	fset    *token.FileSet
	pkgs    map[string]*pkgModel
}

// Generate parses the configured api package, reverse-derives the wire DTOs
// referenced by the surface handlers, and returns the byte-stable TypeScript
// artifact bytes. The output is deterministic: two runs over the same source
// produce identical bytes.
func Generate(cfg Config) ([]byte, error) {
	g := &generator{
		cfg:  cfg,
		fset: token.NewFileSet(),
		pkgs: map[string]*pkgModel{},
	}
	if err := g.loadModulePath(); err != nil {
		return nil, err
	}

	apiPkg, err := g.loadPkg(cfg.APIPkg)
	if err != nil {
		return nil, err
	}
	surfacePkg, err := g.loadPkg(cfg.SurfaceDir)
	if err != nil {
		return nil, err
	}

	roots, err := g.referencedNames(surfacePkg, apiPkg, g.pkgImportPath(cfg.APIPkg))
	if err != nil {
		return nil, err
	}
	if len(roots) == 0 {
		return nil, fmt.Errorf("tsdeclgen: surface package %q references no api type from %q", cfg.SurfaceDir, cfg.APIPkg)
	}
	rootSet := map[string]bool{}
	for _, r := range roots {
		rootSet[r] = true
	}
	// Roots follow the api package declaration order; handler reference order
	// is not a contract ordering.
	orderedRoots := make([]string, 0, len(roots))
	for _, name := range apiPkg.order {
		if rootSet[name] {
			orderedRoots = append(orderedRoots, name)
		}
	}

	structs, err := g.collectStructs(apiPkg, orderedRoots)
	if err != nil {
		return nil, err
	}
	return renderArtifact(structs), nil
}

// ArtifactPath resolves the configured destination on disk.
func ArtifactPath(cfg Config) string {
	return filepath.Clean(filepath.Join(cfg.ModuleRoot, cfg.OutputFile))
}

// loadModulePath reads the module directive from go.mod at ModuleRoot.
func (g *generator) loadModulePath() error {
	body, err := os.ReadFile(filepath.Join(g.cfg.ModuleRoot, "go.mod"))
	if err != nil {
		return fmt.Errorf("tsdeclgen: read go.mod: %w", err)
	}
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "module ") {
			g.modPath = strings.TrimSpace(strings.TrimPrefix(line, "module "))
			return nil
		}
	}
	return fmt.Errorf("tsdeclgen: go.mod at %q has no module directive", g.cfg.ModuleRoot)
}

// loadPkg parses every non-test Go file under the module-relative directory.
func (g *generator) loadPkg(dir string) (*pkgModel, error) {
	if cached, ok := g.pkgs[dir]; ok {
		return cached, nil
	}
	abs := filepath.Join(g.cfg.ModuleRoot, filepath.FromSlash(dir))
	entries, err := os.ReadDir(abs)
	if err != nil {
		return nil, fmt.Errorf("tsdeclgen: read package %q: %w", dir, err)
	}
	pm := &pkgModel{dir: dir, imports: map[string]string{}, decls: map[string]*typeDecl{}}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		file, err := parser.ParseFile(g.fset, filepath.Join(abs, entry.Name()), nil, parser.ParseComments)
		if err != nil {
			return nil, fmt.Errorf("tsdeclgen: parse %s: %w", filepath.Join(dir, entry.Name()), err)
		}
		for _, spec := range file.Imports {
			path := strings.Trim(spec.Path.Value, `"`)
			qual := path
			if spec.Name != nil {
				qual = spec.Name.Name
			} else if i := strings.LastIndexByte(path, '/'); i >= 0 {
				qual = path[i+1:]
			}
			pm.imports[qual] = path
		}
		for _, decl := range file.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.TYPE {
				continue
			}
			for _, spec := range gd.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok || !ast.IsExported(ts.Name.Name) {
					continue
				}
				td := &typeDecl{name: ts.Name.Name}
				switch t := ts.Type.(type) {
				case *ast.StructType:
					td.kind = declStruct
					td.structType = t
				case *ast.InterfaceType:
					td.kind = declInterface
					for _, m := range t.Methods.List {
						if ft, ok := m.Type.(*ast.FuncType); ok {
							method := interfaceMethod{name: m.Names[0].Name}
							for _, p := range ft.Params.List {
								method.params = append(method.params, p.Type)
							}
							if ft.Results != nil {
								for _, r := range ft.Results.List {
									method.results = append(method.results, r.Type)
								}
							}
							td.ifaceMethods = append(td.ifaceMethods, method)
							continue
						}
						// Embedded interface: the embedded reference is followed
						// like a method signature reference.
						td.embeddedRefs = append(td.embeddedRefs, m.Type)
					}
				case *ast.Ident:
					if _, ok := basicTSName(t.Name); ok {
						td.kind = declBasic
					} else {
						td.kind = declAlias
					}
					td.aliasExpr = t
				case *ast.SelectorExpr:
					td.kind = declAlias
					td.aliasExpr = t
				default:
					td.kind = declOther
				}
				pm.decls[ts.Name.Name] = td
				pm.order = append(pm.order, ts.Name.Name)
			}
		}
	}
	g.pkgs[dir] = pm
	return pm, nil
}

// pkgImportPath returns the module import path for a module-relative directory.
func (g *generator) pkgImportPath(dir string) string {
	if dir == "" || dir == "." {
		return g.modPath
	}
	return g.modPath + "/" + dir
}

// referencedNames collects the exported api.<Ident> selectors referenced by the
// surface package files, in declaration-stable order. When a referenced
// declaration is an api interface, its method parameter and result types are
// followed recursively so the DTOs the interface exposes are also roots;
// interfaces, constants, functions and variables are skipped later by the
// resolver.
func (g *generator) referencedNames(surfacePkg *pkgModel, apiPkg *pkgModel, apiImportPath string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, entry := range g.pkgFiles(surfacePkg.dir) {
		file, err := parser.ParseFile(g.fset, entry, nil, parser.ParseComments)
		if err != nil {
			return nil, fmt.Errorf("tsdeclgen: parse %s: %w", entry, err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			xid, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			if surfacePkg.imports[xid.Name] != apiImportPath {
				return true
			}
			name := sel.Sel.Name
			if !ast.IsExported(name) || seen[name] {
				return true
			}
			seen[name] = true
			out = append(out, name)
			return true
		})
	}

	// Follow api interfaces referenced from the surface: each method signature
	// (and each embedded interface) may expose further api types as roots.
	queue := append([]string{}, out...)
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		td, ok := apiPkg.decls[name]
		if !ok || td.kind != declInterface {
			continue
		}
		refs, err := g.interfaceSignatureRefs(apiPkg, td, apiImportPath)
		if err != nil {
			return nil, err
		}
		for _, ref := range refs {
			if !seen[ref] {
				seen[ref] = true
				out = append(out, ref)
				queue = append(queue, ref)
			}
		}
	}
	return out, nil
}

// interfaceSignatureRefs collects the api-package type names referenced by an
// interface's method parameter/result types and embedded interfaces.
func (g *generator) interfaceSignatureRefs(pm *pkgModel, td *typeDecl, apiImportPath string) ([]string, error) {
	var refs []string
	refSet := map[string]bool{}
	add := func(name string) {
		if !refSet[name] {
			refSet[name] = true
			refs = append(refs, name)
		}
	}
	for _, m := range td.ifaceMethods {
		for _, e := range m.params {
			name, ok, err := g.extractApiRef(pm, e, apiImportPath)
			if err != nil {
				return nil, err
			}
			if ok {
				add(name)
			}
		}
		for _, e := range m.results {
			name, ok, err := g.extractApiRef(pm, e, apiImportPath)
			if err != nil {
				return nil, err
			}
			if ok {
				add(name)
			}
		}
	}
	for _, e := range td.embeddedRefs {
		name, ok, err := g.extractApiRef(pm, e, apiImportPath)
		if err != nil {
			return nil, err
		}
		if ok {
			add(name)
		}
	}
	return refs, nil
}

// extractApiRef unpacks a signature type (pointers, slices, maps, variadic
// slices) and reports the api-package type name it references. Non-api,
// stdlib, and predeclared types return ok=false; unsupported shapes are
// fail-closed.
func (g *generator) extractApiRef(pm *pkgModel, expr ast.Expr, apiImportPath string) (string, bool, error) {
	switch t := expr.(type) {
	case *ast.StarExpr:
		return g.extractApiRef(pm, t.X, apiImportPath)
	case *ast.ArrayType:
		return g.extractApiRef(pm, t.Elt, apiImportPath)
	case *ast.Ellipsis:
		return g.extractApiRef(pm, t.Elt, apiImportPath)
	case *ast.MapType:
		if _, ok, err := g.extractApiRef(pm, t.Key, apiImportPath); err != nil {
			return "", false, err
		} else if !ok {
			// Map keys are expected to be plain strings; a non-string key is
			// rejected later by the field mapping if it ever reaches one.
		}
		return g.extractApiRef(pm, t.Value, apiImportPath)
	case *ast.Ident:
		if _, ok := basicTSName(t.Name); ok {
			return "", false, nil
		}
		if t.Name == "error" {
			return "", false, nil
		}
		if _, ok := pm.decls[t.Name]; ok {
			return t.Name, true, nil
		}
		return "", false, fmt.Errorf("tsdeclgen: unrecognized interface signature type %s", t.Name)
	case *ast.SelectorExpr:
		xid, ok := t.X.(*ast.Ident)
		if !ok {
			return "", false, fmt.Errorf("tsdeclgen: unsupported interface selector %s", exprString(expr))
		}
		path := pm.imports[xid.Name]
		if path == "" || path == "context" {
			return "", false, nil
		}
		if path == apiImportPath {
			return t.Sel.Name, true, nil
		}
		return "", false, nil
	default:
		return "", false, fmt.Errorf("tsdeclgen: unsupported interface signature type %s", exprString(expr))
	}
}

// pkgFiles returns the non-test Go files of a package directory on disk.
func (g *generator) pkgFiles(dir string) []string {
	abs := filepath.Join(g.cfg.ModuleRoot, filepath.FromSlash(dir))
	entries, err := os.ReadDir(abs)
	if err != nil {
		return nil
	}
	var files []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		files = append(files, filepath.Join(abs, entry.Name()))
	}
	sort.Strings(files)
	return files
}

// collectStructs resolves the root api types and their struct dependencies,
// returning them in topological order (referenced structs first; ties follow
// api package declaration order, then name).
func (g *generator) collectStructs(apiPkg *pkgModel, roots []string) ([]*resolvedStruct, error) {
	rendered := map[string]*resolvedStruct{}
	var order []string
	var visit func(pm *pkgModel, name string, visited map[string]bool) error
	visit = func(pm *pkgModel, name string, visited map[string]bool) error {
		st, depKeys, skipped, err := g.resolveStruct(pm, name)
		if err != nil {
			return err
		}
		if skipped {
			return nil
		}
		key := st.key
		if rendered[key] != nil {
			return nil
		}
		if visited[key] {
			return fmt.Errorf("tsdeclgen: cyclic type reference at %s", key)
		}
		visited[key] = true

		for _, dep := range depKeys {
			i := strings.LastIndex(dep, "/")
			depPkg, depName := dep[:i], dep[i+1:]
			depPM, err := g.loadPkg(depPkg)
			if err != nil {
				return err
			}
			if err := visit(depPM, depName, visited); err != nil {
				return err
			}
		}
		rendered[key] = st
		order = append(order, key)
		return nil
	}

	for _, root := range roots {
		if err := visit(apiPkg, root, map[string]bool{}); err != nil {
			return nil, err
		}
	}
	structs := make([]*resolvedStruct, 0, len(order))
	for _, key := range order {
		structs = append(structs, rendered[key])
	}
	return structs, nil
}

// resolveStruct follows aliases (including aliases into foundation packages)
// until it reaches a concrete struct, then renders its fields. depKeys lists
// the struct identities the returned struct depends on. skipped reports
// that the referenced declaration is an interface, function, variable or
// constant: those are not wire DTOs and are excluded from the artifact.
func (g *generator) resolveStruct(pm *pkgModel, name string) (*resolvedStruct, []string, bool, error) {
	td, ok := pm.decls[name]
	if !ok {
		// A const, var or function referenced by the handler is not a wire DTO.
		return nil, nil, true, nil
	}
	switch td.kind {
	case declStruct:
		fields, depKeys, err := g.structFields(pm, td.structType, name)
		if err != nil {
			return nil, nil, false, err
		}
		return &resolvedStruct{key: pm.dir + "/" + name, name: name, fields: fields}, depKeys, false, nil
	case declAlias:
		aliasPM, aliasName, err := g.followAlias(pm, td.aliasExpr)
		if err != nil {
			return nil, nil, false, err
		}
		return g.resolveStruct(aliasPM, aliasName)
	default:
		return nil, nil, true, nil
	}
}

// followAlias resolves an alias RHS (ident or selector) to its owning package
// and target name.
func (g *generator) followAlias(pm *pkgModel, expr ast.Expr) (*pkgModel, string, error) {
	switch t := expr.(type) {
	case *ast.Ident:
		return pm, t.Name, nil
	case *ast.SelectorExpr:
		xid, ok := t.X.(*ast.Ident)
		if !ok {
			return nil, "", fmt.Errorf("tsdeclgen: unsupported alias selector %s", exprString(expr))
		}
		path := pm.imports[xid.Name]
		if path == "" {
			return nil, "", fmt.Errorf("tsdeclgen: qualifier %q is not imported", xid.Name)
		}
		rel, ok := g.relOfImport(path)
		if !ok {
			return nil, "", fmt.Errorf("tsdeclgen: alias imports outside the module: %s", path)
		}
		depPM, err := g.loadPkg(rel)
		if err != nil {
			return nil, "", err
		}
		return depPM, t.Sel.Name, nil
	default:
		return nil, "", fmt.Errorf("tsdeclgen: unsupported alias expression %s", exprString(expr))
	}
}

// relOfImport strips the module prefix from an import path.
func (g *generator) relOfImport(path string) (string, bool) {
	if path == g.modPath {
		return "", true
	}
	if strings.HasPrefix(path, g.modPath+"/") {
		return strings.TrimPrefix(path, g.modPath+"/"), true
	}
	return "", false
}

// promotedCandidate is one field competing for a JSON name after anonymous
// embedding promotion. depth follows Go encoding/json: outer fields are 0,
// fields promoted from the first embed are 1, and so on. tagged records whether
// the field carried an explicit json tag.
type promotedCandidate struct {
	f      resolvedField
	depth  int
	tagged bool
	owner  string
}

// structFields renders one struct's fields and collects its struct
// dependencies. Anonymous embedded structs follow Go encoding/json promotion:
// an untagged embed flattens its exported fields in place; a tagged embed is a
// nested field; a "-" embed is skipped entirely.
func (g *generator) structFields(pm *pkgModel, st *ast.StructType, owner string) ([]resolvedField, []string, error) {
	var depKeys []string
	seenDeps := map[string]bool{}
	winners := map[string]*promotedCandidate{}
	ordered := []string{}

	add := func(cand promotedCandidate) error {
		key := cand.f.tsName
		existing, ok := winners[key]
		if !ok {
			winners[key] = &cand
			ordered = append(ordered, key)
			return nil
		}
		// Shallow candidates always win; an outer (depth 0) field shadows any
		// promoted field.
		if existing.depth == 0 {
			return nil
		}
		if cand.depth == 0 {
			winners[key] = &cand
			return nil
		}
		if cand.depth < existing.depth {
			winners[key] = &cand
			return nil
		}
		if cand.depth > existing.depth {
			return nil
		}
		// Same depth: an explicit tag beats an untagged field; a tie is an
		// ambiguous conflict the generator refuses to resolve silently.
		switch {
		case cand.tagged && !existing.tagged:
			winners[key] = &cand
		case existing.tagged && !cand.tagged:
			// keep existing
		default:
			return fmt.Errorf("tsdeclgen: ambiguous json field %q in struct %s: conflict between embedded candidate from %s and embedded candidate from %s",
				key, owner, existing.owner, cand.owner)
		}
		return nil
	}

	for _, field := range st.Fields.List {
		if len(field.Names) == 0 {
			if err := g.flattenEmbedded(pm, field, 1, owner, add, &depKeys, seenDeps); err != nil {
				return nil, nil, err
			}
			continue
		}
		name := field.Names[0].Name
		if !ast.IsExported(name) {
			continue
		}
		jsonName, omitempty, skip, err := fieldJSONTag(field)
		if err != nil {
			return nil, nil, err
		}
		if skip {
			continue
		}
		mapped, depKey, pointer, err := g.mapType(pm, field.Type)
		if err != nil {
			return nil, nil, fmt.Errorf("tsdeclgen: field %s.%s: %w", pm.dir, name, err)
		}
		if depKey != "" && !seenDeps[depKey] {
			seenDeps[depKey] = true
			depKeys = append(depKeys, depKey)
		}
		if err := add(promotedCandidate{
			f:      resolvedField{tsName: jsonName, tsType: mapped, optional: omitempty, nullable: pointer && !omitempty},
			depth:  0,
			tagged: true,
			owner:  owner,
		}); err != nil {
			return nil, nil, err
		}
	}

	fields := make([]resolvedField, 0, len(ordered))
	for _, key := range ordered {
		fields = append(fields, winners[key].f)
	}
	return fields, depKeys, nil
}

// flattenEmbedded processes one anonymous embedded field: a tagged embed is
// emitted as a nested field; an untagged embed promotes its exported struct
// fields recursively at depth+1.
func (g *generator) flattenEmbedded(pm *pkgModel, field *ast.Field, depth int, owner string,
	add func(promotedCandidate) error, depKeys *[]string, seenDeps map[string]bool) error {

	emb, err := g.resolveEmbeddedType(pm, field.Type)
	if err != nil {
		return err
	}
	name, omitempty, skip, err := embeddedJSONTag(field)
	if err != nil {
		return err
	}
	if skip {
		return nil
	}
	if name != "" {
		mapped, depKey, pointer, err := g.mapType(pm, field.Type)
		if err != nil {
			return fmt.Errorf("tsdeclgen: embedded field %s.%s: %w", pm.dir, emb.name, err)
		}
		if depKey != "" && !seenDeps[depKey] {
			seenDeps[depKey] = true
			*depKeys = append(*depKeys, depKey)
		}
		return add(promotedCandidate{
			f:      resolvedField{tsName: name, tsType: mapped, optional: omitempty, nullable: pointer && !omitempty},
			depth:  depth,
			tagged: true,
			owner:  emb.name,
		})
	}

	for _, inner := range emb.st.Fields.List {
		if len(inner.Names) == 0 {
			if err := g.flattenEmbedded(emb.pm, inner, depth+1, emb.name, add, depKeys, seenDeps); err != nil {
				return err
			}
			continue
		}
		iname := inner.Names[0].Name
		if !ast.IsExported(iname) {
			continue
		}
		ijson, iomit, iskip, err := fieldJSONTag(inner)
		if err != nil {
			return err
		}
		if iskip {
			continue
		}
		mapped, depKey, pointer, err := g.mapType(emb.pm, inner.Type)
		if err != nil {
			return fmt.Errorf("tsdeclgen: embedded field %s.%s.%s: %w", emb.pm.dir, emb.name, iname, err)
		}
		if depKey != "" && !seenDeps[depKey] {
			seenDeps[depKey] = true
			*depKeys = append(*depKeys, depKey)
		}
		if err := add(promotedCandidate{
			f:      resolvedField{tsName: ijson, tsType: mapped, optional: iomit, nullable: pointer && !iomit},
			depth:  depth + 1,
			tagged: inner.Tag != nil,
			owner:  emb.name,
		}); err != nil {
			return err
		}
	}
	return nil
}

// embeddedDecl is the resolved concrete struct behind an embedded field.
type embeddedDecl struct {
	pm   *pkgModel
	name string
	st   *ast.StructType
}

// resolveEmbeddedType resolves an embedded field's expression (ident, selector,
// or pointer wrapping either) to a concrete struct, following aliases. Embeds
// of non-struct types are fail-closed.
func (g *generator) resolveEmbeddedType(pm *pkgModel, expr ast.Expr) (*embeddedDecl, error) {
	switch t := expr.(type) {
	case *ast.StarExpr:
		expr = t.X
	}
	var depPM *pkgModel
	var name string
	switch e := expr.(type) {
	case *ast.Ident:
		depPM = pm
		name = e.Name
	case *ast.SelectorExpr:
		xid, ok := e.X.(*ast.Ident)
		if !ok {
			return nil, fmt.Errorf("tsdeclgen: unsupported embedded selector %s", exprString(expr))
		}
		path := pm.imports[xid.Name]
		if path == "" {
			return nil, fmt.Errorf("tsdeclgen: qualifier %q is not imported", xid.Name)
		}
		rel, ok := g.relOfImport(path)
		if !ok {
			return nil, fmt.Errorf("tsdeclgen: embedded type imports outside the module: %s", path)
		}
		var err error
		depPM, err = g.loadPkg(rel)
		if err != nil {
			return nil, err
		}
		name = e.Sel.Name
	default:
		return nil, fmt.Errorf("tsdeclgen: unsupported embedded type %s", exprString(expr))
	}
	td, ok := depPM.decls[name]
	if !ok {
		return nil, fmt.Errorf("tsdeclgen: unrecognized embedded type %s", name)
	}
	switch td.kind {
	case declStruct:
	case declAlias:
		aliasPM, aliasName, err := g.followAlias(depPM, td.aliasExpr)
		if err != nil {
			return nil, err
		}
		depPM, name = aliasPM, aliasName
		td = depPM.decls[name]
		if td.kind != declStruct {
			return nil, fmt.Errorf("tsdeclgen: embedded type %s.%s is not a struct", depPM.dir, name)
		}
	default:
		return nil, fmt.Errorf("tsdeclgen: embedded type %s.%s is not a struct", depPM.dir, name)
	}
	return &embeddedDecl{pm: depPM, name: name, st: td.structType}, nil
}

// embeddedJSONTag parses the tag of an anonymous embedded field: a missing
// tag promotes the embedded fields; an explicit name makes a nested field;
// "-" skips the whole embed.
func embeddedJSONTag(field *ast.Field) (string, bool, bool, error) {
	if field.Tag == nil {
		return "", false, false, nil
	}
	raw, err := strconv.Unquote(field.Tag.Value)
	if err != nil {
		return "", false, false, err
	}
	jsonTag := reflect.StructTag(raw).Get("json")
	if jsonTag == "" {
		return "", false, false, nil
	}
	parts := strings.Split(jsonTag, ",")
	if parts[0] == "-" {
		return "", false, true, nil
	}
	omitempty := false
	for _, p := range parts[1:] {
		if p == "omitempty" {
			omitempty = true
		}
	}
	return parts[0], omitempty, false, nil
}

// fieldJSONTag extracts the json tag: wire name, omitempty flag, and whether
// the field must be skipped entirely. A missing json tag on an exported
// field is fail-closed: the generator does not fall back to the Go identifier.
func fieldJSONTag(field *ast.Field) (string, bool, bool, error) {
	if field.Tag == nil {
		return "", false, false, fmt.Errorf("field %s has no json tag", field.Names[0].Name)
	}
	raw, err := strconv.Unquote(field.Tag.Value)
	if err != nil {
		return "", false, false, fmt.Errorf("field %s tag is malformed: %w", field.Names[0].Name, err)
	}
	tag := reflect.StructTag(raw)
	jsonTag := tag.Get("json")
	if jsonTag == "" {
		return "", false, false, fmt.Errorf("field %s has no explicit json tag", field.Names[0].Name)
	}
	parts := strings.Split(jsonTag, ",")
	name := parts[0]
	if name == "-" {
		return "", false, true, nil
	}
	omitempty := false
	for _, opt := range parts[1:] {
		if opt == "omitempty" {
			omitempty = true
		}
	}
	return name, omitempty, false, nil
}

// mapType maps a Go field expression to its TS wire type. A named struct field
// reports its dependency key so topological ordering can place it first.
func (g *generator) mapType(pm *pkgModel, expr ast.Expr) (string, string, bool, error) {
	switch t := expr.(type) {
	case *ast.StarExpr:
		mapped, depKey, _, err := g.mapType(pm, t.X)
		if err != nil {
			return "", "", false, err
		}
		return mapped, depKey, true, nil
	case *ast.ArrayType:
		mapped, depKey, _, err := g.mapType(pm, t.Elt)
		if err != nil {
			return "", "", false, err
		}
		return mapped + "[]", depKey, false, nil
	case *ast.MapType:
		key, _, _, err := g.mapType(pm, t.Key)
		if err != nil {
			return "", "", false, err
		}
		if key != "string" {
			return "", "", false, fmt.Errorf("map key %s is not a string", exprString(t.Key))
		}
		value, depKey, _, err := g.mapType(pm, t.Value)
		if err != nil {
			return "", "", false, err
		}
		return "Record<string, " + value + ">", depKey, false, nil
	case *ast.Ident:
		return g.mapIdent(pm, t)
	case *ast.SelectorExpr:
		return g.mapSelector(pm, t)
	default:
		return "", "", false, fmt.Errorf("unsupported type expression %s", exprString(expr))
	}
}

// basicTSName maps a basic Go type identifier to its TS scalar type.
func basicTSName(name string) (string, bool) {
	switch name {
	case "string":
		return "string", true
	case "bool":
		return "boolean", true
	case "int", "int8", "int16", "int32", "int64",
		"uint", "uint8", "uint16", "uint32", "uint64",
		"float32", "float64":
		return "number", true
	}
	return "", false
}

// basicUnderlyingName returns the basic type name behind a declBasic alias
// expression (an ast.Ident).
func basicUnderlyingName(expr ast.Expr) (string, bool) {
	if id, ok := expr.(*ast.Ident); ok {
		_, ok := basicTSName(id.Name)
		return id.Name, ok
	}
	return "", false
}

// mapIdent maps a bare identifier: basic Go types first, then a named type in
// the same package.
func (g *generator) mapIdent(pm *pkgModel, id *ast.Ident) (string, string, bool, error) {
	if ts, ok := basicTSName(id.Name); ok {
		return ts, "", false, nil
	}
	td, ok := pm.decls[id.Name]
	if !ok {
		return "", "", false, fmt.Errorf("unrecognized type %s", id.Name)
	}
	switch td.kind {
	case declStruct:
		return id.Name, pm.dir + "/" + id.Name, false, nil
	case declAlias:
		aliasPM, aliasName, err := g.followAlias(pm, td.aliasExpr)
		if err != nil {
			return "", "", false, err
		}
		// The rendered interface keeps the alias's own name; the dependency
		// points at the concrete struct behind it.
		mapped, depKey, _, err := g.mapNamed(aliasPM, aliasName)
		return mapped, depKey, false, err
	case declBasic:
		bn, _ := basicUnderlyingName(td.aliasExpr)
		ts, ok := basicTSName(bn)
		if !ok {
			return "", "", false, fmt.Errorf("type %s has unsupported basic underlying %s", id.Name, bn)
		}
		return ts, "", false, nil
	default:
		return "", "", false, fmt.Errorf("type %s is not a wire DTO struct", id.Name)
	}
}

// mapSelector maps a qualified selector: stdlib well-known shapes first, then
// a named type in the imported package.
func (g *generator) mapSelector(pm *pkgModel, sel *ast.SelectorExpr) (string, string, bool, error) {
	xid, ok := sel.X.(*ast.Ident)
	if !ok {
		return "", "", false, fmt.Errorf("unsupported selector %s", exprString(sel))
	}
	switch pm.imports[xid.Name] {
	case "time":
		if sel.Sel.Name == "Time" {
			return "string", "", false, nil
		}
	case "encoding/json":
		if sel.Sel.Name == "RawMessage" {
			return "unknown", "", false, nil
		}
	}
	path := pm.imports[xid.Name]
	if path == "" {
		return "", "", false, fmt.Errorf("qualifier %q is not imported", xid.Name)
	}
	rel, ok := g.relOfImport(path)
	if !ok {
		return "", "", false, fmt.Errorf("import %s is outside the module", path)
	}
	depPM, err := g.loadPkg(rel)
	if err != nil {
		return "", "", false, err
	}
	mapped, depKey, _, err := g.mapNamed(depPM, sel.Sel.Name)
	return mapped, depKey, false, err
}

// mapNamed resolves a named type to its rendered TS name and dependency key.
func (g *generator) mapNamed(pm *pkgModel, name string) (string, string, bool, error) {
	td, ok := pm.decls[name]
	if !ok {
		return "", "", false, fmt.Errorf("unrecognized type %s.%s", pm.dir, name)
	}
	switch td.kind {
	case declStruct:
		return name, pm.dir + "/" + name, false, nil
	case declAlias:
		aliasPM, aliasName, err := g.followAlias(pm, td.aliasExpr)
		if err != nil {
			return "", "", false, err
		}
		return g.mapNamed(aliasPM, aliasName)
	case declBasic:
		bn, _ := basicUnderlyingName(td.aliasExpr)
		ts, ok := basicTSName(bn)
		if !ok {
			return "", "", false, fmt.Errorf("type %s.%s has unsupported basic underlying %s", pm.dir, name, bn)
		}
		return ts, "", false, nil
	default:
		return "", "", false, fmt.Errorf("type %s.%s is not a wire DTO struct", pm.dir, name)
	}
}

// exprString renders an expression for error messages only.
func exprString(expr ast.Expr) string {
	if expr == nil {
		return "<nil>"
	}
	var buf bytes.Buffer
	if err := format.Node(&buf, token.NewFileSet(), expr); err != nil {
		return "<expr>"
	}
	return buf.String()
}

// renderArtifact serializes the collected interfaces in byte-stable style:
// 2-space indent, no semicolons, single quotes are not needed for types,
// one trailing newline, no timestamp or environment information.
func renderArtifact(structs []*resolvedStruct) []byte {
	var buf strings.Builder
	buf.WriteString("// Code generated by tsdeclgen; DO NOT EDIT.\n")
	for i, st := range structs {
		if i > 0 {
			buf.WriteString("\n")
		}
		fmt.Fprintf(&buf, "export interface %s {\n", st.name)
		for _, f := range st.fields {
			sep := ": "
			if f.optional {
				sep = "?: "
			}
			tsType := f.tsType
			if f.nullable {
				tsType = tsType + " | null"
			}
			fmt.Fprintf(&buf, "  %s%s%s\n", f.tsName, sep, tsType)
		}
		buf.WriteString("}\n")
	}
	return []byte(buf.String())
}

// DiffSummary locates the first differing line between two artifacts, for a
// stale-check failure message.
func DiffSummary(got, want []byte) string {
	line := 1
	for i := 0; i < len(got) && i < len(want); i++ {
		if got[i] == want[i] {
			if got[i] == '\n' {
				line++
			}
			continue
		}
		return "第 " + strconv.Itoa(line) + " 行起不一致"
	}
	if len(got) == len(want) {
		return "第 " + strconv.Itoa(line) + " 行起不一致（长度相同）"
	}
	if len(got) < len(want) {
		return "生成物缺内容（第 " + strconv.Itoa(line) + " 行后）"
	}
	return "生成物多内容（第 " + strconv.Itoa(line) + " 行后）"
}
