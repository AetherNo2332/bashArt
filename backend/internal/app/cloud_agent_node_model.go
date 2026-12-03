package app

import (
	"encoding/json"
	"errors"
	"strings"

	"yingce/backend/internal/canvas/capability"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// The model protocol belongs to the authenticated Agent boundary. Domain
// capabilities receive ordinary canvas selections, never user-bound tokens.
type cloudAgentNodeModels struct {
	service *Service
	repo    *repository.Repository
	userID  string
	views   map[string]map[string]any
}

func firstCloudAgentNodeModels(models []*cloudAgentNodeModels) *cloudAgentNodeModels {
	if len(models) > 0 {
		return models[0]
	}
	return nil
}

func (m *cloudAgentNodeModels) resolve(token, mode string) (*model.ChannelModel, error) {
	if m == nil || m.service == nil || m.repo == nil {
		return nil, cloudAgentModelQueryRequired("model", "节点选模缺少服务上下文，请重新查询模型")
	}
	selection, err := m.service.resolveCloudAgentSelectionID(m.userID, token, m.repo)
	if err != nil {
		var field *cloudAgentFieldArgumentError
		if errors.As(err, &field) {
			return nil, cloudAgentFieldError("model", field.Issue, err.Error())
		}
		return nil, err
	}
	record, err := m.repo.ChannelModel(selection.ChannelModelID)
	if err != nil {
		return nil, err
	}
	if !record.Enabled || record.ChannelID != selection.ChannelID || record.ModelKey != selection.ChannelModelKey {
		return nil, cloudAgentModelQueryRequired("model", "模型记录在解析期间发生变化，请重新查询")
	}
	if mode == "" || record.Capability != mode {
		return nil, cloudAgentFieldError("model", "capability_mismatch", "所选模型不适用于目标节点的生成模式，请按节点类型重新查询 model_list")
	}
	return record, nil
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
	if err := d.ApplyPatch(staged, normalized); err != nil {
		return cloudAgentFieldError("patch", "invalid_value", err.Error())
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

func cloudAgentNodeModelPatchSchema(key string, definition map[string]any) map[string]any {
	switch key {
	case "model":
		definition = map[string]any{"type": "string", "description": "原样复制 model_list 返回的 selectionId；空字符串清除显式选择，省略则保留。不得传渠道编号、模型键或模型名。"}
	case "generationSpec":
		if properties, ok := definition["properties"].(map[string]any); ok {
			delete(properties, "modelSelection")
		}
		definition["description"] = "生成参数与引用合同；保留当前模型，换模使用同级 model 字段的 selectionId。"
	}
	return definition
}

func normalizeCloudAgentNodeModelPatch(node map[string]any, d capability.Descriptor, patch map[string]any, models *cloudAgentNodeModels) (map[string]any, *model.ChannelModel, error) {
	raw, err := json.Marshal(patch)
	if err != nil {
		return nil, nil, err
	}
	normalized := map[string]any{}
	if err := json.Unmarshal(raw, &normalized); err != nil {
		return nil, nil, err
	}
	var record *model.ChannelModel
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
	if spec, ok := normalized["generationSpec"].(map[string]any); ok {
		if _, exists := spec["modelSelection"]; exists {
			return nil, nil, cloudAgentModelQueryRequired("generationSpec.modelSelection", "Agent 不能直接写模型身份；请在 model 字段传入 model_list 的 selectionId")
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

func cloudAgentNodeModelMode(node map[string]any, d capability.Descriptor, patch map[string]any) string {
	if d.GenerationMode != "" {
		return d.GenerationMode
	}
	if d.Type != "config" {
		return ""
	}
	if value, exists := patch["generationMode"]; exists {
		return stringValue(value)
	}
	meta, _ := node["metadata"].(map[string]any)
	return stringValue(meta["generationMode"])
}

func cloudAgentStoredNodeSelection(meta map[string]any) map[string]any {
	if spec, exists := meta["generationSpec"].(map[string]any); exists {
		selection, _ := spec["modelSelection"].(map[string]any)
		return selection
	}
	if logical := strings.TrimSpace(stringValue(meta["logicalModelId"])); logical != "" {
		return map[string]any{"kind": "logical", "logicalModelId": logical}
	}
	channel, key := stringValue(meta["channelId"]), stringValue(meta["channelModelKey"])
	if channel == "" {
		channel, key, _ = strings.Cut(stringValue(meta["model"]), "::")
	}
	if channel == "" && key == "" {
		return nil
	}
	return map[string]any{"kind": "channel", "channelId": channel, "modelKey": key}
}
