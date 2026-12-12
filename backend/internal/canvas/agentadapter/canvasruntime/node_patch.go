package canvasruntime

import (
	"encoding/json"
	"sort"
	"strings"
	"yingce/backend/internal/canvas/capability"
)

// writeNodeContent 是内容域唯一写入门面。暴露面的 prompt/content 都是扁平 key；
// 草稿统一写 metadata.prompt，提交词只进生成请求/任务快照。
func writeNodeContent(node map[string]any, key string, value any) error {
	switch key {
	case "prompt", "content":
	default:
		return cloudAgentFieldError(key, "unexpected_field", "字段不属于内容域")
	}
	meta := cloudAgentNodeMetadata(node)
	if value == nil {
		if key == "content" {
			meta[key] = ""
		} else {
			meta["prompt"] = ""
		}
		return nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	var stored any
	if err := json.Unmarshal(encoded, &stored); err != nil {
		return err
	}
	if key == "content" {
		meta[key] = stored
	} else {
		meta["prompt"] = stored
	}
	return nil
}

// writeGenerationSetting 是设定域唯一写入门面。ratio/size 等扁平 key 在这里翻译成
// generationSettings.options，agent 与前端共用一个翻译口径。
func writeGenerationSetting(node map[string]any, key string, value any) error {
	if key == "modelSelection" {
		return cloudAgentModelQueryRequired("modelSelection", "Agent 不能直接写模型身份；请在 model 字段传入 model_list 的 selectionId")
	}
	if !capability.IsGenerationOptionKey(key) {
		return cloudAgentFieldError(key, "unexpected_field", "字段不属于设定域")
	}
	mode := canvasNodeGenerationMode(node)
	if err := capability.WriteGenerationOption(node, key, value, mode); err != nil {
		return cloudAgentFieldError(key, "invalid_value", err.Error())
	}
	return nil
}

// splitCloudAgentPatchKeys 把暴露面 patch 分成 descriptor 直写字段与域门面字段。
func splitCloudAgentPatchKeys(normalized map[string]any) (map[string]any, []string) {
	ordinary := map[string]any{}
	domainKeys := []string{}
	for key, value := range normalized {
		if key == "content" || key == "prompt" || capability.IsGenerationOptionKey(key) {
			domainKeys = append(domainKeys, key)
			continue
		}
		ordinary[key] = value
	}
	sort.Strings(domainKeys)
	return ordinary, domainKeys
}

func applyCloudAgentNodePatch(node map[string]any, d capability.Descriptor, patch map[string]any, models *cloudAgentNodeModels) error {
	normalized, record, err := normalizeCloudAgentNodeModelPatch(node, d, patch, models)
	if err != nil {
		return err
	}
	staged, err := canvasCommandCloneDocument(node)
	if err != nil {
		return err
	}
	var baseParams map[string]any
	if _, changing := patch["params"]; changing {
		baseParams, err = readCanvasNodeRawImageParameters(node)
		if err != nil {
			return err
		}
	}
	// 先按完整契约校验（含跨字段一致性），再按域门面分发写入。
	if err := d.ValidatePatch(normalized); err != nil {
		return cloudAgentFieldError("patch", "invalid_value", err.Error())
	}
	// 暴露面 key → 域门面：内容域与设定域不再经 descriptor 的 metadata 路径直写。
	ordinary, domainKeys := splitCloudAgentPatchKeys(normalized)
	if len(ordinary) > 0 {
		if err := d.ApplyPatch(staged, ordinary); err != nil {
			return cloudAgentFieldError("patch", "invalid_value", err.Error())
		}
	}
	for _, key := range domainKeys {
		if key == "content" || key == "prompt" {
			if err := writeNodeContent(staged, key, normalized[key]); err != nil {
				return err
			}
			continue
		}
		if err := writeGenerationSetting(staged, key, normalized[key]); err != nil {
			return err
		}
	}
	if _, changed := patch["model"]; changed {
		meta := cloudAgentNodeMetadata(staged)
		delete(meta, "logicalModelId")
		delete(meta, "channelId")
		delete(meta, "channelModelKey")
		if record != nil {
			meta["channelId"], meta["channelModelKey"] = record.ChannelID, record.ModelKey
		} else {
			delete(meta, "model")
		}
	}
	if err := normalizeCloudAgentProjectedPatch(staged, d, patch, baseParams, models); err != nil {
		return err
	}
	for key := range node {
		delete(node, key)
	}
	for key, value := range staged {
		node[key] = value
	}
	return nil
}

func normalizeCloudAgentNodeModelPatch(node map[string]any, d capability.Descriptor, patch map[string]any, models *cloudAgentNodeModels) (map[string]any, *NodeModelRecord, error) {
	raw, err := json.Marshal(patch)
	if err != nil {
		return nil, nil, err
	}
	normalized := map[string]any{}
	if err := json.Unmarshal(raw, &normalized); err != nil {
		return nil, nil, err
	}
	var record *NodeModelRecord
	value, changing := normalized["model"]
	if changing {
		token, ok := value.(string)
		if !ok {
			return nil, nil, cloudAgentFieldError("model", "invalid_value", "model 必须为 selectionId 字符串；清除显式模型请传空字符串")
		}
		if token != "" {
			record, err = models.resolve(token, cloudAgentNodeModelMode(node, d, normalized))
			if err != nil {
				return nil, nil, err
			}
			normalized["model"] = record.ChannelID + "::" + record.ModelKey
		} else {
			normalized["model"] = ""
		}
	}
	if spec, ok := normalized["generationSettings"].(map[string]any); ok {
		if _, exists := spec["modelSelection"]; exists {
			return nil, nil, cloudAgentModelQueryRequired("generationSettings.modelSelection", "Agent 不能直接写模型身份；请在 model 字段传入 model_list 的 selectionId")
		}
		meta, _ := node["metadata"].(map[string]any)
		if selection := cloudAgentStoredNodeSelection(meta); selection != nil {
			spec["modelSelection"] = selection
		}
		if changing {
			delete(spec, "modelSelection")
			if record != nil {
				spec["modelSelection"] = map[string]any{"kind": "channel", "channelId": record.ChannelID, "modelKey": record.ModelKey}
			}
		}
	}
	return normalized, record, nil
}

func cloudAgentNodeModelPatchSchema(key string, definition map[string]any) map[string]any {
	switch key {
	case "model":
		definition = map[string]any{"type": "string", "description": "原样复制 model_list 返回的 selectionId；空字符串清除显式选择，省略则保留。不得传渠道编号、模型键或模型名。"}
	case "generationSettings":
		if properties, ok := definition["properties"].(map[string]any); ok {
			delete(properties, "modelSelection")
		}
		definition["description"] = "生成参数与引用合同；保留当前模型，换模使用同级 model 字段的 selectionId。"
	}
	return definition
}

func cloudAgentModelQueryRequired(field, message string) error {
	if strings.TrimSpace(message) == "" {
		message = "请重新调用 model_list 取得新的 selectionId 后再提交"
	}
	return cloudAgentFieldError(field, "model_query_required", message)
}
