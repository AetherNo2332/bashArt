package main

import (
	"go/ast"
	"go/token"
	"strings"
)

const (
	ruleNoGlobalState  = "G4"
	detailInit         = "func init() is banned: registration and wiring happen in assembly/, never at import time"
	detailGlobalVar    = "package-level mutable var %q is banned: only `var ErrXxx = errors.New(...)` and `var _ = (...)` assertions survive a restart and a parallel test"
	detailSyncOnce     = "sync.Once global initialisation is banned: dependencies arrive through New(Deps) (%q)"
	detailNewSignature = "New at %q must be exactly `func New(deps Deps) (T, error)`: one Deps parameter is the whole dependency statement"
	detailNewVariadic  = "New at %q uses variadic/optional dependencies: Deps is a closed struct, not an option bag"
	detailNewResults   = "New at %q must return (value, error) so a wiring mistake fails at construction, not at first use"
	detailSetInject    = "post-construction injector %q is banned: dependencies are fixed by New(Deps)"
	detailWithInject   = "post-construction hook %q is banned outside surface/ and store/: dependencies are fixed by New(Deps)"
	detailCtxDep       = "context.WithValue is banned for dependency transport: pass dependencies through New(Deps)"
)

// maxFuncBagFields is an advisory observation threshold, not an admission
// hard gate (AGENTS.md §2.1, unified 2026-12-16). A count of function-typed
// fields is only a numeric approximation of a "function bag"; exceeding it
// emits `arch: observe` for every domain and never fails. There is no reliable
// mechanical property criterion for a function bag here, so it is observation
// only rather than an AST hard gate.
const maxFuncBagFields = 5

// g4NoGlobalState bans every shape that lets a dependency bypass the
// constructor (PR12 §4A.2 / §4A.3).
func g4NoGlobalState(p *Project) []Finding {
	var out []Finding
	for _, pkg := range p.Packages {
		switch ClassOf(pkg.Rel) {
		case ClassFoundation, ClassCapability, ClassModules, ClassAssembly:
		default:
			continue
		}
		for _, sf := range pkg.Files {
			out = append(out, g4File(p, sf)...)
		}
	}
	return out
}

func g4File(p *Project, sf *SourceFile) []Finding {
	var out []Finding

	strict := isCapability(sf.Rel)
	for _, d := range sf.AST.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			if d.Recv == nil && d.Name.Name == "init" {
				out = append(out, Finding{Rule: ruleNoGlobalState, Path: sf.Rel, Line: lineOf(sf, d), Detail: detailInit})
			}
			if d.Recv == nil && d.Name.Name == "New" && strict {
				out = append(out, checkNewSignature(sf, d)...)
			}
			if d.Recv != nil && isSetInjector(d.Name.Name) {
				out = append(out, Finding{Rule: ruleNoGlobalState, Path: sf.Rel, Line: lineOf(sf, d),
					Detail: fmtStr(detailSetInject, d.Name.Name)})
			}
			if d.Recv == nil && isPostConstructionHook(d.Name.Name) && !InSurface(sf.Rel) && !InStore(sf.Rel) {
				out = append(out, Finding{Rule: ruleNoGlobalState, Path: sf.Rel, Line: lineOf(sf, d),
					Detail: fmtStr(detailWithInject, d.Name.Name)})
			}
		case *ast.GenDecl:
			if d.Tok != token.VAR {
				continue
			}
			for _, spec := range d.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok || allowPackageVar(sf, vs) {
					continue
				}
				// Business modules may hold immutable declaration tables
				// (node field declarations, enum values, surface sets) and
				// typed error sentinels at package level: these are single
				// sources of truth, not restart-fragile mutable state. Capability
				// packages keep the strict rule.
				if !strict && allowBusinessVar(vs) {
					continue
				}
				for _, n := range vs.Names {
					out = append(out, Finding{Rule: ruleNoGlobalState, Path: sf.Rel, Line: lineOf(sf, n),
						Detail: fmtStr(detailGlobalVar, n.Name)})
				}
			}
		}
	}

	funcTypes := namedFuncTypes(sf)
	for name, st := range structTypes(sf) {
		funcs := 0
		for _, f := range st.Fields.List {
			if len(f.Names) == 0 {
				if _, ok := f.Type.(*ast.FuncType); ok {
					funcs++
				}
				continue
			}
			funcs += len(f.Names) * funcFieldWeight(f.Type, funcTypes)
		}
		// Function-field count is a numeric approximation, advisory for EVERY
		// domain (capability and modules alike, AGENTS.md §2.1): observe only,
		// never a failing Finding, never a capability admission gate.
		if funcs >= maxFuncBagFields {
			observe("%s: struct %s holds %d function-typed fields (advisory %d) — review trigger, not an admission gate",
				sf.Rel, name, funcs, maxFuncBagFields)
		}
	}

	forEachSelector(sf, func(sel *ast.SelectorExpr, importPath string) {
		if importPath != "sync" && !strings.HasSuffix(importPath, "/sync") {
			return
		}
		switch sel.Sel.Name {
		case "Once", "OnceFunc", "OnceValue", "OnceValues":
			out = append(out, Finding{Rule: ruleNoGlobalState, Path: sf.Rel, Line: lineOf(sf, sel),
				Detail: fmtStr(detailSyncOnce, "sync."+sel.Sel.Name)})
		}
	})
	forEachCall(sf, func(call *ast.CallExpr, importPath, name string, _ bool) {
		if importPath == "context" && name == "WithValue" && !inRequestMetaCarrier(sf.Rel) {
			out = append(out, Finding{Rule: ruleNoGlobalState, Path: sf.Rel, Line: lineOf(sf, call), Detail: detailCtxDep})
		}
	})
	return out
}

// inRequestMetaCarrier reports whether rel lives in foundation/requestmeta, the
// sole neutral carrier allowed to bind per-request observation metadata
// (request id / trace id) into context. This is not dependency transport: the
// stored values are observation facts read back by audit/observation write lines
// through From(ctx); services and ports still arrive via New(Deps). Any other
// package using context.WithValue still fails the G4 dependency-transport gate.
func inRequestMetaCarrier(rel string) bool {
	segs := strings.Split(rel, "/")
	return len(segs) >= 2 && segs[0] == "foundation" && segs[1] == "requestmeta"
}

// funcFieldWeight counts 1 for a direct func type and for a field whose named
// type is a locally declared `type X func(...)`.
func funcFieldWeight(expr ast.Expr, named map[string]bool) int {
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}
	switch t := expr.(type) {
	case *ast.FuncType:
		return 1
	case *ast.Ident:
		if named[t.Name] {
			return 1
		}
	}
	return 0
}

// namedFuncTypes indexes local `type X func(...)` declarations.
func namedFuncTypes(sf *SourceFile) map[string]bool {
	out := map[string]bool{}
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
			if _, ok := ts.Type.(*ast.FuncType); ok {
				out[ts.Name.Name] = true
			}
		}
	}
	return out
}

// allowBusinessVar keeps package-level values that are single sources of
// truth in a business module: typed error sentinels and immutable declaration
// tables (maps/slices built from literals). It deliberately rejects a bare
// `var x map[...]` with no initializer — an uninitialised package var is
// mutable state, not a declaration.
func allowBusinessVar(vs *ast.ValueSpec) bool {
	for i, n := range vs.Names {
		if n.Name == "_" {
			continue
		}
		if i >= len(vs.Values) || vs.Values[i] == nil {
			return false
		}
		v := vs.Values[i]
		switch t := v.(type) {
		case *ast.CompositeLit: // map/slice/struct literal: declaration table
		case *ast.CallExpr: // constructor call, e.g. errors.New or NewError
		case *ast.UnaryExpr: // &Error{...}: typed error sentinel as pointer
			if t.Op != token.AND {
				return false
			}
			if _, ok := t.X.(*ast.CompositeLit); !ok {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// allowPackageVar keeps error sentinels and compile-time interface assertions.
// Sentinels may be built by foundation/errclass (NewError, Wrap, ...) so the
// effectful HTTP classification required by G8-error-hygiene stays declarative;
// errors.New / fmt.Errorf keep their existing allowance.
func allowPackageVar(sf *SourceFile, vs *ast.ValueSpec) bool {
	alias := aliasPath(sf)
	for i, n := range vs.Names {
		if n.Name == "_" {
			continue
		}
		if !strings.HasPrefix(n.Name, "Err") && !strings.HasPrefix(n.Name, "err") {
			return false
		}
		if i >= len(vs.Values) {
			return false
		}
		ce, ok := vs.Values[i].(*ast.CallExpr)
		if !ok {
			return false
		}
		sel, ok := ce.Fun.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		if qualifier, ok := sel.X.(*ast.Ident); ok {
			if strings.HasSuffix(alias[qualifier.Name], "/foundation/errclass") {
				continue // any constructor from foundation/errclass
			}
		}
		if sel.Sel.Name != "New" && sel.Sel.Name != "Errorf" {
			return false
		}
	}
	return true
}

func checkNewSignature(sf *SourceFile, fd *ast.FuncDecl) []Finding {
	var out []Finding
	where := sf.Rel
	if fd.Type.Params == nil || len(fd.Type.Params.List) != 1 {
		out = append(out, Finding{Rule: ruleNoGlobalState, Path: sf.Rel, Line: lineOf(sf, fd),
			Detail: fmtStr(detailNewSignature, where)})
		return out
	}
	field := fd.Type.Params.List[0]
	if _, variadic := field.Type.(*ast.Ellipsis); variadic {
		out = append(out, Finding{Rule: ruleNoGlobalState, Path: sf.Rel, Line: lineOf(sf, fd),
			Detail: fmtStr(detailNewVariadic, where)})
		return out
	}
	id, ok := field.Type.(*ast.Ident)
	if !ok {
		// module.go legitimately takes api.Deps from its own contract package.
		if sel, isSel := field.Type.(*ast.SelectorExpr); isSel {
			ok = sel.Sel.Name == "Deps"
			id = &ast.Ident{Name: "Deps"}
		}
	}
	if !ok || id.Name != "Deps" || len(field.Names) != 1 {
		out = append(out, Finding{Rule: ruleNoGlobalState, Path: sf.Rel, Line: lineOf(sf, fd),
			Detail: fmtStr(detailNewSignature, where)})
		return out
	}
	res := fd.Type.Results
	if res == nil || len(res.List) != 2 {
		out = append(out, Finding{Rule: ruleNoGlobalState, Path: sf.Rel, Line: lineOf(sf, fd),
			Detail: fmtStr(detailNewResults, where)})
		return out
	}
	last, ok := res.List[1].Type.(*ast.Ident)
	if !ok || last.Name != "error" {
		out = append(out, Finding{Rule: ruleNoGlobalState, Path: sf.Rel, Line: lineOf(sf, fd),
			Detail: fmtStr(detailNewResults, where)})
	}
	return out
}

func isSetInjector(name string) bool {
	if !strings.HasPrefix(name, "Set") || len(name) < 4 {
		return false
	}
	c := name[3]
	return c >= 'A' && c <= 'Z'
}

func isPostConstructionHook(name string) bool {
	switch {
	case strings.HasPrefix(name, "With"), strings.HasPrefix(name, "Inject"), strings.HasPrefix(name, "Register"):
		return true
	}
	return false
}
