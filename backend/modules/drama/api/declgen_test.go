package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// 本文件是 **drama 限额跨端声明三件套的生成器 + 陈旧守卫**，不是业务测试。
//
// 唯一真源是 api/contract.go 里的 Limits const 块（由文档注释标记圈定）。
// 前端 web/src/features/drama/model/generated/drama-limits.json 只是生成物，
// 不是第二份手抄清单。改了真源不重生成即红：
//
//	UPDATE_DRAMA_LIMITS=1 go test ./api -run TestDramaLimitsArtifactCurrent
//
// 稳定性要求（两次生成必须字节相同）：键按后端 const 声明序、值取后端精确常量值、
// 两空格缩进、末尾保留一个换行；不写入时间戳或任何环境信息。
//
// 枚举方式：go/parser 解析 api 包源文件，用 Limits const 块的**文档注释标记**
// 圈定该块（不按常量名硬选），再由 go/types 对 const 声明做类型检查，
// 从 *types.Const.Val() 取精确值（常量表达式如 int64(8) << 30 会被求值成数值）。
// 生成器里不存在"常量名 → 值"或"导出哪些常量"的名单。

// limitsBlockMarker 是 Limits const 块的文档注释标记；圈定用，不写常量名。
const limitsBlockMarker = "Limits fixed by the Drama plan"

// limitsArtifactRelPath 是生成物相对本包目录的路径
// （backend/modules/drama/api → 仓库根 → web）。
const limitsArtifactRelPath = "../../../../web/src/features/drama/model/generated/drama-limits.json"

// limitsEntry 是生成物里的一条限额：键 = 后端常量名首字母小写化，值 = 常量精确值。
type limitsEntry struct {
	Key   string
	Value json.RawMessage
}

// limitsArtifact 是生成物：有序键值对对象，顺序即后端 const 声明序。
type limitsArtifact struct {
	Entries []limitsEntry
}

// MarshalJSON 按声明序输出对象（encoding/json 会给 map 键排序，那样会丢掉声明序）。
func (a limitsArtifact) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, e := range a.Entries {
		if i > 0 {
			buf.WriteByte(',')
		}
		key, err := json.Marshal(e.Key)
		if err != nil {
			return nil, err
		}
		buf.Write(key)
		buf.WriteByte(':')
		buf.Write(e.Value)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// loadLimitsSources 解析 api 包的全部非测试源文件。
func loadLimitsSources(t *testing.T) (*token.FileSet, []*ast.File) {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("读取 api 包目录失败: %v", err)
	}
	fset := token.NewFileSet()
	var files []*ast.File
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, e.Name(), nil, parser.ParseComments)
		if err != nil {
			t.Fatalf("解析 %s 失败: %v", e.Name(), err)
		}
		files = append(files, f)
	}
	if len(files) == 0 {
		t.Fatal("api 包里没有可解析的源文件")
	}
	return fset, files
}

// findLimitsBlock 按**文档注释标记**圈定 Limits const 块；不按常量名硬选。
func findLimitsBlock(t *testing.T, files []*ast.File) (*ast.GenDecl, *ast.File) {
	t.Helper()
	var found *ast.GenDecl
	var foundFile *ast.File
	for _, f := range files {
		for _, d := range f.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.CONST || gd.Doc == nil {
				continue
			}
			if !strings.Contains(gd.Doc.Text(), limitsBlockMarker) {
				continue
			}
			if found != nil {
				t.Fatalf("有多个 const 块带 %q 标记，无法确定唯一真源", limitsBlockMarker)
			}
			found = gd
			foundFile = f
		}
	}
	if found == nil {
		t.Fatalf("api 包里找不到带 %q 文档注释标记的 const 块", limitsBlockMarker)
	}
	return found, foundFile
}

// checkLimitsConsts 对给定的 const 声明做类型检查，返回常量对象的定义表。
func checkLimitsConsts(t *testing.T, fset *token.FileSet, decls []ast.Decl) (*types.Info, []error) {
	t.Helper()
	info := &types.Info{Defs: map[*ast.Ident]types.Object{}}
	var errs []error
	conf := types.Config{
		Error: func(err error) { errs = append(errs, err) },
	}
	file := &ast.File{Name: ast.NewIdent("api"), Decls: decls}
	if _, err := conf.Check("bashart/backend/modules/drama/api", fset, []*ast.File{file}, info); err != nil {
		errs = append(errs, err)
	}
	return info, errs
}

// collectConstDecls 收集一组文件里的全部 const 声明（类型检查用求值环境）。
func collectConstDecls(files []*ast.File) []ast.Decl {
	var decls []ast.Decl
	for _, f := range files {
		for _, d := range f.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.CONST {
				continue
			}
			decls = append(decls, gd)
		}
	}
	return decls
}

// buildLimitsArtifact 从真源 const 块派生生成物：键按声明序，值取精确常量值。
func buildLimitsArtifact(t *testing.T) limitsArtifact {
	t.Helper()
	fset, files := loadLimitsSources(t)
	block, blockFile := findLimitsBlock(t, files)

	// 先用 api 包全部 const 声明做求值环境（常量之间可以互相引用）；
	// 若失败，退回到真源所在文件的 const 声明再试一次。
	info, errs := checkLimitsConsts(t, fset, collectConstDecls(files))
	if len(errs) > 0 {
		var local []ast.Decl
		for _, d := range blockFile.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.CONST {
				continue
			}
			local = append(local, gd)
		}
		info, errs = checkLimitsConsts(t, fset, local)
	}
	if len(errs) > 0 {
		msgs := make([]string, 0, len(errs))
		for _, err := range errs {
			msgs = append(msgs, err.Error())
		}
		t.Fatalf("类型检查 Limits const 块失败: %s", strings.Join(msgs, "; "))
	}

	artifact := limitsArtifact{}
	for _, spec := range block.Specs {
		vs, ok := spec.(*ast.ValueSpec)
		if !ok {
			t.Fatalf("Limits const 块里有非 ValueSpec 声明")
		}
		for _, name := range vs.Names {
			obj := info.Defs[name]
			c, ok := obj.(*types.Const)
			if !ok {
				t.Fatalf("常量 %s 没有类型检查结果", name.Name)
			}
			value, err := limitsConstJSON(c.Val())
			if err != nil {
				t.Fatalf("常量 %s 的值无法表示: %v", name.Name, err)
			}
			artifact.Entries = append(artifact.Entries, limitsEntry{
				Key:   limitsKeyName(name.Name),
				Value: value,
			})
		}
	}
	if len(artifact.Entries) == 0 {
		t.Fatal("Limits const 块里没有常量")
	}
	return artifact
}

// limitsKeyName 是键名规则：后端常量名首字母小写化（MinChapters → minChapters）。
func limitsKeyName(constName string) string {
	if constName == "" {
		return constName
	}
	r := []rune(constName)
	r[0] = []rune(strings.ToLower(string(r[0])))[0]
	return string(r)
}

// limitsConstJSON 把常量值转成 JSON 数字/字符串（常量表达式已被 go/types 求值）。
func limitsConstJSON(v constant.Value) (json.RawMessage, error) {
	switch v.Kind() {
	case constant.Int:
		i, ok := constant.Int64Val(v)
		if !ok {
			return nil, errConstantNotExact
		}
		return json.RawMessage(strconv.FormatInt(i, 10)), nil
	case constant.String:
		s := constant.StringVal(v)
		b, err := json.Marshal(s)
		if err != nil {
			return nil, err
		}
		return json.RawMessage(b), nil
	default:
		return nil, errConstantNotExact
	}
}

// errConstantNotExact 表示常量值无法精确表示成 JSON 数字/字符串。
var errConstantNotExact = errors.New("常量值无法精确表示成 JSON 数字或字符串")

// marshalLimitsArtifact 是生成物的唯一序列化入口：两空格缩进 + 末尾换行。
func marshalLimitsArtifact(t *testing.T, artifact limitsArtifact) []byte {
	t.Helper()
	body, err := json.MarshalIndent(artifact, "", "  ")
	if err != nil {
		t.Fatalf("序列化限额生成物失败: %v", err)
	}
	return append(body, '\n')
}

// TestDramaLimitsArtifactCurrent 是陈旧守卫：生成物必须与真源 const 块逐字节一致。
//
// 它不是可跳过的一致性检查——不一致即说明有人改了后端限额却没重生成，
// 前端会拿着过期清单做校验（章节数 / 字数 / 并发 / 提示词长度等）。
func TestDramaLimitsArtifactCurrent(t *testing.T) {
	want := marshalLimitsArtifact(t, buildLimitsArtifact(t))
	path := filepath.Clean(limitsArtifactRelPath)

	if os.Getenv("UPDATE_DRAMA_LIMITS") == "1" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("创建生成物目录失败: %v", err)
		}
		if err := os.WriteFile(path, want, 0o644); err != nil {
			t.Fatalf("写入限额生成物失败: %v", err)
		}
		t.Logf("已重新生成 %s（%d 个限额）", path, len(buildLimitsArtifact(t).Entries))
		return
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取限额生成物失败（先跑 UPDATE_DRAMA_LIMITS=1 go test ./api -run TestDramaLimitsArtifactCurrent）: %v", err)
	}
	if bytes.Equal(got, want) {
		return
	}
	if doc := limitsDiffSummary(got, want); doc != "" {
		t.Fatalf("限额生成物已过期：%s；先跑 UPDATE_DRAMA_LIMITS=1 go test ./api -run TestDramaLimitsArtifactCurrent", doc)
	}
	t.Fatalf("限额生成物 %s 与真源不一致；先跑 UPDATE_DRAMA_LIMITS=1 go test ./api -run TestDramaLimitsArtifactCurrent", path)
}

// limitsDiffSummary 给出一句可定位的差异摘要（首个不同字节所在行）。
func limitsDiffSummary(got, want []byte) string {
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
