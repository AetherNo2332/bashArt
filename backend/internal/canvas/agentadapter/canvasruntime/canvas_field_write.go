package canvasruntime

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
	"yingce/backend/internal/canvas/capability"
)

func canvasCommandEdit(doc map[string]any, fs *canvasCommandFS, step canvasCommandStep) (cloudAgentApprovalPreviewItem, string, error) {
	args := step.Args
	if len(args) == 0 {
		return cloudAgentApprovalPreviewItem{}, "", canvasCommandError("command", "required", "edit 需要 <字段文件> 或 --glob <pattern>")
	}
	glob := false
	if args[0] == "--glob" {
		if len(args) < 2 {
			return cloudAgentApprovalPreviewItem{}, "", canvasCommandError("command", "required", "edit --glob 缺少 pattern")
		}
		glob = true
		args = args[1:]
	}
	if glob {
		pattern := canvasCommandPathKey(args[0])
		value := strings.Join(args[1:], " ")
		targets := canvasCommandFieldPaths(fs)
		matched := make([]string, 0)
		for _, path := range targets {
			if canvasCommandGlobMatch(pattern, canvasCommandPathKey(path)) {
				matched = append(matched, path)
			}
		}
		if len(matched) == 0 {
			return cloudAgentApprovalPreviewItem{}, "", canvasCommandError("command", "not_found", fmt.Sprintf("--glob %s 没有匹配到任何字段文件", args[0]))
		}
		outputs := make([]string, 0, len(matched))
		for _, path := range matched {
			entry, key, err := fs.ResolveFieldPath(path)
			if err != nil {
				return cloudAgentApprovalPreviewItem{}, "", err
			}
			if err := canvasCommandWriteField(entry, key, value); err != nil {
				return cloudAgentApprovalPreviewItem{}, "", err
			}
			outputs = append(outputs, entry.Path+key)
		}
		return cloudAgentApprovalPreviewItem{Operation: "edit", Fields: []string{args[0]}, Summary: fmt.Sprintf("批量写入 %d 个字段文件", len(matched))}, "已写入 " + strings.Join(outputs, "、"), nil
	}
	if len(args) < 1 {
		return cloudAgentApprovalPreviewItem{}, "", canvasCommandError("command", "required", "edit 需要字段文件路径")
	}
	entry, key, err := fs.ResolveFieldPath(args[0])
	if err != nil {
		return cloudAgentApprovalPreviewItem{}, "", err
	}
	// heredoc 与行内值二选一：多行正文落 step.Body，不参与 token 拼接。
	value := strings.Join(args[1:], " ")
	if step.Body != "" {
		if value != "" {
			return cloudAgentApprovalPreviewItem{}, "", canvasCommandError("command", "invalid_value", "edit 的 heredoc 正文与行内值二选一，不能同时给")
		}
		value = step.Body
	}
	if err := canvasCommandWriteField(entry, key, value); err != nil {
		return cloudAgentApprovalPreviewItem{}, "", err
	}
	writes := utf8.RuneCountInString(value)
	suffix := ""
	if step.Body != "" {
		suffix = fmt.Sprintf("（%d 字）", writes)
	}
	return cloudAgentApprovalPreviewItem{Operation: "edit", NodeID: entry.ID, NodeTitle: strings.TrimSpace(stringValue(entry.Node["title"])), NodeType: entry.Type, NodeTypeLabel: entry.Descriptor.Label, Fields: []string{key}, Summary: fmt.Sprintf("写入 %s%s", entry.Path, key)}, fmt.Sprintf("已写入 %s%s%s", entry.Path, key, suffix), nil
}

func canvasCommandSed(doc map[string]any, fs *canvasCommandFS, step canvasCommandStep) (cloudAgentApprovalPreviewItem, string, error) {
	if len(step.Args) != 3 || step.Args[0] != "-i" {
		return cloudAgentApprovalPreviewItem{}, "", canvasCommandError("command", "invalid_value", "sed 只支持 sed -i s/<原文>/<替换>/ <字段文件>")
	}
	from, to, err := canvasCommandParseSubstitution(step.Args[1])
	if err != nil {
		return cloudAgentApprovalPreviewItem{}, "", err
	}
	entry, key, err := fs.ResolveFieldPath(step.Args[2])
	if err != nil {
		return cloudAgentApprovalPreviewItem{}, "", err
	}
	if err := canvasCommandRequireUnlocked(entry); err != nil {
		return cloudAgentApprovalPreviewItem{}, "", err
	}
	value, _ := canvasCommandFieldValue(entry, key)
	text := canvasCommandValueText(value)
	if count := strings.Count(text, from); count != 1 {
		return cloudAgentApprovalPreviewItem{}, "", canvasCommandError("command", "invalid_value", fmt.Sprintf("sed 原文必须在字段值里唯一命中，当前命中 %d 次；请扩大匹配片段，或改用 cat > <字段文件> <<'EOF' 整段重写", count))
	}
	if err := canvasCommandWriteField(entry, key, strings.Replace(text, from, to, 1)); err != nil {
		return cloudAgentApprovalPreviewItem{}, "", err
	}
	return cloudAgentApprovalPreviewItem{Operation: "sed", NodeID: entry.ID, NodeTitle: strings.TrimSpace(stringValue(entry.Node["title"])), NodeType: entry.Type, NodeTypeLabel: entry.Descriptor.Label, Fields: []string{key}, Summary: fmt.Sprintf("替换 %s%s 中的一段文本", entry.Path, key)}, fmt.Sprintf("已替换 %s%s 中的一段文本", entry.Path, key), nil
}

func canvasCommandParseSubstitution(script string) (string, string, error) {
	if len(script) < 4 || script[0] != 's' {
		return "", "", canvasCommandError("command", "invalid_value", "sed 脚本必须是 s/<原文>/<替换>/")
	}
	delimiter := script[1]
	if delimiter == '\\' || delimiter == '\n' {
		return "", "", canvasCommandError("command", "invalid_value", "sed 分隔符无效")
	}
	parts := strings.Split(script[2:], string(delimiter))
	if len(parts) < 2 {
		return "", "", canvasCommandError("command", "invalid_value", "sed 脚本缺少替换段；格式 s/<原文>/<替换>/")
	}
	if parts[0] == "" {
		return "", "", canvasCommandError("command", "invalid_value", "sed 原文不能为空")
	}
	return parts[0], parts[1], nil
}

func canvasCommandHeredocWrite(doc map[string]any, fs *canvasCommandFS, step canvasCommandStep) (cloudAgentApprovalPreviewItem, string, error) {
	if step.Body == "" {
		return cloudAgentApprovalPreviewItem{}, "", canvasCommandError("command", "required", "cat > 需要 heredoc 正文；格式 cat > ./image-1/prompt.txt <<'EOF'")
	}
	entry, key, err := fs.ResolveFieldPath(step.Redirect)
	if err != nil {
		return cloudAgentApprovalPreviewItem{}, "", err
	}
	if err := canvasCommandWriteField(entry, key, step.Body); err != nil {
		return cloudAgentApprovalPreviewItem{}, "", err
	}
	return cloudAgentApprovalPreviewItem{Operation: "edit", NodeID: entry.ID, NodeTitle: strings.TrimSpace(stringValue(entry.Node["title"])), NodeType: entry.Type, NodeTypeLabel: entry.Descriptor.Label, Fields: []string{key}, Summary: fmt.Sprintf("用 heredoc 写入 %s%s", entry.Path, key)}, fmt.Sprintf("已写入 %s%s（%d 字）", entry.Path, key, utf8.RuneCountInString(step.Body)), nil
}

func canvasCommandWriteField(entry canvasCommandNode, key, raw string) error {
	encoded, err := json.Marshal(entry.Node)
	if err != nil {
		return err
	}
	var node map[string]any
	if err := json.Unmarshal(encoded, &node); err != nil {
		return err
	}
	staged := entry
	staged.Node = node
	if err := canvasCommandWriteFieldValue(staged, key, raw); err != nil {
		return err
	}
	for name := range entry.Node {
		delete(entry.Node, name)
	}
	for name, value := range node {
		entry.Node[name] = value
	}
	return nil
}

func canvasCommandWriteFieldValue(entry canvasCommandNode, key, raw string) error {
	if err := canvasCommandRequireUnlocked(entry); err != nil {
		return err
	}
	for _, field := range canvasCommandFields(entry) {
		if field.Key != key {
			continue
		}
		if !field.Writable {
			return canvasCommandError("command", "read_only_field", fmt.Sprintf("%s%s 是只读字段，Agent 不能写入", entry.Path, key))
		}
		if field.Field != nil {
			value, err := canvasCommandCoerceField(field, raw)
			if err != nil {
				return err
			}
			coerced, err := field.Field.Coerce(value, key)
			if err != nil {
				return canvasCommandError("command", "invalid_value", err.Error())
			}
			if entry.Projection != nil {
				switch key {
				case "size":
					coerced, err = entry.Projection.aspectRatioWrite(entry.Node, stringValue(coerced))
				case "params":
					base, baseErr := readCanvasNodeRawImageParameters(entry.Node)
					if baseErr != nil {
						return baseErr
					}
					coerced, err = entry.Projection.paramWrite(entry.Node, coerced.(map[string]any), base, false)
				}
				if err != nil {
					return canvasCommandError("command", "invalid_value", err.Error())
				}
			}
			if key == "params" {
				return canvasNodeStoreImageParams(entry.Node, coerced.(map[string]any))
			}
			if _, declared := entry.Descriptor.PatchFields[key]; declared {
				return applyCloudAgentNodePatch(entry.Node, entry.Descriptor, map[string]any{key: coerced}, entry.Models)
			}
			field.Field.Write(entry.Node, coerced)
			return nil
		}
		value, err := canvasCommandCoercePatch(field, raw)
		if err != nil {
			return err
		}
		if err := applyCloudAgentNodePatch(entry.Node, entry.Descriptor, map[string]any{key: value}, entry.Models); err != nil {
			return err
		}
		return nil
	}
	return canvasCommandFieldNotFound(entry, key)
}

func canvasCommandCoerceField(field canvasCommandField, raw string) (any, error) {
	if field.Field == nil {
		return nil, canvasCommandError("command", "invalid_value", "字段声明缺失")
	}
	switch field.Field.Kind {
	case capability.KindString:
		return raw, nil
	case capability.KindNumber:
		number, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
		if err != nil {
			return nil, canvasCommandError("command", "invalid_value", fmt.Sprintf("%s 必须是数字", field.Key))
		}
		return number, nil
	case capability.KindBoolean:
		value, err := strconv.ParseBool(strings.TrimSpace(raw))
		if err != nil {
			return nil, canvasCommandError("command", "invalid_value", fmt.Sprintf("%s 必须是布尔值", field.Key))
		}
		return value, nil
	case capability.KindStrings:
		values, err := canvasCommandStringList(raw)
		if err != nil {
			return nil, canvasCommandError("command", "invalid_value", fmt.Sprintf("%s 必须是 JSON 数组或一行一项的文本列表", field.Key))
		}
		return values, nil
	case capability.KindMap:
		if strings.TrimSpace(raw) == "" {
			return map[string]any{}, nil
		}
		var value map[string]any
		if err := json.Unmarshal([]byte(raw), &value); err != nil {
			return nil, canvasCommandError("command", "invalid_value", fmt.Sprintf("%s 必须是 JSON 对象", field.Key))
		}
		return value, nil
	case capability.KindCollection:
		if strings.TrimSpace(raw) == "" {
			return []any{}, nil
		}
		var value []any
		if err := json.Unmarshal([]byte(raw), &value); err != nil {
			return nil, canvasCommandError("command", "invalid_value", fmt.Sprintf("%s 必须是 JSON 对象数组", field.Key))
		}
		return value, nil
	default:
		return raw, nil
	}
}

func canvasCommandCoercePatch(field canvasCommandField, raw string) (any, error) {
	if field.Patch == nil {
		return nil, canvasCommandError("command", "invalid_value", "字段声明缺失")
	}
	switch field.Patch.Kind {
	case "string":
		return raw, nil
	case "number":
		number, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
		if err != nil {
			return nil, canvasCommandError("command", "invalid_value", fmt.Sprintf("%s 必须是数字", field.Key))
		}
		return number, nil
	case "boolean":
		value, err := strconv.ParseBool(strings.TrimSpace(raw))
		if err != nil {
			return nil, canvasCommandError("command", "invalid_value", fmt.Sprintf("%s 必须是布尔值", field.Key))
		}
		return value, nil
	case "array":
		if field.Patch.Items != nil && field.Patch.Items.Kind == "string" {
			values, err := canvasCommandStringList(raw)
			if err != nil {
				return nil, canvasCommandError("command", "invalid_value", fmt.Sprintf("%s 必须是 JSON 数组或一行一项的文本列表", field.Key))
			}
			return values, nil
		}
		if strings.TrimSpace(raw) == "" {
			return []any{}, nil
		}
		var value []any
		if err := json.Unmarshal([]byte(raw), &value); err != nil {
			return nil, canvasCommandError("command", "invalid_value", fmt.Sprintf("%s 必须是 JSON 数组", field.Key))
		}
		return value, nil
	case "object":
		if strings.TrimSpace(raw) == "" {
			return map[string]any{}, nil
		}
		var value map[string]any
		if err := json.Unmarshal([]byte(raw), &value); err != nil {
			return nil, canvasCommandError("command", "invalid_value", fmt.Sprintf("%s 必须是 JSON 对象", field.Key))
		}
		return value, nil
	default:
		return raw, nil
	}
}

func canvasCommandStringList(raw string) ([]any, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return []any{}, nil
	}
	if strings.HasPrefix(trimmed, "[") {
		var values []any
		if err := json.Unmarshal([]byte(trimmed), &values); err != nil {
			return nil, err
		}
		return values, nil
	}
	text := strings.ReplaceAll(raw, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = strings.TrimSuffix(text, "\n")
	if text == "" {
		return []any{}, nil
	}
	lines := strings.Split(text, "\n")
	values := make([]any, 0, len(lines))
	for _, line := range lines {
		values = append(values, line)
	}
	return values, nil
}

func canvasCommandRequireUnlocked(entry canvasCommandNode) error {
	if canvasCommandLocked(entry.Node) {
		return canvasCommandError("command", "locked", fmt.Sprintf("节点 %s 已锁定；请让用户解锁后再修改", entry.Path))
	}
	return nil
}

func canvasCommandLocked(node map[string]any) bool {
	meta, _ := node["metadata"].(map[string]any)
	return meta != nil && meta["locked"] == true
}
