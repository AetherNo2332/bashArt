package canvasruntime

import (
	"fmt"
	"strconv"
	"strings"

	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/document"
)

func canvasCommandValueText(value any) string {
	return agentadapter.ValueText(value)
}

func canvasCommandRenderNode(entry canvasCommandNode) (string, error) {
	if !entry.Known {
		return "", canvasCommandError("command", "unsupported", fmt.Sprintf("节点 %s 的类型 %q 未注册能力，无法以文档形式读取；改用 canvas_get_state 查看基础信息", entry.ID, entry.Type))
	}
	node := entry.Node
	if entry.ReadNode != nil {
		node = entry.ReadNode
	}
	text, err := document.Render(entry.Descriptor, node)
	if err != nil {
		return "", canvasCommandError("command", "invalid_value", fmt.Sprintf("节点 %s 无法渲染成文档：%s", entry.ID, err.Error()))
	}
	if entry.ReadNode != nil {
		meta, _ := entry.ReadNode["metadata"].(map[string]any)
		if info := meta["modelInfo"]; info != nil {
			text += "\n\n## 模型选择\n" + canvasCommandValueText(info)
		}
	}
	return text, nil
}

func canvasCommandSubmapIndex(fs *canvasCommandFS, submapID string) string {
	children := fs.Children(submapID)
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
	return agentadapter.SplitLines(text)
}

func canvasCommandTruncate(text string, limit int) (string, bool) {
	return agentadapter.Truncate(text, limit)
}

func canvasCommandGlobMatch(pattern, path string) bool {
	return agentadapter.GlobMatch(pattern, path)
}
