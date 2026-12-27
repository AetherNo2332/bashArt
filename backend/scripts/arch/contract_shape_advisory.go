package main

import (
	"fmt"
	"go/ast"
	"go/types"
	"sort"
	"strings"
)

// Contract-shape guards (adapter/contract alignment audit 2026-12-25; X13
// ruling 2026-12-27).
//
// Two channels share one scan over capability/modules api/ packages (production
// files only; deps.go, contracttest and type-alias declarations are out):
//
//  1. HARD rule: an exported wire DTO — an exported struct carrying at least one
//     explicit json tag on an exported field — must not redeclare the same
//     field shape (exported field name + type set, >= minDuplicateShapeFields
//     fields) in a second capability/modules api/ package. One owning api/
//     declaration plus `type X = ownerapi.X` alias is the only accepted shape
//     (X13 ①). Alias declarations are skipped, so the alias itself never hits.
//  2. OBSERVE advisory "contract-shape-advisory" (never a Finding, never changes
//     the exit code) classifies every exported api/ struct as wire or seam:
//     - wire DTO (>=1 explicit json tag): fields still missing an explicit json
//       tag are reported (wire casing would silently follow the Go name);
//     - seam candidate (zero json tags): silent when the doc comment carries the
//       marker `// seam: <owner> / <reason>`; otherwise reported as an
//       "unannotated seam candidate" (未标注 seam 候选);
//     - raw JSON text fields (*JSON string) and big.Int money fields in api/
//       DTOs stay reported as before;
//     - the same type NAME (struct or interface) declared with DIFFERENT shapes
//       in two or more api/ packages is reported as an observe-only triage list
//       (X13 four-way classification pending; never a hard finding this round).

// ruleContractShapeAdvisory is the observe-channel id for the contract-shape scan.
const ruleContractShapeAdvisory = "contract-shape-advisory"

// ruleDuplicateWireShape is the hard rule id for cross-package duplicate wire
// DTOs (registered in rule.go rules()).
const ruleDuplicateWireShape = "G5-DUP-SHAPE"

// minDuplicateShapeFields keeps coincidental tiny structs (ID-only pairs) out
// of the duplicate-shape report; an advisory false positive still costs review.
const minDuplicateShapeFields = 5

// runContractShapeAdvisory emits the non-failing observe notes for the scan.
func runContractShapeAdvisory(p *Project, scope string) {
	for _, note := range contractShapeNotes(p, scope) {
		observe("%s: %s", ruleContractShapeAdvisory, note)
	}
}

// apiShapeDecl is one exported non-alias type declaration (struct or
// interface) in a capability or modules api/ package.
type apiShapeDecl struct {
	pkg        string // module-relative package dir
	file       string // module-relative file path
	name       string
	kind       string // "struct" or "interface"
	line       int
	where      string
	fields     int      // exported struct fields, or interface methods (incl. embedded)
	tagged     int      // exported fields carrying an explicit json tag
	untagged   []string // labels (Type.Field) of exported fields without a json tag
	jsonText   []string // labels of string/*string fields whose Go name contains JSON
	bigInt     []string // labels of math/big.Int fields
	seamMarked bool     // doc comment carries `// seam: <owner> / <reason>`
	shapeKey   string   // sorted shape of the exported fields / interface methods
}

func (d apiShapeDecl) wire() bool { return d.kind == "struct" && d.tagged > 0 }

func (d apiShapeDecl) shapeLabel() string {
	if d.kind == "interface" {
		return itoa(d.fields) + " methods"
	}
	return itoa(d.fields) + " fields"
}

// apiShapeDecls scans exported non-alias type declarations in capability and
// modules api/ packages. Production files only; deps.go and contracttest are out.
func apiShapeDecls(p *Project) []apiShapeDecl {
	var out []apiShapeDecl
	for _, pkg := range p.Packages {
		cls := ClassOf(pkg.Rel)
		if cls != ClassCapability && cls != ClassModules {
			continue
		}
		if !InAPI(pkg.Rel) || strings.Contains(pkg.Rel, "/contracttest") {
			continue
		}
		for _, sf := range pkg.Files { // production files only
			if sf.Name == "deps.go" {
				continue
			}
			alias := aliasPath(sf)
			for _, d := range sf.AST.Decls {
				gd, ok := d.(*ast.GenDecl)
				if !ok {
					continue
				}
				for _, spec := range gd.Specs {
					ts, ok := spec.(*ast.TypeSpec)
					if !ok || !isExported(ts.Name.Name) || ts.Assign.IsValid() {
						continue
					}
					switch typ := ts.Type.(type) {
					case *ast.StructType:
						if decl, ok := structShapeDecl(pkg.Rel, sf, gd, ts, typ, alias); ok {
							out = append(out, decl)
						}
					case *ast.InterfaceType:
						if decl, ok := interfaceShapeDecl(pkg.Rel, sf, gd, ts, typ); ok {
							out = append(out, decl)
						}
					}
				}
			}
		}
	}
	return out
}

func structShapeDecl(pkgRel string, sf *SourceFile, gd *ast.GenDecl, ts *ast.TypeSpec, st *ast.StructType, alias map[string]string) (apiShapeDecl, bool) {
	decl := apiShapeDecl{
		pkg:        pkgRel,
		file:       sf.Rel,
		name:       ts.Name.Name,
		kind:       "struct",
		line:       lineOf(sf, ts),
		seamMarked: hasSeamMarker(gd.Doc, ts.Doc, ts.Comment),
	}
	decl.where = sf.Rel + ":" + itoa(decl.line)
	var shape []string
	for _, f := range st.Fields.List {
		if len(f.Names) == 0 {
			continue // embedded field, not a wire field by itself
		}
		typeStr := types.ExprString(f.Type)
		tagged := f.Tag != nil && strings.Contains(f.Tag.Value, `json:"`)
		for _, n := range f.Names {
			if !isExported(n.Name) {
				continue
			}
			decl.fields++
			label := ts.Name.Name + "." + n.Name
			if tagged {
				decl.tagged++
			} else {
				decl.untagged = append(decl.untagged, label)
			}
			if (typeStr == "string" || typeStr == "*string") && strings.Contains(strings.ToUpper(n.Name), "JSON") {
				decl.jsonText = append(decl.jsonText, label)
			}
			if isBigIntExpr(f.Type, alias) {
				decl.bigInt = append(decl.bigInt, label)
			}
			shape = append(shape, n.Name+":"+typeStr)
		}
	}
	if decl.fields == 0 {
		return decl, false // empty structs carry no shape to compare
	}
	sort.Strings(shape)
	decl.shapeKey = strings.Join(shape, ",")
	return decl, true
}

func interfaceShapeDecl(pkgRel string, sf *SourceFile, gd *ast.GenDecl, ts *ast.TypeSpec, it *ast.InterfaceType) (apiShapeDecl, bool) {
	decl := apiShapeDecl{
		pkg:        pkgRel,
		file:       sf.Rel,
		name:       ts.Name.Name,
		kind:       "interface",
		line:       lineOf(sf, ts),
		seamMarked: hasSeamMarker(gd.Doc, ts.Doc, ts.Comment),
	}
	decl.where = sf.Rel + ":" + itoa(decl.line)
	var shape []string
	for _, m := range it.Methods.List {
		typeStr := types.ExprString(m.Type)
		if len(m.Names) == 0 {
			decl.fields++ // embedded interface counts as one member
			shape = append(shape, "embed:"+typeStr)
			continue
		}
		for _, n := range m.Names {
			decl.fields++
			shape = append(shape, n.Name+":"+typeStr)
		}
	}
	if decl.fields == 0 {
		return decl, false // empty interface (any) carries no shape
	}
	sort.Strings(shape)
	decl.shapeKey = strings.Join(shape, ",")
	return decl, true
}

// hasSeamMarker reports whether a struct's doc comment carries the X13 seam
// annotation `// seam: <owner> / <reason>` on its own comment line.
func hasSeamMarker(groups ...*ast.CommentGroup) bool {
	for _, cg := range groups {
		if cg == nil {
			continue
		}
		for _, c := range cg.List {
			text := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(c.Text), "//"))
			if !strings.HasPrefix(text, "seam:") {
				continue
			}
			if strings.TrimSpace(strings.TrimPrefix(text, "seam:")) != "" {
				return true
			}
		}
	}
	return false
}

// g5DuplicateWireShape is the hard rule behind X13 ①: a wire DTO shape
// (>= minDuplicateShapeFields exported fields, at least one explicit json tag)
// may be declared in exactly one capability/modules api/ package; any second
// package redeclaring the same shape is a Finding on every participating
// declaration.
func g5DuplicateWireShape(p *Project) []Finding {
	decls := apiShapeDecls(p)
	groups := map[string][]apiShapeDecl{}
	for _, d := range decls {
		if !d.wire() || d.fields < minDuplicateShapeFields {
			continue
		}
		groups[d.shapeKey] = append(groups[d.shapeKey], d)
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var out []Finding
	for _, k := range keys {
		group := groups[k]
		pkgs := map[string]bool{}
		for _, d := range group {
			pkgs[d.pkg] = true
		}
		if len(pkgs) < 2 {
			continue // identical shape within one api package is not a cross-package mirror
		}
		sort.SliceStable(group, func(i, j int) bool {
			if group[i].pkg != group[j].pkg {
				return group[i].pkg < group[j].pkg
			}
			if group[i].name != group[j].name {
				return group[i].name < group[j].name
			}
			return group[i].line < group[j].line
		})
		sites := make([]string, 0, len(group))
		for _, d := range group {
			sites = append(sites, d.pkg+"."+d.name+" ("+d.where+")")
		}
		for _, d := range group {
			out = append(out, Finding{
				Rule: ruleDuplicateWireShape,
				Path: d.file,
				Line: d.line,
				Detail: fmt.Sprintf(
					"duplicate wire DTO shape (%d exported fields) declared as %s: keep one owning api/ declaration and alias it (type X = ownerapi.X); do not redeclare the same wire fields in a second api package (X13)",
					d.fields, strings.Join(sites, ", ")),
			})
		}
	}
	return out
}

// contractShapeNotes returns the advisory notes (pure, so tests can assert on
// them without stdout redirection).
func contractShapeNotes(p *Project, scope string) []string {
	prefix := strings.Trim(scope, "/")
	inScope := func(rel string) bool {
		return prefix == "" || strings.HasPrefix(rel, prefix)
	}

	type fileScan struct {
		wireUntagged int
		wireTotal    int
		wireSamples  []string
		seamCand     []string
		jsonSamples  []string
		bigSamples   []string
	}
	scans := map[string]*fileScan{}
	var order []string
	var scoped []apiShapeDecl
	for _, d := range apiShapeDecls(p) {
		if !inScope(d.file) {
			continue
		}
		scoped = append(scoped, d)
		if d.kind != "struct" {
			continue // interfaces only take part in the same-name observation
		}
		fs := scans[d.file]
		if fs == nil {
			fs = &fileScan{}
			scans[d.file] = fs
			order = append(order, d.file)
		}
		if d.wire() {
			fs.wireTotal += d.fields
			fs.wireUntagged += len(d.untagged)
			for _, s := range d.untagged {
				if len(fs.wireSamples) < 3 {
					fs.wireSamples = append(fs.wireSamples, s)
				}
			}
		} else if !d.seamMarked {
			// Zero json tags and no `// seam: <owner> / <reason>` marker.
			fs.seamCand = append(fs.seamCand, fmt.Sprintf("%s (%d fields, %s)", d.name, d.fields, itoa(d.line)))
		}
		for _, s := range d.jsonText {
			if len(fs.jsonSamples) < 3 {
				fs.jsonSamples = append(fs.jsonSamples, s)
			}
		}
		for _, s := range d.bigInt {
			if len(fs.bigSamples) < 3 {
				fs.bigSamples = append(fs.bigSamples, s)
			}
		}
	}

	var notes []string
	for _, file := range order {
		fs := scans[file]
		if fs.wireUntagged > 0 {
			notes = append(notes, fmt.Sprintf(
				"%s: %d/%d exported wire DTO fields lack an explicit json tag (wire casing follows the Go name; e.g. %s): declare snake_case json tags so the wire shape is part of the contract",
				file, fs.wireUntagged, fs.wireTotal, strings.Join(fs.wireSamples, ", ")))
		}
		if len(fs.seamCand) > 0 {
			names := fs.seamCand
			if len(names) > 6 {
				names = append(append([]string{}, names[:6]...), fmt.Sprintf("… (+%d more)", len(fs.seamCand)-6))
			}
			notes = append(notes, fmt.Sprintf(
				"%s: 未标注 seam 候选 (unannotated seam candidate) %d struct(s): %s — add `// seam: <owner> / <reason>` when this is a deliberate seam type, or explicit snake_case json tags when it is a wire DTO (X13)",
				file, len(fs.seamCand), strings.Join(names, ", ")))
		}
		if len(fs.jsonSamples) > 0 {
			notes = append(notes, fmt.Sprintf(
				"%s: raw JSON text field(s) %s in api DTO: parse/serialize at the domain boundary and expose a typed value",
				file, strings.Join(fs.jsonSamples, ", ")))
		}
		if len(fs.bigSamples) > 0 {
			notes = append(notes, fmt.Sprintf(
				"%s: big.Int field(s) %s in api DTO: storage is BIGINT and wire is a JSON number; review money type alignment",
				file, strings.Join(fs.bigSamples, ", ")))
		}
	}
	notes = append(notes, sameNameDifferentShapeNotes(scoped)...)
	return notes
}

// sameNameDifferentShapeNotes reports exported api/ types (structs and
// interfaces) that share a NAME across two or more capability/modules api/
// packages with DIFFERENT shapes. Observe-only: X13 four-way triage is pending
// for these names.
func sameNameDifferentShapeNotes(decls []apiShapeDecl) []string {
	byName := map[string][]apiShapeDecl{}
	for _, d := range decls {
		byName[d.name] = append(byName[d.name], d)
	}
	names := make([]string, 0, len(byName))
	for n := range byName {
		names = append(names, n)
	}
	sort.Strings(names)

	var notes []string
	for _, name := range names {
		group := byName[name]
		pkgs := map[string]bool{}
		shapes := map[string]bool{}
		for _, d := range group {
			pkgs[d.pkg] = true
			shapes[d.kind+"/"+d.shapeKey] = true
		}
		if len(pkgs) < 2 || len(shapes) < 2 {
			continue
		}
		sites := make([]string, 0, len(group))
		for _, d := range group {
			sites = append(sites, fmt.Sprintf("%s.%s (%s %s, %s)", d.pkg, name, d.kind, d.shapeLabel(), d.where))
		}
		sort.Strings(sites)
		notes = append(notes, fmt.Sprintf(
			"same-name api type %q declared with different shapes: %s — X13 triage pending (same fact -> one owner + alias; pure value -> foundation; seam -> distinct name; read subset -> narrow at boundary); observe only, not a hard finding",
			name, strings.Join(sites, "; ")))
	}
	return notes
}

// isBigIntExpr reports whether expr names math/big.Int through the file's
// import alias (pointer or value).
func isBigIntExpr(expr ast.Expr, alias map[string]string) bool {
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Int" {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	return alias[id.Name] == "math/big"
}