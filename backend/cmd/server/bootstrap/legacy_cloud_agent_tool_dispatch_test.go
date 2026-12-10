package bootstrap

import (
	"go/ast"
	"go/parser"
	"go/token"
	"sort"
	"strings"
	"testing"
)

// 本文件是一致性守卫：工具表（模型看到的契约）与运行期分派必须始终一致。
//
// 背景：把上游 v1.5.2–v1.5.7 合进来时，布局工具出现过"算法与测试都在、注册与分派全丢"的
// 半状态——`cloud_agent_layout.go` 里 642 行实现和 6 个用例都是绿的，但 `cloud_agent_tools.go`
// 的工具表里没有它的 schema，运行期的审批/执行分派也没有它的分支，于是模型永远看不到这个工具，
// 而全套测试仍然全绿。这类退化必须在 CI 立刻变红。
//
// 实现方式与取舍：执行分派由 Pi 接线、sessiontools 路由和 canvas owner 共同承担，
// 没有统一可注入的分派表；因此这里**用 go/ast 读真实 owner 的分派函数源码**
// 抽取三条集合，再做集合断言（用户已允许在结构做不到纯断言时退一步做源码级断言）。
// 读源码的好处是它检查的正是"分派有没有写"，而不会被运行期提前 return 掩盖。
func TestCloudAgentToolTableMatchesRuntimeDispatch(t *testing.T) {
	registered := append(cloudAgentRegisteredToolNames(t), stringField(nativeSkillReadToolSchema()["function"].(map[string]any), "name"))
	supported := CloudAgentSupportedToolNames()
	// 两种公开权限及内部只读 profile 都必须与分派合同一致。
	for _, req := range []CloudAgentRequest{
		{PermissionMode: "auto", ContextScope: []string{"canvas"}},
		{PermissionMode: "request_approval", ContextScope: []string{"canvas"}},
		{PermissionMode: "request_approval", ContextScope: []string{"canvas"}, ReadOnlyProfile: true},
	} {
		for _, tool := range cloudAgentTools(req) {
			supported = append(supported, stringField(tool["function"].(map[string]any), "name"))
		}
	}
	dispatched := cloudAgentDispatchedToolNames(t)
	// 旧 Go loop 为兼容历史检查点仍保留类别选择分支；Pi registry 已改为平铺披露，
	// 这些内部类别入口不再是可见工具，不能参与具体工具表的集合相等断言。
	modelCallableDispatch := make([]string, 0, len(dispatched))
	for _, name := range dispatched {
		if !cloudAgentIsToolCategory(name) {
			modelCallableDispatch = append(modelCallableDispatch, name)
		}
	}
	dispatched = modelCallableDispatch

	// 1. 平台支持集合里每个名字都能被执行分派处理（读/写两条分派路径都算）。
	missing := difference(supported, dispatched)
	if len(missing) > 0 {
		t.Fatalf("平台声明支持但运行期没有分派分支的工具：%s", strings.Join(missing, ", "))
	}

	// 2. 工具表里所有 add(...) 注册的名字都有分派分支（集合相等，而不是子集）。
	if extra := difference(dispatched, registered); len(extra) > 0 {
		t.Fatalf("运行期有分派分支但没有注册进工具表的工具：%s", strings.Join(extra, ", "))
	}
	if missing := difference(registered, dispatched); len(missing) > 0 {
		t.Fatalf("工具表注册了但没有分派分支的工具：%s", strings.Join(missing, ", "))
	}
	// 工具表全集必须与各角色的编译结果并集逐一相同，覆盖所有条件暴露分支。
	if missing := difference(registered, supported); len(missing) > 0 {
		t.Fatalf("各角色能力并集漏掉了工具表里的：%s", strings.Join(missing, ", "))
	}
	if missing := difference(supported, registered); len(missing) > 0 {
		t.Fatalf("各角色能力并集多出了工具表里没有的：%s", strings.Join(missing, ", "))
	}

	// 3. 被判定为"写画布"的名字 ⊆ 可执行集合，且都在写入分派里。
	canvasWrites := cloudAgentCanvasWriteToolNames(t)
	if extra := difference(canvasWrites, registered); len(extra) > 0 {
		t.Fatalf("被判为写画布但不在工具表里的工具：%s", strings.Join(extra, ", "))
	}
	if missing := difference(canvasWrites, dispatched); len(missing) > 0 {
		t.Fatalf("被判为写画布但没有分派分支的工具：%s", strings.Join(missing, ", "))
	}
	for _, name := range canvasWrites {
		if !cloudAgentWrite(name) {
			t.Fatalf("写画布工具 %s 不在 cloudAgentWrite 名单里，不会进审批链", name)
		}
	}
}

// cloudAgentRegisteredToolNames 收集 add("name", …)，以及字面量 []string
// 的 range 中实际传给 add(name, …) 的注册名。无 add 调用的循环不构成注册。
func cloudAgentRegisteredToolNames(t *testing.T) []string {
	t.Helper()
	file := parseCloudAgentFile(t, "../../../internal/canvas/agentadapter/canvasruntime/tool_compile.go")
	batch := parseCloudAgentFile(t, "../../../internal/canvas/agentadapter/canvasruntime/canvas_batch_catalog.go")
	file.Decls = append(file.Decls, batch.Decls...)
	names := map[string]bool{}
	ast.Inspect(file, func(node ast.Node) bool {
		if loop, ok := node.(*ast.RangeStmt); ok {
			value, valueOK := loop.Value.(*ast.Ident)
			list, listOK := loop.X.(*ast.CompositeLit)
			if valueOK && listOK {
				array, arrayOK := list.Type.(*ast.ArrayType)
				if arrayOK {
					elt, eltOK := array.Elt.(*ast.Ident)
					if eltOK && elt.Name == "string" {
						ast.Inspect(loop.Body, func(item ast.Node) bool {
							call, ok := item.(*ast.CallExpr)
							if !ok || len(call.Args) == 0 {
								return true
							}
							arg, argOK := call.Args[0].(*ast.Ident)
							if cloudAgentToolAddCall(call) && argOK && arg.Name == value.Name {
								collectStringLiteralsOf(list.Elts, names)
							}
							return true
						})
					}
				}
			}
		}
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		if !cloudAgentToolAddCall(call) || len(call.Args) == 0 {
			return true
		}
		if literal, ok := call.Args[0].(*ast.BasicLit); ok && literal.Kind == token.STRING {
			names[strings.Trim(literal.Value, `"`)] = true
		}
		return true
	})
	if len(names) == 0 {
		t.Fatal("没有从工具编译器解析到任何 add(...) 工具注册")
	}
	return sortedKeys(names)
}

// cloudAgentToolAddCall 识别工具注册调用：编译器方法 c.add(...)。
func cloudAgentToolAddCall(call *ast.CallExpr) bool {
	selector, ok := call.Fun.(*ast.SelectorExpr)
	return ok && selector.Sel.Name == "add"
}

// cloudAgentCanvasWriteToolNames 收集 cloudAgentCanvasWriteTool 的 case 字面量。
func cloudAgentCanvasWriteToolNames(t *testing.T) []string {
	t.Helper()
	file := parseCloudAgentFile(t, "../../../internal/canvas/agentadapter/canvasruntime/canvas_tool_rules.go")
	names := map[string]bool{}
	ast.Inspect(file, func(node ast.Node) bool {
		decl, ok := node.(*ast.FuncDecl)
		if !ok || decl.Name.Name != "cloudAgentCanvasWriteTool" || decl.Body == nil {
			return true
		}
		collectStringLiterals(decl.Body, names)
		return false
	})
	if len(names) == 0 {
		t.Fatal("没有解析到 cloudAgentCanvasWriteTool 的工具名")
	}
	return sortedKeys(names)
}

// cloudAgentDispatchedToolNames 只扫描真实分派函数，不把工具分类表或支持集合当作执行证据。
// Step17 将按工具名的路由拆到 sessiontools 和 canvasruntime；app 保留消费端接线、
// 默认读取和会话分派。selector 明确每个 owner 的工具名表达式，避免收集其他状态分支。
func cloudAgentDispatchedToolNames(t *testing.T) []string {
	t.Helper()
	names := map[string]bool{}
	for _, target := range []struct {
		file     string
		fn       string
		selector string
	}{
		{"cloud_agent_pi_turn.go", "routeCloudAgentToolCall", ""},
		{"../../../internal/canvas/agentadapter/runops/approval_request.go", "RequestWriteApproval", ""},
		{"../../../internal/canvas/agentadapter/runops/read_dispatch.go", "DispatchReadTool", ""},
		{"step17_session_conversation.go", "dispatchCloudAgentConversationTool", ""},
		{"../../../internal/agent/sessiontools/dispatch.go", "SelectRoute", "f.Name"},
		{"../../../internal/agent/sessiontools/dispatch.go", "AdmittedRoute", "f.Name"},
		{"../../../internal/agent/sessiontools/checkpoint.go", "SelectControl", "name"},
		{"../../../internal/agent/sessiontools/checkpoint.go", "CheckpointTool", "name"},
		{"../../../internal/canvas/agentadapter/canvasruntime/session_dispatch.go", "ClassifyWriteTool", "name"},
	} {
		file := parseCloudAgentFile(t, target.file)
		found := false
		for _, node := range file.Decls {
			decl, ok := node.(*ast.FuncDecl)
			if !ok || decl.Name.Name != target.fn || decl.Body == nil {
				continue
			}
			found = true
			branches := map[string]bool{}
			collectToolNameBranches(decl.Body, branches, target.selector)
			if len(branches) == 0 {
				t.Fatalf("%s 的 %s 没有工具名分派分支：守卫需要同步更新", target.file, target.fn)
			}
			for name := range branches {
				names[name] = true
			}
		}
		if !found {
			t.Fatalf("%s 里找不到 %s：分派实现被重命名或搬走了，守卫需要同步更新", target.file, target.fn)
		}
	}
	if len(names) == 0 {
		t.Fatal("没有解析到任何分派分支的工具名")
	}
	return sortedKeys(names)
}

// collectToolNameBranches 收集工具名相等比较和 switch case 中的字面量。
// selector 为空时匹配 X.Function.Name，否则只匹配指定的 owner 参数表达式。
func collectToolNameBranches(body *ast.BlockStmt, out map[string]bool, selector string) {
	ast.Inspect(body, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.BinaryExpr:
			if typed.Op != token.EQL {
				return true
			}
			if literal, ok := comparedToolName(typed, selector); ok {
				out[literal] = true
			}
		case *ast.SwitchStmt:
			if !isCloudAgentToolNameExpression(typed.Tag, selector) {
				return true
			}
			for _, item := range typed.Body.List {
				clause, ok := item.(*ast.CaseClause)
				if !ok {
					continue
				}
				collectStringLiteralsOf(clause.List, out)
			}
		}
		return true
	})
}

// comparedToolName 判断相等比较的一端是否是当前分派函数的工具名表达式。
func comparedToolName(binary *ast.BinaryExpr, selector string) (string, bool) {
	for _, pair := range [][2]ast.Expr{{binary.X, binary.Y}, {binary.Y, binary.X}} {
		if !isCloudAgentToolNameExpression(pair[0], selector) {
			continue
		}
		if literal, ok := pair[1].(*ast.BasicLit); ok && literal.Kind == token.STRING {
			return strings.Trim(literal.Value, `"`), true
		}
	}
	return "", false
}

func isCloudAgentToolNameExpression(node ast.Node, selector string) bool {
	if selector == "" {
		return isFunctionNameSelector(node)
	}
	if ident, ok := node.(*ast.Ident); ok {
		return ident.Name == selector
	}
	if field, ok := node.(*ast.SelectorExpr); ok {
		if receiver, ok := field.X.(*ast.Ident); ok {
			return receiver.Name+"."+field.Sel.Name == selector
		}
	}
	return false
}

// isFunctionNameSelector 判断表达式是否是 `X.Function.Name`（工具调用名的统一读法）。
func isFunctionNameSelector(node ast.Node) bool {
	outer, ok := node.(*ast.SelectorExpr)
	if !ok || outer.Sel.Name != "Name" {
		return false
	}
	inner, ok := outer.X.(*ast.SelectorExpr)
	if !ok || inner.Sel.Name != "Function" {
		return false
	}
	_, ok = inner.X.(*ast.Ident)
	return ok
}

func collectStringLiterals(node ast.Node, out map[string]bool) {
	ast.Inspect(node, func(item ast.Node) bool {
		literal, ok := item.(*ast.BasicLit)
		if ok && literal.Kind == token.STRING {
			out[strings.Trim(literal.Value, `"`)] = true
		}
		return true
	})
}

func collectStringLiteralsOf(nodes []ast.Expr, out map[string]bool) {
	for _, node := range nodes {
		collectStringLiterals(node, out)
	}
}

func parseCloudAgentFile(t *testing.T, name string) *ast.File {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
	if err != nil {
		t.Fatalf("解析 %s 失败：%v", name, err)
	}
	return file
}

func sortedKeys(values map[string]bool) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func difference(from, without []string) []string {
	index := make(map[string]bool, len(without))
	for _, item := range without {
		index[item] = true
	}
	diff := make([]string, 0)
	for _, item := range from {
		if !index[item] {
			diff = append(diff, item)
		}
	}
	return diff
}
