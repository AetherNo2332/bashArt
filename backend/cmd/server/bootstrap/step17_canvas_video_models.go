package bootstrap

import (
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
)

func (h *step17CanvasNodes) LogicalVideoProfile(id string) (runops.VideoProfile, error) {
	if h == nil || h.models == nil {
		return runops.VideoProfile{}, runops.ErrUnavailable
	}
	raw, err := h.models.RouteCatalogStateRaw()
	if err != nil {
		return runops.VideoProfile{}, err
	}
	snapshot, err := logicalmodel.DecodeRouteCatalogState(raw)
	if err != nil {
		return runops.VideoProfile{}, err
	}
	item, ok := snapshot.Models[id]
	if !ok {
		return runops.VideoProfile{}, kernel.InvalidModelSelection("指定的逻辑模型不存在")
	}
	return runops.VideoProfile{Operations: item.ProductSpec.Operations}, nil
}
func (h *step17CanvasNodes) ChannelVideoProfile(channel, key string) (runops.VideoProfile, error) {
	if h == nil || h.repo == nil || h.models == nil {
		return runops.VideoProfile{}, runops.ErrUnavailable
	}
	item, err := h.repo.ChannelModelByKey(channel, key)
	if err != nil {
		mapped := kernel.NewModelError(kernel.ErrCodeInvalidModelSelection, "指定的模型不存在")
		mapped.Cause = err
		return runops.VideoProfile{}, mapped
	}
	profile, err := step17CanvasNormalizedCapability(h.models, item)
	if err != nil {
		return runops.VideoProfile{}, err
	}
	if profile == nil || profile.Video == nil {
		return runops.VideoProfile{}, kernel.ModelCapabilityNotSupported("所选模型与视频生成能力不匹配")
	}
	return runops.VideoProfile{Operations: profile.Video.Operations, DefaultOperation: profile.Video.DefaultOperation}, nil
}
func (h *step17CanvasNodes) VisionBudget(channel, key string) (runops.VisionBudget, error) {
	if h == nil || h.repo == nil || h.models == nil {
		return runops.VisionBudget{}, runops.ErrUnavailable
	}
	if channel == "" || key == "" {
		return runops.VisionBudget{}, kernel.BadAuthRequest("看图需要指定支持图片输入的渠道模型")
	}
	item, err := h.repo.ChannelModelByKey(channel, key)
	if err != nil || item == nil {
		return runops.VisionBudget{}, kernel.BadAuthRequest("看图渠道模型不可用")
	}
	profile, err := step17CanvasNormalizedCapability(h.models, item)
	if err != nil || profile == nil || profile.Text == nil {
		return runops.VisionBudget{}, kernel.BadAuthRequest("当前模型未声明图片输入能力")
	}
	return runops.ResolveVisionBudget(profile)
}
