package runops

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/protocol"
)

type ProjectionCapability struct {
	Mode     string
	Spec     json.RawMessage
	Image    *generation.ImageCapabilityConfig
	Video    *generation.VideoCapabilityConfig
	Defaults json.RawMessage
	Known    bool
}
type LogicalProjection struct {
	Spec           json.RawMessage
	Defaults       json.RawMessage
	Found, Visible bool
}
type ChannelProjection struct {
	ChannelID, Capability string
	Enabled, Visible      bool
	Profile               *generation.ModelCapabilityConfig
}
type ProjectionReader interface {
	LogicalProjection(id string) (LogicalProjection, error)
	ChannelProjection(channelID, modelKey string) (ChannelProjection, error)
}

func ResolveProjection(reader ProjectionReader, selection canvasruntime.NodeModelSelection, mode string) (ProjectionCapability, error) {
	if selection.Kind == "" {
		return ProjectionCapability{}, nil
	}
	if missing(reader) {
		return ProjectionCapability{}, ErrUnavailable
	}
	switch selection.Kind {
	case "logical":
		if selection.LogicalID == "" {
			return ProjectionCapability{}, fmt.Errorf("逻辑模型选择缺少 logicalModelId")
		}
		facts, err := reader.LogicalProjection(selection.LogicalID)
		if err != nil {
			return ProjectionCapability{}, err
		}
		if !facts.Found {
			return ProjectionCapability{}, fmt.Errorf("逻辑模型 %s 不在路由目录中", selection.LogicalID)
		}
		if !facts.Visible {
			return ProjectionCapability{}, kernel.Forbidden("当前逻辑模型不可用或无权访问")
		}
		return ProjectionCapability{Mode: mode, Spec: facts.Spec, Defaults: facts.Defaults, Known: true}, nil
	case "channel":
		if selection.ChannelID == "" || selection.ModelKey == "" {
			return ProjectionCapability{}, fmt.Errorf("渠道模型选择缺少 channelId 或 modelKey")
		}
		facts, err := reader.ChannelProjection(selection.ChannelID, selection.ModelKey)
		if err != nil {
			return ProjectionCapability{}, err
		}
		if !facts.Enabled || !facts.Visible {
			return ProjectionCapability{}, kernel.Forbidden("当前模型不可用或无权访问")
		}
		spec, err := generation.CapabilitySpecFromModelCapabilityConfig(facts.Profile, facts.Capability)
		if err != nil {
			return ProjectionCapability{}, err
		}
		specRaw, err := json.Marshal(spec)
		if err != nil {
			return ProjectionCapability{}, err
		}
		result := ProjectionCapability{Mode: mode, Spec: specRaw, Known: true}
		if facts.Profile != nil {
			result.Image, result.Video = facts.Profile.Image, facts.Profile.Video
		}
		if result.Mode == "" {
			result.Mode = analytics.NormalizeCapability(facts.Capability)
		}
		return result, nil
	default:
		return ProjectionCapability{}, fmt.Errorf("未知模型选择类型 %q", selection.Kind)
	}
}
func ResolveImageParameterValues(parameters, values json.RawMessage) (json.RawMessage, error) {
	var schema []protocol.ImageParameter
	if err := json.Unmarshal(parameters, &schema); err != nil {
		return nil, fmt.Errorf("解码图片参数声明: %w", err)
	}
	if schema == nil {
		return nil, fmt.Errorf("图片参数声明必须是 JSON 数组")
	}
	input, err := decodeNodeObject(values)
	if err != nil {
		return nil, err
	}
	resolved, err := generation.ResolveImageParameterValues(schema, input)
	if err != nil {
		return nil, err
	}
	return json.Marshal(resolved)
}
func decodeNodeObject(raw json.RawMessage) (map[string]any, error) {
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return nil, fmt.Errorf("解码节点字段对象: %w", err)
	}
	if decoded == nil {
		return nil, fmt.Errorf("节点字段必须是 JSON 对象")
	}
	return decoded, nil
}
func ProjectionSelection(node json.RawMessage) (canvasruntime.NodeModelSelection, error) {
	decoded, err := decodeNodeObject(node)
	if err != nil {
		return canvasruntime.NodeModelSelection{}, err
	}
	metadata, _ := decoded["metadata"].(map[string]any)
	spec, _ := metadata["generationSettings"].(map[string]any)
	selection, _ := spec["modelSelection"].(map[string]any)
	return canvasruntime.NodeModelSelection{Kind: strings.TrimSpace(stringValue(selection["kind"])), LogicalID: strings.TrimSpace(stringValue(selection["logicalModelId"])), ChannelID: strings.TrimSpace(stringValue(selection["channelId"])), ModelKey: strings.TrimSpace(stringValue(selection["modelKey"]))}, nil
}
func VideoCapabilityFromSpec(raw, defaults json.RawMessage, profile *generation.VideoCapabilityConfig) (canvasruntime.VideoNodeCapability, error) {
	var spec generation.CapabilitySpec
	if err := json.Unmarshal(raw, &spec); err != nil {
		return canvasruntime.VideoNodeCapability{}, err
	}
	var values map[string]any
	if len(defaults) > 0 && string(defaults) != "null" {
		if err := json.Unmarshal(defaults, &values); err != nil {
			return canvasruntime.VideoNodeCapability{}, err
		}
	}
	return TypedVideoCapability(spec, values, profile), nil
}
func TypedVideoCapability(spec generation.CapabilitySpec, values map[string]any, profile *generation.VideoCapabilityConfig) canvasruntime.VideoNodeCapability {
	names := []string{"size", "vquality", "videoSeconds", "videoGenerateAudio", "videoWatermark"}
	options := make([]canvasruntime.VideoModelOption, 0, len(names))
	for _, name := range names {
		options = append(options, canvasruntime.VideoModelOption{Name: name, Constraint: spec.Options[name], Default: values[name]})
	}
	return canvasruntime.VideoCapabilityFromOptions(options, profile)
}
func VideoAspectRatioRead(video canvasruntime.VideoNodeCapability, value string) (string, bool) {
	if !video.Known {
		return "", false
	}
	ratio, ok := canvasruntime.CanvasVideoSemanticRatio(value)
	if ok && slices.Contains(video.Ratios, ratio) {
		return ratio, true
	}
	return "", false
}
func VideoAspectRatioWrite(video canvasruntime.VideoNodeCapability, width, height float64) (string, error) {
	if !video.Known {
		return canvasruntime.NormalizedAspectRatio(width, height), nil
	}
	if ratio, ok := canvasruntime.AcceptedSemanticRatio(video.Ratios, width, height); ok {
		return ratio, nil
	}
	return "", fmt.Errorf("当前模型不支持画幅比例 %s", canvasruntime.NormalizedAspectRatio(width, height))
}
