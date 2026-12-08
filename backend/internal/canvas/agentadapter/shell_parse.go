package agentadapter

import (
	"fmt"
	"strings"
	"unicode"
)

// FieldError 是画布命令面的结构化错误：Field / Issue 供模型修复与日志定位，
// Message 是可直接展示的中文说明。app 侧把它转换成自己的参数错误类型。
type FieldError struct {
	Field   string
	Issue   string
	Message string
}

func (e *FieldError) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

func commandError(field, issue, message string) error {
	return &FieldError{Field: field, Issue: issue, Message: message}
}

// UnknownCommandMessage 生成未知命令的统一提示。
func UnknownCommandMessage(name string) string {
	return fmt.Sprintf("不支持的命令 %q；支持的命令：%s。运行 canvas help 看用法与路径语义。参考关系由字段表达：给消费方节点写 referenceNodeIds / referenceTextNodeIds / 首尾帧字段，服务端自动维护连线", name, strings.Join(Names(false), "、"))
}

// Connector 是命令段与前一段的衔接方式；程序执行层据此短路。
type Connector uint8

const (
	ConnectorNone      Connector = iota
	ConnectorAnd                 // &&
	ConnectorOr                  // ||
	ConnectorSemicolon           // ;
)

func (c Connector) String() string {
	switch c {
	case ConnectorAnd:
		return "&&"
	case ConnectorOr:
		return "||"
	case ConnectorSemicolon:
		return ";"
	default:
		return ""
	}
}

// Step 是编译后的一条命令。Pipeline 只保存过滤段，第一段是主体。
type Step struct {
	Name     string
	Args     []string
	Number   bool
	Body     string
	Redirect string
	Pipeline []Step
	// Source 是本步骤的命令原文；Connector 是与前一步的衔接方式（&& / || / ;）。
	// 二者供程序执行层做逐步回执与短路判定，不改变单条命令的解析语义。
	Source    string
	Connector Connector
}

// Sensitive 报告该步骤是否写画布：写命令或带重定向都算。
func (s Step) Sensitive() bool {
	return Sensitive(s.Name) || s.Redirect != ""
}

// Destructive 报告该步骤在 auto 模式下是否仍要审批。
func (s Step) Destructive() bool {
	return Destructive(s.Name)
}

// Compile 把一条命令编译成按执行顺序排列的步骤。
func Compile(raw string) ([]Step, error) {
	return CompileStatements(raw)
}

type segment struct {
	Text      string
	Connector Connector
}

// CompileStatements 是编译的唯一实现：命令原文 → 保序步骤列表，每步带 Source 与 Connector。
func CompileStatements(raw string) ([]Step, error) {
	head, body, heredoc, err := splitHeredoc(raw)
	if err != nil {
		return nil, commandError("command", "invalid_value", err.Error())
	}
	segments, err := splitSegmentsEx(head)
	if err != nil {
		return nil, commandError("command", "invalid_value", err.Error())
	}
	steps := make([]Step, 0, len(segments))
	for index, item := range segments {
		stepsInSegment, parseErr := parseSegment(item.Text)
		if parseErr != nil {
			return nil, parseErr
		}
		// Source 保留每段的命令原文（管道左侧与过滤段各自独立），不再用整段
		// 文本覆盖：低层读路径凭 Source 判断是否含未消费的管道并 fail-closed。
		for i := range stepsInSegment {
			stepsInSegment[i].Connector = item.Connector
		}
		if index == len(segments)-1 && heredoc {
			attached := false
			for i := len(stepsInSegment) - 1; i >= 0; i-- {
				step := &stepsInSegment[i]
				switch {
				case step.Name == "cat" && step.Redirect != "":
					step.Body = body
					attached = true
				case step.Name == "edit" && len(step.Args) > 0 && step.Args[0] != "--glob":
					// edit <字段文件> <<EOF：多行正文写字段，值不占 Args。
					step.Body = body
					attached = true
				case step.Name == "new" && argsContain(step.Args, "--prompt"):
					// new <type> <title> --prompt <<EOF：多行正文预填 prompt/content。
					step.Body = body
					attached = true
				}
				if attached {
					break
				}
			}
			if !attached {
				return nil, commandError("command", "invalid_value", "heredoc 只能接在 cat > <字段文件>、edit <字段文件> 或 new ... --prompt 后面")
			}
		}
		steps = append(steps, stepsInSegment...)
	}
	if len(steps) == 0 {
		return nil, commandError("command", "required", "命令不能为空；运行 canvas help 查看用法")
	}
	return steps, nil
}

// splitHeredoc 取出命令末尾的 heredoc 正文。heredoc 只允许出现在最后一段，
// 且分隔符必须独占一行结束。
func splitHeredoc(raw string) (head, body string, ok bool, err error) {
	index := findHeredoc(raw)
	if index < 0 {
		return raw, "", false, nil
	}
	lineEnd := strings.IndexByte(raw[index:], '\n')
	if lineEnd < 0 {
		return "", "", false, fmt.Errorf("heredoc 缺少正文和结束标记")
	}
	lineEnd += index
	marker := strings.TrimSpace(raw[index:lineEnd])
	marker = strings.TrimPrefix(marker, "<<-")
	marker = strings.TrimPrefix(marker, "<<")
	marker = strings.Trim(strings.TrimSpace(marker), "'\"")
	if marker == "" {
		return "", "", false, fmt.Errorf("heredoc 缺少结束标记")
	}
	rest := raw[lineEnd+1:]
	lines := strings.Split(rest, "\n")
	for i, line := range lines {
		if strings.TrimSpace(line) == marker {
			body = strings.Join(lines[:i], "\n")
			if i < len(lines)-1 {
				trailing := strings.Join(lines[i+1:], "\n")
				if strings.TrimSpace(trailing) != "" {
					return "", "", false, fmt.Errorf("heredoc 结束后不能再有命令；请拆成多次调用")
				}
			}
			return strings.TrimRight(raw[:index], " 	"), body, true, nil
		}
	}
	return "", "", false, fmt.Errorf("heredoc 结束标记 %q 未找到", marker)
}

func findHeredoc(raw string) int {
	var quote rune
	for index, r := range raw {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '\'' || r == '"':
			quote = r
		case r == '<':
			if index+1 < len(raw) && raw[index+1] == '<' {
				return index
			}
		}
	}
	return -1
}

// splitSegmentsEx 按词法分隔符切段，并记录每段与前一段的衔接方式。
func splitSegmentsEx(raw string) ([]segment, error) {
	var segments []segment
	var current strings.Builder
	var quote rune
	connector := ConnectorNone
	flush := func(next Connector) {
		text := strings.TrimSpace(current.String())
		if text != "" {
			segments = append(segments, segment{Text: text, Connector: connector})
		}
		current.Reset()
		connector = next
	}
	runes := []rune(raw)
	for index := 0; index < len(runes); index++ {
		r := runes[index]
		switch {
		case quote != 0:
			current.WriteRune(r)
			if r == quote {
				quote = 0
			}
		case r == '\'' || r == '"':
			quote = r
			current.WriteRune(r)
		case r == '&' && index+1 < len(runes) && runes[index+1] == '&':
			index++
			flush(ConnectorAnd)
		case r == '|' && index+1 < len(runes) && runes[index+1] == '|':
			index++
			flush(ConnectorOr)
		case r == ';' || r == '\n':
			flush(ConnectorSemicolon)
		default:
			current.WriteRune(r)
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("引号未闭合")
	}
	flush(ConnectorNone)
	return segments, nil
}

func parseSegment(text string) ([]Step, error) {
	parts, err := splitPipes(text)
	if err != nil {
		return nil, commandError("command", "invalid_value", err.Error())
	}
	steps := make([]Step, 0, len(parts))
	for index, part := range parts {
		tokens, err := Tokens(part)
		if err != nil {
			return nil, commandError("command", "invalid_value", err.Error())
		}
		step, err := parseTokens(tokens)
		if err != nil {
			return nil, err
		}
		step.Source = strings.TrimSpace(part)
		if index > 0 && !pipelineFilter(step.Name) {
			return nil, commandError("command", "invalid_value", fmt.Sprintf("%s 不能作为管道过滤器；管道只支持 head/tail/grep/wc", step.Name))
		}
		steps = append(steps, step)
	}
	if len(steps) == 0 {
		return nil, commandError("command", "required", "命令不能为空")
	}
	if len(steps) > 1 {
		if !pipelineSource(steps[0].Name) {
			return nil, commandError("command", "invalid_value", fmt.Sprintf("%s 不能作为管道左侧；左侧只支持 cat/head/tail", steps[0].Name))
		}
		steps[0].Pipeline = steps[1:]
		steps = steps[:1]
	}
	return steps, nil
}

func splitPipes(text string) ([]string, error) {
	var parts []string
	var current strings.Builder
	var quote rune
	for _, r := range text {
		switch {
		case quote != 0:
			current.WriteRune(r)
			if r == quote {
				quote = 0
			}
		case r == '\'' || r == '"':
			quote = r
			current.WriteRune(r)
		case r == '|':
			parts = append(parts, strings.TrimSpace(current.String()))
			current.Reset()
		default:
			current.WriteRune(r)
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("引号未闭合")
	}
	parts = append(parts, strings.TrimSpace(current.String()))
	return parts, nil
}

func pipelineSource(name string) bool {
	switch name {
	case "cat", "head", "tail":
		return true
	default:
		return false
	}
}

func pipelineFilter(name string) bool {
	switch name {
	case "head", "tail", "grep", "wc":
		return true
	default:
		return false
	}
}

// Tokens 按引号与空白把一段命令切成参数。
func Tokens(command string) ([]string, error) {
	var out []string
	var current strings.Builder
	started := false
	var quote rune
	for _, r := range command {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
				continue
			}
			current.WriteRune(r)
		case r == '"' || r == '\'':
			quote = r
			started = true
		case unicode.IsSpace(r):
			if started {
				out = append(out, current.String())
				current.Reset()
				started = false
			}
		default:
			current.WriteRune(r)
			started = true
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("引号未闭合")
	}
	if started {
		out = append(out, current.String())
	}
	return out, nil
}

func parseTokens(tokens []string) (Step, error) {
	if len(tokens) == 0 {
		return Step{}, commandError("command", "required", "命令不能为空")
	}
	step := Step{Name: tokens[0]}
	if !Known(step.Name) {
		return Step{}, commandError("command", "unknown_command", UnknownCommandMessage(step.Name))
	}
	rest := tokens[1:]
	// 重定向只允许 cat > <字段文件>：写正文的唯一形态，不接受裸 echo/printf。
	for i := 0; i < len(rest); i++ {
		if rest[i] == ">" {
			if step.Name != "cat" {
				return Step{}, commandError("command", "unsupported", "只支持 cat > <字段文件> 写正文；其它命令没有重定向")
			}
			if i+1 >= len(rest) {
				return Step{}, commandError("command", "invalid_value", "cat > 缺少字段文件路径")
			}
			step.Redirect = rest[i+1]
			rest = append(append([]string{}, rest[:i]...), rest[i+2:]...)
			break
		}
	}
	switch step.Name {
	case "cat", "grep":
		rest, step.Number = stripNumberFlag(rest)
	case "wc":
		rest, _ = stripWordCountFlags(rest)
	case "ls":
		rest, step.Number = stripNumberFlag(rest)
	}
	step.Args = rest
	return step, nil
}

func stripNumberFlag(args []string) ([]string, bool) {
	numbered := false
	out := make([]string, 0, len(args))
	for _, arg := range args {
		switch arg {
		case "-n":
			numbered = true
		case "-l":
			out = append(out, arg)
		default:
			out = append(out, arg)
		}
	}
	return out, numbered
}

func stripWordCountFlags(args []string) ([]string, bool) {
	out := make([]string, 0, len(args))
	for _, arg := range args {
		switch arg {
		case "-l", "-w", "-c", "-lwc", "-lc", "-lw":
			continue
		default:
			out = append(out, arg)
		}
	}
	return out, true
}

// argsContain 只做 token 精确匹配；词法仍由 Tokens 唯一负责。
func argsContain(args []string, want string) bool {
	for _, arg := range args {
		if arg == want {
			return true
		}
	}
	return false
}
