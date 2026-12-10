package application

import (
	"strings"
	"yingce/backend/internal/kernel"
)

func validateCreationTaskIntent(req taskIntent) (string, map[string]any, error) {
	config, _ := req.Input["config"].(map[string]any)
	if req.LogicalModelID == "" && strings.TrimSpace(stringValue(config["channelId"])) == "" {
		return "", nil, kernel.BadAuthRequest("智能创作目前仅支持后端受管模型，请在原入口使用其他渠道")
	}
	if isUnsupportedCreationRouteRequest(req) {
		return "", nil, kernel.BadAuthRequest("智能创作不支持本机、工作流或文本回放任务")
	}
	// System selectors are the only authority; discard frontend sentinel credentials.
	safeConfig := creationSafeConfig(config)
	config = safeConfig
	req.Input["config"] = safeConfig
	if err := validateCreationJSON(req); err != nil {
		return "", nil, err
	}
	return validateCreationTaskShape(req, config)
}
func validateCreationTaskShape(req taskIntent, config map[string]any) (string, map[string]any, error) {
	if req.Type != "canvas_text" && req.Type != "text" && req.Type != "canvas_image" && req.Type != "canvas_video" {
		return "", nil, kernel.BadAuthRequest("智能创作任务类型不受支持")
	}
	expectedMode := map[string]string{"text": "text", "canvas_text": "text", "canvas_image": "image", "canvas_video": "video"}[req.Type]
	if stringValue(req.Input["mode"]) != expectedMode || strings.TrimSpace(stringValue(req.Input["prompt"])) != strings.TrimSpace(req.Prompt) {
		return "", nil, kernel.BadAuthRequest("任务类型、模式和实际提示词必须一致")
	}
	if expectedMode != "text" && req.Input["agentRequests"] != nil {
		return "", nil, kernel.BadAuthRequest("媒体任务不允许携带独立模型协议请求")
	}
	if count := stringValue(config["count"]); count != "" && count != "1" {
		return "", nil, kernel.BadAuthRequest("每个获批执行项只能生成一个产物")
	}
	if req.Input["mask"] != nil {
		return "", nil, kernel.BadAuthRequest("本期智能创作暂不支持蒙版任务")
	}
	return expectedMode, config, nil
}
func (s *Application) validateCreationImageReferences(userID string, req taskIntent) error {
	_, _, doc, e := canvasDocument(s.store, userID, req.ProjectID)
	if e != nil {
		return creationError(e)
	}
	nodes, e := creationObjects(doc["nodes"])
	if e != nil {
		return e
	}
	if refs, ok := req.Input["referenceImages"].([]any); ok {
		for _, raw := range refs {
			ref, _ := raw.(map[string]any)
			node := nodes[stringValue(ref["id"])]
			meta, _ := node["metadata"].(map[string]any)
			if node == nil || node["type"] != "image" || meta["status"] != "success" || stringValue(ref["storageKey"]) != stringValue(meta["storageKey"]) {
				return creationConflict("参考素材已变化或尚未就绪")
			}
		}
	}
	return nil
}
func validateResolvedCreationSpec(config, resolved map[string]any) error {
	for _, key := range []string{"size", "videoSeconds", "vquality", "quality", "count"} {
		if requested := stringValue(config[key]); requested != "" && !strings.EqualFold(requested, stringValue(resolved[key])) {
			return creationConflict("模型解析后的生成规格与请求不同，请调整方案后重新报价")
		}
	}
	return nil
}
