package materializer

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/canvas/mediaversions"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// errMediaVersionUnchanged means the writeback leaves the canvas untouched
// (target deleted, binding changed). The canvas write rolls back and only the
// binding result plus the materialization job are recorded.
var errMediaVersionUnchanged = errors.New("media version writeback leaves canvas unchanged")

// settleMediaVersion records the result in node metadata.mediaVersions: a success
// appends and adopts a new version (the server equivalent of
// recordReplacedMediaVersion); a version the user changed meanwhile only enters
// history.
func settleMediaVersion(tx *repository.Repository, doc commands.Document, binding model.CanvasTaskBinding, base mediaversions.Base, task model.Task, outputs []model.CanvasTaskOutput, c consumer) (commands.Document, string, error) {
	node := findNode(doc, base.NodeID)
	row, claimField, blocked := mediaClaim(doc, binding, task.ID, base.NodeID, c)
	// 投影记录的单调标记在行级原因之后：具体的行删除/改绑原因优先报告。
	if blocked == "" {
		blocked = base.Blocked
	}
	if blocked == "" && node != nil && base.OutputOwners != nil && fmt.Sprint(mediaversions.OutputOwners(objectList(doc["nodes"]), base.NodeID)) != fmt.Sprint(base.OutputOwners) {
		blocked = "output_binding_changed"
	}
	if node == nil {
		return nil, "target_deleted", errMediaVersionUnchanged
	}
	if _, err := mediaversions.ScopeForNode(tx, binding.OwnerID, binding.CanvasID, base.NodeID); err != nil {
		return nil, "target_deleted", errMediaVersionUnchanged
	}
	before, err := json.Marshal(doc)
	if err != nil {
		return nil, "", err
	}
	result, err := settledResult(node, task, outputs, blocked)
	if err != nil {
		return nil, "", err
	}
	if task.Status == model.TaskStatusFailed && task.MediaRecoveryJSON != "" {
		// 媒体已生成但保存未完成：保持生成标记，恢复原任务后再写回，不允许重新付费生成。
		return doc, "media_save_pending", nil
	}
	settled, outcome := mediaversions.Finish(node, result, base, task, blocked, time.Now())
	replaceNode(doc, settled)
	releaseClaim(row, claimField, task, settled, blocked, base.NodeID)
	base.ResultVersionID, base.Adopted, base.Settled = outcome.VersionID, outcome.Adopted, true
	after, err := json.Marshal(doc)
	if err != nil {
		return nil, "", err
	}
	if string(after) == string(before) {
		return nil, outcome.Reason, errMediaVersionUnchanged
	}
	if err := tx.UpdateCanvasTaskBindingMediaVersion(task.ID, binding.OwnerID, base.Encode()); err != nil {
		return nil, "", err
	}
	return doc, outcome.Reason, nil
}

// mediaClaim resolves the structured row that owns this output for the task and
// the first row-level reason that blocks writeback.
func mediaClaim(doc commands.Document, binding model.CanvasTaskBinding, taskID, baseNode string, c consumer) (map[string]any, string, string) {
	if c.Kind != "storyboard" && c.Kind != "batch" {
		return nil, "", ""
	}
	var row map[string]any
	if parent := findNode(doc, binding.TargetNodeID); parent != nil {
		row = consumerRow(parent, c)
	}
	field := c.Field
	if c.Kind == "batch" {
		field = "outputNodeId"
	}
	switch {
	case row == nil:
		return nil, field, "row_deleted"
	case str(row["taskId"]) != taskID:
		return row, field, "binding_changed"
	case str(row[field]) != baseNode || c.OutputNodeID != baseNode:
		return row, field, "output_binding_changed"
	}
	return row, field, ""
}

// releaseClaim updates only the row that still claims this task's output. A
// restored row keeps its current ownership and merely drops the stale pending
// marker.
func releaseClaim(row map[string]any, claimField string, task model.Task, settled map[string]any, blocked, baseNode string) {
	if row == nil {
		return
	}
	switch {
	case str(row["taskId"]) == task.ID && str(row[claimField]) == baseNode && blocked != "":
		delete(row, "taskId")
		delete(row, "taskStatus")
		delete(row, "errorDetails")
		row["status"] = "idle"
		if mediaversions.HasMedia(settled) {
			row["status"] = "success"
		}
	case str(row["taskId"]) == task.ID && blocked == "":
		row["taskStatus"] = string(task.Status)
		row["status"] = resultStatus(task.Status)
		if task.Status != model.TaskStatusSucceeded {
			row["errorDetails"] = safeError(task)
		} else {
			delete(row, "errorDetails")
		}
	}
}

// settledResult is the node content a successful, unblocked result adopts. A
// failure or blocked binding records identity only, so media history stays
// unchanged.
func settledResult(node map[string]any, task model.Task, outputs []model.CanvasTaskOutput, blocked string) (map[string]any, error) {
	if task.Status != model.TaskStatusSucceeded || blocked != "" {
		return map[string]any{"id": node["id"], "type": node["type"]}, nil
	}
	if len(outputs) == 0 {
		return nil, fmt.Errorf("media version output missing")
	}
	result := cloneNode(node)
	if err := applyOutput(result, task, outputs[0]); err != nil {
		return nil, err
	}
	return result, nil
}

func cloneNode(node map[string]any) map[string]any {
	out := map[string]any{}
	for key, value := range node {
		out[key] = value
	}
	m := map[string]any{}
	for key, value := range metadata(node) {
		m[key] = value
	}
	out["metadata"] = m
	if position, ok := node["position"].(map[string]any); ok {
		copied := map[string]any{}
		for key, value := range position {
			copied[key] = value
		}
		out["position"] = copied
	}
	return out
}

func replaceNode(doc commands.Document, next map[string]any) {
	switch nodes := doc["nodes"].(type) {
	case []any:
		for i, value := range nodes {
			if node, ok := value.(map[string]any); ok && str(node["id"]) == str(next["id"]) {
				nodes[i] = next
				return
			}
		}
	case []map[string]any:
		for i, node := range nodes {
			if str(node["id"]) == str(next["id"]) {
				nodes[i] = next
				return
			}
		}
	}
}
