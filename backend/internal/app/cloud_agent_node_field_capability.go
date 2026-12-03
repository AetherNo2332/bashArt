package app

// 节点模型能力解析层：只回答「当前模型支持什么」，不解释具体字段语义。
// 图片与视频的字段投影各自在同一文件族内消费这份结果。

import (
	"fmt"
	"strings"
)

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
	if p == nil || p.service == nil {
		return canvasNodeGenerationCapability{}, fmt.Errorf("模型能力解析服务不可用")
	}
	mode := canvasNodeGenerationMode(node)
	access, err := cloudAgentSelectionAccess(p.service.repo, p.userID)
	if err != nil {
		return canvasNodeGenerationCapability{}, err
	}
	switch selection.kind {
	case "logical":
		return p.logicalGenerationCapability(selection, mode, access)
	case "channel":
		return p.channelGenerationCapability(selection, mode, access)
	default:
		return canvasNodeGenerationCapability{}, fmt.Errorf("未知模型选择类型 %q", selection.kind)
	}
}

type canvasNodeModelSelection struct {
	kind      string
	logicalID string
	channelID string
	modelKey  string
}

func canvasNodeModelSelectionOf(node map[string]any) canvasNodeModelSelection {
	metadata, _ := node["metadata"].(map[string]any)
	spec, _ := metadata["generationSpec"].(map[string]any)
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
	spec, _ := metadata["generationSpec"].(map[string]any)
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

func (p *canvasNodeFieldProjection) logicalGenerationCapability(selection canvasNodeModelSelection, mode string, access *userGroupAccess) (canvasNodeGenerationCapability, error) {
	if selection.logicalID == "" {
		return canvasNodeGenerationCapability{}, fmt.Errorf("逻辑模型选择缺少 logicalModelId")
	}
	snapshot, err := p.service.routeCatalogSnapshot()
	if err != nil {
		return canvasNodeGenerationCapability{}, err
	}
	cached, ok := snapshot.Models[selection.logicalID]
	if !ok {
		return canvasNodeGenerationCapability{}, fmt.Errorf("逻辑模型 %s 不在路由目录中", selection.logicalID)
	}
	visible, err := p.service.PublicLogicalModels(access, nil)
	if err != nil {
		return canvasNodeGenerationCapability{}, err
	}
	permitted := false
	for _, item := range visible {
		if item.ID == selection.logicalID {
			permitted = true
			break
		}
	}
	if !permitted {
		return canvasNodeGenerationCapability{}, Forbidden("当前逻辑模型不可用或无权访问")
	}
	return canvasNodeGenerationCapability{
		mode: mode, spec: cached.ProductSpec, defaults: cached.Defaults, known: true,
	}, nil
}

func (p *canvasNodeFieldProjection) channelGenerationCapability(selection canvasNodeModelSelection, mode string, access *userGroupAccess) (canvasNodeGenerationCapability, error) {

	if selection.channelID == "" || selection.modelKey == "" {
		return canvasNodeGenerationCapability{}, fmt.Errorf("渠道模型选择缺少 channelId 或 modelKey")
	}
	if p.service.repo == nil {
		return canvasNodeGenerationCapability{}, fmt.Errorf("渠道模型解析缺少仓储")
	}
	item, err := p.service.repo.ChannelModelByKey(selection.channelID, selection.modelKey)
	if err != nil {
		return canvasNodeGenerationCapability{}, err
	}
	if !item.Enabled || !access.allowsChannel(item.ChannelID) {
		return canvasNodeGenerationCapability{}, Forbidden("当前模型不可用或无权访问")
	}
	profile, err := normalizedChannelModelCapability(item, p.service.protocolRegistry())
	if err != nil {
		return canvasNodeGenerationCapability{}, err
	}
	spec, err := CapabilitySpecFromModelCapabilityConfig(profile, item.Capability)
	if err != nil {
		return canvasNodeGenerationCapability{}, err
	}
	var image *ImageCapabilityConfig
	var video *VideoCapabilityConfig
	if profile != nil {
		image = profile.Image
		video = profile.Video
	}
	if mode == "" {
		mode = normalizeCapability(item.Capability)
	}
	return canvasNodeGenerationCapability{
		mode: mode, spec: spec, image: image, video: video, known: true,
	}, nil
}
