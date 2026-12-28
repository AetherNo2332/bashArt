package main

import (
	"go/ast"
	"go/token"
	"sort"
	"strings"
)

// policysettings consumer-contract and policy-key guards (2026-12-23).
//
// Ruling: docs/design/gen2/admin-settings-capability-policy-2026-12-23.md
// (OD-2026-12-23-13). Policy definitions (keys, DTOs, validation, defaults)
// belong to the capability that owns the policy; policysettings is generic KV
// persistence + revision CAS + audit + fail-closed snapshot + read-only
// catalogue only. These four guards freeze the stock migration surface with
// explicit ledgers and make any new consumer-specific surface red.

const (
	rulePSAPIFreeze     = "G5-PS-API-FREEZE"
	rulePSKeySource     = "G5-PS-KEY-SOURCE"
	rulePSRuntimeFreeze = "G5-PS-RUNTIME-FREEZE"
	rulePSConsumerIndex = "G5-PS-CONSUMER-INDEX"

	psAPIDir          = "capability/policysettings/api"
	psAPISection      = "policysettings-consumer-legacy"
	psKeySection      = "policysettings-key-legacy"
	psRuntimeSection  = "runtime-policy-allowlist"
	psConsumerSection = "policysettings-consumers"
)

// psGenericAPITypes are generic KV / persistence-port / key-catalogue
// vocabulary that any api/ contract may legitimately declare; they are NOT
// consumer-specific policy DTOs and therefore never need a freeze entry:
//   - Deps / Store / Values: every capability api declares its own Deps and
//     persistence ports (Store/Values); the same name in two api packages is
//     the normal port shape, not a duplicated policy contract.
//   - PolicysettingsSnapshot: the generic multi-key read value (a requested key
//     missing from Values is a configuration hole), not a business policy DTO.
//   - CredentialCodec: the transport-neutral seal/open port shared with
//     capability/assets/api.
//   - KeySpec / Setting / KeyDescriptor: the generic key-catalogue vocabulary
//     (catalogue entry, one KV row, read-only catalogue projection). The newly
//     added catalog DTO KeyDescriptor and the KeySpec.Owner field are generic
//     catalogue metadata and must not be mistaken for a consumer policy DTO.
var psGenericAPITypes = map[string]bool{
	"Deps":                   true,
	"Store":                  true,
	"Values":                 true,
	"PolicysettingsSnapshot": true,
	"CredentialCodec":        true,
	"KeySpec":                true,
	"Setting":                true,
	"KeyDescriptor":          true,
}

// psGenericAPIConsts are generic contract constants (the snapshot fan-out cap).
var psGenericAPIConsts = map[string]bool{
	"MaxSnapshotKeys": true,
}

const (
	detailPSAPIConsumerType        = "exported type %q in capability/policysettings/api is consumer-specific and not frozen: policy DTOs belong to their owning capability api/ (OD-2026-12-23-13); move it in B3 or list it in " + guardLedgerFile + " (" + psAPISection + " section)"
	detailPSAPIConsumerTypeCollide = "exported type %q in capability/policysettings/api is consumer-specific and collides with the same exported type in %s; it is not frozen — move it to the owning capability api/ (OD-2026-12-23-13)"
	detailPSAPIConsumerConst       = "exported constant %q in capability/policysettings/api is not frozen: new policy keys/constants must live in the owning capability api/ (OD-2026-12-23-13); list only stock entries in " + guardLedgerFile + " (" + psAPISection + " section)"
	detailPSKeyUnresolved          = "cannot resolve the Key expression of a policysettingsapi.KeySpec in assembly: the key must resolve to an exported Key*/SettingKey* constant declared in a capability/*/api or modules/*/api package"
	detailPSKeyNotSingle           = "custom policy key %q has %d exported Key*/SettingKey* declaration(s) in capability/*/api or modules/*/api (want exactly one): %s"
	detailPSBuiltinForeign         = "policysettings built-in key %q is owned by %q and is not frozen in " + guardLedgerFile + " (" + psKeySection + " section): foreign built-in keys are stock-only; do not add new ones"
	detailPSBareConsumerLiteral    = "bare policysettings key literal %q in consumer code: reference the owning api/ constant instead of a string literal"
	detailPSAssemblyStorageLiteral = "bare storage key literal %q in assembly is not frozen: storage.system / storage.setting. literals are legacy-only in " + guardLedgerFile + " (" + psKeySection + " section)"
	detailPSRuntimeRef             = "runtime_policy reference (%s) outside the freeze allowlist (" + guardLedgerFile + " " + psRuntimeSection + " section): runtime_policy is retiring (OD-2026-12-23-13); do not add new references"
	detailPSNewConsumer            = "new consumer %q of policy key %q is not declared in " + guardLedgerFile + " (" + psConsumerSection + " section) (OD-2026-12-23-13: the pair must be reviewed and frozen)"
	detailPSStaleConsumer          = "stale consumer %q of policy key %q is declared but no code references it; remove the ledger line"
)

// psIsAPIDir reports whether rel is a capability/*/api or modules/*/api dir.
func psIsAPIDir(rel string) bool {
	d := DomainRoot(rel)
	return d != "" && rel == d+"/api"
}

// psReadLedgerLines reads one section of guardLedgerFile and returns its
// non-empty lines with trailing inline `# ...` annotations stripped.
func psReadLedgerLines(p *Project, section string) []string {
	var out []string
	for _, line := range readLedgerSection(p, section) {
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}

func psReadLineSet(p *Project, section string) map[string]bool {
	out := map[string]bool{}
	for _, line := range psReadLedgerLines(p, section) {
		out[line] = true
	}
	return out
}

// psReadAPILegacy reads the freeze ledger of G5-PS-API-FREEZE: each entry is
// "<kind> <name>" (kind is "type" or "const"); trailing "# ..." annotations
// name the owning capability and the B3 migration batch.
func psReadAPILegacy(p *Project) map[string]bool {
	out := map[string]bool{}
	for _, line := range psReadLedgerLines(p, psAPISection) {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		out[fields[0]+" "+fields[1]] = true
	}
	return out
}

// --- G5-PS-API-FREEZE -------------------------------------------------------

func g5PSAPIFreeze(p *Project) []Finding {
	var out []Finding
	legacy := psReadAPILegacy(p)
	collisions := psOtherAPIExportedTypes(p)
	pkg := p.Package(psAPIDir)
	if pkg == nil {
		return nil
	}
	for _, sf := range pkg.Files {
		for _, d := range exportedDecls(sf) {
			switch d.kind {
			case declType:
				if psGenericAPITypes[d.name] {
					continue
				}
				if legacy["type "+d.name] {
					continue
				}
				detail := fmtStr(detailPSAPIConsumerType, d.name)
				if pkgs := collisions[d.name]; len(pkgs) > 0 {
					detail = fmtStr(detailPSAPIConsumerTypeCollide, d.name, strings.Join(pkgs, ", "))
				}
				out = append(out, Finding{Rule: rulePSAPIFreeze, Path: sf.Rel, Line: lineOf(sf, d.node), Detail: detail})
			case declConst:
				if psGenericAPIConsts[d.name] {
					continue
				}
				if legacy["const "+d.name] {
					continue
				}
				out = append(out, Finding{Rule: rulePSAPIFreeze, Path: sf.Rel, Line: lineOf(sf, d.node),
					Detail: fmtStr(detailPSAPIConsumerConst, d.name)})
			}
		}
	}
	return out
}

// psOtherAPIExportedTypes maps every exported type name declared by another
// capability/*/api or modules/*/api package to the packages declaring it.
func psOtherAPIExportedTypes(p *Project) map[string][]string {
	out := map[string][]string{}
	for _, pkg := range p.Packages {
		if !psIsAPIDir(pkg.Rel) || pkg.Rel == psAPIDir {
			continue
		}
		for _, sf := range pkg.Files {
			for _, d := range exportedDecls(sf) {
				if d.kind != declType {
					continue
				}
				out[d.name] = append(out[d.name], pkg.Rel)
			}
		}
	}
	for name, pkgs := range out {
		sort.Strings(pkgs)
		out[name] = pkgs
	}
	return out
}

// --- G5-PS-KEY-SOURCE -------------------------------------------------------

// psKeyLegacy is the freeze ledger of the key single-source rule.
type psKeyLegacy struct {
	builtinKeys map[string]bool // policysettings built-in keys owned by others
	customKeys  map[string]bool // stock assembly custom keys frozen as-is
	literals    map[string]bool // "assembly/<file> <literal>" storage literals
}

func psReadKeyLegacy(p *Project) psKeyLegacy {
	l := psKeyLegacy{
		builtinKeys: map[string]bool{},
		customKeys:  map[string]bool{},
		literals:    map[string]bool{},
	}
	for _, line := range psReadLedgerLines(p, psKeySection) {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		switch fields[0] {
		case "builtin":
			l.builtinKeys[fields[1]] = true
		case "custom":
			l.customKeys[fields[1]] = true
		case "literal":
			if len(fields) >= 3 {
				l.literals[fields[1]+" "+fields[2]] = true
			}
		}
	}
	return l
}

type psKeyDecl struct {
	pkg  string
	name string
	file string
	line int
}

type psKeyUse struct {
	key      string
	file     string
	line     int
	resolved bool
}

type psBuiltinKey struct {
	key   string
	owner string
	file  string
	line  int
}

func g5PSKeySource(p *Project) []Finding {
	var out []Finding
	legacy := psReadKeyLegacy(p)
	apiKeys := psAPIKeyConsts(p)
	uses := psAssemblyKeySpecKeys(p)

	// 1. Every custom key passed through assembly KeySpec{Key: ...} must have
	// exactly one exported Key*/SettingKey* declaration in an api/ package.
	for _, u := range uses {
		if !u.resolved {
			out = append(out, Finding{Rule: rulePSKeySource, Path: u.file, Line: u.line, Detail: detailPSKeyUnresolved})
			continue
		}
		decls := apiKeys[u.key]
		if len(decls) == 1 || legacy.customKeys[u.key] {
			continue
		}
		out = append(out, Finding{Rule: rulePSKeySource, Path: u.file, Line: u.line,
			Detail: fmtStr(detailPSKeyNotSingle, u.key, len(decls), psFormatKeyDecls(decls))})
	}

	// 2. policysettings built-in keys owned by another capability are frozen:
	// the stock rows are allowed, any new foreign built-in key is red.
	for _, b := range psPolicysettingsBuiltinKeys(p) {
		if b.owner == "" || b.owner == "policysettings" || legacy.builtinKeys[b.key] {
			continue
		}
		out = append(out, Finding{Rule: rulePSKeySource, Path: b.file, Line: b.line,
			Detail: fmtStr(detailPSBuiltinForeign, b.key, b.owner)})
	}

	// 3. capability/** and modules/** production code may not use bare string
	// literals of a known policy key; the owning api/ constant is the one source.
	// The policysettings self package is in scope too: its own builtin catalogue
	// references the owning api/ constants; only the frozen stock storage keys
	// survive as literals, covered by the ledger lanes.
	known := psKnownPolicyKeys(p, apiKeys, uses)
	out = append(out, psConsumerLiteralFindings(p, known, legacy)...)

	// 4. The composition roots (assembly/, cmd/) are consumers too: a bare
	// literal of a known policy key is red wherever it appears (KeySpec Key,
	// comparison, map key, read path), and the stock storage literals are the
	// only frozen ones.
	out = append(out, psCompositionRootBareKeyFindings(p, known, legacy)...)
	return out
}

// psAPIKeyConsts indexes every exported Key*/SettingKey* string constant of
// every capability/*/api and modules/*/api package by its value.
func psAPIKeyConsts(p *Project) map[string][]psKeyDecl {
	out := map[string][]psKeyDecl{}
	for _, pkg := range p.Packages {
		if !psIsAPIDir(pkg.Rel) {
			continue
		}
		consts := packageStringConsts(pkg)
		for _, sf := range pkg.Files {
			for _, d := range exportedDecls(sf) {
				if d.kind != declConst {
					continue
				}
				if !psIsKeyConstName(d.name) {
					continue
				}
				v, ok := consts[d.name]
				if !ok {
					continue
				}
				out[v] = append(out[v], psKeyDecl{pkg: pkg.Rel, name: d.name, file: sf.Rel, line: lineOf(sf, d.node)})
			}
		}
	}
	return out
}

// psIsKeyConstName reports whether name is an exported setting-key constant:
// Key* (policysettings and other capabilities) or SettingKey* (affiliate).
// The owning api package's Key*/SettingKey* constant is the single declaration
// of a policy key. The prefix is what makes the declaration discoverable from
// the AST alone: a stock key declared under any other name cannot be tied to
// its key value by name, so it would have to be frozen in the legacy ledger
// instead of being found automatically. Keys never rely on that escape hatch.
func psIsKeyConstName(name string) bool {
	return strings.HasPrefix(name, "Key") || strings.HasPrefix(name, "SettingKey")
}

func psFormatKeyDecls(decls []psKeyDecl) string {
	if len(decls) == 0 {
		return "(none declared)"
	}
	parts := make([]string, 0, len(decls))
	for _, d := range decls {
		parts = append(parts, d.pkg+"."+d.name+" ("+d.file+":"+itoa(d.line)+")")
	}
	return strings.Join(parts, ", ")
}

func psKnownPolicyKeys(p *Project, apiKeys map[string][]psKeyDecl, uses []psKeyUse) map[string]bool {
	known := map[string]bool{}
	for k := range apiKeys {
		known[k] = true
	}
	for _, b := range psPolicysettingsBuiltinKeys(p) {
		if b.key != "" {
			known[b.key] = true
		}
	}
	for _, u := range uses {
		if u.resolved && u.key != "" {
			known[u.key] = true
		}
	}
	known["storage.system"] = true
	known["storage.setting."] = true
	return known
}

func psIsKeySpecType(expr ast.Expr) bool {
	if expr == nil {
		return false
	}
	switch e := unparenExpr(expr).(type) {
	case *ast.Ident:
		return e.Name == "KeySpec"
	case *ast.SelectorExpr:
		return e.Sel.Name == "KeySpec"
	}
	return false
}

func psResolveStringExpr(p *Project, sf *SourceFile, pkg *Package, expr ast.Expr) (string, bool) {
	if expr == nil {
		return "", false
	}
	switch e := unparenExpr(expr).(type) {
	case *ast.BasicLit:
		if e.Kind == token.STRING {
			return unquoteGoString(e.Value)
		}
	case *ast.Ident:
		if pkg != nil {
			if v, ok := packageStringConsts(pkg)[e.Name]; ok {
				return v, true
			}
		}
	case *ast.SelectorExpr:
		id, ok := e.X.(*ast.Ident)
		if !ok {
			return "", false
		}
		target := p.PackageByImport(aliasPath(sf)[id.Name])
		if target == nil {
			return "", false
		}
		if v, ok := packageStringConsts(target)[e.Sel.Name]; ok {
			return v, true
		}
	}
	return "", false
}

func psExtractKeySpecKey(p *Project, sf *SourceFile, pkg *Package, cl *ast.CompositeLit) (psKeyUse, bool) {
	for _, elt := range cl.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		id, ok := kv.Key.(*ast.Ident)
		if !ok || id.Name != "Key" {
			continue
		}
		val, resolved := psResolveStringExpr(p, sf, pkg, kv.Value)
		return psKeyUse{key: val, file: sf.Rel, line: lineOf(sf, kv), resolved: resolved}, true
	}
	return psKeyUse{}, false
}

// psAssemblyKeySpecKeys collects every KeySpec{Key: ...} literal under
// assembly/, including the elided element form inside []policysettingsapi.KeySpec.
func psAssemblyKeySpecKeys(p *Project) []psKeyUse {
	var out []psKeyUse
	for _, pkg := range p.Packages {
		if pkg.Rel != "assembly" && !strings.HasPrefix(pkg.Rel, "assembly/") {
			continue
		}
		for _, sf := range pkg.Files {
			ast.Inspect(sf.AST, func(n ast.Node) bool {
				cl, ok := n.(*ast.CompositeLit)
				if !ok {
					return true
				}
				if psIsKeySpecType(cl.Type) {
					if use, ok := psExtractKeySpecKey(p, sf, pkg, cl); ok {
						out = append(out, use)
					}
					return false
				}
				if at, ok := cl.Type.(*ast.ArrayType); ok && psIsKeySpecType(at.Elt) {
					for _, elt := range cl.Elts {
						inner, ok := elt.(*ast.CompositeLit)
						if !ok {
							continue
						}
						if use, ok := psExtractKeySpecKey(p, sf, pkg, inner); ok {
							out = append(out, use)
						}
					}
					return false
				}
				return true
			})
		}
	}
	return out
}

func psExtractBuiltin(p *Project, sf *SourceFile, pkg *Package, cl *ast.CompositeLit) (psBuiltinKey, bool) {
	b := psBuiltinKey{file: sf.Rel, line: lineOf(sf, cl)}
	foundKey := false
	for _, elt := range cl.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		id, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		switch id.Name {
		case "Key":
			v, ok := psResolveStringExpr(p, sf, pkg, kv.Value)
			if !ok {
				return psBuiltinKey{}, false
			}
			b.key = v
			b.line = lineOf(sf, kv)
			foundKey = true
		case "Owner":
			if lit, ok := unparenExpr(kv.Value).(*ast.BasicLit); ok && lit.Kind == token.STRING {
				if v, ok := unquoteGoString(lit.Value); ok {
					b.owner = v
				}
			}
		}
	}
	return b, foundKey
}

// psPolicysettingsBuiltinKeys reads builtinKeySpecs in capability/policysettings
// and returns each built-in key with its declared Owner tag.
func psPolicysettingsBuiltinKeys(p *Project) []psBuiltinKey {
	var out []psBuiltinKey
	pkg := p.Package("capability/policysettings")
	if pkg == nil {
		return nil
	}
	for _, sf := range pkg.Files {
		for _, d := range sf.AST.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Name.Name != "builtinKeySpecs" || fd.Body == nil {
				continue
			}
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				cl, ok := n.(*ast.CompositeLit)
				if !ok {
					return true
				}
				if psIsKeySpecType(cl.Type) {
					if b, ok := psExtractBuiltin(p, sf, pkg, cl); ok {
						out = append(out, b)
					}
					return false
				}
				if at, ok := cl.Type.(*ast.ArrayType); ok && psIsKeySpecType(at.Elt) {
					for _, elt := range cl.Elts {
						inner, ok := elt.(*ast.CompositeLit)
						if !ok {
							continue
						}
						if b, ok := psExtractBuiltin(p, sf, pkg, inner); ok {
							out = append(out, b)
						}
					}
					return false
				}
				return true
			})
		}
	}
	return out
}

// psSkipLiteralPositions marks string literals that are not bare key uses:
// import paths, struct tags and exported const declarations in api/ packages
// (the single-source declaration itself).
func psSkipLiteralPositions(sf *SourceFile, isAPI bool) map[token.Pos]bool {
	skip := map[token.Pos]bool{}
	for _, imp := range sf.AST.Imports {
		if imp.Path != nil {
			skip[imp.Path.Pos()] = true
		}
	}
	ast.Inspect(sf.AST, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.StructType:
			if x.Fields != nil {
				for _, f := range x.Fields.List {
					if f.Tag != nil {
						skip[f.Tag.Pos()] = true
					}
				}
			}
		case *ast.GenDecl:
			if !isAPI || x.Tok != token.CONST {
				return true
			}
			for _, spec := range x.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				exported := false
				for _, nm := range vs.Names {
					if isExported(nm.Name) {
						exported = true
						break
					}
				}
				if !exported {
					continue
				}
				for _, v := range vs.Values {
					if lit, ok := v.(*ast.BasicLit); ok {
						skip[lit.Pos()] = true
					}
				}
			}
		}
		return true
	})
	return skip
}

func psConsumerLiteralFindings(p *Project, known map[string]bool, legacy psKeyLegacy) []Finding {
	var out []Finding
	for _, pkg := range p.Packages {
		cl := ClassOf(pkg.Rel)
		if cl != ClassCapability && cl != ClassModules {
			continue
		}
		isAPI := psIsAPIDir(pkg.Rel)
		for _, sf := range pkg.Files {
			skip := psSkipLiteralPositions(sf, isAPI)
			ast.Inspect(sf.AST, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING || skip[lit.Pos()] {
					return true
				}
				v, ok := unquoteGoString(lit.Value)
				if !ok {
					return true
				}
				if !known[v] && !strings.HasPrefix(v, "storage.setting.") {
					return true
				}
				if legacy.builtinKeys[v] || legacy.customKeys[v] {
					return true
				}
				out = append(out, Finding{Rule: rulePSKeySource, Path: sf.Rel, Line: lineOf(sf, lit),
					Detail: fmtStr(detailPSBareConsumerLiteral, v)})
				return true
			})
		}
	}
	return out
}

// psCompositionRootBareKeyFindings reports bare policy-key literals anywhere under
// the composition roots (assembly/, cmd/). The composition root is a consumer
// like any other: a KeySpec Key, a key comparison, a map key or a read path all
// have to name the owning api/ constant, otherwise the literal is a second
// hand-written copy of the key value that keeps working after the constant is
// renamed. Stock storage literals and the frozen builtin/custom keys are the
// exceptions (ledger lanes builtin/custom/literal), and those lanes only shrink.
func psCompositionRootBareKeyFindings(p *Project, known map[string]bool, legacy psKeyLegacy) []Finding {
	var out []Finding
	for _, pkg := range p.Packages {
		cl := ClassOf(pkg.Rel)
		if cl != ClassAssembly && cl != ClassCmd {
			continue
		}
		for _, sf := range pkg.Files {
			skip := psSkipLiteralPositions(sf, false)
			ast.Inspect(sf.AST, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING || skip[lit.Pos()] {
					return true
				}
				v, ok := unquoteGoString(lit.Value)
				if !ok || legacy.literals[sf.Rel+" "+v] || legacy.builtinKeys[v] || legacy.customKeys[v] {
					return true
				}
				switch {
				case v == "storage.system" || strings.HasPrefix(v, "storage.setting."):
					out = append(out, Finding{Rule: rulePSKeySource, Path: sf.Rel, Line: lineOf(sf, lit),
						Detail: fmtStr(detailPSAssemblyStorageLiteral, v)})
				case known[v]:
					out = append(out, Finding{Rule: rulePSKeySource, Path: sf.Rel, Line: lineOf(sf, lit),
						Detail: fmtStr(detailPSBareConsumerLiteral, v)})
				}
				return true
			})
		}
	}
	return out
}

// --- G5-PS-RUNTIME-FREEZE ---------------------------------------------------

func g5PSRuntimeFreeze(p *Project) []Finding {
	var out []Finding
	allow := psReadLineSet(p, psRuntimeSection)
	for _, pkg := range p.Packages {
		if ClassOf(pkg.Rel) == ClassScripts {
			continue
		}
		for _, sf := range pkg.Files {
			if allow[sf.Rel] {
				continue
			}
			lines := map[int]string{}
			ast.Inspect(sf.AST, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.Ident:
					if strings.Contains(x.Name, "RuntimePolicy") {
						lines[lineOf(sf, x)] = x.Name
					}
				case *ast.BasicLit:
					if x.Kind == token.STRING {
						if v, ok := unquoteGoString(x.Value); ok && strings.Contains(v, "runtime_policy") {
							lines[lineOf(sf, x)] = "runtime_policy"
						}
					}
				}
				return true
			})
			for ln, tok := range lines {
				out = append(out, Finding{Rule: rulePSRuntimeFreeze, Path: sf.Rel, Line: ln,
					Detail: fmtStr(detailPSRuntimeRef, tok)})
			}
		}
	}
	return out
}

// --- G5-PS-CONSUMER-INDEX ---------------------------------------------------

// psConsumerPair is one (policy key, consumer domain) edge. Because a consumer
// may only reference the owning api/ constant, the edge is computable from the
// AST: selector <alias>.<Key*> whose import path is the declaring api package.
type psConsumerPair struct {
	key      string
	consumer string
	file     string
	line     int
}

func psConsumerPairID(key, consumer string) string { return key + "\x00" + consumer }

// psKeyConstIndex indexes the api key declarations by package dir and constant
// name: index[<pkg rel>][<const name>] = key value.
func psKeyConstIndex(keys map[string][]psKeyDecl) map[string]map[string]string {
	out := map[string]map[string]string{}
	for k, decls := range keys {
		for _, d := range decls {
			m := out[d.pkg]
			if m == nil {
				m = map[string]string{}
				out[d.pkg] = m
			}
			m[d.name] = k
		}
	}
	return out
}

// psKeyOwners maps every key to the domains declaring it (a key with more than
// one declaration is already red under G5-PS-KEY-SOURCE; here every declaring
// domain counts as an owner so self-consumption stays excluded).
func psKeyOwners(keys map[string][]psKeyDecl) map[string]map[string]bool {
	out := map[string]map[string]bool{}
	for k, decls := range keys {
		for _, d := range decls {
			if out[k] == nil {
				out[k] = map[string]bool{}
			}
			out[k][DomainRoot(d.pkg)] = true
		}
	}
	return out
}

// psConsumerDomain names the consumer of a package dir: its domain root when it
// lives under capability/ or modules/, otherwise its first path segment
// (assembly, cmd).
func psConsumerDomain(rel string) string {
	if d := DomainRoot(rel); d != "" {
		return d
	}
	if i := strings.IndexByte(rel, '/'); i >= 0 {
		return rel[:i]
	}
	return rel
}

// g5PSConsumerIndex freezes the cross-package consumer index of the policy
// keys: every (key, consumer domain) pair computed from the AST must be
// declared in the ledger, and every ledger line must still have a reference.
// Test files are out of scope and self-consumption is not a cross-package
// relation, so neither produces a pair.
func g5PSConsumerIndex(p *Project) []Finding {
	var out []Finding
	decls := psAPIKeyConsts(p)
	byPkg := psKeyConstIndex(decls)
	owners := psKeyOwners(decls)

	computed := map[string]psConsumerPair{}
	for _, pkg := range p.Packages {
		if ClassOf(pkg.Rel) == ClassScripts {
			continue
		}
		consumer := psConsumerDomain(pkg.Rel)
		if consumer == "" {
			continue
		}
		for _, sf := range pkg.Files {
			forEachSelector(sf, func(sel *ast.SelectorExpr, importPath string) {
				rel, ok := p.RelOfImport(importPath)
				if !ok {
					return
				}
				key, ok := byPkg[rel][sel.Sel.Name]
				if !ok || owners[key][consumer] {
					return
				}
				id := psConsumerPairID(key, consumer)
				if _, dup := computed[id]; dup {
					return
				}
				computed[id] = psConsumerPair{key: key, consumer: consumer, file: sf.Rel, line: lineOf(sf, sel)}
			})
		}
	}

	pairs := make([]psConsumerPair, 0, len(computed))
	for _, pair := range computed {
		pairs = append(pairs, pair)
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].key != pairs[j].key {
			return pairs[i].key < pairs[j].key
		}
		return pairs[i].consumer < pairs[j].consumer
	})

	declared := []psConsumerPair{}
	for _, line := range psReadLedgerLines(p, psConsumerSection) {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		declared = append(declared, psConsumerPair{key: fields[0], consumer: fields[1]})
	}

	frozen := map[string]bool{}
	for _, pair := range declared {
		frozen[psConsumerPairID(pair.key, pair.consumer)] = true
	}

	for _, pair := range pairs {
		if frozen[psConsumerPairID(pair.key, pair.consumer)] {
			continue
		}
		out = append(out, Finding{Rule: rulePSConsumerIndex, Path: pair.file, Line: pair.line,
			Detail: fmtStr(detailPSNewConsumer, pair.consumer, pair.key)})
	}

	var stale []psConsumerPair
	for _, pair := range declared {
		if _, ok := computed[psConsumerPairID(pair.key, pair.consumer)]; ok {
			continue
		}
		stale = append(stale, pair)
	}
	sort.Slice(stale, func(i, j int) bool {
		if stale[i].key != stale[j].key {
			return stale[i].key < stale[j].key
		}
		return stale[i].consumer < stale[j].consumer
	})
	for _, pair := range stale {
		out = append(out, Finding{Rule: rulePSConsumerIndex, Path: guardLedgerFile,
			Detail: fmtStr(detailPSStaleConsumer, pair.consumer, pair.key)})
	}
	return out
}
