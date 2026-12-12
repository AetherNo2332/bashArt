package runops

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
	"yingce/backend/internal/agent/checkpointpatch"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/kernel"
)

type DirectorView struct {
	Preview   *canvasruntime.DirectorPreview `json:"directorPreview,omitempty"`
	Calls     []canvasruntime.Call           `json:"calls"`
	CallIndex int                            `json:"callIndex"`
}
type DirectorEvent struct {
	Kind    string
	Payload json.RawMessage
}
type DirectorTransition struct {
	Changes                             []checkpointpatch.Change
	Phase, WaitKind, WaitID, WaitReason string
	Events                              []DirectorEvent
	Result                              json.RawMessage
	ToolError                           error
}
type PreviewResource struct {
	ID, Status, MimeType string
	Size                 int64
}

func RunFinished(status string) bool {
	switch status {
	case "completed", "failed", "cancelled", "rejected":
		return true
	}
	return false
}

func creationMaps(value any) []map[string]any {
	result := []map[string]any{}
	switch items := value.(type) {
	case []any:
		for _, item := range items {
			if m, ok := item.(map[string]any); ok {
				result = append(result, m)
			}
		}
	case []map[string]any:
		return items
	}
	return result
}

func stringValue(value any) string {
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "<nil>" {
		return ""
	}
	return text
}

func DirectorReceipt(preview *canvasruntime.DirectorPreview, status string) json.RawMessage {
	if preview == nil {
		return nil
	}
	raw, _ := json.Marshal(map[string]any{"action": "preview", "status": status, "requestId": preview.RequestID, "canvasId": preview.CanvasID, "nodeId": preview.NodeID, "sceneId": preview.SceneID, "shotId": preview.ShotID, "duration": preview.Duration, "fps": preview.FPS, "execution": "browser_previs_viewport"})
	return raw
}
func DirectorNotFound() error {
	return &kernel.AppError{Status: kernel.CodeNotFound, Code: kernel.CodeNotFound, Reason: canvasruntime.DirectorPreviewNotFound, Message: "导演台预演请求不存在或已过期"}
}
func ValidateDirectorSubmission(requestID, resourceID, message string) (string, string, string, error) {
	requestID, resourceID, message = strings.TrimSpace(requestID), strings.TrimSpace(resourceID), strings.TrimSpace(message)
	if requestID == "" || len(requestID) > 120 {
		return "", "", "", DirectorNotFound()
	}
	if (resourceID == "") == (message == "") {
		return "", "", "", kernel.BadAuthRequest("videoResourceId 与 error 必须且只能提供一个")
	}
	if utf8.RuneCountInString(message) > canvasruntime.DirectorPreviewErrorMax || strings.ContainsAny(message, "\x00\r\n") {
		return "", "", "", kernel.BadAuthRequest("error 无效")
	}
	return requestID, resourceID, message, nil
}
func directorPreviewChange(checkpoint json.RawMessage, preview *canvasruntime.DirectorPreview) ([]checkpointpatch.Change, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(checkpoint, &fields); err != nil {
		return nil, err
	}
	if fields == nil {
		return nil, ErrUnavailable
	}
	raw, err := json.Marshal(preview)
	if err != nil {
		return nil, err
	}
	return []checkpointpatch.Change{{Path: []string{"directorPreview"}, Before: fields["directorPreview"], After: raw}}, nil
}
func StartDirector(checkpoint json.RawMessage, preview *canvasruntime.DirectorPreview, requestID string, now time.Time, timeout time.Duration, call canvasruntime.Call) (DirectorTransition, error) {
	if preview == nil {
		return DirectorTransition{}, ErrUnavailable
	}
	copied := *preview
	copied.RequestID = requestID
	copied.Deadline = now.UTC().Add(timeout)
	changes, err := directorPreviewChange(checkpoint, &copied)
	if err != nil {
		return DirectorTransition{}, err
	}
	open := canvasruntime.DirectorOpenPayload(copied.CanvasID, copied.NodeID, copied.SceneID, copied.ShotID, "preview", copied.RequestID)
	var receipt map[string]json.RawMessage
	if err = json.Unmarshal(DirectorReceipt(&copied, "awaiting_viewport"), &receipt); err != nil {
		return DirectorTransition{}, err
	}
	receipt["callId"], _ = json.Marshal(call.ID)
	receipt["toolName"], _ = json.Marshal(call.Function.Name)
	receipt["deadline"], _ = json.Marshal(copied.Deadline)
	raw, err := json.Marshal(receipt)
	if err != nil {
		return DirectorTransition{}, err
	}
	return DirectorTransition{Changes: changes, Phase: "waiting_tool", WaitKind: canvasruntime.DirectorPreviewWaitKind, WaitID: requestID, WaitReason: canvasruntime.DirectorPreviewWaitLabel, Events: []DirectorEvent{{Kind: "director_open", Payload: open}, {Kind: "director_preview_requested", Payload: raw}}}, nil
}
func TimeoutDirector(checkpoint json.RawMessage, now time.Time) (DirectorTransition, bool, error) {
	var view DirectorView
	if err := json.Unmarshal(checkpoint, &view); err != nil {
		return DirectorTransition{}, false, err
	}
	if view.Preview == nil {
		return DirectorTransition{}, false, ErrUnavailable
	}
	if now.UTC().Before(view.Preview.Deadline) {
		return DirectorTransition{}, false, nil
	}
	var result map[string]any
	if err := json.Unmarshal(DirectorReceipt(view.Preview, "timed_out"), &result); err != nil {
		return DirectorTransition{}, false, err
	}
	result["reason"], result["retryable"] = canvasruntime.DirectorViewportReason, true
	result["guidance"] = "导演台页面未打开或未在时限内完成录制；请提示用户打开画布中的导演台后再预览，或继续其他工作"
	raw, err := json.Marshal(result)
	if err != nil {
		return DirectorTransition{}, false, err
	}
	changes, err := directorPreviewChange(checkpoint, nil)
	return DirectorTransition{Changes: changes, Phase: "running", Result: raw}, true, err
}
func CompleteDirector(checkpoint json.RawMessage, status, requestID, resourceID, message string, resource PreviewResource, now time.Time) (DirectorTransition, canvasruntime.Call, error) {
	var view DirectorView
	if err := json.Unmarshal(checkpoint, &view); err != nil {
		return DirectorTransition{}, canvasruntime.Call{}, DirectorNotFound()
	}
	p := view.Preview
	if RunFinished(status) || p == nil || p.RequestID != requestID || view.CallIndex < 0 || view.CallIndex >= len(view.Calls) || view.Calls[view.CallIndex].ID != p.CallID || !now.UTC().Before(p.Deadline) {
		return DirectorTransition{}, canvasruntime.Call{}, DirectorNotFound()
	}
	var result json.RawMessage
	var toolErr error
	if resourceID != "" {
		if resource.ID == "" || resource.Status != "ready" || resource.Size <= 0 || !strings.HasPrefix(resource.MimeType, "video/") {
			return DirectorTransition{}, canvasruntime.Call{}, kernel.BadAuthRequest("预演视频资源不存在、未就绪或不属于当前账号")
		}
		var fields map[string]any
		if err := json.Unmarshal(DirectorReceipt(p, "completed"), &fields); err != nil {
			return DirectorTransition{}, canvasruntime.Call{}, err
		}
		fields["videoResourceId"], fields["text"] = resource.ID, "导演台已在浏览器视口录制白模预演并保存为视频资源"
		var err error
		result, err = json.Marshal(fields)
		if err != nil {
			return DirectorTransition{}, canvasruntime.Call{}, err
		}
	} else {
		toolErr = kernel.BadAuthRequest("导演台预演录制失败：" + message)
	}
	changes, err := directorPreviewChange(checkpoint, nil)
	return DirectorTransition{Changes: changes, Phase: "running", Result: result, ToolError: toolErr}, view.Calls[view.CallIndex], err
}
