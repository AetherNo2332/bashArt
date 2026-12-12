package mediaflow

import (
	"encoding/json"
	"errors"
	"strings"

	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/mediaversions"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	taskmod "yingce/backend/internal/task"
	tasks "yingce/backend/internal/task/canvasbinding"
)

type writebackError struct {
	error
	reason string
}

func (e *writebackError) Unwrap() error { return e.error }
func writeback(reason, message string) error {
	return &writebackError{cpapp.CreationConflict(message), reason}
}
func (r *Runtime) createMediaNode(tx Transaction, document Document, plan Plan, task *model.Task) error {
	a := plan.Args
	doc, err := object(document.Raw)
	if err != nil {
		return err
	}
	scoped := *r
	scoped.deps.References = tx.References()
	if missing(scoped.deps.References) {
		return ErrUnavailable
	}
	refs, err := scoped.admitDocument(tx.Documents(), document, doc, a, plan.TransientReferences)
	if err != nil {
		return err
	}
	if a.Intent == "new_version" {
		return nil
	}
	if err := r.projectMediaNode(tx, document, doc, refs, plan, task); err != nil {
		return err
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	if err := tx.SaveDocument(document, raw); err != nil {
		return err
	}
	operation := "generate_media_draft"
	taskID := ""
	if task != nil {
		operation = "generate_media_submit"
		taskID = task.ID
	}
	return tx.RecordMutation(Mutation{RunID: a.DraftRunID, CallID: plan.CallID, Operation: operation, Before: document, After: raw, TaskID: taskID})
}
func (r *Runtime) projectMediaNode(tx Transaction, document Document, doc, refs map[string]any, plan Plan, task *model.Task) error {
	a := plan.Args
	nodes := objects(doc["nodes"])
	x, y := mediaNodePosition(nodes, a.SourceNodeID)
	var input struct {
		Config map[string]any `json:"config"`
	}
	if task != nil {
		if err := json.Unmarshal([]byte(task.InputJSON), &input); err != nil {
			return err
		}
	}
	spec, err := generationSettings(a, refs, input.Config)
	if err != nil {
		return err
	}
	meta, err := spec.NodeMetadata()
	if err != nil {
		return err
	}
	meta["status"], meta["agentDraftRunId"], meta["referenceNodeIds"] = "idle", a.DraftRunID, a.ReferenceNodeIDs
	meta["prompt"] = agenttool.MediaComposerPrompt(a.Prompt, promptReferences(refs))
	meta["composerContent"] = meta["prompt"]
	descriptor, supported := cloudAgentNodeCapabilityForGenerationMode(a.Mode)
	if !supported || !cloudAgentGenerationModeSupported(a.Mode) {
		return kernel.BadAuthRequest("生成模式当前不受 Agent 支持")
	}
	width, height := canvasruntime.AddedNodeSize(descriptor.Type)
	if a.Size == "9:16" {
		width, height = 360, 640
	}
	merged := map[string]any{"content": "", "status": "idle"}
	for key, value := range meta {
		merged[key] = value
	}
	node := map[string]any{"id": a.NodeID, "type": descriptor.Type, "title": a.Title, "position": map[string]any{"x": x, "y": y}, "width": width, "height": height, "metadata": merged}
	doc["nodes"] = replaceMediaNode(nodes, node, meta, a, task)
	if a.StoryboardNodeID != "" {
		doc["id"] = document.CanvasID
		raw, err := json.Marshal(doc)
		if err != nil {
			return err
		}
		bound, err := r.deps.Storyboard.BindOutput(tx, document.UserID, document.CanvasID, raw, a, task)
		if err != nil {
			return err
		}
		updated, err := object(bound)
		if err != nil {
			return err
		}
		for key, value := range updated {
			doc[key] = value
		}
	}
	if err := markDocumentMediaSubmitted(doc, a.NodeID, task); err != nil {
		return err
	}
	return nil
}
func (r *Runtime) completeMediaNode(tx Transaction, userID, canvasID, targetNodeID string, task *model.Task) (string, error) {
	if task == nil {
		return "", ErrUnavailable
	}
	binding, err := tx.Documents().ReadBinding(task.ID)
	if err != nil && !errors.Is(err, ErrMissing) {
		return "", err
	}
	if binding != nil {
		base, versioned, err := mediaversions.BindingBase(binding)
		if err != nil {
			return "", err
		}
		if versioned {
			return versionWriteback(tx.Documents(), userID, canvasID, task, base)
		}
	}
	if nodeID, handled, err := storyboardWriteback(tx.Documents(), binding, task); handled || err != nil {
		return nodeID, err
	}
	if validateCloudAgentID(targetNodeID, "生成节点ID", 80) != nil {
		return "", writeback("target_node_unknown", "任务缺少有效的目标节点记录，未回写画布")
	}
	document, err := tx.Documents().ReadDocument(userID, canvasID)
	if errors.Is(err, ErrMissing) {
		return "", writeback("canvas_unavailable", "目标画布不存在或已不可访问，未回写任务状态")
	}
	if err != nil {
		return "", err
	}
	doc, err := object(document.Raw)
	if err != nil {
		return "", err
	}
	return r.writeTerminalNode(tx, document, doc, targetNodeID, task)
}
func (r *Runtime) writeTerminalNode(tx Transaction, document Document, doc map[string]any, targetNodeID string, task *model.Task) (string, error) {
	userID := document.UserID
	for _, node := range objects(doc["nodes"]) {
		if text(node["id"]) != targetNodeID {
			continue
		}
		meta, _ := node["metadata"].(map[string]any)
		if text(meta["taskId"]) != task.ID {
			return "", writeback("task_binding_changed", "目标节点的任务绑定已变化，未覆盖现有内容")
		}
		meta["taskStatus"], meta["status"], meta["errorDetails"] = string(task.Status), "error", "媒体任务"+string(task.Status)+"："+cloudAgentSafeMediaTaskError(task)
		writeErr := r.applyReadyOutput(tx.Documents(), userID, node, meta, task)
		raw, err := json.Marshal(doc)
		if err != nil {
			return "", err
		}
		if err := tx.SaveDocument(document, raw); err != nil {
			return targetNodeID, err
		}
		return targetNodeID, writeErr
	}
	return "", writeback("target_node_missing", "目标生成节点不存在，未重建节点；任务记录仍保留在任务中心")
}
func (r *Runtime) applyReadyOutput(store DocumentStore, userID string, node, meta map[string]any, task *model.Task) error {
	if task.Status != model.TaskStatusSucceeded {
		return nil
	}
	id, _ := taskmod.OutputResource(task.ResultJSON, task.Type)
	resource, err := store.ReadResource(userID, id)
	if err != nil || resource == nil || resource.Status != "ready" || !strings.HasPrefix(resource.MimeType, text(node["type"])+"/") {
		meta["status"], meta["errorDetails"] = "error", "生成结果没有可用的账号资源，未写入媒体地址"
		return &writebackError{kernel.BadAuthRequest("生成结果没有可用的账号资源，未写入媒体地址"), "result_resource_unavailable"}
	}
	meta["content"], meta["storageKey"], meta["status"] = assets.FileURL(id), "resource:"+id, "success"
	meta["naturalWidth"], meta["naturalHeight"] = resource.Width, resource.Height
	if resource.Width > 0 && resource.Height > 0 {
		if width, ok := node["width"].(float64); ok && width > 0 {
			node["height"] = width * float64(resource.Height) / float64(resource.Width)
		}
	}
	delete(meta, "errorDetails")
	return nil
}
func versionWriteback(store DocumentStore, userID, canvasID string, task *model.Task, base mediaversions.Base) (string, error) {
	job, err := store.ReadMaterialization(task.ID)
	if err != nil {
		return "", err
	}
	document, err := store.ReadDocument(userID, canvasID)
	if err != nil {
		return "", writeback("canvas_unavailable", "目标画布不可用，作品保留在资源库")
	}
	doc, err := object(document.Raw)
	if err != nil {
		return "", err
	}
	nodes, err := creationObjects(doc["nodes"])
	if err != nil {
		return "", err
	}
	if nodes[base.NodeID] == nil && job.Outcome != "applied" {
		return "", writeback("target_node_missing", "目标节点不存在，作品保留在资源库")
	}
	if job.State != "done" {
		return "", writeback("result_resource_unavailable", "媒体仍待保存或写回，请恢复原任务")
	}
	switch job.Outcome {
	case "applied", "selection_changed", "media_save_pending":
		return base.NodeID, nil
	case "target_deleted", "entity_deleted", "document_epoch_mismatch":
		return "", writeback("target_node_missing", "目标节点不存在，作品保留在资源库")
	case "binding_changed":
		return "", writeback("task_binding_changed", "目标节点的任务绑定已变化，版本保留在节点历史或资源库")
	}
	return base.NodeID, writeback(job.Outcome, "输出归属已变化，作品保留在资源库")
}

func mediaNodePosition(nodes []map[string]any, sourceID string) (float64, float64) {
	x, y := 80.0, 80.0
	for _, node := range nodes {
		position, _ := node["position"].(map[string]any)
		nx, _ := position["x"].(float64)
		width, _ := node["width"].(float64)
		if nx+width+80 > x {
			x = nx + width + 80
		}
		if text(node["id"]) == sourceID {
			y, _ = position["y"].(float64)
		}
	}
	return x, y
}
func storyboardWriteback(store DocumentStore, binding *model.CanvasTaskBinding, task *model.Task) (string, bool, error) {
	var input struct {
		Metadata struct {
			StoryboardNodeID string `json:"storyboardNodeId"`
		} `json:"metadata"`
	}
	if json.Unmarshal([]byte(task.InputJSON), &input) != nil || input.Metadata.StoryboardNodeID == "" || binding == nil {
		return "", false, nil
	}
	var consumer tasks.Consumer
	if err := json.Unmarshal([]byte(binding.ConsumerJSON), &consumer); err != nil {
		return "", true, err
	}
	if consumer.Kind != "storyboard" {
		return "", false, nil
	}
	job, err := store.ReadMaterialization(task.ID)
	if err != nil {
		return "", true, err
	}
	if job.State == "done" && job.Outcome == "applied" {
		return consumer.OutputNodeID, true, nil
	}
	return "", true, writeback("output_binding_changed", "分镜输出归属已变化，作品保留在资源库")
}

func replaceMediaNode(nodes []map[string]any, node, meta map[string]any, a Args, task *model.Task) []map[string]any {
	for _, existing := range nodes {
		if text(existing["id"]) != a.NodeID {
			continue
		}
		existing["metadata"] = meta
		if task == nil {
			existing["title"] = a.Title
		}
		return nodes
	}
	return append(nodes, node)
}
func markMediaSubmitted(meta, merged map[string]any, task *model.Task) {
	if task == nil {
		return
	}
	for _, value := range []map[string]any{meta, merged} {
		value["status"], value["taskId"], value["taskStatus"] = "loading", task.ID, "queued"
		delete(value, "agentDraftRunId")
	}
}

// BindOutput round-trips JSON and replaces node identity. Resolve the output
// again after binding; marking it before reference validation makes it busy.
func markDocumentMediaSubmitted(doc map[string]any, nodeID string, task *model.Task) error {
	if task == nil {
		return nil
	}
	for _, node := range objects(doc["nodes"]) {
		if text(node["id"]) != nodeID {
			continue
		}
		metadata, ok := node["metadata"].(map[string]any)
		if !ok {
			return kernel.BadAuthRequest("生成节点缺少有效的媒体配置")
		}
		markMediaSubmitted(metadata, metadata, task)
		return nil
	}
	return kernel.BadAuthRequest("生成目标节点在分镜绑定期间消失，未提交生成任务")
}

// WritebackReason exposes a stable diagnostic classification and retains the
// complete original error chain for admission and retry decisions.
func WritebackReason(err error) string {
	var failure *writebackError
	if errors.As(err, &failure) {
		return failure.reason
	}
	return ""
}
