package canvasruntime

// 节点模型能力解析层：只回答「当前模型支持什么」，不解释具体字段语义。
// 图片与视频的字段投影各自在同一文件族内消费这份结果。

import (
	"encoding/json"
	"fmt"
	"strings"
)

// nodeGenerationCapabilityDocument is decoded only inside the runtime boundary.
type nodeGenerationCapabilityDocument struct {
	Mode     string
	Spec     *CapabilitySpec
	Image    *ImageCapabilityConfig
	Video    *VideoCapabilityConfig
	Defaults map[string]any
	Known    *bool
}

// canvasNodeGenerationCapability 是一次节点模型能力解析结果。
type canvasNodeGenerationCapability struct {
	mode  string
	spec  CapabilitySpec
	image *ImageCapabilityConfig
	video *VideoCapabilityConfig
	// defaults 是逻辑模型快照的 DefaultOptions；渠道模型的默认值在 video profile 上。
	defaults map[string]any
	known    bool
}

// generationCapability 解析节点当前模型的能力规格。logical 走路由目录的 ProductSpec，
// channel 走渠道模型持久化能力；两者都失败时返回错误，调用方 fail-closed。
func (p *canvasNodeFieldProjection) generationCapability(node map[string]any) (canvasNodeGenerationCapability, error) {
	selection := canvasNodeModelSelectionOf(node)
	if selection.kind == "" {
		return canvasNodeGenerationCapability{}, nil
	}
	if p == nil || p.host == nil {
		return canvasNodeGenerationCapability{}, fmt.Errorf("模型能力解析服务不可用")
	}
	raw, err := p.host.ResolveCapability(NodeModelSelection{
		Kind: selection.kind, LogicalID: selection.logicalID,
		ChannelID: selection.channelID, ModelKey: selection.modelKey,
	}, canvasNodeGenerationMode(node))
	if err != nil {
		return canvasNodeGenerationCapability{}, err
	}
	var resolved *nodeGenerationCapabilityDocument
	if err := json.Unmarshal(raw, &resolved); err != nil {
		return canvasNodeGenerationCapability{}, fmt.Errorf("解码节点模型能力: %w", err)
	}
	if resolved == nil || resolved.Known == nil || resolved.Spec == nil {
		return canvasNodeGenerationCapability{}, fmt.Errorf("节点模型能力必须是包含 Known 与 Spec 的 JSON 对象")
	}
	return canvasNodeGenerationCapability{
		mode: resolved.Mode, spec: *resolved.Spec, image: resolved.Image,
		video: resolved.Video, defaults: resolved.Defaults, known: *resolved.Known,
	}, nil
}

type canvasNodeModelSelection struct {
	kind      string
	logicalID string
	channelID string
	modelKey  string
}

func canvasNodeModelSelectionOf(node map[string]any) canvasNodeModelSelection {
	metadata, _ := node["metadata"].(map[string]any)
	spec, _ := metadata["generationSettings"].(map[string]any)
	selection, _ := spec["modelSelection"].(map[string]any)
	return canvasNodeModelSelection{
		kind:      strings.TrimSpace(stringValue(selection["kind"])),
		logicalID: strings.TrimSpace(stringValue(selection["logicalModelId"])),
		channelID: strings.TrimSpace(stringValue(selection["channelId"])),
		modelKey:  strings.TrimSpace(stringValue(selection["modelKey"])),
	}
}

// canvasNodeGenerationOptions 读 options 与生成模式。模式缺省时退回节点类型，
// 让老节点的「比例字符串」仍能按 image/video 语义处理。
func canvasNodeGenerationOptions(node map[string]any) (map[string]any, string) {
	metadata, _ := node["metadata"].(map[string]any)
	spec, _ := metadata["generationSettings"].(map[string]any)
	options, _ := spec["options"].(map[string]any)
	if options == nil {
		options = map[string]any{}
	}
	mode := strings.TrimSpace(stringValue(spec["mode"]))
	if mode == "" {
		mode = strings.TrimSpace(stringValue(node["type"]))
	}
	return options, mode
}

func canvasNodeGenerationMode(node map[string]any) string {
	_, mode := canvasNodeGenerationOptions(node)
	return mode
}
