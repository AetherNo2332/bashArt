package materializer

import (
	"fmt"
	"time"

	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/model"
)

// applyOutput writes one task result into a node. Presentation fields the
// previous generation left behind are cleared, because the node now stands for a
// new result.
func applyOutput(node map[string]any, task model.Task, o model.CanvasTaskOutput) error {
	if str(node["type"]) != o.Kind {
		return fmt.Errorf("output node kind changed")
	}
	m := metadata(node)
	data := outputData(o)
	m["content"], m["assetId"], m["status"], m["taskStatus"], m["taskProgress"], m["taskStage"] = data["content"], o.AssetID, "success", string(task.Status), 100, task.Stage
	m["taskId"], m["prompt"] = task.ID, task.Prompt
	for _, key := range []string{"richText", "errorDetails", "generationErrorCode", "failedPromptFingerprint", "resourceReloadAvailable", "runninghubWorkflowConfig", "workflowProvider", "runningHubWorkflowId", "runningHubWorkflowKind", "workflowParameters", "videoPreview"} {
		delete(m, key)
	}
	if o.Kind != "text" {
		produced := str(m["producedModelCandidate"])
		if produced == "" {
			produced = task.Model
		}
		delete(m, "producedModelCandidate")
		delete(m, "producedModel")
		if produced != "" {
			m["producedModel"] = produced
		}
		m["content"], m["storageKey"] = data["url"], data["storageKey"]
		if data["videoPreview"] != nil {
			m["videoPreview"] = data["videoPreview"]
		}
		m["naturalWidth"], m["naturalHeight"], m["bytes"], m["mimeType"], m["durationMs"] = data["width"], data["height"], data["bytes"], data["mimeType"], data["durationMs"]
		if hasAudio, ok := data["hasAudio"].(bool); ok {
			m["hasAudio"] = hasAudio
		} else {
			delete(m, "hasAudio")
		}
		if m["locked"] != true && o.Kind != "audio" {
			fitMedia(node, data, o.Kind)
		}
	}
	if task.CompletedAt != nil {
		m["taskCompletedAt"] = task.CompletedAt.Format(time.RFC3339Nano)
	}
	m["taskMediaStage"], m["taskCreatedAt"], m["taskUpdatedAt"] = task.MediaStage, task.CreatedAt.Format(time.RFC3339Nano), task.UpdatedAt.Format(time.RFC3339Nano)
	if task.StartedAt != nil {
		m["taskStartedAt"] = task.StartedAt.Format(time.RFC3339Nano)
		if task.CompletedAt != nil {
			m["taskDurationMs"] = task.CompletedAt.Sub(*task.StartedAt).Milliseconds()
		}
	}
	return nil
}

func numeric(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case int64:
		return float64(n)
	}
	return 0
}

// fitMedia keeps the result inside the node's current box (720x520 for video)
// and recenters it; image edit nodes without an explicit size keep their box.
func fitMedia(node, data map[string]any, kind string) {
	w, h := numeric(data["width"]), numeric(data["height"])
	if w <= 0 || h <= 0 {
		return
	}
	oldW, oldH := numeric(node["width"]), numeric(node["height"])
	maxW, maxH := oldW, oldH
	if kind == "video" {
		maxW, maxH = 720, 520
	}
	if kind == "image" {
		m := metadata(node)
		if m["generationType"] == "edit" && (str(m["size"]) == "" || str(m["size"]) == "auto") {
			return
		}
	}
	if maxW <= 0 || maxH <= 0 {
		return
	}
	scale := maxW / w
	if maxH/h < scale {
		scale = maxH / h
	}
	nw, nh := w*scale, h*scale
	p, _ := node["position"].(map[string]any)
	if p != nil {
		p["x"], p["y"] = numeric(p["x"])+(oldW-nw)/2, numeric(p["y"])+(oldH-nh)/2
	}
	node["width"], node["height"] = nw, nh
}

// selectVersion marks the written version node as the primary version of its
// root node.
func selectVersion(doc commands.Document, node map[string]any) {
	root := str(metadata(node)["versionOfNodeId"])
	if root == "" {
		return
	}
	for _, n := range objectList(doc["nodes"]) {
		m := metadata(n)
		id := str(m["versionOfNodeId"])
		if id == "" {
			id = str(n["id"])
		}
		if id == root {
			m["versionPrimary"] = str(n["id"]) == str(node["id"])
		}
	}
}
