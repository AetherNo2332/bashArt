package app

// 4AI 收敛桥接层：把 shortplay 合并文件用到的 canvasShell* 名字映射到 4AI
// canvasCommand* 引擎的同一套数据结构。这里只提供类型别名与纯函数，**不含第二套
// 命令表、发号源或字段声明**——命令表仍是 canvasCommandSpecs，执行仍走
// applyCloudAgentCanvasCommandWithLedger / canvasCommandHandleRead。
import (
	"fmt"
	"strings"
)

// 类型别名：字段索引、投影、预执行都复用 4AI 命令面的同一份节点/文件视图。
type canvasShellStep = canvasCommandStep
type canvasShellNode = canvasCommandNode
type canvasShellFS = canvasCommandFS

// 控制流连接符：程序执行层据此决定前一步失败后是否继续。
type canvasShellConnector uint8

const (
	canvasShellNone      canvasShellConnector = iota
	canvasShellAnd                            // &&
	canvasShellOr                             // ||
	canvasShellSemicolon                      // ;
)

// canvasShellError 与 canvasCommandError 同一错误域，避免两套 issue 口径。
func canvasShellError(issue, message string) error {
	return canvasCommandError("command", issue, message)
}

// canvasShellNormalizePath 是路径归一化的唯一实现（fs 视图与写侧共用）。
func canvasShellNormalizePath(raw string) string {
	path := strings.TrimSpace(raw)
	path = strings.ReplaceAll(path, "\\", "/")
	for _, prefix := range []string{"./", "/"} {
		for strings.HasPrefix(path, prefix) {
			path = strings.TrimPrefix(path, prefix)
		}
	}
	for strings.Contains(path, "//") {
		path = strings.Replace(path, "//", "/", -1)
	}
	return strings.TrimSuffix(path, "/")
}

// canvasShellLocalID 取 submap 子节点在父目录里的本地名。
func canvasShellLocalID(scopeID, nodeID string) string {
	if scopeID != "" && strings.HasPrefix(nodeID, scopeID+"__") {
		return strings.TrimPrefix(nodeID, scopeID+"__")
	}
	return nodeID
}

// canvasShellNotFound 是「路径不存在」的统一报错。
func canvasShellNotFound(fs *canvasShellFS, path string) error {
	message := fmt.Sprintf("路径 %s 不在当前画布", path)
	if fs != nil && strings.TrimSpace(fs.canvasID) != "" {
		message += "（画布 " + fs.canvasID + "）"
	}
	return canvasShellError("not_found", message)
}

// lookupLoose 按归一化路径查节点目录；字段索引的读面解析只认 4AI 建好的
// byPath / byID，不另建第三套路径索引。
func (fs *canvasShellFS) lookupLoose(path string) (canvasShellNode, bool) {
	if fs == nil {
		return canvasShellNode{}, false
	}
	key := canvasCommandPathKey(canvasShellNormalizePath(path))
	if index, ok := fs.byPath[key]; ok && index >= 0 && index < len(fs.nodes) {
		return fs.nodes[index], true
	}
	if index, ok := fs.byID[strings.TrimSpace(path)]; ok && index >= 0 && index < len(fs.nodes) {
		return fs.nodes[index], true
	}
	return canvasShellNode{}, false
}

// stringIDs 把 JSON 数组或字符串数组归一成非空 ID 列表。
func stringIDs(value any) []string {
	switch values := value.(type) {
	case []any:
		ids := make([]string, 0, len(values))
		for _, item := range values {
			if id := stringValue(item); id != "" {
				ids = append(ids, id)
			}
		}
		return ids
	case []string:
		ids := make([]string, 0, len(values))
		for _, item := range values {
			if id := strings.TrimSpace(item); id != "" {
				ids = append(ids, id)
			}
		}
		return ids
	}
	return nil
}

// dedupeStrings 去重且保持稳定顺序，供视频能力候选归一使用。
func dedupeStrings(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

// Reserved legacy namespace, rejected by prewarm. Skill text uses native read.
const canvasShellSkillDir = "skill"

// canvasShellEncodeArgs 用无 HTML 转义的 JSON 编码工具参数。
func canvasShellEncodeArgs(args map[string]any) string {
	encoded, err := marshalJSONNoHTMLEscape(args)
	if err != nil {
		return "{}"
	}
	return string(encoded)
}

// canvasShellFileNodePath / canvasShellResourceReferenceHint 是上传资源正文的只读视图路径。
func canvasShellFileNodePath(nodeID string) string {
	return "./file/" + nodeID + ".txt"
}

func canvasShellResourceReferenceHint(nodeID string) string {
	return "cat " + canvasShellFileNodePath(nodeID) + "（只读视图）"
}
