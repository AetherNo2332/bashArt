package app

import (
	"encoding/json"
	"errors"
	"strings"

	"yingce/backend/internal/model"
)

func (m *cloudAgentNodeModels) project(node map[string]any) (map[string]any, error) {
	raw, err := json.Marshal(node)
	if err != nil {
		return nil, err
	}
	var projected map[string]any
	if err := json.Unmarshal(raw, &projected); err != nil {
		return nil, err
	}
	meta, _ := projected["metadata"].(map[string]any)
	if meta == nil {
		return projected, nil
	}
	d, known := cloudAgentNodeCapabilityForNode(node)
	mode := cloudAgentNodeModelMode(node, d, nil)
	if !known || mode == "" {
		return projected, nil
	}
	info, err := m.view(meta, mode)
	if err != nil {
		return nil, err
	}
	meta["modelInfo"] = info
	delete(meta, "model")
	if info["status"] == "available" || info["status"] == "unset" {
		meta["model"] = stringValue(info["selectionId"])
	}
	for _, key := range []string{"channelId", "channelModelKey", "logicalModelId"} {
		delete(meta, key)
	}
	if spec, ok := meta["generationSpec"].(map[string]any); ok {
		delete(spec, "modelSelection")
	}
	return projected, nil
}

func (m *cloudAgentNodeModels) view(meta map[string]any, mode string) (map[string]any, error) {
	selection, err := json.Marshal(cloudAgentStoredNodeSelection(meta))
	if err != nil {
		return nil, err
	}
	key := mode + ":" + string(selection)
	if cached := m.views[key]; cached != nil {
		return cached, nil
	}
	info, err := m.resolveView(meta, mode)
	if err != nil {
		return nil, err
	}
	if m.views == nil {
		m.views = map[string]map[string]any{}
	}
	m.views[key] = info
	return info, nil
}

func (m *cloudAgentNodeModels) resolveView(meta map[string]any, mode string) (map[string]any, error) {
	selection := cloudAgentStoredNodeSelection(meta)
	if selection["kind"] == "logical" {
		return map[string]any{"status": "logical", "message": "当前使用逻辑模型；保留原配置，显式换模请查询 model_list 并写入 selectionId"}, nil
	}
	channelID, key := stringValue(selection["channelId"]), stringValue(selection["modelKey"])
	if channelID == "" && key == "" {
		return map[string]any{"status": "unset", "message": "未显式选择模型，沿用现有默认规则"}, nil
	}
	record, err := m.repo.ChannelModelByKey(channelID, key)
	if err != nil {
		if m.repo.IsMissing(err) {
			return cloudAgentNodeModelUnavailable(), nil
		}
		return nil, err
	}
	token, err := m.service.issueCloudAgentSelectionID(m.userID, cloudAgentSelection{ChannelModelID: record.ID})
	if err != nil {
		return nil, err
	}
	record, err = m.resolve(token, mode)
	if err != nil {
		var argument *cloudAgentArgumentError
		var appError *AppError
		if errors.As(err, &argument) || errors.As(err, &appError) {
			return cloudAgentNodeModelUnavailable(), nil
		}
		return nil, err
	}
	return map[string]any{
		"status": "available", "selectionId": token,
		"displayName": cloudAgentNodeModelDisplayName(record),
		"routeLabel":  cloudAgentRouteLabel(record.ChannelID, record.ChannelLabel),
	}, nil
}

func cloudAgentNodeModelDisplayName(record *model.ChannelModel) string {
	if name := strings.TrimSpace(record.DisplayName); name != "" {
		return name
	}
	return "未命名模型"
}

func cloudAgentNodeModelUnavailable() map[string]any {
	return map[string]any{"status": "unavailable", "message": "当前模型不可用或无权访问，请重新查询 model_list"}
}

func newCanvasCommandModelFS(canvasID string, doc map[string]any, revision int64, models *cloudAgentNodeModels) (*canvasCommandFS, error) {
	var projection *canvasNodeFieldProjection
	if models != nil {
		projection = newCanvasNodeFieldProjection(models.repo, models.userID, models.service)
	}
	fs := newCanvasCommandFS(canvasID, doc, revision, projection)
	for index := range fs.nodes {
		entry := &fs.nodes[index]
		entry.models = models
		if models == nil {
			continue
		}
		readNode, err := models.project(entry.Node)
		if err != nil {
			return nil, err
		}
		entry.readNode = readNode
	}
	return fs, nil
}
