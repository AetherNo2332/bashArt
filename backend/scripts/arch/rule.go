package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"sort"
	"strings"
)

func fmtStr(format string, args ...any) string { return fmt.Sprintf(format, args...) }

// Finding is one guard violation. Zero findings is the only accepted state.
type Finding struct {
	Rule   string `json:"rule"`
	Path   string `json:"path"`
	Line   int    `json:"line"`
	Detail string `json:"detail"`
}

func (f Finding) String() string {
	if f.Line > 0 {
		return f.Rule + " " + f.Path + ":" + itoa(f.Line) + ": " + f.Detail
	}
	return f.Rule + " " + f.Path + ": " + f.Detail
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [12]byte
	i := len(b)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// Rule is one named guard.
type Rule struct {
	ID   string
	Desc string
	Run  func(*Project) []Finding
}

// rules returns the day-0 guards plus the property guards added by the
// capability-safety ruling and no-polling guard, in execution order.
func rules() []Rule {
	return []Rule{
		{"G1", "export-surface: api kind whitelist (no ORM/exported funcs), facade purity, one New; export counts advisory (observe only)", g1ExportSurface},
		{"G2", "import-graph: cross-domain edges only to .../api, foundation depends on nothing business", g2ImportGraph},
		{"G2-outbound", "outbound-url: hand-written url.Parse + .Scheme/.User/.Hostname() checks must import foundation/outbound (surface/http excluded)", g2Outbound},
		{"G2-redact", "redaction: regexp.Compile/MustCompile literals may not carry a second credential word list (use foundation/redact)", g2Redact},
		{"G3", "deps-refs: interfaces declared in api/deps.go may only be referenced by assembly/, module.go and api/contracttest", g3DepsRefs},
		{"G4", "no-global-state: no init/vars/sync.Once/option injection; New(Deps) only", g4NoGlobalState},
		{"G5", "subpackage-discipline: flat invariant subpackages, pure facade, edges, tx/log/config/test red lines", g5SubpackageDiscipline},
		{"G5-template", "local-adapter-template: no WrapSQL/sqlDB/sqlTx func/type/var redeclared outside foundation/sqldb", g5LocalTemplate},
		{"G5-rebind", "rebind-sink: capability/modules production code may not call sqltext.Rebind (sqldb/migrations own the rebound execution)", g5RebindCall},
		{"G5-dialect", "dialect-branch: stores must not branch on dialect constants or write raw FOR UPDATE; bool/time/lock go through sqldb API, except annotated //arch:allow-dialect-branch:", g5DialectBranch},
		{"G5-dialect-string", "dialect-string-reskin: stores must not decide dialect by comparing hand-typed \"postgres\"/\"sqlite\" literals (the constant-based G5-dialect cannot see a rename)", g5DialectStringCompare},
		{"G5-dialect-rawn", "dialect-raw-placeholder: no raw $n placeholder in production SQL literals; '?' is rebound once inside foundation/sqldb", g5RawDollarPlaceholder},
		{"G5-rebind-reskin", "rebind-reskin: no hand-rolled ?->$n rebinding outside foundation/sqltext (a renamed Rebind copy)", g5RebindReskin},
		{"G5-unique-sink", "unique-sink: single uniqueness-violation predicate in foundation/sqltext; no second driver-code implementation, sqldb re-export stays a pure delegate", g5UniqueSink},
		{"G5-IO-ROSTER", "io-roster: internal/ may not import an IO capability sibling (store/billing/assets/task/generation/audit/eventbus/policysettings/identity/db/sql); a registered DAG edge does not authorize an IO capability", g5IORoster},
		{"G5-SUB-HTTP", "sub-http: an invariant subpackage root may not import net/http; the only allowed reference is the transport-neutral http.SameSite* value", g5SubHTTP},
		{"G5-SQL-SINK", "sql-sink: SQL statement literals live in store/ only; the invariant layer receives values through Deps", g5SQLSink},
		{"G5-GEN-MARK", "gen-mark: a file named like a generated artifact must carry the // Code generated ... DO NOT EDIT. marker", g5GenMark},
		{"G5-PS-API-FREEZE", "policysettings-api-freeze: capability/policysettings/api exports only generic KV vocabulary; stock consumer-specific types/constants are frozen in scripts/arch/policysettings-consumer-legacy.txt", g5PSAPIFreeze},
		{"G5-PS-KEY-SOURCE", "policysettings-key-source: every assembly KeySpec key has exactly one exported Key*/SettingKey* api constant; stock foreign built-in keys and storage literals are frozen; no bare key literals in capability/modules, policysettings self, assembly or cmd", g5PSKeySource},
		{"G5-PS-RUNTIME-FREEZE", "runtime-policy-freeze: production .go references to runtime_policy / RuntimePolicy* are frozen to scripts/arch/runtime-policy-allowlist.txt; no new references (OD-2026-12-23-13)", g5PSRuntimeFreeze},
		{"G5-PS-CONSUMER-INDEX", "policysettings-consumer-index: every (policy key, consumer domain) pair must be declared in scripts/arch/policysettings-consumers.txt; the computed index and the ledger must match in both directions", g5PSConsumerIndex},
		{"G5-PS-WIRED-PORT", "policysettings-wired-port: every declared Key*/SettingKey* api key must be catalogued (assembly KeySpec or policysettings built-in) and read/injected outside the catalogue literal, alias re-exports, contracttest and tests (DEBT-ADMIN-WIRING-01)", g5PSWiredPort},
		{"G5-AUDIT-VOCAB", "audit-vocab: audit entry TargetType/Result/Action and metadata keys must reference foundation/audit (or owning api/) constants, not bare literals; stock literals are frozen in scripts/arch/audit-vocab-legacy.txt", g5AuditVocab},
		{"G5-DECL-STALE", "declaration-staleness: every cross-end declaration list's byte-level stale check is registered and run by --decl (DEBT-DECL-01)", g5DeclStaleReport},
		{"G6", "migration-ownership: one owner prefix per file, no cross-domain REFERENCES/FOREIGN KEY", g6MigrationOwnership},
		{"G6-sql-owner", "sql-owner: SQL in a domain's production code may only name tables that domain owns in migrations/ownership.txt", g6SQLOwner},
		{"G8-error-hygiene", "error-hygiene: no string matching on *.Error(), no direct err ==/!= Err*, errclass.Code callers need errclass.* sentinels", g8ErrorHygiene},
		{"G7", "isolated-build: build + race-test each capability/foundation/modules package separately (--isolated)", g7IsolatedBuildReport},
		{"G8", "no-polling: capability/ and modules/ must not run time.Ticker/Tick/After/NewTimer/AfterFunc polling loops (publish/consume via eventbus); roster: capability/generation/polling/", g8NoPolling},
		{"G5-ROUTE-AUTH", "route-auth: every registered route -> handler -> ServeHTTP dispatch leaf must reach an authorization primitive (userID/adminActor/adminActorAuthFirst/authorize/Authorize/principal/VerifyPlatformAuth); public routes need an explicit scripts/arch/route-auth-public.txt line with a reason", g5RouteAuth},
		{ruleDuplicateWireShape, "duplicate-wire-dto: exported wire DTO structs (explicit json tag) may not redeclare the same exported field shape across capability/modules api/ packages; keep one owning api/ declaration and alias it (X13)", g5DuplicateWireShape},
	}
}

// preSubpackageRuleIDs are the hard rules that existed before the
// subpackage/file-level property guards were added. Every hard rule registered
// in rules() outside this set must ship a "write wrong -> red, delete ->
// green" fixture; the guard test suite enforces that
// (TestHardRules_EveryHardRuleHasFixture).
var preSubpackageRuleIDs = map[string]bool{
	"G1": true, "G2": true, "G2-outbound": true, "G2-redact": true,
	"G3": true, "G4": true, "G5": true, "G5-template": true,
	"G5-rebind": true, "G5-dialect": true, "G5-dialect-string": true,
	"G5-dialect-rawn": true, "G5-rebind-reskin": true, "G5-unique-sink": true,
	"G6": true, "G6-sql-owner": true, "G8-error-hygiene": true,
	"G7": true, "G8": true,
}

// outOfSweepRuleIDs are the hard rules whose real work happens outside the
// static sweep, because it spawns builds and tests: G7 builds and race-tests
// every package (--isolated) and G5-DECL-STALE runs the declaration stale
// checks (--decl). Their fixture requirement is the registry validation in
// declaration_stale_test.go and the isolated-build test, so they are exempt from
// the in-process "write wrong -> red, delete -> green" fixture map — but they
// are still subject to the SKIPPED status below, so a sweep never reports "0"
// for work it did not do.
var outOfSweepRuleIDs = map[string]bool{
	ruleDeclStale: true,
}

// ruleStatus renders the status of one rule in the sweep table.
//
// G7 (the isolated build) does NOT run inside a normal sweep: it spawns a
// build and a race test per package, which a static sweep must never do. The
// rule therefore reports SKIPPED unless --isolated asked for it, so nobody
// reads a "0" as "the isolated build passed".
//
// G5-DECL-STALE reads the same way: its checks are test runs, so it stays
// SKIPPED until --decl asks for them.
func ruleStatus(id string, count int, isolated, decl bool) string {
	if id == ruleIsolatedBuild && !isolated {
		return "SKIPPED (--isolated runs it)"
	}
	if id == ruleDeclStale && !decl {
		return "SKIPPED (--decl runs it)"
	}
	if count > 0 {
		return itoa(count) + " FINDING(S)"
	}
	return "0"
}

// listRulesLines renders the registered rules. The list is derived from the
// registry (rules()), never from a second hand-written id list, so it cannot
// drift away from the rules that actually run.
func listRulesLines() []string {
	registered := rules()
	out := make([]string, 0, len(registered))
	for _, r := range registered {
		out = append(out, r.ID+"\t"+r.Desc)
	}
	return out
}

// filterScope keeps findings under a path prefix and returns them.
func filterScope(fs []Finding, scope string) []Finding {
	if scope == "" {
		return fs
	}
	scope = strings.Trim(scope, "/")
	out := fs[:0:0]
	for _, f := range fs {
		if strings.HasPrefix(f.Path, scope+"/") || f.Path == scope {
			out = append(out, f)
		}
	}
	return out
}

func sortFindings(fs []Finding) {
	sort.SliceStable(fs, func(i, j int) bool {
		if fs[i].Path != fs[j].Path {
			return fs[i].Path < fs[j].Path
		}
		if fs[i].Line != fs[j].Line {
			return fs[i].Line < fs[j].Line
		}
		if fs[i].Rule != fs[j].Rule {
			return fs[i].Rule < fs[j].Rule
		}
		return fs[i].Detail < fs[j].Detail
	})
}

// declKind describes one package-level exported name.
type declKind int

const (
	declType declKind = iota
	declFunc
	declConst
	declVar
)

type decl struct {
	name string
	kind declKind
	node ast.Node
}

// exportedDecls lists the package-level exported names of a file.
func exportedDecls(sf *SourceFile) []decl {
	var out []decl
	for _, d := range sf.AST.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			if d.Recv != nil || !isExported(d.Name.Name) {
				continue
			}
			out = append(out, decl{name: d.Name.Name, kind: declFunc, node: d})
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					if isExported(s.Name.Name) {
						out = append(out, decl{name: s.Name.Name, kind: declType, node: s})
					}
				case *ast.ValueSpec:
					k := declVar
					if d.Tok == token.CONST {
						k = declConst
					}
					for _, n := range s.Names {
						if isExported(n.Name) {
							out = append(out, decl{name: n.Name, kind: k, node: s})
						}
					}
				}
			}
		}
	}
	return out
}

// exportedInterfaces lists exported interface type names of a file.
func exportedInterfaces(sf *SourceFile) []string {
	var out []string
	for _, d := range sf.AST.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range gd.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok || !isExported(ts.Name.Name) {
				continue
			}
			if _, ok := ts.Type.(*ast.InterfaceType); ok {
				out = append(out, ts.Name.Name)
			}
		}
	}
	return out
}

// exportedMethods lists exported method names declared on any receiver.
func exportedMethods(sf *SourceFile) []string {
	var out []string
	for _, d := range sf.AST.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Recv == nil {
			continue
		}
		if isExported(fd.Name.Name) {
			out = append(out, fd.Name.Name)
		}
	}
	return out
}

type importRef struct {
	Path  string
	Alias string
	Name  string // the identifier used in code
	Line  int
}

// imports returns the import references of a file with the identifier used to
// qualify selectors.
func imports(sf *SourceFile) []importRef {
	var out []importRef
	for _, spec := range sf.AST.Imports {
		path := strings.Trim(spec.Path.Value, `"`)
		alias := ""
		if spec.Name != nil {
			alias = spec.Name.Name
		}
		name := alias
		if name == "" {
			name = path
			if i := strings.LastIndexByte(name, '/'); i >= 0 {
				name = name[i+1:]
			}
		}
		out = append(out, importRef{Path: path, Alias: alias, Name: name, Line: sf.Fset.Position(spec.Pos()).Line})
	}
	return out
}

// aliasPath maps the in-file qualifier to its import path.
func aliasPath(sf *SourceFile) map[string]string {
	m := map[string]string{}
	for _, imp := range imports(sf) {
		if imp.Name == "_" || imp.Name == "." {
			continue
		}
		m[imp.Name] = imp.Path
	}
	return m
}

// forEachSelector calls fn for every selector expression with its resolved
// import path ("" when the qualifier is not an import).
func forEachSelector(sf *SourceFile, fn func(sel *ast.SelectorExpr, importPath string)) {
	alias := aliasPath(sf)
	ast.Inspect(sf.AST, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		id, ok := sel.X.(*ast.Ident)
		if !ok {
			return true
		}
		fn(sel, alias[id.Name])
		return true
	})
}

// forEachCall calls fn for every call whose callee is a selector. chained is true
// when the receiver is itself a selector or call (t.deps.DB.Begin()), which is
// exactly the shape a shallow matcher misses.
func forEachCall(sf *SourceFile, fn func(call *ast.CallExpr, importPath, name string, chained bool)) {
	alias := aliasPath(sf)
	ast.Inspect(sf.AST, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		switch recv := sel.X.(type) {
		case *ast.Ident:
			fn(call, alias[recv.Name], sel.Sel.Name, false)
		case *ast.SelectorExpr, *ast.CallExpr, *ast.IndexExpr, *ast.ParenExpr, *ast.TypeAssertExpr:
			fn(call, "", sel.Sel.Name, true)
		}
		return true
	})
}

// structTypes indexes struct type declarations by name.
func structTypes(sf *SourceFile) map[string]*ast.StructType {
	out := map[string]*ast.StructType{}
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
			if st, ok := ts.Type.(*ast.StructType); ok {
				out[ts.Name.Name] = st
			}
		}
	}
	return out
}

// fieldTypePath resolves the imported package a field type comes from.
func fieldTypePath(expr ast.Expr, alias map[string]string) (importPath, typeName string, ok bool) {
	if star, isStar := expr.(*ast.StarExpr); isStar {
		expr = star.X
	}
	sel, isSel := expr.(*ast.SelectorExpr)
	if !isSel {
		return "", "", false
	}
	id, isID := sel.X.(*ast.Ident)
	if !isID {
		return "", "", false
	}
	path := alias[id.Name]
	if path == "" {
		return "", sel.Sel.Name, false
	}
	return path, sel.Sel.Name, true
}

// lineOf returns the 1-based line of a node inside its file.
func lineOf(sf *SourceFile, node ast.Node) int {
	return sf.Fset.Position(node.Pos()).Line
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}
