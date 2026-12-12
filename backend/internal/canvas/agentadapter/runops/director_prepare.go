package runops

import (
	"encoding/json"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/previs"
	cpapp "yingce/backend/internal/creationplatform/application"
)

type DirectorPreviewReader interface {
	Document() (json.RawMessage, error)
	Preview(canvasruntime.Call) (json.RawMessage, error)
}

func PrepareDirectorPreview(reader DirectorPreviewReader, canvasID string, call canvasruntime.Call) (*canvasruntime.DirectorPreview, error) {
	if missing(reader) {
		return nil, ErrUnavailable
	}
	args, err := canvasruntime.DirectorDecode(call)
	if err != nil {
		return nil, err
	}
	if args.Template != "" || args.Title != "" || len(args.Patch) > 0 {
		return nil, canvasruntime.CloudAgentFieldError("patch", "unexpected_field", "preview 只接受 nodeId、sceneId、shotId")
	}
	rawDoc, err := reader.Document()
	var doc map[string]any
	if err == nil {
		err = json.Unmarshal(rawDoc, &doc)
	}
	if err != nil {
		return nil, err
	}
	scene, nodeID, err := resolveDirectorScene(doc, args)
	if err != nil {
		return nil, err
	}
	if scene == nil {
		return nil, canvasruntime.CloudAgentFieldError("sceneId", "required", "preview 必须指定 sceneId 或已绑定场景的 nodeId")
	}
	if args.ExpectedSceneHash == "" {
		return nil, canvasruntime.CloudAgentFieldError("target", "reread_required", canvasruntime.CloudAgentRereadTargetMessage)
	}
	if args.ExpectedSceneHash != cpapp.CreationHash(scene) {
		return nil, canvasruntime.CloudAgentStaleReadError("target", "导演场景已变化，请重新读取后再预演")
	}
	shotID := args.ShotID
	if shotID == "" {
		shotID = stringValue(scene["activeShotId"])
	}
	encoded, _ := json.Marshal(map[string]any{"sceneId": stringValue(scene["id"]), "shotId": shotID})
	inner := canvasruntime.Call{ID: call.ID}
	inner.Function.Name, inner.Function.Arguments = canvasruntime.DirectorTool, string(encoded)
	rawResult, err := reader.Preview(inner)
	if err != nil {
		return nil, err
	}
	var fields map[string]any
	if err = json.Unmarshal(rawResult, &fields); err != nil {
		return nil, err
	}
	return &canvasruntime.DirectorPreview{
		CallID: call.ID, CanvasID: canvasID, NodeID: nodeID, SceneID: stringValue(fields["sceneId"]), ShotID: shotID,
		Duration: previs.NumberValue(fields["duration"], 5), FPS: int(previs.NumberValue(fields["fps"], 24)),
	}, nil
}
func resolveDirectorScene(doc map[string]any, args canvasruntime.DirectorArgs) (map[string]any, string, error) {
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, "", err
	}
	result, nodeID, err := canvasruntime.DirectorResolveScene(raw, args)
	if err != nil {
		return nil, "", err
	}
	var scene map[string]any
	err = json.Unmarshal(result, &scene)
	return scene, nodeID, err
}
