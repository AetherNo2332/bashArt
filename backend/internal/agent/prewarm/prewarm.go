package prewarm

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// WireError 是预执行载荷的字段级解码错误。调用方决定映射到哪种 HTTP/工具
// 错误；本包不依赖 app 的错误类型。
type WireError struct {
	Field   string
	Issue   string
	Message string
}

func (e *WireError) Error() string { return e.Message }

func wireError(field, issue, message string) error {
	return &WireError{Field: field, Issue: issue, Message: message}
}

// Tool 是配方 wire 与内部预执行项的公共形态。Arguments 在解码时归一化为
// 规范 JSON 对象串，模型传对象、服务端/前端传规范字符串都得到同一指纹。
type Tool struct {
	Tool      string `json:"tool"`
	Arguments string `json:"arguments"`
}

// UnmarshalJSON decodes one prewarm tool item and canonicalizes its arguments.
func (t *Tool) UnmarshalJSON(data []byte) error {
	parsed, err := ParseTool(data)
	if err != nil {
		return err
	}
	*t = parsed
	return nil
}

// Program 是一段预执行程序（文本）。wire 上它就是一个字符串；命名类型只为挂上
// 解码期的旧形态拒绝。
type Program string

// UnmarshalJSON accepts only the string program form and rejects the retired
// item-array shape instead of silently ignoring it.
func (p *Program) UnmarshalJSON(data []byte) error {
	program, err := ParseProgramTransport(data)
	if err != nil {
		return err
	}
	*p = Program(program)
	return nil
}

// ParseTool decodes one prewarm tool item and canonicalizes its arguments.
func ParseTool(data []byte) (Tool, error) {
	var raw struct {
		Tool      string          `json:"tool"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return Tool{}, err
	}
	arguments, err := NormalizeArguments(raw.Arguments)
	if err != nil {
		return Tool{}, err
	}
	return Tool{Tool: strings.TrimSpace(raw.Tool), Arguments: arguments}, nil
}

// NormalizeArguments canonicalizes a prewarm argument payload. Empty and null
// become "{}"; objects and JSON-encoded object strings are both accepted.
func NormalizeArguments(raw json.RawMessage) (string, error) {
	arguments := strings.TrimSpace(string(raw))
	if arguments == "" || arguments == "null" {
		return "{}", nil
	}
	var object map[string]any
	if err := json.Unmarshal(raw, &object); err != nil {
		var text string
		if stringErr := json.Unmarshal(raw, &text); stringErr != nil {
			return "", fmt.Errorf("预执行参数 arguments 必须是 JSON 对象")
		}
		object = map[string]any{}
		if err := json.Unmarshal([]byte(strings.TrimSpace(text)), &object); err != nil {
			return "", fmt.Errorf("预执行参数 arguments 必须是 JSON 对象")
		}
	}
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(object); err != nil {
		return "", err
	}
	return string(bytes.TrimSuffix(buffer.Bytes(), []byte("\n"))), nil
}

// ParseProgramTransport decodes the prewarm program wire. Only a string is
// accepted; the retired item-array form is rejected with the replacement shape.
func ParseProgramTransport(data []byte) (string, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return "", nil
	}
	if trimmed[0] == '[' {
		return "", wireError("prewarm", "invalid_type",
			"prewarm 已改成一段程序（字符串），条目数组形态不再支持")
	}
	var text string
	if err := json.Unmarshal(trimmed, &text); err != nil {
		return "", wireError("prewarm", "invalid_type",
			"prewarm 必须是一段程序字符串（多行只读命令）")
	}
	return text, nil
}

// MountChange 是一次显式的技能挂载变更声明。集合语义，顺序无关。
type MountChange struct {
	Added   []string `json:"added"`
	Removed []string `json:"removed"`
}

// MountDiff 算两轮挂载增量，顺序沿用 next / previous 的出现顺序。
func MountDiff(previous, next []string) (added, removed []string) {
	before := make(map[string]bool, len(previous))
	for _, id := range previous {
		before[id] = true
	}
	after := make(map[string]bool, len(next))
	for _, id := range next {
		after[id] = true
	}
	for _, id := range next {
		if !before[id] {
			added = append(added, id)
		}
	}
	for _, id := range previous {
		if !after[id] {
			removed = append(removed, id)
		}
	}
	return added, removed
}

// StringSetContains 判断 want 的每一项都在 have 里（子集判据，不看顺序）。
// 空 want 恒成立：没声明新增就不会补读。
func StringSetContains(have, want []string) bool {
	set := make(map[string]bool, len(have))
	for _, id := range have {
		set[id] = true
	}
	for _, id := range want {
		if !set[id] {
			return false
		}
	}
	return true
}

// ToolCovered 判断内部预执行项里是否已有某个工具（不比较参数）。
func ToolCovered(tools []string, tool string) bool {
	for _, name := range tools {
		if name == tool {
			return true
		}
	}
	return false
}

// HasItem 判断清单里是否已有完全相同的条目（工具名 + 规范化参数）。
func HasItem(items []Tool, tool, arguments string) bool {
	for _, existing := range items {
		if existing.Tool == tool && existing.Arguments == arguments {
			return true
		}
	}
	return false
}

// Outcome 是一次程序步骤的通用结果。命令原文用于失败回执定位。
type Outcome struct {
	Skipped bool
	Err     error
	Command string
}

// LastFailure 按 shell 语义返回最后一条非 skipped 步骤是否失败。index 为 0 基；
// ok=false 表示没有可判定的失败步骤（全部 skipped 或最后一步成功）。
func LastFailure(outcomes []Outcome) (index int, ok bool) {
	last := -1
	for position, outcome := range outcomes {
		if !outcome.Skipped {
			last = position
		}
	}
	if last < 0 || outcomes[last].Err == nil {
		return 0, false
	}
	return last, true
}

// SingleLine 把多行命令/错误压成一行回执：含换行会被上层脱敏成通用文案。
func SingleLine(text string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(text, "\r", "\n")), " ")
}
