package storyboard

import (
	"fmt"
	"strings"
	"yingce/backend/internal/canvas/capability"
	"yingce/backend/internal/kernel"

	"yingce/backend/internal/canvas/storyboard"
)

// Mirrors the editor's attachNodeToStoryboardRow. Output identities are derived
// from actual endpoints, never supplied as writable row fields by the model.
func (a *Adapter) AttachEdge(nodes []map[string]any, edge map[string]any) error {
	for _, side := range []string{"from", "to"} {
		handle := kernel.StringValue(edge[side+"HandleId"])
		if !strings.HasPrefix(handle, "row:") && handle != "storyboard:context" {
			continue
		}
		otherSide := "from"
		if side == "from" {
			otherSide = "to"
		}
		index := nodeIndex(nodes, kernel.StringValue(edge[side+"NodeId"]))
		other := nodeIndex(nodes, kernel.StringValue(edge[otherSide+"NodeId"]))
		if index < 0 || other < 0 || kernel.StringValue(nodes[index]["type"]) != "script" {
			continue
		}
		board, _ := nodeMetadata(nodes[index])["storyboard"].(map[string]any)
		if board == nil {
			continue
		}
		linked := nodes[other]
		if handle == "storyboard:context" {
			storyboard.AddContextReference(board, kernel.StringValue(linked["id"]))
			continue
		}
		rows := mapsOf(board["rows"])
		rowIndex := nodeIndex(rows, strings.TrimPrefix(handle, "row:"))
		if rowIndex < 0 {
			continue
		}
		row := rows[rowIndex]
		if side == "from" {
			if err := a.BindRowOutput(nodes, nodes[index], row, linked); err != nil {
				return err
			}
		} else {
			storyboard.BindAsset(row, linked)
		}
	}
	return nil
}

// BindRowOutput records an image or video output on the
// row; a video node also takes the row's shot metadata and composed prompt.
func (a *Adapter) BindRowOutput(nodes []map[string]any, storyboard, row, linked map[string]any) error {
	linkedID := kernel.StringValue(linked["id"])
	switch kernel.StringValue(linked["type"]) {
	case "image":
		row["imageNodeId"] = linkedID
	case "video":
		row["videoNodeId"] = linkedID
		return a.PrepareVideo(nodes, storyboard, row, linked)
	}
	return nil
}

func (a *Adapter) PrepareVideo(nodes []map[string]any, storyboard, row, linked map[string]any) error {
	prompt := kernel.StringValue(row["videoMotionPrompt"])
	if strings.TrimSpace(prompt) == "" {
		prompt = kernel.StringValue(row["plotDescription"])
	}
	meta := nodeMetadata(linked)
	meta["workflowKind"], meta["shotIndex"], meta["generationMode"] = "shot", row["shotNumber"], "video"
	prompt = strings.TrimSpace(prompt)
	linked["title"] = "镜头 " + fmt.Sprint(row["shotNumber"]) + " · 视频"
	meta["workflowTitle"] = "镜头 " + fmt.Sprint(row["shotNumber"]) + " 视频"
	// Keep the last submitted prompt while editing the next generation draft.
	if _, submitted := meta["prompt"]; !submitted {
		meta["prompt"] = prompt
	}
	if kernel.StringValue(meta["videoEditOperation"]) == "" {
		meta["videoEditOperation"] = "text_to_video"
	}
	if variables, ok := row["videoPromptTemplateVariables"].(map[string]any); ok {
		meta["promptTemplateOperation"] = "storyboard_video"
		meta["promptTemplateVariables"] = variables
	} else {
		delete(meta, "promptTemplateOperation")
		delete(meta, "promptTemplateVariables")
	}
	patch := map[string]any{"content": a.host.ComposeVideo(storyboard, row, nodes, prompt)}
	if seconds := row["durationSeconds"]; seconds != nil {
		patch["seconds"] = fmt.Sprint(seconds)
	}
	descriptor, _ := capability.BuiltinRegistry().ResolveNode(kernel.StringValue(linked["type"]), kernel.StringValue(nodeMetadata(linked)["workflowKind"]))
	if err := descriptor.ApplyPatch(linked, patch); err != nil {
		return kernel.BadAuthRequest("分镜提示词或时长与目标视频配置不一致：" + err.Error())
	}
	return nil
}
