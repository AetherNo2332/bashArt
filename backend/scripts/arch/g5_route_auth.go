package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/printer"
	"go/token"
	"io/fs"
	"path"
	"sort"
	"strconv"
	"strings"
)

// Route -> handler -> authorization observation channel (OPT-I-04, 2026-12-25;
// demoted to advisory-only on 2026-12-28).
//
// Advisory only: G5-OBS-ROUTE-AUTH emits `arch: observe:` notes for open
// candidates and never produces a Finding or affects the exit code. The hard
// guard G5-ROUTE-AUTH was removed from rules() on 2026-12-28; the candidate
// scan is kept intact so the observe channel continues to report open
// candidates and the public-route reason ledger continues to denoise known
// public routes.
//
// What it checks, as a property and never as a string match:
//
//  1. Every HTTP handler type whose ServeHTTP dispatches to sibling methods
//     (switch / r.URL.Path == / strings.HasPrefix branches) is walked from its
//     ServeHTTP entry: each dispatched handler method must reach an
//     authorization primitive (userID / adminActor / authorize / principal /
//     resolve ...), either directly or through same-package helper methods
//     (caller, requireAdmin, authenticate, serveCaller, ...). A method whose
//     only gate is done by an already-authorized wrapper (a handler callback
//     passed to an authorized helper, Guard.Wrap, http.HandlerFunc(x)) is NOT
//     reported.
//  2. Every http.ServeMux registration (X.Handle / X.HandleFunc on out.Routes,
//     mux, h.mux, ...) in production code resolves its handler expression
//     through same-package helpers / constructors (wireX, pkg.New,
//     NewAgentWorkerExecutionHandler, http.HandlerFunc(h.M), Guard.Wrap(h))
//     to a handler type or method; that target is then judged with the same
//     reachability walk.
//  3. Anything that reaches no authorization primitive is a candidate. A
//     candidate is only cleared by one explicit entry in the public-route
//     reason ledger (scripts/arch/route-auth-public.txt): key plus a one-line
//     reason. Public routes are whitelisted one by one, never by guessing from
//     a file name or a literal. A ledger entry without a reason is ignored
//     (fail-closed), and a missing ledger clears nothing.
//
// The observation never decides "public" or "private" by file name: a handler
// with a recognized authorization primitive reachable from the entry is
// covered, and anything else needs a ledger entry with a reason.

const (
	// ruleRouteAuth is the former hard-rule identifier, kept only for the
	// candidate-projection helper and its tests; it is not registered in rules().
	ruleRouteAuth = "G5-ROUTE-AUTH"
	obsRouteAuth  = "G5-OBS-ROUTE-AUTH"

	// routeAuthPublicLedger is the observation de-noising ledger. One entry per
	// line: `<key> <one-line reason>`. Keys:
	//   branch:<pkgRel>#<Type>.<Method>   one ServeHTTP dispatch target
	//   route:<file>#<pattern>            one unroutable/whole-route registration
	routeAuthPublicLedger = "scripts/arch/route-auth-public.txt"
)

// routeAuthPrimitiveNames are the authorization primitives a handler chain
// must reach. Only a call whose name is NOT a method declared on the same
// package counts as a primitive: a same-package method named e.g. principal is
// resolved through its own body instead of being trusted by name, so a helper
// cannot authorize itself by its name alone.
var routeAuthPrimitiveNames = map[string]bool{
	// Injected identity / authorization ports (surface Deps).
	"userID":              true,
	"adminActor":          true,
	"adminActorAuthFirst": true,
	// Authorization decision / session resolution calls.
	"authorize":            true,
	"Authorize":            true,
	"principal":            true,
	"resolve":              true,
	"ResolveSession":       true,
	"AuthenticatePlatform": true,
	// Platform / agent-worker authorization primitives.
	"VerifyPlatformAuth":   true,
	"authorizeOwnerTarget": true,
	"requireActiveOwner":   true,
	"TaskPrincipal":        true,
}

// raFunc is one function or method declaration in the parsed module.
type raFunc struct {
	fd       *ast.FuncDecl
	sf       *SourceFile
	pkg      *Package
	recvType string
	recvVar  string
	key      string // "Type.Method" or "func:Name"
}

// raPackage is the per-package authorization index.
type raPackage struct {
	pkg   *Package
	funcs map[string]*raFunc
	reach map[string]bool // keys that reach an authorization primitive
}

// raTypeRef is a concrete type declared in a package of this module.
type raTypeRef struct {
	pkg      *Package
	typeName string
}

// handlerTarget is what a handler expression resolves to.
type handlerTarget struct {
	kind     string // "method" | "type" | "inline"
	pkgRel   string
	typeName string
	method   string
	lit      *ast.FuncLit
	rf       *raFunc
}

// routeRegistration is one resolved (or unresolved) mux registration.
type routeRegistration struct {
	file        string
	line        int
	pattern     string
	handlerExpr string
	targets     []handlerTarget
	unresolved  string
	inlineRF    *raFunc // context for inline func literals
	inlinePkg   *raPackage
}

// routeAuthCandidate is one unresolved authorization candidate.
type routeAuthCandidate struct {
	Key    string
	File   string
	Line   int
	Detail string
}

// raResolver carries the module-wide index used to resolve handler
// expressions across packages.
type raResolver struct {
	p    *Project
	idx  map[string]*raPackage
	pubs map[string]string // public-route ledger key -> reason
}

// loadRouteAuthPublicLedger reads the public-route reason ledger. A missing
// ledger clears nothing (fail-closed); an entry without a non-empty reason is
// ignored.
func loadRouteAuthPublicLedger(p *Project) map[string]string {
	out := map[string]string{}
	body, err := fs.ReadFile(p.FS, path.Join(p.Root, routeAuthPublicLedger))
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		cut := strings.IndexAny(line, " \t")
		if cut <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:cut])
		reason := strings.TrimSpace(line[cut:])
		if key == "" || reason == "" {
			continue
		}
		out[key] = reason
	}
	return out
}

func recvTypeName(fd *ast.FuncDecl) string {
	if fd.Recv == nil || len(fd.Recv.List) == 0 {
		return ""
	}
	expr := fd.Recv.List[0].Type
	for {
		switch t := expr.(type) {
		case *ast.StarExpr:
			expr = t.X
			continue
		case *ast.ParenExpr:
			expr = t.X
			continue
		case *ast.Ident:
			return t.Name
		case *ast.IndexExpr:
			expr = t.X
			continue
		}
		return ""
	}
}

func recvVarName(fd *ast.FuncDecl) string {
	if fd.Recv == nil || len(fd.Recv.List) == 0 {
		return ""
	}
	if names := fd.Recv.List[0].Names; len(names) > 0 {
		return names[0].Name
	}
	return ""
}

func raFuncKey(fd *ast.FuncDecl) string {
	if t := recvTypeName(fd); t != "" {
		return t + "." + fd.Name.Name
	}
	return "func:" + fd.Name.Name
}

// buildRouteAuthIndex builds the per-package function/authorization index.
func buildRouteAuthIndex(p *Project) map[string]*raPackage {
	idx := map[string]*raPackage{}
	for _, pkg := range p.Packages {
		rp := &raPackage{pkg: pkg, funcs: map[string]*raFunc{}, reach: map[string]bool{}}
		for _, sf := range pkg.Files {
			if isGeneratedSource(sf) {
				continue
			}
			for _, d := range sf.AST.Decls {
				fd, ok := d.(*ast.FuncDecl)
				if !ok || fd.Body == nil {
					continue
				}
				rf := &raFunc{fd: fd, sf: sf, pkg: pkg, recvType: recvTypeName(fd), recvVar: recvVarName(fd)}
				rf.key = raFuncKey(fd)
				rp.funcs[rf.key] = rf
			}
		}
		computeRouteAuthReach(rp)
		idx[pkg.Rel] = rp
	}
	return idx
}

// computeRouteAuthReach marks the functions/methods of one package that reach
// an authorization primitive: direct primitive calls seed it, same-package
// calls propagate it to a fixed point.
func computeRouteAuthReach(rp *raPackage) {
	edges := map[string][]string{}
	direct := map[string]bool{}
	for key, rf := range rp.funcs {
		ast.Inspect(rf.fd.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			switch fun := call.Fun.(type) {
			case *ast.Ident:
				if rp.funcs["func:"+fun.Name] != nil {
					edges[key] = append(edges[key], "func:"+fun.Name)
				} else if routeAuthPrimitiveNames[fun.Name] {
					direct[key] = true
				}
			case *ast.SelectorExpr:
				name := fun.Sel.Name
				if id, ok := fun.X.(*ast.Ident); ok && id.Name == rf.recvVar && rf.recvType != "" {
					if mkey := rf.recvType + "." + name; rp.funcs[mkey] != nil {
						edges[key] = append(edges[key], mkey)
						return true
					}
				}
				if routeAuthPrimitiveNames[name] {
					direct[key] = true
				}
			}
			return true
		})
	}
	for k := range direct {
		rp.reach[k] = true
	}
	// A caller reaches a primitive when one of its callees does.
	changed := true
	for changed {
		changed = false
		for caller, callees := range edges {
			if rp.reach[caller] {
				continue
			}
			for _, c := range callees {
				if rp.reach[c] {
					rp.reach[caller] = true
					changed = true
					break
				}
			}
		}
	}
}

// isResponseWriterExpr reports whether an AST type expression is the
// http.ResponseWriter parameter type.
func isResponseWriterExpr(expr ast.Expr) bool {
	if sel, ok := expr.(*ast.SelectorExpr); ok {
		return sel.Sel.Name == "ResponseWriter"
	}
	if id, ok := expr.(*ast.Ident); ok {
		return id.Name == "ResponseWriter"
	}
	return false
}

// isHandlerTargetMethod reports whether a method has the shape of an HTTP
// handler leaf: at least (w http.ResponseWriter, r *http.Request), no callback
// parameter, and either zero results or a single error result (the shape the
// h.serve / h.post adapter wrappers dispatch to). A callback parameter marks a
// dispatcher wrapper (serveCaller, post, serve), whose handler argument is
// judged instead.
func isHandlerTargetMethod(fd *ast.FuncDecl) bool {
	if fd.Type.Results != nil && len(fd.Type.Results.List) > 0 {
		rs := resultTypeExprs(fd)
		if len(rs) != 1 {
			return false
		}
		id, ok := rs[0].(*ast.Ident)
		if !ok || id.Name != "error" {
			return false
		}
	}
	if fd.Type.Params == nil || len(fd.Type.Params.List) < 2 {
		return false
	}
	if !isResponseWriterExpr(fd.Type.Params.List[0].Type) {
		return false
	}
	for _, p := range fd.Type.Params.List {
		if _, ok := p.Type.(*ast.FuncType); ok {
			return false
		}
	}
	return true
}

// calleeKeyForEntry maps a call's callee to a function key of the package when
// the callee is a same-package function or a method on the entry's receiver.
func calleeKeyForEntry(rp *raPackage, rf *raFunc, fun ast.Expr) (string, bool) {
	switch f := fun.(type) {
	case *ast.Ident:
		key := "func:" + f.Name
		if rp.funcs[key] != nil {
			return key, true
		}
	case *ast.SelectorExpr:
		if id, ok := f.X.(*ast.Ident); ok && rf.recvVar != "" && rf.recvType != "" && id.Name == rf.recvVar {
			key := rf.recvType + "." + f.Sel.Name
			if rp.funcs[key] != nil {
				return key, true
			}
		}
	}
	return "", false
}

// handlerTargetsIn collects the handler-shaped methods referenced inside a
// node. References nested in the arguments of an already-authorized call
// (serveCaller(..., h.resolve), serveResourceBatch(..., h.purgeResources)) are
// covered by that gate and are not collected.
func handlerTargetsIn(rp *raPackage, rf *raFunc, root ast.Node) []string {
	out := make([]string, 0, 4)
	seen := map[string]bool{}
	var walk func(n ast.Node) bool
	walk = func(n ast.Node) bool {
		if n == nil {
			return false
		}
		if call, ok := n.(*ast.CallExpr); ok {
			if key, ok2 := calleeKeyForEntry(rp, rf, call.Fun); ok2 && rp.reach[key] {
				return false
			}
		}
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if id, ok2 := sel.X.(*ast.Ident); ok2 && rf.recvVar != "" && id.Name == rf.recvVar {
				if trf := rp.funcs[rf.recvType+"."+sel.Sel.Name]; trf != nil && isHandlerTargetMethod(trf.fd) {
					if !seen[sel.Sel.Name] {
						seen[sel.Sel.Name] = true
						out = append(out, sel.Sel.Name)
					}
				}
			}
		}
		return true
	}
	ast.Inspect(root, walk)
	sort.Strings(out)
	return out
}

// stmtHasAuthorizedCall reports whether a statement calls an authorization
// primitive or a same-package helper that reaches one.
func stmtHasAuthorizedCall(rp *raPackage, rf *raFunc, stmt ast.Stmt) bool {
	found := false
	ast.Inspect(stmt, func(n ast.Node) bool {
		if found {
			return false
		}
		if _, ok := n.(*ast.FuncLit); ok {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		switch fun := call.Fun.(type) {
		case *ast.Ident:
			if routeAuthPrimitiveNames[fun.Name] {
				found = true
				return false
			}
			if rp.funcs["func:"+fun.Name] != nil && rp.reach["func:"+fun.Name] {
				found = true
				return false
			}
		case *ast.SelectorExpr:
			name := fun.Sel.Name
			if id, ok := fun.X.(*ast.Ident); ok && rf.recvVar != "" && id.Name == rf.recvVar {
				if mkey := rf.recvType + "." + name; rp.funcs[mkey] != nil {
					if rp.reach[mkey] {
						found = true
						return false
					}
					return true
				}
			}
			if routeAuthPrimitiveNames[name] {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

// stmtHasReturn reports whether a statement contains a return.
func stmtHasReturn(stmt ast.Node) bool {
	found := false
	ast.Inspect(stmt, func(n ast.Node) bool {
		if found {
			return false
		}
		if _, ok := n.(*ast.ReturnStmt); ok {
			found = true
			return false
		}
		return true
	})
	return found
}

// stmtServesResponse reports whether a statement serves data before any gate:
// a chained data access (h.directory.X(...), h.service.X(...)) or a JSON body
// writer. A bare method-not-allowed / error reply does not count, so a method
// guard before the gate is not reported.
func stmtServesResponse(stmt ast.Node) bool {
	found := false
	ast.Inspect(stmt, func(n ast.Node) bool {
		if found {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		switch fun := call.Fun.(type) {
		case *ast.SelectorExpr:
			if _, chained := fun.X.(*ast.SelectorExpr); chained {
				found = true
				return false
			}
			if fun.Sel.Name == "WriteJSON" || fun.Sel.Name == "writeJSON" || fun.Sel.Name == "writeResultStatus" {
				found = true
				return false
			}
		case *ast.Ident:
			if fun.Name == "writeJSON" || fun.Name == "writeResultStatus" || fun.Name == "WriteJSON" {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

// entryGate inspects the top-level statements of an entry until the first
// statement that references a dispatch target:
//   - gated: a statement calls an authorization primitive or an authorized
//     helper before any dispatch;
//   - earlyUngated: a statement before that gate serves a response and returns
//     (an inline public read path, e.g. /api/models in logicalmodel).
func entryGate(rp *raPackage, rf *raFunc) (gated, earlyUngated bool) {
	if rf.fd.Body == nil {
		return false, false
	}
	for _, stmt := range rf.fd.Body.List {
		if len(handlerTargetsIn(rp, rf, stmt)) > 0 {
			return false, earlyUngated
		}
		if stmtHasAuthorizedCall(rp, rf, stmt) {
			return true, earlyUngated
		}
		if stmtServesResponse(stmt) && stmtHasReturn(stmt) {
			earlyUngated = true
		}
	}
	return false, earlyUngated
}

// delegatesToMux reports whether an entry only forwards to an inner ServeMux
// (h.mux.ServeHTTP(w, r)); the inner mux registrations are judged as their own
// route registrations.
func delegatesToMux(rp *raPackage, rf *raFunc) bool {
	if rf.fd.Body == nil {
		return false
	}
	found := false
	ast.Inspect(rf.fd.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "ServeHTTP" {
			return true
		}
		if id, ok := sel.X.(*ast.Ident); ok && rf.recvVar != "" && id.Name == rf.recvVar {
			return true
		}
		found = true
		return false
	})
	return found
}

// checkEntry walks one handler entry and returns the uncovered dispatch leaves.
func checkEntry(rp *raPackage, rf *raFunc, visited map[string]bool) []routeAuthCandidate {
	if rf == nil || rf.fd.Body == nil {
		return nil
	}
	if visited[rf.key] {
		return nil
	}
	visited[rf.key] = true
	gated, early := entryGate(rp, rf)
	if gated && !early {
		return nil
	}
	var out []routeAuthCandidate
	if early {
		out = append(out, routeAuthCandidate{
			Key:  "branch:" + rp.pkg.Rel + "#" + rf.key,
			File: rf.sf.Rel,
			Line: lineOf(rf.sf, rf.fd),
			Detail: fmt.Sprintf("handler %s#%s serves a response and returns before reaching any authorization primitive (inline public branch; list each public route in the ledger reason)", rp.pkg.Rel, rf.key),
		})
	}
	if gated {
		// The gate precedes every dispatch target: an inline public branch
		// returned earlier (reported above), and everything despatched after
		// the gate (e.g. logicalmodel adminRequest -> simulate) is covered by
		// the caller's authorization.
		return out
	}
	targets := handlerTargetsIn(rp, rf, rf.fd.Body)
	if len(targets) == 0 {
		if gated || early || delegatesToMux(rp, rf) || rp.reach[rf.key] {
			return out
		}
		return append(out, routeAuthCandidate{
			Key:  "branch:" + rp.pkg.Rel + "#" + rf.key,
			File: rf.sf.Rel,
			Line: lineOf(rf.sf, rf.fd),
			Detail: fmt.Sprintf("handler %s#%s reaches no authorization primitive (no gate before its response and no gated dispatch)", rp.pkg.Rel, rf.key),
		})
	}
	for _, m := range targets {
		trf := rp.funcs[rf.recvType+"."+m]
		if trf == nil {
			continue
		}
		out = append(out, checkEntry(rp, trf, visited)...)
	}
	return out
}

// rexprText renders an AST expression back to source.
func rexprText(sf *SourceFile, expr ast.Expr) string {
	if expr == nil {
		return ""
	}
	var buf bytes.Buffer
	if err := printer.Fprint(&buf, sf.Fset, expr); err != nil {
		return ""
	}
	return strings.TrimSpace(buf.String())
}

// patternText renders a route pattern: string literals are unquoted, any other
// expression is rendered as source.
func patternText(sf *SourceFile, expr ast.Expr) string {
	if lit, ok := expr.(*ast.BasicLit); ok && lit.Kind == token.STRING {
		if s, err := strconv.Unquote(lit.Value); err == nil {
			return s
		}
	}
	return rexprText(sf, expr)
}

func isNilIdent(expr ast.Expr) bool {
	id, ok := expr.(*ast.Ident)
	return ok && id.Name == "nil"
}

// typeDeclaredInPkg reports whether pkg declares a type with this name.
func typeDeclaredInPkg(pkg *Package, name string) bool {
	for _, sf := range pkg.Files {
		if isGeneratedSource(sf) {
			continue
		}
		for _, d := range sf.AST.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.TYPE {
				continue
			}
			for _, spec := range gd.Specs {
				if ts, ok := spec.(*ast.TypeSpec); ok && ts.Name.Name == name {
					return true
				}
			}
		}
	}
	return false
}

func pkgForAlias(p *Project, sf *SourceFile, alias string) *Package {
	imp := aliasPath(sf)[alias]
	if imp == "" {
		return nil
	}
	return p.PackageByImport(imp)
}

// resultTypeExprs flattens a function's result list into one type expression per
// positional result.
func resultTypeExprs(fd *ast.FuncDecl) []ast.Expr {
	var out []ast.Expr
	if fd.Type.Results == nil {
		return out
	}
	for _, f := range fd.Type.Results.List {
		n := len(f.Names)
		if n == 0 {
			n = 1
		}
		for i := 0; i < n; i++ {
			out = append(out, f.Type)
		}
	}
	return out
}

func stripPtrParen(expr ast.Expr) ast.Expr {
	for {
		switch t := expr.(type) {
		case *ast.StarExpr:
			expr = t.X
		case *ast.ParenExpr:
			expr = t.X
		default:
			return expr
		}
	}
}

// concreteTypeRef resolves a type expression to a concrete named type declared
// in a package of this module. Standard-library / interface result types
// (http.Handler) return false so the caller follows the function's returns.
func concreteTypeRef(r *raResolver, pkg *Package, sf *SourceFile, expr ast.Expr) (raTypeRef, bool) {
	expr = stripPtrParen(expr)
	switch t := expr.(type) {
	case *ast.Ident:
		if t.Name == "error" || isBuiltinScalar(t.Name) {
			return raTypeRef{}, false
		}
		if typeDeclaredInPkg(pkg, t.Name) {
			return raTypeRef{pkg: pkg, typeName: t.Name}, true
		}
		return raTypeRef{}, false
	case *ast.SelectorExpr:
		id, ok := t.X.(*ast.Ident)
		if !ok {
			return raTypeRef{}, false
		}
		pkg2 := pkgForAlias(r.p, sf, id.Name)
		if pkg2 == nil {
			return raTypeRef{}, false
		}
		if typeDeclaredInPkg(pkg2, t.Sel.Name) {
			return raTypeRef{pkg: pkg2, typeName: t.Sel.Name}, true
		}
		return raTypeRef{}, false
	}
	return raTypeRef{}, false
}

// resolveTypeExpr resolves a Go type expression in the context of a file.
func resolveTypeExpr(r *raResolver, rf *raFunc, expr ast.Expr) (raTypeRef, bool) {
	expr = stripPtrParen(expr)
	switch t := expr.(type) {
	case *ast.Ident:
		if typeDeclaredInPkg(rf.pkg, t.Name) {
			return raTypeRef{pkg: rf.pkg, typeName: t.Name}, true
		}
	case *ast.SelectorExpr:
		id, ok := t.X.(*ast.Ident)
		if !ok {
			return raTypeRef{}, false
		}
		pkg2 := pkgForAlias(r.p, rf.sf, id.Name)
		if pkg2 != nil && typeDeclaredInPkg(pkg2, t.Sel.Name) {
			return raTypeRef{pkg: pkg2, typeName: t.Sel.Name}, true
		}
	}
	return raTypeRef{}, false
}

// localDecl is one local variable declaration / assignment of a function.
type localDecl struct {
	typ         ast.Expr
	rhs         ast.Expr
	resultIndex int
	found       bool
}

// findLocalDecl finds the declaration or assignment of a local identifier.
func findLocalDecl(rf *raFunc, name string) localDecl {
	var found localDecl
	record := func(d localDecl) bool {
		if found.found {
			return false
		}
		found = d
		return false
	}
	ast.Inspect(rf.fd.Body, func(n ast.Node) bool {
		if found.found {
			return false
		}
		switch st := n.(type) {
		case *ast.DeclStmt:
			gd, ok := st.Decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.VAR {
				return true
			}
			for _, spec := range gd.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for i, id := range vs.Names {
					if id.Name != name {
						continue
					}
					d := localDecl{found: true}
					if vs.Type != nil {
						d.typ = vs.Type
					}
					if i < len(vs.Values) {
						d.rhs = vs.Values[i]
					}
					return record(d)
				}
			}
		case *ast.AssignStmt:
			for i, lhs := range st.Lhs {
				id, ok := lhs.(*ast.Ident)
				if !ok || id.Name != name {
					continue
				}
				d := localDecl{found: true}
				if len(st.Lhs) == len(st.Rhs) {
					d.rhs = st.Rhs[i]
				} else if len(st.Rhs) == 1 {
					d.rhs = st.Rhs[0]
					d.resultIndex = i
				}
				return record(d)
			}
		}
		return true
	})
	return found
}

// findFuncParam type resolves a named parameter or receiver of a function.
// findLocalAssign finds the last assignment to a local identifier (used when a
// variable was declared with an interface type such as http.Handler and later
// assigned the concrete handler).
func findLocalAssign(rf *raFunc, name string) localDecl {
	var found localDecl
	ast.Inspect(rf.fd.Body, func(n ast.Node) bool {
		st, ok := n.(*ast.AssignStmt)
		if !ok {
			return true
		}
		for i, lhs := range st.Lhs {
			id, ok := lhs.(*ast.Ident)
			if !ok || id.Name != name {
				continue
			}
			d := localDecl{found: true}
			if len(st.Lhs) == len(st.Rhs) {
				d.rhs = st.Rhs[i]
			} else if len(st.Rhs) == 1 {
				d.rhs = st.Rhs[0]
				d.resultIndex = i
			}
			found = d
		}
		return true
	})
	return found
}

func findFuncParamType(r *raResolver, rf *raFunc, name string) (raTypeRef, bool) {
	if rf.fd.Recv != nil {
		for _, f := range rf.fd.Recv.List {
			for _, n := range f.Names {
				if n.Name == name {
					if tr, ok := resolveTypeExpr(r, rf, f.Type); ok {
						return tr, true
					}
				}
			}
		}
	}
	if rf.fd.Type.Params != nil {
		for _, f := range rf.fd.Type.Params.List {
			for _, n := range f.Names {
				if n.Name == name {
					if tr, ok := resolveTypeExpr(r, rf, f.Type); ok {
						return tr, true
					}
				}
			}
		}
	}
	return raTypeRef{}, false
}

// findPackageVarDecl resolves a package-level var declaration of an identifier.
func findPackageVarDecl(r *raResolver, pkg *Package, name string) (raTypeRef, bool) {
	for _, sf := range pkg.Files {
		if isGeneratedSource(sf) {
			continue
		}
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
				for i, id := range vs.Names {
					if id.Name != name {
						continue
					}
					rf := &raFunc{sf: sf, pkg: pkg, key: "func:" + sf.Name}
					if vs.Type != nil {
						if tr, ok := resolveTypeExpr(r, rf, vs.Type); ok {
							return tr, true
						}
					}
					if i < len(vs.Values) {
						if tr, ok, _ := resolveValueType(r, rf, vs.Values[i], 4); ok {
							return tr, true
						}
					}
				}
			}
		}
	}
	return raTypeRef{}, false
}

// resolveValueType resolves the concrete type of a value expression.
func resolveValueType(r *raResolver, rf *raFunc, expr ast.Expr, depth int) (tr raTypeRef, ok bool, why string) {
	if depth <= 0 {
		return raTypeRef{}, false, "type resolution depth exceeded"
	}
	switch e := expr.(type) {
	case *ast.ParenExpr:
		return resolveValueType(r, rf, e.X, depth-1)
	case *ast.UnaryExpr:
		if e.Op == token.AND {
			return resolveValueType(r, rf, e.X, depth-1)
		}
	case *ast.Ident:
		if rf.recvVar != "" && rf.recvType != "" && e.Name == rf.recvVar {
			return raTypeRef{pkg: rf.pkg, typeName: rf.recvType}, true, ""
		}
		if pt, ok := findFuncParamType(r, rf, e.Name); ok {
			return pt, true, ""
		}
		ld := findLocalDecl(rf, e.Name)
		if ld.found {
			if ld.typ != nil {
				if t, ok := resolveTypeExpr(r, rf, ld.typ); ok {
					return t, true, ""
				}
			}
			if ld.rhs != nil {
				if call, ok := ld.rhs.(*ast.CallExpr); ok {
					if tr, ts, why := resolveCallResult(r, rf, call, ld.resultIndex, depth-1); tr != nil {
						return *tr, true, ""
					} else if len(ts) == 0 {
						return raTypeRef{}, false, why
					}
				}
				return resolveValueType(r, rf, ld.rhs, depth-1)
			}
		}
		if t, ok := findPackageVarDecl(r, rf.pkg, e.Name); ok {
			return t, true, ""
		}
		return raTypeRef{}, false, "ident " + e.Name
	case *ast.CallExpr:
		if tr, _, why := resolveCallResult(r, rf, e, 0, depth-1); tr != nil {
			return *tr, true, ""
		} else {
			return raTypeRef{}, false, why
		}
	case *ast.SelectorExpr:
		return raTypeRef{}, false, "selector value type unresolved"
	}
	return raTypeRef{}, false, "unsupported value expression"
}

// followReturnTargets resolves the handler targets a function returns at one
// positional result.
func followReturnTargets(r *raResolver, rf *raFunc, resultIndex, depth int) []handlerTarget {
	if depth <= 0 || rf == nil || rf.fd.Body == nil {
		return nil
	}
	var out []handlerTarget
	ast.Inspect(rf.fd.Body, func(n ast.Node) bool {
		if _, ok := n.(*ast.FuncLit); ok {
			return false
		}
		ret, ok := n.(*ast.ReturnStmt)
		if !ok {
			return true
		}
		if resultIndex >= len(ret.Results) || isNilIdent(ret.Results[resultIndex]) {
			return true
		}
		ts, _ := resolveHandlerTargets(r, rf, ret.Results[resultIndex], depth-1)
		out = append(out, ts...)
		return true
	})
	return out
}

// resolveCallResult resolves the result of a call expression: a concrete type
// (raTypeRef) when the callee's result type is a module type, otherwise the
// handler targets its return statements resolve to.
func resolveCallResult(r *raResolver, rf *raFunc, call *ast.CallExpr, resultIndex, depth int) (*raTypeRef, []handlerTarget, string) {
	if depth <= 0 {
		return nil, nil, "call resolution depth exceeded"
	}
	var callee *raFunc
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		if rp := r.idx[rf.pkg.Rel]; rp != nil {
			callee = rp.funcs["func:"+fun.Name]
		}
	case *ast.SelectorExpr:
		if x, ok := fun.X.(*ast.Ident); ok {
			if x.Name == rf.recvVar && rf.recvType != "" {
				if rp := r.idx[rf.pkg.Rel]; rp != nil {
					callee = rp.funcs[rf.recvType+"."+fun.Sel.Name]
				}
			} else if isImportAlias(rf.sf, x.Name) {
				if pkg2 := pkgForAlias(r.p, rf.sf, x.Name); pkg2 != nil {
					if rp2 := r.idx[pkg2.Rel]; rp2 != nil {
						callee = rp2.funcs["func:"+fun.Sel.Name]
					}
				}
			} else if tr, ok, _ := resolveValueType(r, rf, x, depth-1); ok {
				if rp2 := r.idx[tr.pkg.Rel]; rp2 != nil {
					callee = rp2.funcs[tr.typeName+"."+fun.Sel.Name]
				}
			}
		}
	}
	if callee == nil {
		return nil, nil, "callee not resolved"
	}
	results := resultTypeExprs(callee.fd)
	if resultIndex >= len(results) {
		return nil, nil, "result index out of range for " + callee.key
	}
	if tr, ok := concreteTypeRef(r, callee.pkg, callee.sf, results[resultIndex]); ok {
		return &tr, nil, ""
	}
	ts := followReturnTargets(r, callee, resultIndex, depth-1)
	if len(ts) > 0 {
		return nil, ts, ""
	}
	return nil, nil, "call " + callee.key + " returns no concrete handler"
}

func isImportAlias(sf *SourceFile, name string) bool {
	_, ok := aliasPath(sf)[name]
	return ok
}

// resolveHandlerTargets resolves a handler expression (registration argument,
// returned value, or method reference) to its concrete handler target(s).
func resolveHandlerTargets(r *raResolver, rf *raFunc, expr ast.Expr, depth int) ([]handlerTarget, string) {
	if depth <= 0 {
		return nil, "handler resolution depth exceeded"
	}
	switch e := expr.(type) {
	case *ast.ParenExpr:
		return resolveHandlerTargets(r, rf, e.X, depth)
	case *ast.UnaryExpr:
		if e.Op == token.AND {
			return resolveHandlerTargets(r, rf, e.X, depth)
		}
	case *ast.FuncLit:
		return []handlerTarget{{kind: "inline", lit: e, rf: rf}}, ""
	case *ast.CompositeLit:
		tr, ok := resolveTypeExpr(r, rf, e.Type)
		if !ok {
			return nil, "composite literal type unresolved"
		}
		return []handlerTarget{{kind: "type", pkgRel: tr.pkg.Rel, typeName: tr.typeName, rf: rf}}, ""
	case *ast.SelectorExpr:
		tr, ok, why := resolveValueType(r, rf, e.X, depth-1)
		if !ok {
			return nil, "method receiver type unresolved: " + why
		}
		rp2 := r.idx[tr.pkg.Rel]
		if rp2 == nil || rp2.funcs[tr.typeName+"."+e.Sel.Name] == nil {
			return nil, "method " + tr.typeName + "." + e.Sel.Name + " not found in " + tr.pkg.Rel
		}
		return []handlerTarget{{kind: "method", pkgRel: tr.pkg.Rel, typeName: tr.typeName, method: e.Sel.Name, rf: rf}}, ""
	case *ast.Ident:
		if rf.recvVar != "" && rf.recvType != "" && e.Name == rf.recvVar {
			return []handlerTarget{{kind: "type", pkgRel: rf.pkg.Rel, typeName: rf.recvType, rf: rf}}, ""
		}
		if pt, ok := findFuncParamType(r, rf, e.Name); ok {
			return []handlerTarget{{kind: "type", pkgRel: pt.pkg.Rel, typeName: pt.typeName, rf: rf}}, ""
		}
		ld := findLocalDecl(rf, e.Name)
		if ld.found {
			if ld.typ != nil {
				if tr, ok := resolveTypeExpr(r, rf, ld.typ); ok {
					return []handlerTarget{{kind: "type", pkgRel: tr.pkg.Rel, typeName: tr.typeName, rf: rf}}, ""
				}
			}
			if ld.rhs != nil {
				switch rhs := ld.rhs.(type) {
				case *ast.CallExpr:
					tr, ts, why := resolveCallResult(r, rf, rhs, ld.resultIndex, depth-1)
					if tr != nil {
						return []handlerTarget{{kind: "type", pkgRel: tr.pkg.Rel, typeName: tr.typeName, rf: rf}}, ""
					}
					if len(ts) > 0 {
						return ts, ""
					}
					return nil, why
				default:
					return resolveHandlerTargets(r, rf, rhs, depth-1)
				}
			}
			// Declared with an interface type (var h http.Handler) and assigned
			// the concrete handler later: follow the assignment.
			if as := findLocalAssign(rf, e.Name); as.found && as.rhs != nil {
				switch rhs := as.rhs.(type) {
				case *ast.CallExpr:
					tr, ts, why := resolveCallResult(r, rf, rhs, as.resultIndex, depth-1)
					if tr != nil {
						return []handlerTarget{{kind: "type", pkgRel: tr.pkg.Rel, typeName: tr.typeName, rf: rf}}, ""
					}
					if len(ts) > 0 {
						return ts, ""
					}
					return nil, why
				default:
					return resolveHandlerTargets(r, rf, rhs, depth-1)
				}
			}
		}
		if tr, ok := findPackageVarDecl(r, rf.pkg, e.Name); ok {
			return []handlerTarget{{kind: "type", pkgRel: tr.pkg.Rel, typeName: tr.typeName, rf: rf}}, ""
		}
		return nil, "variable " + e.Name + " has no resolvable handler type"
	case *ast.CallExpr:
		if sel, ok := e.Fun.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok {
				if imp := aliasPath(rf.sf)[id.Name]; imp == "net/http" && sel.Sel.Name == "HandlerFunc" && len(e.Args) == 1 {
					return resolveHandlerTargets(r, rf, e.Args[0], depth-1)
				}
				// A guard wrapper (Guard.Wrap(handler)) gates the write paths
				// itself; the wrapped handler is still judged on its own reads.
				if sel.Sel.Name == "Wrap" && len(e.Args) == 1 {
					return resolveHandlerTargets(r, rf, e.Args[0], depth-1)
				}
			}
		}
		tr, ts, why := resolveCallResult(r, rf, e, 0, depth-1)
		if tr != nil {
			return []handlerTarget{{kind: "type", pkgRel: tr.pkg.Rel, typeName: tr.typeName, rf: rf}}, ""
		}
		if len(ts) > 0 {
			return ts, ""
		}
		return nil, why
	}
	return nil, "unsupported handler expression"
}

// isMuxTypeExpr reports whether a type expression is *http.ServeMux.
func isMuxTypeExpr(rf *raFunc, expr ast.Expr) bool {
	expr = stripPtrParen(expr)
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "ServeMux" {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && aliasPath(rf.sf)[id.Name] == "net/http"
}

// isMuxReceiver reports whether a Handle/HandleFunc receiver is an HTTP route
// table: out.Routes, wb.Routes, p.Routes, mux, h.mux, m := h.mux,
// http.NewServeMux(), or a *http.ServeMux parameter/local.
func (r *raResolver) isMuxReceiver(rf *raFunc, expr ast.Expr, depth int) bool {
	if depth <= 0 {
		return false
	}
	switch e := expr.(type) {
	case *ast.ParenExpr:
		return r.isMuxReceiver(rf, e.X, depth-1)
	case *ast.SelectorExpr:
		if id, ok := e.X.(*ast.Ident); ok {
			if imp := aliasPath(rf.sf)[id.Name]; imp == "net/http" && e.Sel.Name == "ServeMux" {
				return true
			}
		}
		return strings.EqualFold(e.Sel.Name, "mux") || strings.EqualFold(e.Sel.Name, "routes")
	case *ast.Ident:
		if strings.EqualFold(e.Name, "mux") || strings.EqualFold(e.Name, "routes") {
			return true
		}
		ld := findLocalDecl(rf, e.Name)
		if ld.found {
			if ld.typ != nil && isMuxTypeExpr(rf, ld.typ) {
				return true
			}
			if ld.rhs != nil {
				return r.isMuxReceiver(rf, ld.rhs, depth-1)
			}
		}
		if rf.fd.Type.Params != nil {
			for _, f := range rf.fd.Type.Params.List {
				for _, n := range f.Names {
					if n.Name == e.Name && isMuxTypeExpr(rf, f.Type) {
						return true
					}
				}
			}
		}
	case *ast.CallExpr:
		if sel, ok := e.Fun.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok && aliasPath(rf.sf)[id.Name] == "net/http" && sel.Sel.Name == "NewServeMux" {
				return true
			}
		}
	}
	return false
}

// scanRouteRegistrations finds every http route-table registration and resolves
// its handler expression.
func scanRouteRegistrations(r *raResolver) []routeRegistration {
	var out []routeRegistration
	for _, pkg := range r.p.Packages {
		class := ClassOf(pkg.Rel)
		switch class {
		case ClassAssembly, ClassCapability, ClassModules, ClassCmd:
		default:
			continue
		}
		rp := r.idx[pkg.Rel]
		if rp == nil {
			continue
		}
		for _, sf := range pkg.Files {
			if isGeneratedSource(sf) {
				continue
			}
			for _, d := range sf.AST.Decls {
				fd, ok := d.(*ast.FuncDecl)
				if !ok || fd.Body == nil {
					continue
				}
				rf := rp.funcs[raFuncKey(fd)]
				if rf == nil {
					rf = &raFunc{fd: fd, sf: sf, pkg: pkg, recvType: recvTypeName(fd), recvVar: recvVarName(fd), key: raFuncKey(fd)}
				}
				ast.Inspect(fd.Body, func(n ast.Node) bool {
					call, ok := n.(*ast.CallExpr)
					if !ok {
						return true
					}
					sel, ok := call.Fun.(*ast.SelectorExpr)
					if !ok || (sel.Sel.Name != "Handle" && sel.Sel.Name != "HandleFunc") || len(call.Args) != 2 {
						return true
					}
					if !r.isMuxReceiver(rf, sel.X, 6) {
						return true
					}
					reg := routeRegistration{
						file:        sf.Rel,
						line:        lineOf(sf, call),
						pattern:     patternText(sf, call.Args[0]),
						handlerExpr: rexprText(sf, call.Args[1]),
						inlineRF:    rf,
						inlinePkg:   rp,
					}
					if lit, ok := call.Args[1].(*ast.FuncLit); ok {
						reg.targets = []handlerTarget{{kind: "inline", lit: lit, rf: rf}}
					} else {
						ts, why := resolveHandlerTargets(r, rf, call.Args[1], 8)
						reg.targets = ts
						reg.unresolved = why
					}
					out = append(out, reg)
					return true
				})
			}
		}
	}
	return out
}

// inlineBodyAuthorized reports whether an inline handler body calls an
// authorization primitive or an authorized helper of its package.
func inlineBodyAuthorized(rp *raPackage, rf *raFunc, lit *ast.FuncLit) bool {
	if lit == nil || lit.Body == nil {
		return false
	}
	found := false
	ast.Inspect(lit.Body, func(n ast.Node) bool {
		if found {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		switch fun := call.Fun.(type) {
		case *ast.Ident:
			if routeAuthPrimitiveNames[fun.Name] {
				found = true
				return false
			}
			if key := "func:" + fun.Name; rp.funcs[key] != nil && rp.reach[key] {
				found = true
				return false
			}
		case *ast.SelectorExpr:
			name := fun.Sel.Name
			if id, ok := fun.X.(*ast.Ident); ok && rf.recvVar != "" && id.Name == rf.recvVar {
				if key := rf.recvType + "." + name; rp.funcs[key] != nil && rp.reach[key] {
					found = true
					return false
				}
			}
			if routeAuthPrimitiveNames[name] {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

// routeAuthCandidates returns the full candidate list: (1) every ServeHTTP
// dispatch leaf that reaches no authorization primitive, and (2) every route
// registration whose resolved handler reaches none or cannot be resolved.
func routeAuthCandidates(p *Project, idx map[string]*raPackage, pubs map[string]string) []routeAuthCandidate {
	r := &raResolver{p: p, idx: idx, pubs: pubs}
	byKey := map[string]routeAuthCandidate{}
	add := func(c routeAuthCandidate) {
		if c.Key == "" {
			return
		}
		if _, seen := byKey[c.Key]; seen {
			return
		}
		byKey[c.Key] = c
	}

	pkgRels := make([]string, 0, len(idx))
	for rel := range idx {
		pkgRels = append(pkgRels, rel)
	}
	sort.Strings(pkgRels)
	for _, rel := range pkgRels {
		rp := idx[rel]
		keys := make([]string, 0, len(rp.funcs))
		for k := range rp.funcs {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			rf := rp.funcs[k]
			if rf.recvType == "" || !strings.HasSuffix(k, ".ServeHTTP") {
				continue
			}
			for _, c := range checkEntry(rp, rf, map[string]bool{}) {
				add(c)
			}
		}
	}

	for _, reg := range scanRouteRegistrations(r) {
		routeKey := "route:" + reg.file + "#" + reg.pattern
		if reg.unresolved != "" && len(reg.targets) == 0 {
			add(routeAuthCandidate{
				Key:    routeKey,
				File:   reg.file,
				Line:   reg.line,
				Detail: fmt.Sprintf("route %q -> %s: handler target unresolved (%s)", reg.pattern, reg.handlerExpr, reg.unresolved),
			})
			continue
		}
		if len(reg.targets) == 0 {
			add(routeAuthCandidate{
				Key:    routeKey,
				File:   reg.file,
				Line:   reg.line,
				Detail: fmt.Sprintf("route %q -> %s: handler target unresolved", reg.pattern, reg.handlerExpr),
			})
			continue
		}
		for _, t := range reg.targets {
			switch t.kind {
			case "inline":
				if !inlineBodyAuthorized(reg.inlinePkg, reg.inlineRF, t.lit) {
					add(routeAuthCandidate{
						Key:    routeKey,
						File:   reg.file,
						Line:   reg.line,
						Detail: fmt.Sprintf("route %q -> inline handler reaches no authorization primitive", reg.pattern),
					})
				}
			case "type":
				rp2 := idx[t.pkgRel]
				if rp2 == nil || rp2.funcs[t.typeName+".ServeHTTP"] == nil {
					add(routeAuthCandidate{
						Key:    routeKey,
						File:   reg.file,
						Line:   reg.line,
						Detail: fmt.Sprintf("route %q -> %s: type %s#%s has no ServeHTTP method", reg.pattern, reg.handlerExpr, t.pkgRel, t.typeName),
					})
					continue
				}
				for _, c := range checkEntry(rp2, rp2.funcs[t.typeName+".ServeHTTP"], map[string]bool{}) {
					add(c)
				}
			case "method":
				rp2 := idx[t.pkgRel]
				if rp2 == nil || rp2.funcs[t.typeName+"."+t.method] == nil {
					add(routeAuthCandidate{
						Key:    routeKey,
						File:   reg.file,
						Line:   reg.line,
						Detail: fmt.Sprintf("route %q -> %s: method %s#%s.%s not found", reg.pattern, reg.handlerExpr, t.pkgRel, t.typeName, t.method),
					})
					continue
				}
				for _, c := range checkEntry(rp2, rp2.funcs[t.typeName+"."+t.method], map[string]bool{}) {
					add(c)
				}
			}
		}
	}

	out := make([]routeAuthCandidate, 0, len(byKey))
	for _, c := range byKey {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].File != out[j].File {
			return out[i].File < out[j].File
		}
		if out[i].Line != out[j].Line {
			return out[i].Line < out[j].Line
		}
		return out[i].Key < out[j].Key
	})
	return out
}

// openRouteAuthCandidates returns the candidates not cleared by the
// public-route ledger.
func openRouteAuthCandidates(p *Project) []routeAuthCandidate {
	idx := buildRouteAuthIndex(p)
	pubs := loadRouteAuthPublicLedger(p)
	all := routeAuthCandidates(p, idx, pubs)
	out := make([]routeAuthCandidate, 0, len(all))
	for _, c := range all {
		if _, cleared := pubs[c.Key]; cleared {
			continue
		}
		out = append(out, c)
	}
	return out
}

// g5RouteAuth projects open candidates into Findings for triage tests only.
// It is NOT registered in rules(): since 2026-12-28 route authorization is a
// hard property no longer, and only the G5-OBS-ROUTE-AUTH advisory runs.
func g5RouteAuth(p *Project) []Finding {
	cands := openRouteAuthCandidates(p)
	out := make([]Finding, 0, len(cands))
	for _, c := range cands {
		out = append(out, Finding{
			Rule:   ruleRouteAuth,
			Path:   c.File,
			Line:   c.Line,
			Detail: c.Detail + " (public-route ledger key: " + c.Key + ")",
		})
	}
	return out
}

// runRouteAuthAdvisory emits the non-failing observe notes for the route
// authorization candidates not yet cleared by the public-route ledger.
func runRouteAuthAdvisory(p *Project, scope string) {
	for _, note := range routeAuthAdvisoryNotes(p, scope) {
		observe("%s: %s", obsRouteAuth, note)
	}
}

// routeAuthAdvisoryNotes renders the observe notes (pure, so tests can assert
// on them without stdout redirection).
func routeAuthAdvisoryNotes(p *Project, scope string) []string {
	prefix := strings.Trim(scope, "/")
	var out []string
	for _, c := range openRouteAuthCandidates(p) {
		if prefix != "" && !strings.HasPrefix(c.File, prefix) {
			continue
		}
		out = append(out, fmt.Sprintf("candidate (候选): %s:%d: %s [ledger key: %s]", c.File, c.Line, c.Detail, c.Key))
	}
	return out
}