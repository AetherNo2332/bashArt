package runops

import (
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func TextVisionSupported(config *generation.TextCapabilityConfig) bool {
	if config == nil {
		return false
	}
	if config.VisionSupported != nil {
		return *config.VisionSupported
	}
	return config.References.MaxImages > 0
}

func VisionEnabled(repo *repository.Repository, resolve func(*model.ChannelModel) (*generation.ModelCapabilityConfig, error), channelID, modelKey string) bool {
	_, err := ResolveVisionReferences(repo, resolve, TextVisionSupported, channelID, modelKey)
	return err == nil
}

// ResolveVisionReferences validates the configured text model and returns its
// image reference limits. Capability normalization stays with the caller's
// existing model runtime; the gate itself is owned here.
func ResolveVisionReferences(repo *repository.Repository, resolve func(*model.ChannelModel) (*generation.ModelCapabilityConfig, error), supported func(*generation.TextCapabilityConfig) bool, channelID, channelModelKey string) (generation.TextReferenceConfig, error) {
	if repo == nil || channelID == "" || channelModelKey == "" {
		return generation.TextReferenceConfig{}, kernel.BadAuthRequest("看图需要指定支持图片输入的渠道模型")
	}
	channelModel, err := repo.ChannelModelByKey(channelID, channelModelKey)
	if err != nil || channelModel == nil || analytics.NormalizeCapability(channelModel.Capability) != "text" {
		return generation.TextReferenceConfig{}, kernel.BadAuthRequest("看图渠道模型不可用")
	}
	config, err := resolve(channelModel)
	if err != nil || config == nil || config.Text == nil || !supported(config.Text) {
		return generation.TextReferenceConfig{}, kernel.BadAuthRequest("当前模型未声明图片输入能力")
	}
	return config.Text.References, nil
}
