package mediaflow

import (
	"encoding/json"
	"fmt"
	"strconv"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/layout"
	"yingce/backend/internal/kernel"
)

func resolvedVideoDefaults(a *Args, config map[string]any) error {
	a.Quality = text(config["vquality"])
	if raw := text(config["videoSeconds"]); raw != "" {
		seconds, err := strconv.Atoi(raw)
		if err != nil || seconds < 0 {
			return kernel.BadAuthRequest("模型目录返回的默认视频时长无效，未提交生成任务")
		}
		a.Duration = seconds
	}
	if raw := text(config["videoGenerateAudio"]); raw != "" {
		audio, err := strconv.ParseBool(raw)
		if err != nil {
			return kernel.BadAuthRequest("模型目录返回的默认音频参数无效，未提交生成任务")
		}
		a.VideoGenerateAudio = &audio
	}
	return nil
}
func (r *Runtime) prepareRetry(tx Transaction, run Run, item *cloudAgentMediaBatchItem, prompt string) error {
	var args Args
	if err := json.Unmarshal([]byte(item.Arguments), &args); err != nil {
		return err
	}
	if len([]rune(prompt)) > 16000 {
		return cloudAgentFieldError("items.prompt", "length_exceeded", "重跑提示词超过 16000 字符")
	}
	document, err := tx.Documents().ReadDocument(run.UserID, run.CanvasID)
	if err != nil {
		return err
	}
	doc, err := object(document.Raw)
	if err != nil {
		return err
	}
	nodes, err := creationObjects(doc["nodes"])
	if err != nil {
		return err
	}
	original := nodes[item.NodeID]
	if original == nil {
		return cloudAgentFieldError("items.nodeId", "not_found", "原节点已被删除，无法重跑")
	}
	meta, _ := original["metadata"].(map[string]any)
	if meta["locked"] == true {
		return cloudAgentFieldError("items.nodeId", "target_locked", "原节点已锁定，无法重跑")
	}
	if meta == nil {
		meta = map[string]any{}
		original["metadata"] = meta
	}
	if item.Status == cloudAgentMediaBatchItemFailed && text(meta["storageKey"]) == "" {
		for _, key := range []string{"taskId", "taskStatus", "taskStage", "taskProgress", "generationTaskId", "error", "errorDetails"} {
			delete(meta, key)
		}
		meta["status"], meta["agentDraftRunId"] = "idle", run.RunID
	} else {
		if err := retrySibling(doc, document, run, item, &args, original, meta); err != nil {
			return err
		}
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	if err := tx.SaveDocument(document, raw); err != nil {
		return err
	}
	if err := tx.RecordMutation(Mutation{RunID: run.RunID, CallID: item.NodeID, Operation: "generate_media_draft", Before: document, After: raw}); err != nil {
		return err
	}
	if prompt != "" {
		args.Prompt = prompt
		item.PromptChanged = true
	}
	raw, err = json.Marshal(args)
	if err != nil {
		return err
	}
	item.Arguments = string(raw)
	item.Attempts++
	item.Status, item.Error = cloudAgentMediaBatchItemPending, ""
	return nil
}
func retrySibling(doc map[string]any, document Document, run Run, item *cloudAgentMediaBatchItem, args *Args, original, meta map[string]any) error {
	width, _ := original["width"].(float64)
	height, _ := original["height"].(float64)
	if width <= 0 || height <= 0 {
		width, height = canvasruntime.AddedNodeSize(text(original["type"]))
	}
	position, _ := original["position"].(map[string]any)
	x, _ := position["x"].(float64)
	y, _ := position["y"].(float64)
	lane, _ := canvasruntime.LayoutLane(text(original["type"]))
	layoutNodes, err := canvasruntime.LayoutNodes(document.Raw)
	if err != nil {
		return err
	}
	slot := layout.FreeSlot(width, height, lane, layoutNodes, &layout.Position{X: x + width + 24, Y: y}, 24)
	siblingID := agentruntime.ExecutionID(run.UserID, fmt.Sprintf("%s:retry:%s:%d", run.RunID, item.NodeID, item.Attempts+1))
	sibling := map[string]any{"id": siblingID, "type": original["type"], "title": kernel.TruncateRunes(text(original["title"]), 200) + fmt.Sprintf(" · 重试%d", item.Attempts+1), "position": map[string]any{"x": slot.X, "y": slot.Y}, "width": width, "height": height, "metadata": map[string]any{"status": "idle", "content": "", "agentDraftRunId": run.RunID, "generationSettings": meta["generationSettings"]}}
	doc["nodes"] = append(objects(doc["nodes"]), sibling)
	edges := objects(doc["connections"])
	for _, edge := range objects(doc["connections"]) {
		if text(edge["toNodeId"]) == item.NodeID && text(edge["toHandleId"]) == "" && text(edge["fromHandleId"]) == "" {
			edges = append(edges, map[string]any{"id": "agent-" + kernel.NewID(), "fromNodeId": edge["fromNodeId"], "toNodeId": siblingID})
		}
	}
	doc["connections"] = edges
	item.PreviousNodeIDs = append(item.PreviousNodeIDs, item.NodeID)
	item.NodeID = siblingID
	args.NodeID, args.Title = siblingID, text(sibling["title"])
	return nil
}
