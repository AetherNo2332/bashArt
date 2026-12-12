package mediaflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/contract"
)

func cloudAgentMediaBatchNodePrompt(node map[string]any) string {
	meta, _ := node["metadata"].(map[string]any)
	if raw, exists := meta["generationSettings"]; exists {
		if encoded, err := json.Marshal(raw); err == nil {
			if spec, err := contract.Decode(encoded); err == nil && strings.TrimSpace(spec.Prompt) != "" {
				return strings.TrimSpace(spec.Prompt)
			}
		}
	}
	for _, key := range []string{"composerContent", "prompt"} {
		if text := strings.TrimSpace(stringValue(meta[key])); text != "" {
			return text
		}
	}
	return ""
}

func cloudAgentMediaBatchItemArgs(doc map[string]any, args cloudAgentMediaBatchArgs, index int) (Args, error) {
	field := func(name string) string { return fmt.Sprintf("items[%d].%s", index, name) }
	item := args.Items[index]
	nodes, err := creationObjects(doc["nodes"])
	if err != nil {
		return Args{}, err
	}
	node := nodes[item.NodeID]
	if node == nil {
		return Args{}, cloudAgentFieldError(field("nodeId"), "not_found", "占位节点不在当前画布；请重新读取画布并使用真实节点 ID")
	}
	if stringValue(node["type"]) != args.Mode {
		return Args{}, cloudAgentFieldError(field("nodeId"), "invalid_value", "占位节点类型与本批生成模式不一致；图片、视频、音频请分批")
	}
	if reason, issue := cloudAgentMediaTargetIssue(node, args.Mode); reason != "" {
		return Args{}, cloudAgentFieldError(field("nodeId"), reason, issue+"；请把它移出本批")
	}
	prompt := strings.TrimSpace(item.Prompt)
	if prompt == "" {
		prompt = cloudAgentMediaBatchNodePrompt(node)
	}
	if prompt == "" {
		return Args{}, cloudAgentFieldError(field("prompt"), "required", "占位节点没有提示词；请在条目里提供 prompt，或先用 canvas_apply_ops 写入节点提示词")
	}
	a := Args{
		Mode: args.Mode, Prompt: prompt, LogicalModelID: args.LogicalModelID, ChannelID: args.ChannelID, ChannelModelKey: args.ChannelModelKey,
		SelectionID: args.SelectionID, ChannelModelID: args.ChannelModelID,
		Size: args.Size, Quality: args.Quality, ImageResolution: args.ImageResolution, ImageParameters: args.ImageParameters, NodeID: item.NodeID,
		Title: strings.TrimSpace(stringValue(node["title"])), ReferenceNodeIDs: []string{},
	}
	if a.Title == "" {
		a.Title = map[string]string{"image": "图片创作", "video": "视频创作", "audio": "音频创作"}[args.Mode]
	}
	if args.Mode == "video" {
		a.Duration = args.Duration
		if item.Duration > 0 {
			a.Duration = item.Duration
		}
		a.VideoGenerateAudio = args.VideoGenerateAudio
		a.VideoWatermark = args.VideoWatermark
		a.VideoArkPrivateAssetUpload = args.VideoArkPrivateAssetUpload
	}
	cloudAgentBatchItemReferences(doc, nodes, item.NodeID, &a)
	composed, composeErr := cloudAgentCanvasComposePrompt(prompt, node, nodes, a.ReferenceNodeIDs)
	if composeErr != nil {
		return Args{}, cloudAgentFieldError(field("prompt"), "invalid_value", composeErr.Error())
	}
	a.Prompt = composed
	if len(a.ReferenceNodeIDs) > 16 {
		return Args{}, cloudAgentFieldError(field("nodeId"), "item_count", "占位节点的参考连线超过 16 个；请减少参考后再生成")
	}
	if args.Mode == "video" {
		meta, _ := node["metadata"].(map[string]any)
		for _, frame := range []struct {
			id     string
			target *string
		}{{stringValue(meta["videoStartFrameNodeId"]), &a.VideoStartFrameNodeID}, {stringValue(meta["videoEndFrameNodeId"]), &a.VideoEndFrameNodeID}} {
			if frame.id != "" && cloudAgentContainsString(a.ReferenceNodeIDs, frame.id) {
				*frame.target = frame.id
			}
		}
	}
	return a, nil
}

func cloudAgentMediaBatchItemCall(callID string, index int, a Args) (Call, error) {
	raw, err := cloudAgentMediaCallArguments(a)
	if err != nil {
		return Call{}, err
	}
	call := Call{ID: fmt.Sprintf("%s-item-%d", callID, index)}
	call.Function.Name, call.Function.Arguments = "generate_media", string(raw)
	return call, nil
}

func cloudAgentBatchItemReferences(doc map[string]any, nodes map[string]map[string]any, nodeID string, a *Args) {
	node := nodes[nodeID]
	seen := map[string]bool{}
	addMedia := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] || nodes[id] == nil {
			return
		}
		seen[id] = true
		a.ReferenceNodeIDs = append(a.ReferenceNodeIDs, id)
	}
	for _, id := range cloudAgentCanvasMediaInputIDs(node) {
		addMedia(id)
	}
	if a.SourceNodeID == "" {
		if texts := cloudAgentCanvasTextInputIDs(node); len(texts) > 0 {
			a.SourceNodeID = texts[0]
		}
	}
	connectionSeen := map[string]bool{}
	for _, edge := range creationMaps(doc["connections"]) {
		if stringValue(edge["toNodeId"]) != nodeID || stringValue(edge["fromHandleId"]) != "" || stringValue(edge["toHandleId"]) != "" {
			continue
		}
		fromID := stringValue(edge["fromNodeId"])
		source := nodes[fromID]
		if source == nil || connectionSeen[fromID] {
			continue
		}
		connectionSeen[fromID] = true
		switch {
		case cloudAgentCharacterNode(source):
			addMedia(fromID)
		case stringValue(source["type"]) == "image" || stringValue(source["type"]) == "video" || stringValue(source["type"]) == "audio":
			addMedia(fromID)
		case (stringValue(source["type"]) == "text" || stringValue(source["type"]) == "markdown") && a.SourceNodeID == "":
			a.SourceNodeID = fromID
		}
	}
}

func cloudAgentMediaBatchItemAdmissionError(index int, err error) error {
	var argumentErr *cloudAgentArgumentError
	if errors.As(err, &argumentErr) {
		var fieldErr *cloudAgentFieldArgumentError
		if errors.As(err, &fieldErr) && !strings.HasPrefix(fieldErr.Field, "items[") {
			return cloudAgentFieldError(fmt.Sprintf("items[%d].%s", index, fieldErr.Field), fieldErr.Issue, cloudAgentSafeToolError(err))
		}
		return err
	}
	var admissionErr *cloudAgentMediaAdmissionError
	if errors.As(err, &admissionErr) {
		switch admissionErr.Reason {
		case "task_bound", "output_exists", "target_locked", "target_not_idle", "target_type_mismatch", "snapshot_conflict":
			return cloudAgentFieldError(fmt.Sprintf("items[%d].nodeId", index), admissionErr.Reason, cloudAgentSafeToolError(err)+"；请把它移出本批或重新读取画布")
		}
	}
	return err
}

func DecodeBatchArgs(raw string) (canvasruntime.RunBatchArgs, error) {
	return decodeCloudAgentMediaBatchArgs(raw)
}
func BatchItemArgs(document json.RawMessage, args canvasruntime.RunBatchArgs, index int) (Args, error) {
	doc, err := object(document)
	if err != nil {
		return Args{}, err
	}
	return cloudAgentMediaBatchItemArgs(doc, args, index)
}
func BatchItemCall(callID string, index int, args Args) (Call, error) {
	return cloudAgentMediaBatchItemCall(callID, index, args)
}
func CreditsLabel(amount int64) string { return cloudAgentCreditsLabel(amount) }
func BatchActive(phase string) bool {
	return phase == cloudAgentMediaBatchPhaseCanary || phase == cloudAgentMediaBatchPhaseRunning
}
func LastTaskID(ids []string) string {
	if len(ids) == 0 {
		return ""
	}
	return ids[len(ids)-1]
}
func BatchInFlight(statuses []string) int {
	count := 0
	for _, status := range statuses {
		if status == cloudAgentMediaBatchItemSubmitted {
			count++
		}
	}
	return count
}
