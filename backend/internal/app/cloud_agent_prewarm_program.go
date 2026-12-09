package app

// 预执行程序（prewarm program）：`conversation_create` 与会话请求里的 `prewarm`
// 字段现在承载的是**一段 canvas 程序**，不是预读清单。
//
// 语义（21 号 §4.2）：`prewarm` = 「创建这个会话时，它需要先知道什么」。
// 载荷是画布命令面的程序文本（多行、逐行执行、`&&` / `||` 控制流），
// 执行期一次编译、一次执行、一条回执（回执的 steps 逐条带每步结果）。
//
// 为什么是「字段 + 程序」而不是「工具 + 清单」：
//   - 字段 = 随会话创建一次性成立的事实；工具 = 运行时可反复调用的动作。
//     预执行的时机被钉死在建 run 路径上（早于任何审批与计费），做成工具等于把
//     一次性建仓事实暴露成动作，语义反了。
//   - 程序不是新语法：`canvas` 工具的 `command` 参数本来就是程序。prewarm 只是
//     把它复用成「会话开工前的一次性执行」。
//
// 只读保证（21 号 §4.2.3 第 5 条）由两条判据合成，二者缺一不可：
//   ① **编译层 write op 为空**：`cloudAgentCanvasWriteOps` 是全仓唯一「哪些写法
//     算写」的定义（命令表的 Sensitive 列只是它的一个输入，不是判据本身）。
//   ② **不在副作用名单里**：`preset save` / `preset delete` 在命令表里
//     Sensitive=false（它写的是用户级预制件、不写画布），但它有副作用，而预执行
//     必须零副作用。
// 命中任一条 → 建 run 时报错，指名**行号**与**命令名**。
import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"bytes"
	agentprewarm "yingce/backend/internal/agent/prewarm"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
)

// 4AI 基座没有 shortplay 的 internal/agent/tool 策略表；画布命令面工具名在
// agent_tool_catalog.go 里以字面量 "canvas" 注册。这里收敛为单一常量，供
// prewarm / preset 三个移植文件共用，不另造第二张工具注册表。
const cloudAgentCanvasToolName = "canvas"

// marshalJSONNoHTMLEscape 与 shortplay json_no_html_escape.go 同语义：工具回执、
// 模型提示与预执行参数按文本读取，不能被 encoding/json 默认的 HTML 转义污染。
func marshalJSONNoHTMLEscape(value any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte("\n")), nil
}

const (
	// cloudAgentPrewarmProgramMaxBytes 是程序文本的体积上限。程序是「创建方已经
	// 知道的确定性前缀」，超长说明创建方在借它搬运正文。
	cloudAgentPrewarmProgramMaxBytes = 64 << 10
	// cloudAgentPrewarmProgramMaxSteps 是程序的语句数上限。预执行省的是首轮侦察
	// 往返，不是无限量搬运。
	cloudAgentPrewarmProgramMaxSteps = 32
)

// cloudAgentPrewarmProgramReadCommands 是程序里允许出现的只读命令：画布命令表
// 18 条里的 10 条。写命令一条都不许进程序（见 validateCloudAgentPrewarmProgram）。
var cloudAgentPrewarmProgramReadCommands = []string{"pwd", "ls", "cat", "grep", "wc", "head", "tail", "find", "log", "help"}

// cloudAgentPrewarmProgramSideEffects 是「命令表 Sensitive=false、但有用户级副作用」
// 的命令。值是副作用的一句话描述，直接进报错文案。
var cloudAgentPrewarmProgramSideEffects = map[string]string{
	"preset save":   "写用户级预制件",
	"preset delete": "删除用户级预制件",
}

// CloudAgentPrewarmProgram 是一段预执行程序（canvas 命令文本）。wire 形态与
// 旧条目数组的拒绝规则在 internal/agent/prewarm；这里保留字段级错误翻译。
type CloudAgentPrewarmProgram string

func (p *CloudAgentPrewarmProgram) UnmarshalJSON(data []byte) error {
	program, err := agentprewarm.ParseProgramTransport(data)
	if err != nil {
		var wire *agentprewarm.WireError
		if errors.As(err, &wire) {
			return canvasruntime.CloudAgentFieldError(wire.Field, wire.Issue, wire.Message)
		}
		return err
	}
	*p = CloudAgentPrewarmProgram(program)
	return nil
}

// cloudAgentPrewarmProgramStatement 是程序里的一条语句：解析出的步骤 + 它在程序里
// 的行号（1 起）。
type cloudAgentPrewarmProgramStatement struct {
	Step canvasruntime.CanvasShellStep
	Line int
}

// cloudAgentPrewarmProgramStatements 把程序切成语句，并记下每条语句的行号。
//
// 行号是报错定位的唯一依据（「第 3 行的 rm 是写命令」），所以这里按**词法层的
// 分隔符**切：换行与 `&&` / `||` / `;` 断开语句，`|` 不断开（管道归一化成一条语句）。
// 切法与 canvasShellParseProgram 同源，语句顺序与编译出的 op 一一对应。
func cloudAgentPrewarmProgramStatements(program string) ([]cloudAgentPrewarmProgramStatement, error) {
	// 与画布命令面共用同一个编译器：语句切分、命令白名单与转义规则没有第二份定义。
	steps, err := canvasruntime.CanvasCommandCompileStatements(program)
	if err != nil {
		return nil, err
	}
	statements := make([]cloudAgentPrewarmProgramStatement, 0, len(steps))
	offset := 0
	for _, step := range steps {
		source := strings.TrimSpace(step.Source)
		line := 1
		if index := strings.Index(program[offset:], source); index >= 0 {
			line = cloudAgentPrewarmProgramLineOf(program, offset+index)
			offset += index + len(source)
		}
		statements = append(statements, cloudAgentPrewarmProgramStatement{Step: step, Line: line})
	}
	return statements, nil
}

// cloudAgentPrewarmProgramLineOf 算出某个字节偏移所在行（1 起）。
func cloudAgentPrewarmProgramLineOf(program string, offset int) int {
	if offset > len(program) {
		offset = len(program)
	}
	if offset < 0 {
		offset = 0
	}
	return 1 + strings.Count(program[:offset], "\n")
}

// cloudAgentPrewarmProgramCompile 编译程序：走画布命令面的解释层，所以「哪些写法
// 算写」只有这一处定义（cloudAgentCanvasWriteOps）。
func cloudAgentPrewarmProgramCompile(program string) (*cloudAgentCanvasProgram, error) {
	call := cloudAgentCall{ID: "prewarm"}
	call.Function.Name = cloudAgentCanvasToolName
	call.Function.Arguments = canvasruntime.CanvasShellEncodeArgs(map[string]any{"command": program})
	return cloudAgentCanvasCompile(call)
}

// validateCloudAgentPrewarmProgram 是预执行程序的只读校验（21 号 §4.2.3 第 5 条）。
//
// 判据两条合成：① 编译层 write op 为空；② 命令不在副作用名单里。
// 命中即报错，指名行号与命令名，并给出可复制的正确写法。
func validateCloudAgentPrewarmProgram(program string) error {
	trimmed := strings.TrimSpace(program)
	if trimmed == "" {
		return nil
	}
	if len(trimmed) > cloudAgentPrewarmProgramMaxBytes {
		return canvasruntime.CloudAgentFieldError("prewarm", "invalid_value",
			fmt.Sprintf("预执行程序过长（上限 %d 字节）；程序是「创建方已经知道的确定性前缀」，不是搬运正文的地方", cloudAgentPrewarmProgramMaxBytes))
	}
	statements, err := cloudAgentPrewarmProgramStatements(trimmed)
	if err != nil {
		return canvasruntime.CloudAgentFieldError("prewarm", "invalid_value",
			"预执行程序语法有误："+err.Error())
	}
	if len(statements) > cloudAgentPrewarmProgramMaxSteps {
		return canvasruntime.CloudAgentFieldError("prewarm", "invalid_value",
			fmt.Sprintf("预执行程序步数过多（%d 步，上限 %d 步）", len(statements), cloudAgentPrewarmProgramMaxSteps))
	}
	compiled, err := cloudAgentPrewarmProgramCompile(trimmed)
	if err != nil {
		return canvasruntime.CloudAgentFieldError("prewarm", "invalid_value",
			"预执行程序编译失败："+err.Error())
	}
	// 判据①：编译层 write op。op 与语句一一对应，索引即语句索引。
	for index, op := range compiled.Ops {
		if !op.Write {
			continue
		}
		line := 0
		if index < len(statements) {
			line = statements[index].Line
		}
		return canvasruntime.CloudAgentFieldError("prewarm", "invalid_value",
			fmt.Sprintf("预执行程序第 %d 行的 %q 是写命令。预执行发生在建 run 路径上、早于任何审批与计费，必须零副作用，写命令一条都不许进程序。程序只允许这些只读命令：%s",
				line, op.Step.Name, strings.Join(cloudAgentPrewarmProgramReadCommands, "、")))
	}
	// 判据②：副作用名单。命令表 Sensitive=false 不等于没有副作用。
	for _, statement := range statements {
		key := cloudAgentPrewarmProgramStatementKey(statement.Step)
		if effect, ok := cloudAgentPrewarmProgramSideEffects[key]; ok {
			return canvasruntime.CloudAgentFieldError("prewarm", "invalid_value",
				fmt.Sprintf("预执行程序第 %d 行的 %q 有副作用（%s）。预执行必须零副作用，这类命令一条都不许进程序", statement.Line, key, effect))
		}
	}
	// 命令白名单：程序里出现的每条命令都必须在只读清单内。
	for _, statement := range statements {
		if !cloudAgentPrewarmProgramCommandAllowed(statement.Step.Name) {
			return canvasruntime.CloudAgentFieldError("prewarm", "invalid_value",
				fmt.Sprintf("预执行程序第 %d 行的 %q 不在允许的只读命令清单内。程序只允许这些命令：%s",
					statement.Line, statement.Step.Name, strings.Join(cloudAgentPrewarmProgramReadCommands, "、")))
		}
	}
	// 判据③：参数完整性。上面三条只看「命令名」，看不到「这条命令少了必填参数」——
	// 例如 `cat` 没有路径在解析层是合法语句，缺参只在执行期报错。预执行跑在建 run
	// 路径上，一条注定失败的程序会让创建方以为「会话已经知道这些」，所以缺参必须在
	// 建 run 时暴露，而不是变成首轮里一条 isError 的 toolResult。
	//
	// 这里只做**语法层**的必填参数检查，不调用执行层函数：执行层要先解析路径，空画布
	// 下任何路径都解析不到，会把「路径不存在」误报成「参数不完整」。
	for _, statement := range statements {
		for _, argument := range statement.Step.Args {
			if normalized := canvasruntime.CanvasShellNormalizePath(argument); normalized == canvasruntime.CanvasShellSkillDir || strings.HasPrefix(normalized, canvasruntime.CanvasShellSkillDir+"/") {
				return canvasruntime.CloudAgentFieldError("prewarm", "invalid_value", "Skill 文本由 Worker 原生 read 读取；prewarm 仅支持画布业务数据，不支持 ./skill 路径")
			}
		}
		if err := cloudAgentPrewarmProgramValidateArgs(statement.Step); err != nil {
			return canvasruntime.CloudAgentFieldError("prewarm", "invalid_value",
				fmt.Sprintf("预执行程序第 %d 行的 %q 参数不完整或不受支持：%s", statement.Line, statement.Step.Name, err.Error()))
		}
	}
	return nil
}

// cloudAgentPrewarmProgramValidateArgs 检查一条语句的必填参数是否在场。
//
// 判据只看「这条命令自身能不能成立」，与画布内容无关（路径是否存在由执行期决定）。
func cloudAgentPrewarmProgramValidateArgs(step canvasruntime.CanvasShellStep) error {
	switch step.Name {
	case "cat":
		if !canvasShellPrewarmHasPositional(step.Args) {
			return errors.New("cat 缺少路径")
		}
	case "grep":
		if !canvasShellPrewarmHasPositional(step.Args) {
			return errors.New("grep 缺少要查找的字面量")
		}
	case "wc":
		if !canvasShellPrewarmHasPositional(step.Args) {
			return errors.New("wc 缺少路径")
		}
	case "head", "tail":
		if !canvasShellPrewarmHasPositional(step.Args) {
			return fmt.Errorf("%s 缺少路径", step.Name)
		}
	case "find":
		if !canvasShellPrewarmHasPositional(step.Args) {
			return errors.New("find 缺少路径通配")
		}
	default:
		// pwd / log / help 没有必填参数。
		return nil
	}
	return nil
}

// canvasShellPrewarmHasPositional 报告参数里有没有非开关的位置参数。
// `-n 20` 的 20 是开关值，不算位置参数；`-lwc` 这类合并开关也不算。
func canvasShellPrewarmHasPositional(args []string) bool {
	skipNext := false
	for _, arg := range args {
		if skipNext {
			skipNext = false
			continue
		}
		if arg == "-n" {
			skipNext = true
			continue
		}
		if strings.HasPrefix(arg, "-") && arg != "-" {
			continue
		}
		return true
	}
	return false
}

// cloudAgentPrewarmProgramStatementKey 取一条语句的判别键：命令名 + 首个参数
// （`preset save` 与 `preset delete` 要能分开，所以带上子命令）。
func cloudAgentPrewarmProgramStatementKey(step canvasruntime.CanvasShellStep) string {
	if len(step.Args) == 0 {
		return step.Name
	}
	return step.Name + " " + step.Args[0]
}

// cloudAgentPrewarmProgramCommandAllowed 报告命令是否在预执行允许的只读清单内。
func cloudAgentPrewarmProgramCommandAllowed(name string) bool {
	for _, allowed := range cloudAgentPrewarmProgramReadCommands {
		if name == allowed {
			return true
		}
	}
	return false
}

// cloudAgentPrewarmProgramAppendCommand 把一条命令并进程序，返回新程序。
//
// 重复判定按语义（命令名 + 参数）而不是文本：同一份 SKILL.md 读两遍是纯浪费，
// 而两条写法不同、意思相同的命令各读一次才是真浪费。
func cloudAgentPrewarmProgramAppendCommand(program string, command string) (string, error) {
	command = strings.TrimSpace(command)
	if command == "" {
		return program, nil
	}
	statements, err := cloudAgentPrewarmProgramStatements(command)
	if err != nil {
		return program, err
	}
	if len(statements) == 0 {
		return program, nil
	}
	if cloudAgentPrewarmProgramHasStatement(program, statements[0].Step) {
		return program, nil
	}
	if strings.TrimSpace(program) == "" {
		return command, nil
	}
	return strings.TrimRight(program, "\n") + "\n" + command, nil
}

// cloudAgentPrewarmProgramHasStatement 判断程序里是否已有语义相同的一条语句。
func cloudAgentPrewarmProgramHasStatement(program string, step canvasruntime.CanvasShellStep) bool {
	if strings.TrimSpace(program) == "" {
		return false
	}
	statements, err := cloudAgentPrewarmProgramStatements(program)
	if err != nil {
		return false
	}
	for _, statement := range statements {
		if statement.Step.Name != step.Name {
			continue
		}
		if len(statement.Step.Args) != len(step.Args) {
			continue
		}
		equal := true
		for index := range step.Args {
			if statement.Step.Args[index] != step.Args[index] {
				equal = false
				break
			}
		}
		if equal {
			return true
		}
	}
	return false
}

// cloudAgentPrewarmProgramReadsNode 判断程序里是否已经**整份**读过某节点的正文
// （`cat ./<节点ID>/<字段>`）。
//
// 只认 `cat`：`head` / `tail` / `grep` 读的是片段，既不算「读过正文」，也不会
// 建立读账本（整份交付才记账），所以不改变聚焦节点的补读判定。
func cloudAgentPrewarmProgramReadsNode(program string, nodeID string) bool {
	prefix := nodeID + "/"
	for _, statement := range cloudAgentPrewarmProgramReadStatements(program) {
		if statement.Step.Name != "cat" {
			continue
		}
		for _, arg := range statement.Step.Args {
			path := canvasruntime.CanvasShellNormalizePath(arg)
			if strings.HasPrefix(path, prefix) {
				return true
			}
		}
	}
	return false
}

// cloudAgentPrewarmProgramReadStatements 取程序里的语句（解析失败时返回空：
// 语法错误由校验层统一报错，这里只做「有没有读过」的判定）。
func cloudAgentPrewarmProgramReadStatements(program string) []cloudAgentPrewarmProgramStatement {
	if strings.TrimSpace(program) == "" {
		return nil
	}
	statements, err := cloudAgentPrewarmProgramStatements(program)
	if err != nil {
		return nil
	}
	return statements
}

// cloudAgentPrewarmProgramItem 把程序包成一条预执行项：画布命令面的一次调用。
//
// 程序是「一次编译、一次执行、一条回执」，所以它对应**一条**工具调用，
// 不是每条命令一条——回执里的 steps 逐条带每步结果。
func cloudAgentPrewarmProgramItem(program string) (CloudAgentPrewarmTool, error) {
	arguments, err := marshalJSONNoHTMLEscape(map[string]any{"command": program})
	if err != nil {
		return CloudAgentPrewarmTool{}, err
	}
	return CloudAgentPrewarmTool{Tool: cloudAgentCanvasToolName, Arguments: string(arguments)}, nil
}
