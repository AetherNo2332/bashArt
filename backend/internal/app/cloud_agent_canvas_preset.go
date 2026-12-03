package app

import (
	"encoding/json"
	"fmt"
	"strings"

	"yingce/backend/internal/canvas/references"
	"yingce/backend/internal/canvas/submappreset"
	"yingce/backend/internal/kernel"
)

// 本文件实现 canvas 命令面的 `preset` 子命令：把当前画布里的某个 submap
// 保存为用户私有预制（save）、列出用户的预制（list）、删除（delete）。
//
// 设计要点：
//   - preset 命令只读写「用户预制表」，不写画布 → Sensitive=false，走只读通道
//     （cloudAgentHandleCanvasShell），从而天然拿到 userID / repo / service，无需改写管道 preparer 签名；
//   - 保存 = 从 fs 的只读节点视图取一棵 submap 子树，做「全局 ID → 局部 ID」投影成
//     submappreset.Snapshot，再交给 service 做通用校验与落库；
//   - 不与 submapworkflow（系统 storyboard 受限 manifest）共享任何契约。

// presetSaveSubtree 把画布里 scopeID 对应的 submap 子树投影成一份局部化快照。
// 容器自身不进快照（title/id 由调用方从容器读）；子节点剥 scopeId__ 前缀成为 localId，
// 三组引用字段同步局部化，组外引用丢弃（快照必须自包含）。
func presetSaveSubtree(fs *canvasShellFS, scopeID string, id string, title string) (submappreset.Snapshot, error) {
	snapshot := submappreset.Snapshot{Version: submappreset.SupportedVersion, ID: id, Title: title}
	globalToLocal := map[string]string{}

	// 按画布顺序取直接子节点（与 fs.submapChildren 同口径）。
	children := make([]canvasShellNode, 0, 4)
	for _, entry := range fs.nodes {
		if entry.ScopeID == scopeID {
			children = append(children, entry)
		}
	}
	if len(children) == 0 {
		return submappreset.Snapshot{}, fmt.Errorf("submap %s 没有子节点，无法保存为预制", scopeID)
	}

	for _, entry := range children {
		localID := canvasShellLocalID(scopeID, entry.ID)
		if localID == entry.ID {
			// ID 不带 scopeId__ 前缀，不是正常的 submap 子节点形态。
			return submappreset.Snapshot{}, fmt.Errorf("节点 %s 不属于 submap %s", entry.ID, scopeID)
		}
		globalToLocal[entry.ID] = localID
	}
	for _, entry := range children {
		localID := globalToLocal[entry.ID]
		metadata := presetCloneMetadata(entry.Node["metadata"])
		// 三组引用字段：全局 → 局部；组外的丢弃（dup 同款语义）。
		for _, field := range references.ArrayFields(canvasCapabilityRegistry) {
			if ids, ok := metadata[field].([]any); ok {
				metadata[field] = remapLocalIDArray(ids, globalToLocal)
			}
		}
		for _, field := range references.ScalarFields(canvasCapabilityRegistry) {
			if value, _ := metadata[field].(string); value != "" {
				if mapped, ok := globalToLocal[value]; ok {
					metadata[field] = mapped
				} else {
					delete(metadata, field)
				}
			}
		}
		snapshot.Nodes = append(snapshot.Nodes, submappreset.Node{
			LocalID:  localID,
			Type:     entry.Type,
			Title:    strings.TrimSpace(stringValue(entry.Node["title"])),
			Metadata: metadata,
		})
	}
	return snapshot, nil
}

// presetCloneMetadata 浅拷贝一层 map[string]any，避免改写 fs 里的只读节点视图。
func presetCloneMetadata(value any) map[string]any {
	source, _ := value.(map[string]any)
	result := make(map[string]any, len(source)+4)
	for key, item := range source {
		result[key] = item
	}
	return result
}

func remapLocalIDArray(ids []any, mapping map[string]string) []any {
	result := make([]any, 0, len(ids))
	for _, item := range ids {
		if global, _ := item.(string); global != "" {
			if local, ok := mapping[global]; ok {
				result = append(result, local)
			}
		}
	}
	return result
}

// presetSnapshotJSON 把快照编成 service 接受的 manifestJson 字段值。
func presetSnapshotJSON(snapshot submappreset.Snapshot) (string, error) {
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		return "", fmt.Errorf("快照序列化失败：%w", err)
	}
	return string(encoded), nil
}

// execCanvasPreset 执行 preset 子命令（走只读通道，不写画布）。
// step.Args[0] 是动作（list/save/delete），其余是参数。
func execCanvasPreset(fs *canvasShellFS, userID string, step canvasShellStep, services ...*Service) (string, error) {
	svc := cloudAgentToolService(services)
	if svc == nil {
		return "", canvasShellError("invalid_value", "保存预制需要 service，请报告")
	}
	if len(step.Args) == 0 {
		return "", canvasShellError("invalid_value", "preset 需要动作：list / save <submap-id> <标题> / delete <id>")
	}

	switch step.Args[0] {
	case "list":
		presets, err := svc.ListUserSubmapPresets(userID)
		if err != nil {
			return "", canvasShellError("invalid_value", err.Error())
		}
		if len(presets) == 0 {
			return "（还没有保存过预制）", nil
		}
		lines := make([]string, 0, len(presets))
		for _, preset := range presets {
			lines = append(lines, fmt.Sprintf("%s\t%s\tv%d", preset.ID, preset.Name, preset.Revision))
		}
		return strings.Join(lines, "\n"), nil

	case "save":
		if len(step.Args) < 2 {
			return "", canvasShellError("invalid_value", "preset save 需要 submap 的 id：preset save <submap-id> --name <标题>")
		}
		scopeID := step.Args[1]
		// 名称是显式设置字段，必须由调用方给出（--name <标题> 或 --name=<标题>）；
		// 不填直接报错，不静默回退容器标题——名称是用户意图，不是能从节点推出来的默认值。
		title, err := presetSaveName(step.Args[2:])
		if err != nil {
			return "", err
		}
		var container *canvasShellNode
		for i := range fs.nodes {
			if fs.nodes[i].ID == scopeID {
				container = &fs.nodes[i]
				break
			}
		}
		if container == nil {
			return "", canvasShellError("not_found", fmt.Sprintf("画布上没有 submap %s", scopeID))
		}
		snapshot, err := presetSaveSubtree(fs, scopeID, kernel.NewID(), title)
		if err != nil {
			return "", canvasShellError("invalid_value", err.Error())
		}
		payload, err := presetSnapshotJSON(snapshot)
		if err != nil {
			return "", canvasShellError("invalid_value", err.Error())
		}
		preset, err := svc.CreateUserSubmapPreset(userID, UserSubmapPresetRequest{ManifestJSON: payload})
		if err != nil {
			return "", canvasShellError("invalid_value", err.Error())
		}
		return fmt.Sprintf("已保存预制 %s《%s》（%d 个节点）", preset.ID, preset.Name, len(snapshot.Nodes)), nil

	case "delete":
		if len(step.Args) < 2 {
			return "", canvasShellError("invalid_value", "preset delete 需要预制 id：preset delete <id>")
		}
		if err := svc.DeleteUserSubmapPreset(userID, step.Args[1]); err != nil {
			return "", canvasShellError("not_found", "预制不存在或不属于你")
		}
		return fmt.Sprintf("已删除预制 %s", step.Args[1]), nil

	default:
		return "", canvasShellError("invalid_value", fmt.Sprintf(
			"未知的 preset 动作 %q；可用：list / save / delete", step.Args[0]))
	}
}

// presetSaveName 从 preset save 的选项区解析显式名称字段。
// 只认 --name <标题> 与 --name=<标题>；其余 token（含位置参数）一律拒绝，
// 避免「名称」退化成靠位置猜的可选尾参，也避免静默回退容器标题。
func presetSaveName(args []string) (string, error) {
	name := ""
	for index := 0; index < len(args); index++ {
		arg := args[index]
		switch {
		case arg == "--name":
			if index+1 >= len(args) {
				return "", canvasShellError("invalid_value", "--name 后面要跟预制名称")
			}
			index++
			name = strings.TrimSpace(args[index])
		case strings.HasPrefix(arg, "--name="):
			name = strings.TrimSpace(strings.TrimPrefix(arg, "--name="))
		default:
			return "", canvasShellError("invalid_value", fmt.Sprintf(
				"preset save 不支持参数 %q；名称必须用 --name <标题> 显式给出", arg))
		}
	}
	if name == "" {
		return "", canvasShellError("required", "preset save 必须显式给出名称：preset save <submap-id> --name <标题>")
	}
	return name, nil
}
