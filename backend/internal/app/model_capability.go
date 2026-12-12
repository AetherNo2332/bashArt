package app

import (
	"errors"
	"fmt"
	"strings"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	protocolcontract "yingce/backend/internal/protocol"
)

// 模型能力契约结构体归属 internal/generation；此处保留类型别名兼容管理校验与现有调用点。
type (
	ModelCapabilityConfig = generation.ModelCapabilityConfig
	TextCapabilityConfig  = generation.TextCapabilityConfig
	TextReferenceConfig   = generation.TextReferenceConfig
	ImageCapabilityConfig = generation.ImageCapabilityConfig
	ImageReferenceConfig  = generation.ImageReferenceConfig
	ImageSizeConfig       = generation.ImageSizeConfig
	ImageSizePreset       = generation.ImageSizePreset
	ImageQualityConfig    = generation.ImageQualityConfig
	ImageResolutionConfig = generation.ImageResolutionConfig
	ParameterSupport      = generation.ParameterSupport
	VideoCapabilityConfig = generation.VideoCapabilityConfig
	VideoProcessingConfig = generation.VideoProcessingConfig
	VideoScreenSpecConfig = generation.VideoScreenSpecConfig
	VideoReferenceConfig  = generation.VideoReferenceConfig
	VideoDurationConfig   = generation.VideoDurationConfig
	VideoBooleanConfig    = generation.VideoBooleanConfig
)

const (
	VideoProcessingFPSKeepSource           = generation.VideoProcessingFPSKeepSource
	VideoProcessingFPSUserSelect           = generation.VideoProcessingFPSUserSelect
	DefaultVideoProcessingMaxSourceSeconds = generation.DefaultVideoProcessingMaxSourceSeconds
	VideoProcessingOperationEnhance        = generation.VideoProcessingOperationEnhance
	VolcengineMediaKitEnhanceVideoProtocol = generation.VolcengineMediaKitEnhanceVideoProtocol
	DefaultVideoPromptMaxChars             = generation.DefaultVideoPromptMaxChars
)

func DecodeModelCapabilityConfig(raw string) (*ModelCapabilityConfig, error) {
	return generation.DecodeModelCapabilityConfig(raw)
}

// normalizedChannelModelCapability 从持久化记录恢复渠道模型的权威能力合同。
// 目录读取可以选择隔离损坏记录；任务创建等写路径必须把错误向上返回并失败关闭。
func normalizedChannelModelCapability(channelModel *model.ChannelModel, registries ...*protocolcontract.Registry) (*ModelCapabilityConfig, error) {
	if channelModel == nil {
		return nil, errors.New("渠道模型为空")
	}
	capability := normalizeCapability(channelModel.Capability)
	if capability == "audio" {
		return nil, nil
	}
	if capability != "text" && capability != "image" && capability != "video" {
		return nil, fmt.Errorf("不支持的渠道模型能力：%s", channelModel.Capability)
	}
	config, err := DecodeModelCapabilityConfig(channelModel.CapabilityConfigJSON)
	if err != nil {
		return nil, fmt.Errorf("解析渠道模型能力配置失败：%w", err)
	}
	normalized, err := NormalizeModelCapabilityConfigForModel(capability, string(channelModel.Protocol), firstNonEmpty(channelModel.ProviderModelKey, channelModel.ModelKey), config, registries...)
	if err != nil {
		return nil, err
	}
	return normalized, nil
}

func NormalizeModelCapabilityConfig(capability string, protocol string, input *ModelCapabilityConfig) (*ModelCapabilityConfig, error) {
	return NormalizeModelCapabilityConfigForModel(capability, protocol, "", input)
}

func NormalizeModelCapabilityConfigForModel(capability string, protocol string, modelName string, input *ModelCapabilityConfig, registries ...*protocolcontract.Registry) (*ModelCapabilityConfig, error) {
	var transport *ReferenceMediaTransport
	if input != nil {
		var err error
		transport, err = normalizeReferenceMediaTransport(input.MediaTransport)
		if err != nil {
			return nil, err
		}
	}
	if capability != "text" && capability != "image" && capability != "video" {
		return nil, nil
	}
	if capability == "text" {
		return normalizeTextModelCapability(input, transport, protocol, registries)
	}
	if capability == "image" {
		if input == nil || input.Image == nil {
			return nil, BadAuthRequest("请配置图片模型能力参数")
		}
		if len(registries) > 0 && registries[0] != nil {
			if adapter, ok := registries[0].Resolve(protocol); ok && adapter.Metadata().ImageParameters != nil {
				if err := resolveImageCapabilityParameters(input.Image, adapter.Metadata().ImageParameters, modelName); err != nil {
					return nil, err
				}
			} else if input.Image.Parameters != nil {
				return nil, BadAuthRequest("当前插件未声明图片参数合同，请先更新插件")
			}
		}
		if input.Image.Parameters != nil {
			if err := projectImageParameters(input.Image); err != nil {
				return nil, err
			}
		} else {
			normalizeLegacyImageResolutionConfig(protocol, input.Image)
			input.Image.ResolutionUsesQuality = strings.TrimSpace(protocol) == string(model.ChannelInterfaceGeminiImage)
		}
		// 旧配置缺换算表时按声明的档位与比例补齐后再校验，保存即把旧线路归一化成当前形态。
		if input.Image.Parameters == nil {
			fillMissingImageSizePresets(input.Image, protocol)
		}
		value := &ModelCapabilityConfig{Version: 1, MediaTransport: transport, Image: input.Image}
		if err := validateImageCapabilityConfig(value.Image); err != nil {
			return nil, err
		}
		return value, nil
	}
	if input == nil || input.Video == nil {
		return nil, BadAuthRequest("请配置视频模型能力参数")
	}
	video := generation.ApplyModelSpecificVideoCapability(input.Video, protocol, modelName)
	if strings.TrimSpace(protocol) == "autodl-comfyui" {
		var err error
		video, err = normalizeAutoDLVideoScreenSpec(video, modelName)
		if err != nil {
			return nil, err
		}
	}
	value := &ModelCapabilityConfig{Version: 1, MediaTransport: transport, Video: video}
	if err := validateVideoCapabilityConfig(value.Video); err != nil {
		return nil, err
	}
	return value, nil
}

// normalizeLegacyImageResolutionConfig 保留 app 内旧调用点；规则归 internal/generation。
func normalizeLegacyImageResolutionConfig(protocol string, image *ImageCapabilityConfig) {
	generation.NormalizeLegacyImageResolutionConfig(protocol, image)
}

// legacyImageResolutionProtocol 保留 app 内旧调用点；规则归 internal/generation。
func legacyImageResolutionProtocol(protocol string) bool {
	return generation.LegacyImageResolutionProtocol(protocol)
}

// legacyImageSizeValues 保留 app 内旧调用点；基础预设归 internal/generation。
func legacyImageSizeValues() []string {
	return generation.LegacyImageSizeValues()
}

// normalizeLegacyImageResolutionRequest adapts only old request fields for the same
// proven protocols. Other plugins retain their own quality semantics.
func normalizeLegacyImageResolutionRequest(protocol string, capability *ModelCapabilityConfig, config map[string]any) string {
	if capability == nil || capability.Image == nil || !capability.Image.Resolution.Supported || capability.Image.Quality.Supported {
		return ""
	}
	imageResolutionProtocol := strings.TrimSpace(protocol) == string(model.ChannelInterfaceGrokImage) || strings.TrimSpace(protocol) == "agnes-image" || strings.Contains(strings.TrimSpace(protocol), "seedream")
	if !imageResolutionProtocol {
		return ""
	}
	legacy := strings.TrimSpace(metadataString(config, "quality"))
	if !containsCapabilityString(capability.Image.Resolution.Values, legacy) {
		return ""
	}
	if strings.TrimSpace(metadataString(config, "imageResolution")) != "" {
		delete(config, "quality")
		return ""
	}
	config["imageResolution"] = legacy
	delete(config, "quality")
	return legacy
}

// CapabilitySpecFromModelCapabilityConfig 保留 app 内调用面；投影规则归 internal/generation。
func CapabilitySpecFromModelCapabilityConfig(config *ModelCapabilityConfig, capability string) (CapabilitySpec, error) {
	return generation.CapabilitySpecFromModelCapabilityConfig(config, capability)
}

func normalizeTextModelCapability(input *ModelCapabilityConfig, transport *ReferenceMediaTransport, protocol string, registries []*protocolcontract.Registry) (*ModelCapabilityConfig, error) {
	if input == nil || input.Text == nil {
		return nil, BadAuthRequest("请配置文本模型能力参数")
	}
	text := *input.Text
	if text.Streaming == nil {
		streaming := true
		text.Streaming = &streaming
	}
	if text.ContextWindowTokens == 0 {
		text.ContextWindowTokens = 128000
	}
	if text.MaxOutputTokens == 0 {
		text.MaxOutputTokens = 16384
	}
	value := &ModelCapabilityConfig{Version: 1, MediaTransport: transport, Text: &text}
	if err := validateTextCapabilityConfig(value.Text); err != nil {
		return nil, err
	}
	var registry *protocolcontract.Registry
	if len(registries) > 0 {
		registry = registries[0]
	}
	thinking, err := normalizeTextThinkingConfig(text.Thinking, thinkingWireForProtocol(protocol, registry), text.MaxOutputTokens)
	if err != nil {
		return nil, err
	}
	value.Text.Thinking = thinking
	return value, nil
}
