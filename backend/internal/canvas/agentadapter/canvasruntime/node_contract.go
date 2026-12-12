package canvasruntime

import (
	"encoding/json"
	"fmt"
	"strings"

	"yingce/backend/internal/canvas/capability"
	"yingce/backend/internal/protocol"
)

func (m *NodeModels) Resolve(token, mode string) (*NodeModelRecord, error) {
	if m == nil || m.host == nil {
		return nil, cloudAgentFieldError("model", "model_query_required", "节点选模缺少服务上下文，请重新查询模型")
	}
	record, err := m.host.Resolve(token, mode)
	if err != nil {
		return nil, err
	}
	return checkedNodeModelRecord(record)
}

func (m *NodeModels) resolve(token, mode string) (*NodeModelRecord, error) {
	return m.Resolve(token, mode)
}

func (m *NodeModels) lookup(channelID, key string) (*NodeModelRecord, error) {
	if m == nil || m.host == nil {
		return nil, cloudAgentFieldError("model", "model_query_required", "节点选模缺少服务上下文，请重新查询模型")
	}
	record, err := m.host.ChannelModelByKey(channelID, key)
	if err != nil {
		return nil, err
	}
	return checkedNodeModelRecord(record)
}

func checkedNodeModelRecord(record *NodeModelRecord) (*NodeModelRecord, error) {
	if record == nil || record.ID == "" || record.ChannelID == "" || record.ModelKey == "" {
		return nil, fmt.Errorf("节点模型解析返回不完整的模型身份")
	}
	return record, nil
}

func (m *NodeModels) missing(err error) bool {
	return m.host.IsMissing(err)
}

func (m *NodeModels) Project(node map[string]any) (map[string]any, error) {
	return m.project(node)
}

func (m *NodeModels) View(meta map[string]any, mode string) (map[string]any, error) {
	return m.view(meta, mode)
}
func (m *NodeModels) Projection() *NodeFieldProjection {
	return m.projection
}

func (m *NodeModels) transition(node map[string]any) (bool, error) {
	return transitionCanvasNodeGenerationSettings(m.projection, node)
}

func (p *NodeFieldProjection) ModelDisplayName(selectionID string) string {
	if p == nil || p.host == nil || strings.TrimSpace(selectionID) == "" {
		return ""
	}
	return p.host.ModelDisplayName(selectionID)
}

func (p *NodeFieldProjection) aspectRatioRead(node map[string]any) (string, bool) {
	options, mode := canvasNodeGenerationOptions(node)
	value, _ := canvasNodeStoredSize(node)
	if value == "" || strings.EqualFold(value, "auto") {
		return "", false
	}
	switch mode {
	case "image":
		return p.imageAspectRatioRead(node, options, value, strings.Contains(value, ":"))
	case "video":
		return p.videoAspectRatioRead(node, value)
	}
	return "", false
}

func canvasNodeStoredSize(node map[string]any) (string, bool) {
	options, _ := canvasNodeGenerationOptions(node)
	raw, exists := options["size"]
	if !exists {
		meta, _ := node["metadata"].(map[string]any)
		raw, exists = meta["size"]
	}
	if !exists {
		return "", true
	}
	value, valid := raw.(string)
	return strings.TrimSpace(value), valid
}

func (p *NodeFieldProjection) paramSchema(node map[string]any) ([]protocol.ImageParameter, error) {
	return p.imageParamSchema(node)
}
func (p *NodeFieldProjection) paramSchemaJSON(node map[string]any) (string, error) {
	return p.imageParamSchemaJSON(node)
}

func (p *NodeFieldProjection) paramRead(node map[string]any) (map[string]any, error) {
	return p.imageParamRead(node)
}

func (p *NodeFieldProjection) paramWrite(node map[string]any, values, base map[string]any, pruneHidden bool) (map[string]any, error) {
	return p.imageParamWrite(node, values, base, pruneHidden)
}
func (p *NodeFieldProjection) aspectRatioWrite(node map[string]any, raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" || strings.EqualFold(value, "auto") {
		return "", nil
	}
	width, height, ok := parseAspectRatio(value)
	if !ok {
		return "", fmt.Errorf("画幅比例只接受 16:9 这样的比例，不接受像素尺寸")
	}
	switch canvasNodeGenerationMode(node) {
	case "image":
		return p.imageAspectRatioWrite(node, width, height)
	case "video":
		return p.videoAspectRatioWrite(node, width, height)
	default:
		return "", fmt.Errorf("节点不是生成媒体节点，没有画幅比例字段")
	}
}

func (p *NodeFieldProjection) activeSpecFields(descriptor capability.Descriptor, node map[string]any) capability.Fields {
	return descriptor.Fields
}

func (p *NodeFieldProjection) videoAspectRatioRead(node map[string]any, value string) (string, bool) {
	if p == nil || p.host == nil {
		return "", false
	}
	raw, err := json.Marshal(node)
	if err != nil {
		// Read projections already fail closed when capability resolution fails.
		return "", false
	}
	ratio, ok, err := p.host.VideoAspectRatioRead(raw, value)
	if err != nil {
		return "", false
	}
	return ratio, ok
}
func (p *NodeFieldProjection) videoAspectRatioWrite(node map[string]any, width, height float64) (string, error) {
	if p == nil || p.host == nil {
		if _, err := p.generationCapability(node); err != nil {
			return "", err
		}
		// Unknown-model writes normalize syntax without reducing the ratio;
		// only declared video candidates are reduced to semantic ratios.
		return normalizedAspectRatio(width, height), nil
	}
	raw, err := json.Marshal(node)
	if err != nil {
		return "", err
	}
	return p.host.VideoAspectRatioWrite(raw, width, height)
}

func firstCloudAgentNodeModels(models []*NodeModels) *NodeModels {
	if len(models) > 0 {
		return models[0]
	}
	return nil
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
	if spec, exists := meta["generationSettings"].(map[string]any); exists {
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

func (p *NodeFieldProjection) AspectRatioRead(node map[string]any) (string, bool) {
	return p.aspectRatioRead(node)
}

func (p *NodeFieldProjection) AspectRatioWrite(node map[string]any, raw string) (string, error) {
	return p.aspectRatioWrite(node, raw)
}

func (p *NodeFieldProjection) ParamSchema(node map[string]any) ([]protocol.ImageParameter, error) {
	return p.paramSchema(node)
}

func (p *NodeFieldProjection) ParamSchemaJSON(node map[string]any) (string, error) {
	return p.paramSchemaJSON(node)
}

func (p *NodeFieldProjection) ParamRead(node map[string]any) (map[string]any, error) {
	return p.paramRead(node)
}

func (p *NodeFieldProjection) ParamWrite(node map[string]any, values, base map[string]any, pruneHidden bool) (map[string]any, error) {
	return p.paramWrite(node, values, base, pruneHidden)
}

func (p *NodeFieldProjection) ActiveSpecFields(descriptor capability.Descriptor, node map[string]any) capability.Fields {
	return p.activeSpecFields(descriptor, node)
}
