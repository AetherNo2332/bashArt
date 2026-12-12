package runops

import (
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	cp "yingce/backend/internal/creationplatform"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
)

type VideoOperationInput struct {
	Mode, LogicalModelID, ChannelID, ModelKey string
	HasStartFrame, HasEndFrame                bool
	Images, Videos, Audios                    int
}
type VideoProfile struct {
	Operations       []string
	DefaultOperation string
}
type VideoProfileReader interface {
	LogicalVideoProfile(id string) (VideoProfile, error)
	ChannelVideoProfile(channelID, modelKey string) (VideoProfile, error)
}

func ResolveMediaOperation(reader VideoProfileReader, input VideoOperationInput) (string, error) {
	if input.Mode != "video" {
		return MediaOperation(input.Mode, input.Images, input.Videos, input.Audios), nil
	}
	if input.HasStartFrame || input.HasEndFrame {
		return "image_to_video", nil
	}
	if missing(reader) {
		return "", ErrUnavailable
	}
	var profile VideoProfile
	var err error
	if input.LogicalModelID != "" {
		profile, err = reader.LogicalVideoProfile(input.LogicalModelID)
	} else {
		profile, err = reader.ChannelVideoProfile(input.ChannelID, input.ModelKey)
	}
	if err != nil {
		return "", err
	}
	operation := generation.SelectVideoOperation(profile.Operations, profile.DefaultOperation, input.Images, input.Videos, input.Audios)
	if operation == "" {
		return "", canvasruntime.CloudAgentFieldError("logicalModelId", "unsupported_value", "所选视频模型不支持当前参考素材")
	}
	return operation, nil
}
func MediaOperation(mode string, images, videos, audios int) string {
	refs := make([]cp.ReferenceResource, 0, images+videos+audios)
	for i := 0; i < images; i++ {
		refs = append(refs, cp.ReferenceResource{Kind: "image"})
	}
	for i := 0; i < videos; i++ {
		refs = append(refs, cp.ReferenceResource{Kind: "video"})
	}
	for i := 0; i < audios; i++ {
		refs = append(refs, cp.ReferenceResource{Kind: "audio"})
	}
	return cp.DeriveOperation(cp.Capability(mode), "", refs)
}
func VideoCatalogMatches(input VideoOperationInput, operations []string, defaultOperation string) bool {
	return input.Mode != "video" || generation.SelectVideoOperation(operations, defaultOperation, input.Images, input.Videos, input.Audios) != ""
}

type VisionBudget struct {
	MaxImages int
	MaxCost   int
}

func ResolveVisionBudget(config *generation.ModelCapabilityConfig) (VisionBudget, error) {
	if config == nil || config.Text == nil {
		return VisionBudget{}, kernel.BadAuthRequest("当前模型未声明图片输入能力")
	}
	images, cost := config.Text.VisionMaxBatchImages, config.Text.VisionMaxBatchCost
	if images <= 0 {
		images = 4
	}
	if config.Text.References.MaxImages > 0 {
		images = min(images, config.Text.References.MaxImages)
	}
	if cost <= 0 {
		cost = 16
	}
	return VisionBudget{MaxImages: images, MaxCost: cost}, nil
}
