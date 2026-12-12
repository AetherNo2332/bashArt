package runops

import (
	"encoding/json"
	"fmt"
	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
)

// DirectorCanvas is bound by the composition root to the caller's store.
// Mutation events cross the boundary as typed facts, never repository handles.
type DirectorCanvas interface {
	Read(userID, canvasID string, call canvasruntime.Call) (json.RawMessage, error)
	Preview(userID, canvasID string, call canvasruntime.Call) (*canvasruntime.DirectorPreview, error)
	Plan(userID, canvasID, runID string, call canvasruntime.Call) (*canvasruntime.DirectorPlanSnapshot, error)
	Apply(userID, canvasID, runID string, call canvasruntime.Call) (*canvasruntime.DirectorPlanSnapshot, json.RawMessage, []canvasruntime.Mutation, error)
}

func DirectorApproval(owner DirectorCanvas, userID, canvasID, runID string, call canvasruntime.Call) (agentadapter.MutationPreview, error) {
	if missing(owner) {
		return agentadapter.MutationPreview{}, ErrUnavailable
	}
	if DirectorPreviewAction(call) {
		preview, err := owner.Preview(userID, canvasID, call)
		if err != nil {
			return agentadapter.MutationPreview{}, err
		}
		return agentadapter.MutationPreview{Kind: "director", Title: "确认导演台预演", Description: "批准后会打开导演台，在浏览器视口录制白模预演视频；页面未打开时会超时返回。", Items: []agentadapter.MutationPreviewItem{{Operation: "director_preview", NodeID: preview.NodeID, Summary: fmt.Sprintf("预演场景 %s 的镜头 %s", preview.SceneID, preview.ShotID)}}}, nil
	}
	plan, err := owner.Plan(userID, canvasID, runID, call)
	if err != nil {
		return agentadapter.MutationPreview{}, err
	}
	if plan == nil {
		return agentadapter.MutationPreview{}, ErrUnavailable
	}
	return plan.Preview, nil
}
func DirectorPreviewAction(call canvasruntime.Call) bool {
	var args struct {
		Action string `json:"action"`
	}
	return json.Unmarshal([]byte(call.Function.Arguments), &args) == nil && args.Action == "preview"
}
