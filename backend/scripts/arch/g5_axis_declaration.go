package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"io/fs"
	"path"
	"regexp"
	"sort"
	"strings"
)

// Axis declaration OBSERVE channel (2026-12-23).
//
// The axis ownership of a carrying unit has exactly ONE registration place:
// the file head of the unit itself. One machine-readable line says which axis
// the unit owns and which real symbol anchors it:
//
//	// axis: <axis id> | root: <anchor symbol>
//
// The shape of the declaration differs per class of unit, because the unit
// differs:
//   - a capability invariant subpackage is ONE axis, so the declaration sits
//     in the subpackage facade <sub>.go and the other files of that subpackage
//     are the implementation of the same axis and declare nothing;
//   - a modules domain file is ONE axis, so every production file of the
//     domain declares its own line.
//
// This channel only reports the MIGRATION SURFACE of that convention:
//
//	G5-OBS-AXIS-UNDECLARED      the unit carries no declaration line
//	G5-OBS-AXIS-SPREAD          one axis id is declared by two different units
//	G5-OBS-AXIS-ROOT-MISSING    the declared anchor symbol does not exist
//	G5-OBS-AXIS-ROOT-DUP        one anchor symbol is declared by two axes
//	G5-OBS-AXIS-MULTI-DECL      one file carries more than one declaration line
//	G5-OBS-AXIS-API-UNDECLARED  a NEW api/ contract file carries no declaration
//
// Two hard limits apply to this channel:
//   - it never produces a Finding and never changes the exit code;
//   - it never judges by a number of lines, files, symbols, exports,
//     interfaces or methods. Every criterion is a property (the declaration
//     exists, the declaration is unique, the anchor really exists, the anchor
//     has exactly one owner) and every note names the next move.
//
// The api/ contract face is frozen for stock files and checked for new files
// (ruling of 2026-12-23, docs/design/gen2/api-contract-axis-split-2026-12-23.md
// §0): stock api/ files are listed in scripts/arch/api-axis-legacy.txt and are
// never asked for a declaration, while a NEW api/ file (not in that ledger)
// that carries no declaration line is reported as G5-OBS-AXIS-API-UNDECLARED
// (observe only). Declarations that ARE already there get checked either way.

// Two readings of the declaration are fixed here:
//   - "// axis: none" is a REAL declaration ("this unit carries no business
//     axis"), not a missing declaration. It counts as declared and it takes
//     part in neither the spread nor the duplicated anchor.
//   - the anchor symbol is judged inside the package of the unit. Two
//     packages that both declare a type called "T" declare two different
//     symbols, so the same name in two packages is never a conflict. The
//     anchor of a unit is a symbol the reader sees on its own facade, so
//     the scope is the files of that package and never internal/**.

// axisNone is the axis id of a unit that carries no business axis at all
// (a pure aggregate or a forwarding facade). It is a real declaration, so
// it never counts as an undeclared unit and never spreads.
const axisNone = "none"

// apiAxisLegacyFile is the stock api/ freeze ledger: one module-relative path
// per line, "#" starts a comment. A file listed here may carry no declaration
// line without a note (stock freeze); a new api/ file is not listed and must
// declare its axis. This is an observe-channel freeze ledger, NOT a baseline
// for hard rules (hard rules keep zero baseline).
const apiAxisLegacyFile = "scripts/arch/api-axis-legacy.txt"

// apiAxisLegacySet reads the stock api/ freeze ledger from the module tree.
// A missing ledger simply means "no stock file is frozen": every undeclared
// api/ file is reported (the channel only observes).
func apiAxisLegacySet(p *Project) map[string]bool {
	out := map[string]bool{}
	body, err := fs.ReadFile(p.FS, path.Join(p.Root, apiAxisLegacyFile))
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out[line] = true
	}
	return out
}

// axisDeclPattern matches the one declaration line format:
//
//	// axis: <axis id> | root: <anchor symbol>
//
// and the bare form of a unit that carries no business axis at all:
//
//	// axis: none
//
// The bare form is a REAL declaration, not a missing one.
var axisDeclPattern = regexp.MustCompile(`^axis:\s*([^\s|]+)(?:\s*\|\s*root:\s*([^\s|]+))?$`)

// axisIDPattern is the shape of an axis id: kebab-case, domain qualified.
var axisIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

// anchorPattern is the shape of an anchor symbol: a Go identifier.
var anchorPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// axisDeclaration is one "// axis:" line of a file.
type axisDeclaration struct {
	axisID string
	root   string
	line   int
	inHead bool   // the line sits before the package clause
	ok     bool   // the line matches the declaration format
	reason string // why the line does not count as a declaration
}

// axisUnit is one carrying unit that registers the axis it owns.
//
// The unit is the registration slot: a capability invariant subpackage
// (declared by its facade) or a modules production file (declared by
// itself). The api/ contract files are units too: a stock file (in the
// freeze ledger) is only checked when it already carries a declaration, and
// a new api/ file (not in the ledger) is reported when it declares none.
type axisUnit struct {
	kind        string // "capability-subpackage" | "modules-file" | "api-file"
	key         string // stable identity of the unit
	declFile    *SourceFile
	scope       []*SourceFile // the files the anchor symbol is searched in
	mustDeclare bool
}

// declaredAxis is one unit together with its accepted declaration.
type declaredAxis struct {
	unit axisUnit
	decl axisDeclaration
}

// runAxisDeclarationAdvisory emits the non-failing axis declaration notes.
func runAxisDeclarationAdvisory(p *Project, scope string) {
	for _, note := range axisDeclarationObserveNotes(p, scope) {
		observe("%s", note)
	}
}

// axisDeclarationObserveNotes returns the observe notes (pure, so tests can
// assert on them without stdout redirection).
func axisDeclarationObserveNotes(p *Project, scope string) []string {
	prefix := strings.Trim(scope, "/")
	var notes []observeNote

	units := axisUnits(p)
	legacy := apiAxisLegacySet(p)
	var declared []declaredAxis

	for _, u := range units {
		decls := axisDeclarations(u.declFile)
		switch {
		case len(decls) > 1:
			notes = append(notes, axisMultiDeclNote(u, decls))
			continue
		case len(decls) == 0:
			switch {
			case u.mustDeclare:
				notes = append(notes, axisUndeclaredNote(u, ""))
			case u.kind == "api-file" && !legacy[u.key]:
				notes = append(notes, axisAPIUndeclaredNote(u))
			}
			continue
		}
		d := decls[0]
		if !d.ok || !d.inHead {
			// A declaration line that is there but cannot be read is never
			// silent: it is reported even on the api/ contract face, where a
			// MISSING declaration is still an open debt carried by the split
			// list.
			reason := d.reason
			if reason == "" {
				reason = "the declaration line does not sit in the file head"
			}
			notes = append(notes, axisUndeclaredNote(u, reason))
			continue
		}
		declared = append(declared, declaredAxis{unit: u, decl: d})
	}

	notes = append(notes, axisRootMissingNotes(declared)...)
	notes = append(notes, axisSpreadNotes(declared)...)
	notes = append(notes, axisRootDupNotes(declared)...)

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

// axisUnits collects the carrying units of the module.
func axisUnits(p *Project) []axisUnit {
	var out []axisUnit
	for _, pkg := range p.Packages {
		switch ClassOf(pkg.Rel) {
		case ClassCapability:
			out = append(out, capabilityAxisUnits(pkg)...)
		case ClassModules:
			out = append(out, modulesAxisUnits(pkg)...)
		}
	}
	return out
}

// capabilityAxisUnits collects the units of a capability package: the
// invariant subpackage (declared by its facade) and the api/ contract files
// (stock files are checked only when they already declare an axis; a new api
// file must declare one).
func capabilityAxisUnits(pkg *Package) []axisUnit {
	var out []axisUnit
	if Entry(pkg.Rel) == "api" {
		if isAPIContractTest(pkg.Rel) {
			return nil
		}
		for _, sf := range pkg.Files {
			if isGeneratedSource(sf) {
				continue
			}
			out = append(out, axisUnit{
				kind:     "api-file",
				key:      sf.Rel,
				declFile: sf,
				scope:    []*SourceFile{sf},
			})
		}
		return out
	}
	if !capabilityInvariantSub(pkg.Rel) {
		return nil
	}
	sub := Entry(pkg.Rel)
	facade := findFile(pkg.Files, pkg.Rel+"/"+sub+".go")
	if facade == nil || isGeneratedSource(facade) {
		return nil
	}
	if packageHasGeneratedSource(pkg) {
		// The facade fronts generated declarations, so it owns no hand-written
		// axis and is not asked for a declaration.
		return nil
	}
	out = append(out, axisUnit{
		kind:        "capability-subpackage",
		key:         pkg.Rel,
		declFile:    facade,
		scope:       pkg.Files,
		mustDeclare: true,
	})
	return out
}

// modulesAxisUnits collects the units of a modules package: every production
// file of the domain except the adapter layers (api/, store/, surface/,
// internal/) and the domain root facade.go / module.go, plus the api/
// contract files (stock files are checked only when they already declare an
// axis; a new api file must declare one).
func modulesAxisUnits(pkg *Package) []axisUnit {
	var out []axisUnit
	if Entry(pkg.Rel) == "api" {
		if isAPIContractTest(pkg.Rel) {
			return nil
		}
		for _, sf := range pkg.Files {
			if isGeneratedSource(sf) {
				continue
			}
			out = append(out, axisUnit{
				kind:     "api-file",
				key:      sf.Rel,
				declFile: sf,
				scope:    []*SourceFile{sf},
			})
		}
		return out
	}
	for _, sf := range pkg.Files {
		if isGeneratedSource(sf) {
			continue
		}
		if !modulesFileDeclaresAxis(sf.Rel) {
			continue
		}
		out = append(out, axisUnit{
			kind:        "modules-file",
			key:         sf.Rel,
			declFile:    sf,
			scope:       []*SourceFile{sf},
			mustDeclare: true,
		})
	}
	return out
}

// capabilityInvariantSub reports whether rel is a capability invariant
// subpackage (capability/<pkg>/<sub>) and not one of the excluded layers.
func capabilityInvariantSub(rel string) bool {
	if !InvariantSub(rel) {
		return false
	}
	switch Entry(rel) {
	case "internal":
		return false
	}
	return true
}

// modulesFileDeclaresAxis reports whether a modules file is a carrying unit:
// a production file of the domain that is not in an adapter layer and not
// the domain root facade.go / module.go.
func modulesFileDeclaresAxis(rel string) bool {
	rest := strings.TrimPrefix(rel, "modules/")
	if i := strings.IndexByte(rest, '/'); i >= 0 {
		rest = rest[i+1:]
	} else {
		rest = ""
	}
	if rest == "" {
		return false
	}
	segs := strings.Split(rest, "/")
	if len(segs) == 1 {
		// Domain root file: only the pure aggregate facade and the
		// constructor module are excluded.
		return segs[0] != "facade.go" && segs[0] != "module.go"
	}
	switch segs[0] {
	case "api", "store", "surface":
		return false
	}
	for _, s := range segs {
		if s == "internal" {
			return false
		}
	}
	return true
}

// isAPIContractTest reports whether rel is the api/contracttest/ directory,
// which holds contract test runners and never a declaration.
func isAPIContractTest(rel string) bool {
	return strings.Contains(rel, "/api/contracttest")
}

// packageHasGeneratedSource reports whether the package holds a generated
// artifact.
func packageHasGeneratedSource(pkg *Package) bool {
	for _, sf := range pkg.Files {
		if isGeneratedSource(sf) {
			return true
		}
	}
	return false
}

// axisDeclarations returns the "// axis:" lines of a file, in source order.
func axisDeclarations(sf *SourceFile) []axisDeclaration {
	var out []axisDeclaration
	for _, cg := range sf.AST.Comments {
		for _, c := range cg.List {
			text := strings.TrimSpace(c.Text)
			if !strings.HasPrefix(text, "//") {
				continue
			}
			body := strings.TrimSpace(strings.TrimPrefix(text, "//"))
			if !strings.HasPrefix(body, "axis:") {
				continue
			}
			d := axisDeclaration{
				line:   sf.Fset.Position(c.Pos()).Line,
				inHead: cg.Pos() < sf.AST.Package,
			}
			m := axisDeclPattern.FindStringSubmatch(body)
			switch {
			case m == nil:
				d.reason = "the declaration line does not match \"// axis: <axis id> | root: <anchor symbol>\" nor the bare \"// axis: none\""
			case !axisIDPattern.MatchString(m[1]):
				d.reason = fmt.Sprintf("the axis id %q is not kebab-case and domain qualified", m[1])
			case m[2] != "" && m[2] != axisNone && !anchorPattern.MatchString(m[2]):
				d.reason = fmt.Sprintf("the anchor symbol %q is not a Go identifier", m[2])
			default:
				d.axisID = m[1]
				d.root = m[2]
				if d.axisID == axisNone {
					// "axis: none" is a real declaration: the unit carries
					// no business axis, so it owns no anchor either.
					d.root = ""
				}
				d.ok = true
			}
			out = append(out, d)
		}
	}
	return out
}

// declaredTypeAndConstNames returns the type and const names a file declares.
func declaredTypeAndConstNames(sf *SourceFile) map[string]bool {
	out := map[string]bool{}
	for _, d := range sf.AST.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok {
			continue
		}
		switch gd.Tok {
		case token.TYPE:
			for _, spec := range gd.Specs {
				if ts, ok := spec.(*ast.TypeSpec); ok {
					out[ts.Name.Name] = true
				}
			}
		case token.CONST:
			for _, spec := range gd.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for _, name := range vs.Names {
					out[name.Name] = true
				}
			}
		}
	}
	return out
}

// anchorExists reports whether the anchor symbol really exists in the unit.
func anchorExists(u axisUnit, name string) bool {
	for _, sf := range u.scope {
		if declaredTypeAndConstNames(sf)[name] {
			return true
		}
	}
	return false
}

// suggestedAxisID spells out the axis id a unit is expected to declare.
func suggestedAxisID(u axisUnit) string {
	switch u.kind {
	case "capability-subpackage":
		domain := path.Base(DomainRoot(u.key))
		return domain + "." + Entry(u.key)
	case "modules-file":
		rest := strings.TrimPrefix(u.key, "modules/")
		mod := rest
		rest = ""
		if i := strings.IndexByte(rest, '/'); i >= 0 {
			mod = rest[:i]
			rest = rest[i+1:]
		}
		file := strings.TrimSuffix(path.Base(u.key), ".go")
		segs := strings.Split(rest, "/")
		if len(segs) <= 1 {
			// A file that sits directly in the domain root.
			return mod + "." + file
		}
		sub := segs[0]
		if sub == file {
			return mod + "." + sub
		}
		return mod + "." + sub + "." + file
	case "api-file":
		domain := path.Base(DomainRoot(u.key))
		sub := Entry(u.key)
		file := strings.TrimSuffix(path.Base(u.key), ".go")
		if sub == file {
			return domain + "." + sub
		}
		return domain + "." + sub + "." + file
	}
	return ""
}

// axisUndeclaredNote reports a carrying unit without a declaration line.
func axisUndeclaredNote(u axisUnit, reason string) observeNote {
	want := suggestedAxisID(u)
	text := fmt.Sprintf("candidate (候选): this unit declares no axis: add the line %q at the top of the file (unit: %s; criterion: the axis ownership is registered by the declaration line — a missing declaration is a registration gap, not a violation; the next move is to let the owner of the unit decide whether the unit carries one axis)",
		"// axis: "+want+" | root: <symbol>", u.key)
	if reason != "" {
		text = fmt.Sprintf("candidate (候选): this unit declares no usable axis (%s): add the line %q at the top of the file (unit: %s; criterion: the axis ownership is registered by the declaration line — a missing declaration is a registration gap, not a violation; the next move is to let the owner of the unit decide whether the unit carries one axis)",
			reason, "// axis: "+want+" | root: <symbol>", u.key)
	}
	return observeNote{rule: obsAxisUndeclared, path: u.declFile.Rel, text: text}
}

// axisAPIUndeclaredNote reports a NEW api/ contract file (not in the stock
// freeze ledger) without a declaration line.
func axisAPIUndeclaredNote(u axisUnit) observeNote {
	want := suggestedAxisID(u)
	text := fmt.Sprintf("candidate (候选): this new api/ contract file is not in the stock freeze ledger %s and declares no axis: add the line %q at the top of the file (a pure index / port / error-classification file writes \"// axis: none\") (file: %s; criterion: a new api file holds one axis per file and registers it in the file head — stock files are frozen, a new file is not; the next move is to declare the axis this file owns)",
		apiAxisLegacyFile, "// axis: "+want+" | root: <symbol>", u.key)
	return observeNote{rule: obsAxisAPIUndeclared, path: u.declFile.Rel, text: text}
}

// axisMultiDeclNote reports a file that carries more than one declaration.
func axisMultiDeclNote(u axisUnit, decls []axisDeclaration) observeNote {
	ids := make([]string, 0, len(decls))
	for _, d := range decls {
		id := d.axisID
		if id == "" {
			id = "(unreadable)"
		}
		ids = append(ids, id)
	}
	return observeNote{
		rule: obsAxisMultiDecl,
		path: u.declFile.Rel,
		text: fmt.Sprintf("candidate (候选): this file declares %d axes (%s) — one file declares one axis: keep the single declaration that owns the axis and drop the others (file: %s; criterion: the declaration is unique per file, NOT a count of files or lines)",
			len(decls), strings.Join(ids, ", "), u.declFile.Rel),
	}
}

// axisSpreadNotes reports the axis ids that more than one unit declares.
func axisSpreadNotes(declared []declaredAxis) []observeNote {
	byAxis := map[string][]declaredAxis{}
	for _, da := range declared {
		if da.decl.axisID == axisNone {
			continue
		}
		byAxis[da.decl.axisID] = append(byAxis[da.decl.axisID], da)
	}
	ids := make([]string, 0, len(byAxis))
	for id := range byAxis {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var out []observeNote
	for _, id := range ids {
		list := byAxis[id]
		if len(list) < 2 {
			continue
		}
		units := make([]string, 0, len(list))
		for _, da := range list {
			units = append(units, da.unit.key)
		}
		sort.Strings(units)
		out = append(out, observeNote{
			rule: obsAxisSpread,
			path: list[0].unit.declFile.Rel,
			text: fmt.Sprintf("candidate (候选): the axis %q is declared by %d units (%s) — this axis crosses several carriers: keep one declaration per carrier with the same axis id, or split the axis along its own boundary (criterion: one axis, one owner declaration — the axis id is the identity of the axis, not the file that happens to hold it)",
				id, len(list), strings.Join(units, ", ")),
		})
	}
	return out
}

// unitPackage returns the package a unit lives in: the capability
// invariant subpackage is a package of its own, a modules file shares the
// package of its domain.
func unitPackage(u axisUnit) string {
	if u.kind == "capability-subpackage" {
		return u.key
	}
	return path.Dir(u.key)
}

// axisRootMissingNotes reports the declarations whose anchor symbol does not
// exist in their unit.
func axisRootMissingNotes(declared []declaredAxis) []observeNote {
	var out []observeNote
	for _, da := range declared {
		if da.decl.root == "" || da.decl.root == axisNone {
			continue
		}
		if anchorExists(da.unit, da.decl.root) {
			continue
		}
		out = append(out, observeNote{
			rule: obsAxisRootMissing,
			path: da.unit.declFile.Rel,
			text: fmt.Sprintf("candidate (候选): the declared anchor symbol %q does not exist in the unit %q — the declaration does not match the reality: point \"root:\" at a type or const that really exists in the unit, or write \"root: none\" (criterion: the anchor must exist, NOT the number of symbols)",
				da.decl.root, da.unit.key),
		})
	}
	return out
}

// axisRootDupNotes reports the anchor symbols that two different axes
// declare inside ONE package.
//
// The anchor is judged inside one package: two packages that both declare a
// type called "T" declare two different symbols, so the same name in two
// packages is never a conflict. Inside one package the name IS one symbol,
// and two axes may not own it.
//
// One axis that uses one anchor in several files of the same package is NOT
// reported here: that is an AXIS-SPREAD signal (one axis across several
// carriers), not a duplicated anchor.
func axisRootDupNotes(declared []declaredAxis) []observeNote {
	byRoot := map[string][]declaredAxis{}
	for _, da := range declared {
		if da.decl.root == "" || da.decl.root == axisNone {
			continue
		}
		key := unitPackage(da.unit) + "\x00" + da.decl.root
		byRoot[key] = append(byRoot[key], da)
	}
	keys := make([]string, 0, len(byRoot))
	for key := range byRoot {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var out []observeNote
	for _, key := range keys {
		list := byRoot[key]
		seen := map[string]bool{}
		var axes []string
		for _, da := range list {
			if seen[da.decl.axisID] {
				continue
			}
			seen[da.decl.axisID] = true
			axes = append(axes, da.decl.axisID)
		}
		if len(axes) < 2 {
			continue
		}
		sort.Strings(axes)
		units := make([]string, 0, len(list))
		for _, da := range list {
			units = append(units, da.unit.key)
		}
		sort.Strings(units)
		out = append(out, observeNote{
			rule: obsAxisRootDup,
			path: list[0].unit.declFile.Rel,
			text: fmt.Sprintf("candidate (候选): the anchor symbol %q is claimed by %d different axes inside one package (%s) — the anchor ownership is not unique: give every axis its own anchor, or merge the declarations into the axis that owns the symbol (package: %s; units: %s; criterion: one anchor, one owning axis)",
				list[0].decl.root, len(axes), strings.Join(axes, ", "), unitPackage(list[0].unit), strings.Join(units, ", ")),
		})
	}
	return out
}
