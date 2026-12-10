package mediaflow

import (
	"encoding/json"
	"fmt"
	"strings"
	storyboardagent "yingce/backend/internal/canvas/agentadapter/storyboard"
	"yingce/backend/internal/canvas/capability"
	"yingce/backend/internal/canvas/contract"
	"yingce/backend/internal/canvas/references"
	"yingce/backend/internal/kernel"
)

func ResolveStoryboardArguments(document json.RawMessage, call Call, a Args) (Args, error) {
	if a.StoryboardNodeID == "" && a.StoryboardRowID == "" {
		return a, nil
	}
	if a.StoryboardNodeID == "" || a.StoryboardRowID == "" || (a.Mode != "image" && a.Mode != "video") {
		return a, kernel.BadAuthRequest("分镜生成需要表、行及 image/video 模式")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(call.Function.Arguments), &fields); err != nil {
		return a, err
	}
	for _, name := range []string{"prompt", "sourceNodeId", "referenceNodeIds", "referenceTransientIds", "durationSeconds"} {
		if _, ok := fields[name]; ok {
			return a, cloudAgentFieldError(name, "storyboard_input_conflict", "分镜输入由行字段确定，请移除重复的 "+name)
		}
	}
	doc, err := object(document)
	if err != nil {
		return a, err
	}
	if !references.Enabled(doc) {
		return a, cloudAgentFieldError("storyboardNodeId", "reference_migration_required", "请先在画布中规范化历史引用")
	}
	row, err := storyboardRow(doc, a)
	if err != nil {
		return a, err
	}
	resolved, err := references.Resolve(doc, references.Scope{Kind: "storyboard-row", NodeID: a.StoryboardNodeID, RowID: a.StoryboardRowID, Mode: a.Mode}, capability.BuiltinRegistry())
	if err != nil {
		if typed, ok := err.(*references.Error); ok {
			return a, cloudAgentFieldError(typed.Field, typed.Reason, typed.Message)
		}
		return a, err
	}
	a.ResolvedBindings = resolved.Bindings
	a.ReferenceNodeIDs = []string{}
	if a.Mode == "video" {
		seconds, _ := row["durationSeconds"].(float64)
		a.Duration = int(seconds)
	}
	field := "imageGenerationPrompt"
	if a.Mode == "video" {
		field = "videoMotionPrompt"
	}
	a.Prompt = strings.TrimSpace(text(row[field]))
	if a.Prompt == "" {
		a.Prompt = strings.TrimSpace(text(row["plotDescription"]))
	}
	return applyStoryboardBindings(doc, a, resolved.Bindings)
}
func storyboardRow(doc map[string]any, a Args) (map[string]any, error) {
	_, _, rows, err := storyboardagent.NodeFromDocument(doc, a.StoryboardNodeID)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if text(row["id"]) != a.StoryboardRowID {
			continue
		}
		if bound := text(row[a.Mode+"NodeId"]); a.NodeID != "" && bound != "" && bound != a.NodeID {
			return nil, cloudAgentFieldError(a.Mode+"NodeId", "output_binding_conflict", "分镜已有输出归属，请续用空闲草稿或先明确解除原输出绑定")
		}
		return row, nil
	}
	return nil, kernel.BadAuthRequest("分镜行不存在")
}
func applyStoryboardBindings(doc map[string]any, a Args, bindings []contract.ReferenceBinding) (Args, error) {
	nodes, err := creationObjects(doc["nodes"])
	if err != nil {
		return a, err
	}
	for _, binding := range bindings {
		meta, _ := nodes[binding.NodeID]["metadata"].(map[string]any)
		if binding.Role == "first-frame" && (text(meta["status"]) == "loading" || text(meta["status"]) == "error") {
			return a, kernel.BadAuthRequest("分镜首帧尚未就绪")
		}
		if binding.Role == "source-text" {
			if content := strings.TrimSpace(text(meta["content"])); content != "" {
				a.Prompt += "\n\n" + content
			}
		} else {
			a.ReferenceNodeIDs = append(a.ReferenceNodeIDs, binding.NodeID)
		}
	}
	if len(a.ReferenceNodeIDs) > 16 {
		return a, kernel.BadAuthRequest("参考节点最多 16 个；请在分镜中调整素材")
	}
	return a, nil
}
func ComposeStoryboardPrompt(prompt string, bindingsRaw, refsRaw json.RawMessage) (string, error) {
	var bindings []contract.ReferenceBinding
	if err := json.Unmarshal(bindingsRaw, &bindings); err != nil {
		return "", err
	}
	refs, err := object(refsRaw)
	if err != nil {
		return "", err
	}
	slots := map[string]string{}
	for _, kind := range []struct{ field, label string }{{"referenceImages", "图片"}, {"referenceVideos", "视频"}, {"referenceAudios", "音频"}} {
		for i, ref := range objects(refs[kind.field]) {
			id := text(ref["id"])
			if slots[id] == "" {
				slots[id] = fmt.Sprintf("@%s%d", kind.label, i+1)
			}
		}
	}
	return references.ResolvePromptHandles(prompt, bindings, slots)
}
func BindStoryboardOutput(document json.RawMessage, a Args, taskID, status string) (json.RawMessage, error) {
	doc, err := object(document)
	if err != nil {
		return nil, err
	}
	if err := references.BindStoryboardOutput(doc, a.StoryboardNodeID, a.StoryboardRowID, a.Mode, a.NodeID); err != nil {
		return nil, err
	}
	if taskID != "" {
		row, err := storyboardRow(doc, a)
		if err != nil {
			return nil, err
		}
		row["taskId"], row["taskStatus"], row["status"] = taskID, status, "loading"
	}
	return json.Marshal(doc)
}
