package agentadapter

// Spec 是画布命令表的一行声明。
//
// Sensitive 管只读拒写与写管道，Destructive 管 auto 模式下仍要审批（当前只有 rm）。
type Spec struct {
	Name        string
	Usage       string
	Summary     string
	Sensitive   bool
	Destructive bool
	Action      string
}

// specs 是 canvas 工具命令表的唯一声明。
var specs = []Spec{
	{Name: "pwd", Usage: "pwd", Summary: "打印当前挂载的画布 ID"},
	{Name: "ls", Usage: "ls [-l] [path]", Summary: "列节点目录、字段文件或可创建类型（--types）"},
	{Name: "cat", Usage: "cat [-n] <path>", Summary: "打印节点文档或字段文件原文；-n 带行号"},
	{Name: "grep", Usage: "grep [-n] <path> <pattern...>", Summary: "在字段值行里查找字面量，输出 路径:文本"},
	{Name: "wc", Usage: "wc [-lwc] <path>", Summary: "统计字段值的行数、词数、字符数"},
	{Name: "head", Usage: "head [-n N] <path>", Summary: "打印前 N 行（默认 10）"},
	{Name: "tail", Usage: "tail [-n N] <path>", Summary: "打印后 N 行（默认 10）"},
	{Name: "find", Usage: "find <pattern...>", Summary: "按路径通配查找节点目录与字段文件；* 段内、** 跨段"},
	{Name: "sed", Usage: "sed -i s/<原文>/<替换>/ <字段文件>", Summary: "就地替换字段值里唯一命中的一段文本", Sensitive: true, Action: "就地替换正文"},
	{Name: "new", Usage: "new [--in <submap>] <type> <title...> [--prompt 正文] [--run]", Summary: "新建节点，ID 由服务端按高水位发号；--prompt 可接 <<'EOF' 多行正文；--run 建完立即提交生成", Sensitive: true, Action: "新建节点"},
	{Name: "dup", Usage: "dup <nodedir> <title...>", Summary: "复制节点；submap 连同子节点复制，内部引用重映射，外部引用不复制", Sensitive: true, Action: "复制节点"},
	{Name: "mv", Usage: "mv <nodedir> <title...>", Summary: "只改节点标题，ID 与路径不变", Sensitive: true, Action: "重命名"},
	{Name: "rm", Usage: "rm <nodedir>", Summary: "删除节点；submap 级联删除子节点，任何权限模式下都需审批", Sensitive: true, Destructive: true, Action: "删除节点"},
	{Name: "run", Usage: "run <nodedir...> [--glob <pattern>] [--mode image|video|audio] [--concurrency N] [--max-retries N] [--canary]", Summary: "按节点 generationSettings 批量触发生成；new --run 会展开为 new && run @new，结果逐条回写各自节点", Sensitive: true, Action: "触发生成"},
	{Name: "edit", Usage: "edit <字段文件> [value...] | edit <字段文件> <<'EOF' | edit --glob <pattern> <value...>", Summary: "写字段文件；省略值表示清空，heredoc 提供多行正文", Sensitive: true, Action: "写字段"},
	{Name: "log", Usage: "log [-n N]", Summary: "打印本画布最近的 Agent 写入留痕"},
	{Name: "preset", Usage: "preset list", Summary: "列出当前用户的 submap 模板；保存和删除使用页面入口", Sensitive: false, Action: "查看模板"},
	{Name: "help", Usage: "help", Summary: "打印命令清单与路径语义"},
}

// Specs 返回命令表副本，调用方可以安全遍历或排序。
func Specs() []Spec {
	out := make([]Spec, len(specs))
	copy(out, specs)
	return out
}

// SpecFor 按名字查命令声明。
func SpecFor(name string) (Spec, bool) {
	for _, spec := range specs {
		if spec.Name == name {
			return spec, true
		}
	}
	return Spec{}, false
}

// Known 报告命令名前缀是否受支持。
func Known(name string) bool {
	_, ok := SpecFor(name)
	return ok
}

// Sensitive 报告命令是否会修改画布或用户数据。
func Sensitive(name string) bool {
	spec, ok := SpecFor(name)
	return ok && spec.Sensitive
}

// Destructive 报告命令在 auto 模式下是否仍需要逐项审批。
func Destructive(name string) bool {
	spec, ok := SpecFor(name)
	return ok && spec.Destructive
}

// Names 列出命令名；onlySensitive 只返回写命令。
func Names(onlySensitive bool) []string {
	names := make([]string, 0, len(specs))
	for _, spec := range specs {
		if onlySensitive && !spec.Sensitive {
			continue
		}
		names = append(names, spec.Name)
	}
	return names
}

// Action 返回命令的人类可读动作描述。
func Action(name string) string {
	if spec, ok := SpecFor(name); ok && spec.Action != "" {
		return spec.Action
	}
	return "执行 " + name + " "
}
