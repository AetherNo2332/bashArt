package app

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
	"yingce/backend/internal/canvas/document"
)

func canvasCommandValueText(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(typed), 'f', -1, 32)
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	default:
		encoded, err := json.MarshalIndent(value, "", "  ")
		if err != nil {
			return fmt.Sprint(value)
		}
		return string(encoded)
	}
}

func canvasCommandRenderNode(entry canvasCommandNode) (string, error) {
	if !entry.Known {
		return "", canvasCommandError("command", "unsupported", fmt.Sprintf("节点 %s 的类型 %q 未注册能力，无法以文档形式读取；改用 canvas_get_state 查看基础信息", entry.ID, entry.Type))
	}
	node := entry.Node
	if entry.readNode != nil {
		node = entry.readNode
	}
	text, err := document.Render(entry.Descriptor, node)
	if err != nil {
		return "", canvasCommandError("command", "invalid_value", fmt.Sprintf("节点 %s 无法渲染成文档：%s", entry.ID, err.Error()))
	}
	if entry.readNode != nil {
		meta, _ := entry.readNode["metadata"].(map[string]any)
		if info := meta["modelInfo"]; info != nil {
			text += "\n\n## 模型选择\n" + canvasCommandValueText(info)
		}
	}
	return text, nil
}

func canvasCommandSubmapIndex(fs *canvasCommandFS, submapID string) string {
	children := fs.children(submapID)
	if len(children) == 0 {
		return "# 子节点：（空 submap；用 new --in " + submapID + " <type> <title> 创建）\n"
	}
	var out strings.Builder
	out.WriteString("# 子节点（" + strconv.Itoa(len(children)) + " 个）：\n")
	for _, child := range children {
		out.WriteString("#   " + child.Path + "	" + strings.TrimSpace(stringValue(child.Node["title"])) + "\n")
	}
	return out.String()
}

func canvasCommandSplitLines(text string) []string {
	return document.ValueLines(text)
}

func canvasCommandTruncate(text string, limit int) (string, bool) {
	if utf8.RuneCountInString(text) <= limit {
		return text, false
	}
	runes := []rune(text)
	return string(runes[:limit]) + "\n# 输出已截断", true
}

func canvasCommandGlobMatch(pattern, path string) bool {
	return canvasCommandGlobSegments(strings.Split(pattern, "/"), strings.Split(path, "/"))
}

func canvasCommandGlobSegments(pattern, path []string) bool {
	if len(pattern) == 0 {
		return len(path) == 0
	}
	if pattern[0] == "**" {
		for index := 0; index <= len(path); index++ {
			if canvasCommandGlobSegments(pattern[1:], path[index:]) {
				return true
			}
		}
		return false
	}
	if len(path) == 0 || !canvasCommandGlobSegment(pattern[0], path[0]) {
		return false
	}
	return canvasCommandGlobSegments(pattern[1:], path[1:])
}

func canvasCommandGlobSegment(pattern, text string) bool {
	p, t := []rune(pattern), []rune(text)
	pi, ti, star, mark := 0, 0, -1, 0
	for ti < len(t) {
		switch {
		case pi < len(p) && (p[pi] == '?' || p[pi] == t[ti]):
			pi++
			ti++
		case pi < len(p) && p[pi] == '*':
			star = pi
			mark = ti
			pi++
		case star >= 0:
			pi = star + 1
			mark++
			ti = mark
		default:
			return false
		}
	}
	for pi < len(p) && p[pi] == '*' {
		pi++
	}
	return pi == len(p)
}
