package application

import "strings"

func validateApprovedCreationIntent(op creationCanvasOp, req taskIntent) error {
	meta := op.Metadata
	if nested, ok := op.Patch["metadata"].(map[string]any); ok {
		meta = mergeCreationMaps(nested, meta)
	}
	prompt := stringValue(meta["prompt"])
	if prompt == "" {
		prompt = stringValue(meta["text"])
	}
	if strings.TrimSpace(req.Prompt) != strings.TrimSpace(prompt) || prompt == "" {
		return creationConflict("任务提示词已超出获批方案")
	}
	if stringValue(meta["model"]) == "" || stringValue(meta["model"]) != req.Model {
		return creationConflict("模型与已批准方案不同")
	}
	if err := validateApprovedCreationSpec(meta, req); err != nil {
		return err
	}
	return validateApprovedCreationReferences(meta, req)
}
func validateApprovedCreationSpec(meta map[string]any, req taskIntent) error {
	config, _ := req.Input["config"].(map[string]any)
	for _, key := range []string{"size", "videoSeconds", "vquality", "quality"} {
		metadataKey := key
		if key == "videoSeconds" {
			metadataKey = "seconds"
		}
		approved := strings.TrimSpace(stringValue(meta[metadataKey]))
		candidate := strings.TrimSpace(stringValue(config[key]))
		if metadataKey == "quality" && equivalentCreationImageQuality(approved, candidate) {
			continue
		}
		if approved != "" && approved != candidate {
			return creationConflict("生成规格与已批准方案不同")
		}
	}
	return nil
}
func equivalentCreationImageQuality(approved, candidate string) bool {
	a, b := strings.ToLower(approved), strings.ToLower(candidate)
	if a == b {
		return true
	}
	return defaultCreationImageQuality(a) && defaultCreationImageQuality(b)
}
func defaultCreationImageQuality(value string) bool {
	switch value {
	case "auto", "any", "":
		return true
	}
	return false
}
func validateApprovedCreationReferences(meta map[string]any, req taskIntent) error {
	refs, _ := meta["referenceNodeIds"].([]any)
	images, _ := req.Input["referenceImages"].([]any)
	if len(refs) != len(images) {
		return creationConflict("参考素材数量与已批准方案不同")
	}
	for index, ref := range refs {
		image, _ := images[index].(map[string]any)
		if stringValue(ref) != stringValue(image["id"]) {
			return creationConflict("参考素材与已批准方案不同")
		}
	}
	for _, kind := range []string{"referenceVideos", "referenceAudios"} {
		if values, ok := req.Input[kind].([]any); ok && len(values) > 0 {
			return creationConflict("本期方案尚未授权视频或音频参考输入")
		}
	}
	return nil
}
