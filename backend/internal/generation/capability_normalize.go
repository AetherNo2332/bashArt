package generation

import (
	"errors"
	"strings"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

// CapabilityNormalization supplies rules whose implementations depend on the
// host's protocol registry or installed workflow package. Values stay typed.
type CapabilityNormalization struct {
	Registry            *protocol.Registry
	NormalizeThinking   func(*TextThinkingConfig, string, int) (*TextThinkingConfig, error)
	NormalizeScreenSpec func(*VideoCapabilityConfig, string) (*VideoCapabilityConfig, error)
}

func NormalizeModelCapabilityConfigWith(capability, protocolID, modelName string, input *ModelCapabilityConfig, host CapabilityNormalization) (*ModelCapabilityConfig, error) {
	var transport *ReferenceMediaTransport
	if input != nil {
		var err error
		transport, err = NormalizeReferenceMediaTransport(input.MediaTransport)
		if err != nil {
			return nil, err
		}
	}
	switch capability {
	case "text":
		return normalizeTextCapability(input, transport, protocolID, host)
	case "image":
		return normalizeImageCapability(input, transport, protocolID, modelName, host.Registry)
	case "video":
		return normalizeVideoCapability(input, transport, protocolID, modelName, host)
	default:
		return nil, nil
	}
}

func normalizeTextCapability(input *ModelCapabilityConfig, transport *ReferenceMediaTransport, protocolID string, host CapabilityNormalization) (*ModelCapabilityConfig, error) {
	if input == nil || input.Text == nil {
		return nil, kernel.BadAuthRequest("请配置文本模型能力参数")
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
	if err := ValidateTextCapabilityConfig(value.Text); err != nil {
		return nil, err
	}
	if host.NormalizeThinking == nil {
		return nil, errors.New("text thinking normalizer is required")
	}
	thinking, err := host.NormalizeThinking(text.Thinking, protocolID, text.MaxOutputTokens)
	if err != nil {
		return nil, err
	}
	value.Text.Thinking = thinking
	return value, nil
}

func normalizeImageCapability(input *ModelCapabilityConfig, transport *ReferenceMediaTransport, protocolID, modelName string, registry *protocol.Registry) (*ModelCapabilityConfig, error) {
	if input == nil || input.Image == nil {
		return nil, kernel.BadAuthRequest("请配置图片模型能力参数")
	}
	if registry != nil {
		if adapter, ok := registry.Resolve(protocolID); ok && adapter.Metadata().ImageParameters != nil {
			if err := ResolveImageCapabilityParameters(input.Image, adapter.Metadata().ImageParameters, modelName); err != nil {
				return nil, err
			}
		} else if input.Image.Parameters != nil {
			return nil, kernel.BadAuthRequest("当前插件未声明图片参数合同，请先更新插件")
		}
	}
	if input.Image.Parameters != nil {
		if err := ProjectImageParameters(input.Image); err != nil {
			return nil, err
		}
	} else {
		NormalizeLegacyImageResolutionConfig(protocolID, input.Image)
		input.Image.ResolutionUsesQuality = strings.TrimSpace(protocolID) == string(model.ChannelInterfaceGeminiImage)
		FillMissingImageSizePresets(input.Image, protocolID)
	}
	value := &ModelCapabilityConfig{Version: 1, MediaTransport: transport, Image: input.Image}
	if err := ValidateImageCapabilityConfig(value.Image); err != nil {
		return nil, err
	}
	defaultTier := value.Image.Quality.Default
	if value.Image.Resolution.Supported {
		defaultTier = value.Image.Resolution.Default
	}
	if err := ValidateImagePresetSelection(value.Image, defaultTier, value.Image.Size.Default); err != nil {
		return nil, kernel.BadAuthRequest("默认图片分辨率与宽高比不在已配置的组合中")
	}
	return value, nil
}

func normalizeVideoCapability(input *ModelCapabilityConfig, transport *ReferenceMediaTransport, protocolID, modelName string, host CapabilityNormalization) (*ModelCapabilityConfig, error) {
	if input == nil || input.Video == nil {
		return nil, kernel.BadAuthRequest("请配置视频模型能力参数")
	}
	video := ApplyModelSpecificVideoCapability(input.Video, protocolID, modelName)
	if strings.TrimSpace(protocolID) == "autodl-comfyui" {
		if host.NormalizeScreenSpec == nil {
			return nil, errors.New("video screen-spec normalizer is required")
		}
		var err error
		video, err = host.NormalizeScreenSpec(video, modelName)
		if err != nil {
			return nil, err
		}
	}
	value := &ModelCapabilityConfig{Version: 1, MediaTransport: transport, Video: video}
	if err := ValidateVideoCapabilityConfig(value.Video); err != nil {
		return nil, err
	}
	return value, nil
}
