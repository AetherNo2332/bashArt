// Package archguard 是 canvas 模块的架构守卫：零 baseline、零豁免，写错就红。
//
// 它跟目录走（用 go/parser 读源码，不依赖仓库级脚本与外部工具）；同域邻接的登记
// 真源是仓库级的 scripts/arch/dag.txt（域内不留第二份邻接表），登记表缺失即
// fail-closed 判红。
package archguard

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"bashart/backend/modules/canvas/node"
)

// sharedDAG 读同域邻接登记表（scripts/arch/dag.txt），返回本域已登记的同域边，
// 键是 "<from> <to>"：from / to 都是相对域根的包路径（域根是 "."，扁平子包是裸名）。
//
// 登记真源只有这一份：域内不留第二张邻接表（第二份清单 = 第二真源）。登记表缺失 =
// 一条边都没登记，按 fail-closed 处理（每个同域边都判红）。
//
// 口径：
//   - api 是契约包（纯声明），域内任何包都可 import 它——这是结构规则，不是登记条目；
//   - 其余同域边（子包→兄弟）必须在登记表里逐条登记，没登记即违规（没有默认放行）；
//   - §3.2 的"任意子包不得 import facade.go / 兄弟 internal"里，"任意子包"只指不变量子包，
//     域根（module.go）与装配面除外——本域的域根就是 "."；
//   - 跨层捷径（read→write、write→view、view→read、任何包→contracttest）一律不允许：
//     它们在登记表里没有条目，因此判红。
func sharedDAG(t *testing.T, domainRoot string) map[string]bool {
	t.Helper()
	registry := filepath.Join(goModuleDir(t), "scripts", "arch", "dag.txt")
	body, err := os.ReadFile(registry)
	if err != nil {
		t.Fatalf("读不到同域邻接登记表 %s：%v（真源只有这一份，域内不留第二张邻接表；缺失即 fail-closed）", registry, err)
	}
	domain := filepath.Base(domainRoot)
	out := map[string]bool{}
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 3 {
			t.Fatalf("登记表 %s 有坏行 %q：每行必须是 <domain> <from> <to>", registry, line)
		}
		if fields[0] != domain {
			continue
		}
		out[fields[1]+" "+fields[2]] = true
	}
	return out
}

// goModuleDir 返回含 go.mod 的目录（Go 模块根）；同域邻接登记表在它的 scripts/arch/ 下。
func goModuleDir(t *testing.T) string {
	t.Helper()
	dir := mustGetwd(t)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("从 %s 向上找不到 go.mod", mustGetwd(t))
		}
		dir = parent
	}
}

// forbiddenDirNames 是域根与技术分层目录黑名单（AGENTS.md §4、§6）。
var forbiddenDirNames = map[string]bool{
	"domain": true, "application": true, "adapters": true, "ports": true,
	"shared": true, "common": true, "pkg": true, "utils": true,
}

// forbiddenImports 是业务代码里出现即违规的 IO / 基础设施 import（C1、C3）。
var forbiddenImports = map[string]string{
	"database/sql": "canvas 不直连数据库：持久化只经 api.Store 端口",
	"net/http":     "canvas 不做 HTTP：适配面在 surface/ 之外",
	"os/exec":      "canvas 不执行外部进程",
	"os":           "canvas 不读环境变量与文件系统（策略与限额归 policysettings）",
}

// pathPrefixes 是只允许出现在 node 声明表里的存储路径前缀（散落路径字面量守卫）。
var pathPrefixes = []string{"geometry.", "content.", "settings.", "structural."}

// TestSameDomainEdgesAreDeclared：同域边（子包→兄弟）必须在唯一真源
// scripts/arch/dag.txt 里逐条登记；域内不留第二张邻接表。
func TestSameDomainEdgesAreDeclared(t *testing.T) {
	root, modPath := moduleInfo(t)
	dag := sharedDAG(t, root)
	for rel, p := range loadPackages(t, root) {
		for _, imp := range p.imports {
			dep, inModule := inModulePath(imp, modPath)
			if !inModule {
				continue
			}
			if dep == rel {
				continue
			}
			if !sameDomainEdgeAllowed(dag, rel, dep) {
				t.Errorf("%s import %s：同域边未在 scripts/arch/dag.txt 登记（真源只有一份，域内不留第二张邻接表；已登记：%v）",
					rel, dep, sortedKeys(dag))
			}
		}
	}
}

// sameDomainEdgeAllowed 判定一条同域边是否被允许：
//   - 契约包 api 是结构规则：域内任何包都可 import 它（它不在登记表里）；
//   - 其余同域边必须在登记表里逐条登记，没有默认放行。
func sameDomainEdgeAllowed(dag map[string]bool, from, to string) bool {
	if to == "api" && from != "api" {
		return true
	}
	return dag[from+" "+to]
}

// TestDeclaredEdgesPointAtRealPackages：登记的每条边都指向真实存在的包，
// 不留预留条目（登记即事实）。
func TestDeclaredEdgesPointAtRealPackages(t *testing.T) {
	root, _ := moduleInfo(t)
	pkgs := loadPackages(t, root)
	for key := range sharedDAG(t, root) {
		from, to, ok := strings.Cut(key, " ")
		if !ok {
			t.Fatalf("登记表条目 %q 不是 <from> <to> 形状", key)
		}
		if _, ok := pkgs[from]; !ok {
			t.Errorf("登记表里的包 %q 在源码里不存在：删掉预留条目，不留空登记", from)
		}
		if _, ok := pkgs[to]; !ok {
			t.Errorf("登记表里的包 %q 在源码里不存在：删掉预留条目，不留空登记", to)
		}
	}
}

func TestBusinessCodeHasNoIOImports(t *testing.T) {
	root, modPath := moduleInfo(t)
	for rel, p := range loadPackages(t, root) {
		for _, file := range p.files {
			if isTestFile(file) {
				continue
			}
			for _, imp := range parseImports(t, file) {
				if reason, bad := forbiddenImports[imp]; bad {
					// store 是持久适配层：database/sql 只在此处的规范本地适配器出现；
					// surface/http 是 HTTP 适配面：net/http 只在此处出现。业务核零 IO 不变。
					if !(rel == "store" && imp == "database/sql") && !(rel == "surface/http" && imp == "net/http") {
						t.Errorf("%s: import %q 违规：%s", rel, imp, reason)
					}
				}
				if _, inModule := inModulePath(imp, modPath); inModule {
					continue
				}
				if isStdlib(imp) {
					continue
				}
				t.Errorf("%s: import %q 是第三方依赖：canvas 域内核零外部依赖", rel, imp)
			}
		}
	}
}

func TestNoTechnicalLayerDirectories(t *testing.T) {
	root, _ := moduleInfo(t)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		if path != root && strings.HasPrefix(d.Name(), ".") {
			return fs.SkipDir
		}
		if forbiddenDirNames[d.Name()] {
			rel, _ := filepath.Rel(root, path)
			t.Errorf("禁止的目录 %q：域内只允许不变量子包 / store / surface，技术分层目录不占域级位置", filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("遍历目录失败: %v", err)
	}
}

func TestFacadeHasNoLogic(t *testing.T) {
	root, modPath := moduleInfo(t)
	path := filepath.Join(root, "facade.go")
	f := parseFile(t, path)
	for _, decl := range f.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			t.Errorf("facade.go 出现函数 %q：门面只许别名 / 常量，逻辑放子包", d.Name.Name)
		case *ast.GenDecl:
			switch d.Tok {
			case token.IMPORT:
				// 门面只允许 import 契约包：不 import node / view / write / read 这些兄弟子包。
				for _, imp := range parseImports(t, path) {
					if dep, inModule := inModulePath(imp, modPath); inModule && dep != "api" {
						t.Errorf("facade.go import 了兄弟包 %q：门面只许引契约包 api", dep)
					}
				}
			case token.TYPE:
				for _, spec := range d.Specs {
					ts, ok := spec.(*ast.TypeSpec)
					if !ok || !ts.Assign.IsValid() {
						t.Errorf("facade.go 的类型声明必须是别名（type X = Y），%v 不是", spec)
					}
				}
			case token.CONST:
				// 常量别名允许：消费方按符号取值，不复制字面量。
			case token.VAR:
				t.Errorf("facade.go 不允许包级变量：禁止可变全局")
			default:
				t.Errorf("facade.go 出现未允许的顶层声明 %v", d.Tok)
			}
		}
	}
}

func TestSingleConstructorPerSubpackage(t *testing.T) {
	root, _ := moduleInfo(t)
	for _, rel := range []string{"read", "write", "lifecycle"} {
		dir := filepath.Join(root, filepath.FromSlash(rel))
		var news []*ast.FuncDecl
		for _, file := range goFiles(t, dir) {
			if isTestFile(file) {
				continue
			}
			f := parseFile(t, file)
			for _, decl := range f.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if ok && fn.Name.Name == "New" {
					news = append(news, fn)
				}
			}
		}
		if len(news) != 1 {
			t.Fatalf("%s: 期望恰好 1 个 New，实际 %d 个（构造函数必须唯一）", rel, len(news))
		}
		fn := news[0]
		if fn.Type.Results == nil || len(fn.Type.Results.List) != 2 {
			t.Fatalf("%s: New 必须返回 (*T, error)", rel)
		}
		if _, ok := fn.Type.Results.List[0].Type.(*ast.StarExpr); !ok {
			t.Errorf("%s: New 的第一个返回值必须是 *T", rel)
		}
		if id, ok := fn.Type.Results.List[1].Type.(*ast.Ident); !ok || id.Name != "error" {
			t.Errorf("%s: New 的第二个返回值必须是 error", rel)
		}
		if fn.Type.Params == nil || len(fn.Type.Params.List) != 1 {
			t.Fatalf("%s: New 只收 1 个参数（本包 Deps），实际 %d 个", rel, len(fn.Type.Params.List))
		}
		id, ok := fn.Type.Params.List[0].Type.(*ast.Ident)
		if !ok || id.Name != "Deps" {
			t.Errorf("%s: New 的参数必须是本包的 Deps 值类型", rel)
		}
	}
}

func TestStoragePathsOnlyInNode(t *testing.T) {
	root, _ := moduleInfo(t)
	for rel, p := range loadPackages(t, root) {
		if rel == "node" {
			continue // 声明表是路径的唯一真源
		}
		for _, file := range p.files {
			if isTestFile(file) {
				continue
			}
			f := parseFile(t, file)
			ast.Inspect(f, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				s, err := strconv.Unquote(lit.Value)
				if err != nil {
					return true
				}
				for _, prefix := range pathPrefixes {
					if strings.HasPrefix(s, prefix) {
						t.Errorf("%s/%s: 出现裸存储路径字面量 %q：字段 key 只能引 node 声明或由声明派生", rel, filepath.Base(file), s)
					}
				}
				return true
			})
		}
	}
}

func TestWriteCoreHasNoSurfaceBranch(t *testing.T) {
	root, _ := moduleInfo(t)
	surfaces := map[string]bool{"SurfaceUser": true, "SurfaceProgram": true, "SurfaceAgent": true}
	for _, file := range goFiles(t, filepath.Join(root, "write")) {
		if isTestFile(file) {
			continue
		}
		f := parseFile(t, file)
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.SelectorExpr:
				if surfaces[x.Sel.Name] {
					t.Errorf("write/%s: 引用 %s：写核不得按操作面分支，面归属只由字段声明的 Writers 判", filepath.Base(file), x.Sel.Name)
				}
			case *ast.Ident:
				if surfaces[x.Name] {
					t.Errorf("write/%s: 引用 %s：写核不得按操作面分支", filepath.Base(file), x.Name)
				}
			}
			return true
		})
	}
}

func TestNoNodeTypeLiteralBranch(t *testing.T) {
	// 类型语义只走 node 声明表：constraint / write 不得出现按节点类型名的比较或 case 分支。
	root, _ := moduleInfo(t)
	typeNames := map[string]bool{}
	for _, ty := range node.Types() {
		typeNames[ty] = true
	}
	for _, rel := range []string{"constraint", "write"} {
		dir := filepath.Join(root, rel)
		for _, file := range goFiles(t, dir) {
			if isTestFile(file) {
				continue
			}
			f := parseFile(t, file)
			ast.Inspect(f, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.BinaryExpr:
					if x.Op == token.EQL || x.Op == token.NEQ {
						checkTypeLit(t, x.X, typeNames, rel, file)
						checkTypeLit(t, x.Y, typeNames, rel, file)
					}
				case *ast.CaseClause:
					for _, e := range x.List {
						checkTypeLit(t, e, typeNames, rel, file)
					}
				}
				return true
			})
		}
	}
}

func checkTypeLit(t *testing.T, e ast.Expr, typeNames map[string]bool, rel, file string) {
	t.Helper()
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return
	}
	s, err := strconv.Unquote(lit.Value)
	if err != nil {
		return
	}
	if typeNames[s] {
		t.Errorf("%s/%s: 出现节点类型字面量分支 %q：类型语义只走 node 声明，不得按类型名分支",
			rel, filepath.Base(file), s)
	}
}

func TestAPIIsPureContract(t *testing.T) {
	root, modPath := moduleInfo(t)
	for _, file := range goFiles(t, filepath.Join(root, "api")) {
		if isTestFile(file) {
			continue
		}
		for _, imp := range parseImports(t, file) {
			if _, inModule := inModulePath(imp, modPath); inModule {
				t.Errorf("api/%s: 契约包不得 import 同域子包 %q（契约在最上游）", filepath.Base(file), imp)
				continue
			}
			if !isStdlib(imp) {
				t.Errorf("api/%s: 契约包不得 import 第三方依赖 %q", filepath.Base(file), imp)
			}
		}
		// R3：api 的类型不得带 ORM tag（域间载体不暴露存储实现）。
		f := parseFile(t, file)
		ast.Inspect(f, func(n ast.Node) bool {
			st, ok := n.(*ast.StructType)
			if !ok {
				return true
			}
			for _, field := range st.Fields.List {
				if field.Tag == nil {
					continue
				}
				tag := field.Tag.Value
				if strings.Contains(tag, "gorm:") || strings.Contains(tag, "sql:") {
					t.Errorf("api/%s: 结构体字段带 ORM tag %s：api 只放 DTO 值类型", filepath.Base(file), tag)
				}
			}
			return true
		})
	}
}

func TestContractTestIsOnlyForTests(t *testing.T) {
	root, modPath := moduleInfo(t)
	contract := modPath + "/api/contracttest"
	for rel, p := range loadPackages(t, root) {
		if rel == "api/contracttest" {
			continue
		}
		for _, file := range p.nonTest {
			for _, imp := range parseImports(t, file) {
				if imp == contract {
					t.Errorf("%s/%s: 生产代码不得 import contracttest（fake 只给测试用）", rel, filepath.Base(file))
				}
			}
		}
	}
}

func TestNoSkippedTests(t *testing.T) {
	// t.Skip 即登记债务：本 module 零豁免，跳过必须显式改成失败或补齐前置。
	root, _ := moduleInfo(t)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && strings.HasPrefix(d.Name(), ".") {
				return fs.SkipDir
			}
			return nil
		}
		if !isTestFile(path) {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(src), "t.Skip"+"(") {
			t.Errorf("%s: 出现 t.Skip：零豁免模块不允许跳过用例（要么补齐前置，要么删掉用例并说明）", filepath.Base(path))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("遍历测试文件失败: %v", err)
	}
}

func TestDeclarationsAreValid(t *testing.T) {
	// 字段声明表是全部校验的前提：runtime 只 program 写、结构字段不给 agent、key/path 唯一。
	if err := node.Check(); err != nil {
		t.Fatalf("字段声明表不合法: %v", err)
	}
	if got := node.ScopePath(); got == "" {
		t.Fatal("scopeId 的存储路径必须能从声明派生")
	}
}

// ---- 加载与解析 ----

type packageInfo struct {
	files   []string
	nonTest []string
	imports []string
}

func moduleInfo(t *testing.T) (root, modPath string) {
	t.Helper()
	// canvas is now a domain inside the single bashart/backend module, not a
	// standalone Go module. Locate the domain root (the dir holding module.go
	// and facade.go) by walking up, then derive its import path from go.mod.
	dir := mustGetwd(t)
	var domainRoot string
	for {
		if _, err := os.Stat(filepath.Join(dir, "module.go")); err == nil {
			if _, err := os.Stat(filepath.Join(dir, "facade.go")); err == nil {
				domainRoot = dir
				break
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("从 %s 向上找不到 canvas 域根（module.go + facade.go）", mustGetwd(t))
		}
		dir = parent
	}
	root = domainRoot

	// Walk further up to go.mod to read the module path.
	modDir := goModuleDir(t)
	src, err := os.ReadFile(filepath.Join(modDir, "go.mod"))
	if err != nil {
		t.Fatalf("读 %s 失败: %v", filepath.Join(modDir, "go.mod"), err)
	}
	var module string
	for _, line := range strings.Split(string(src), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "module ") {
			module = strings.TrimSpace(strings.TrimPrefix(line, "module "))
			break
		}
	}
	if module == "" {
		t.Fatalf("go.mod 缺少 module 声明")
	}
	rel, err := filepath.Rel(modDir, root)
	if err != nil {
		t.Fatalf("计算域根相对路径: %v", err)
	}
	if rel == "." {
		return root, module
	}
	return root, module + "/" + filepath.ToSlash(rel)
}

func loadPackages(t *testing.T, root string) map[string]*packageInfo {
	t.Helper()
	pkgs := map[string]*packageInfo{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && strings.HasPrefix(d.Name(), ".") {
				return fs.SkipDir
			}
			if d.Name() == "testdata" {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		relDir, err := filepath.Rel(root, filepath.Dir(path))
		if err != nil {
			return err
		}
		rel := filepath.ToSlash(relDir)
		info := pkgs[rel]
		if info == nil {
			info = &packageInfo{}
			pkgs[rel] = info
		}
		info.files = append(info.files, path)
		if !isTestFile(path) {
			// DAG 只对生产代码判：测试文件可以 import 同域任意包与 contracttest 的 fake，
			// 它们不进构建产物（contracttest 另有专门守卫）。
			info.nonTest = append(info.nonTest, path)
			info.imports = append(info.imports, parseImports(t, path)...)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("遍历模块失败: %v", err)
	}
	return pkgs
}

func parseImports(t *testing.T, path string) []string {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
	if err != nil {
		t.Fatalf("解析 %s: %v", path, err)
	}
	out := make([]string, 0, len(f.Imports))
	for _, imp := range f.Imports {
		p, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			t.Fatalf("解析 %s 的 import: %v", path, err)
		}
		out = append(out, p)
	}
	return out
}

func parseFile(t *testing.T, path string) *ast.File {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		t.Fatalf("解析 %s: %v", path, err)
	}
	return f
}

func goFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("读目录 %s: %v", dir, err)
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") {
			continue
		}
		out = append(out, filepath.Join(dir, e.Name()))
	}
	return out
}

func isTestFile(path string) bool { return strings.HasSuffix(path, "_test.go") }

func isStdlib(importPath string) bool {
	first := importPath
	if i := strings.Index(importPath, "/"); i >= 0 {
		first = importPath[:i]
	}
	return !strings.Contains(first, ".")
}

func inModulePath(importPath, modPath string) (string, bool) {
	if importPath == modPath {
		return ".", true
	}
	prefix := modPath + "/"
	if strings.HasPrefix(importPath, prefix) {
		return strings.TrimPrefix(importPath, prefix), true
	}
	return "", false
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	// 排序只为报错稳定，不引入额外依赖。
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

func mustGetwd(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	return dir
}
