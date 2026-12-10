package transport

import (
	"errors"
	"strings"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func (s *ConfigResolver) ValidateImageCapability(input *generation.Input) error {
	if s.Ready() != nil || input == nil {
		return generation.ErrExecutionUnavailable
	}
	fallback := generation.DefaultImageCapabilityConfig(input.Config.InterfaceType, input.Config.Model)
	channelID := strings.TrimSpace(input.Config.ChannelID)
	if channelID == "" {
		profile := input.Config.CapabilityConfig
		if profile == nil || profile.Image == nil {
			profile = &generation.ModelCapabilityConfig{Version: 1, Image: fallback}
		}
		normalized, err := s.Normalize("image", input.Config.InterfaceType, input.Config.Model, profile, s.registry())
		if err != nil {
			return err
		}
		input.ImageCapability = normalized.Image
		if err := generation.ApplyImageParameterValues(&input.Config, input.ImageCapability); err != nil {
			return err
		}
		return generation.ValidateImageTask(input.ImageCapability, *input)
	}
	item, err := s.Store.ChannelModelByKey(channelID, generation.ChannelModelKey(input.Config))
	if err != nil {
		return errors.New("当前系统渠道模型未配置或已停用")
	}
	profile, err := s.normalized(item)
	if err != nil {
		return errors.New("当前图片模型能力参数无效")
	}
	if profile != nil && profile.Image != nil {
		input.ImageCapability = profile.Image
	} else {
		input.ImageCapability = fallback
	}
	// 与任务输入边界同一套补齐/失败关闭规则：旧线路没有换算表时先按声明补齐，补不齐再报错。
	if input.ImageCapability.Parameters == nil {
		generation.FillMissingImageSizePresets(input.ImageCapability, input.Config.InterfaceType)
	}
	if presetErr := generation.ImageSizePresetReadyError(input.ImageCapability, input.Config.InterfaceType); presetErr != nil {
		return presetErr
	}
	if err := generation.ApplyImageParameterValues(&input.Config, input.ImageCapability); err != nil {
		return err
	}
	return generation.ValidateImageTask(input.ImageCapability, *input)
}

func (s *ConfigResolver) ValidateVideoCapability(input *generation.Input) error {
	if s.Ready() != nil || input == nil {
		return generation.ErrExecutionUnavailable
	}
	channelID := strings.TrimSpace(input.Config.ChannelID)
	if channelID == "" {
		profile := input.Config.CapabilityConfig
		if profile == nil || profile.Video == nil {
			if input.Config.InterfaceType != string(model.ChannelInterfaceAgnesVideo) {
				return nil
			}
			profile = generation.DefaultModelCapabilityConfigForModel(input.Config.InterfaceType, input.Config.Model)
		}
		normalized, err := s.Normalize("video", input.Config.InterfaceType, input.Config.Model, profile)
		if err != nil || normalized == nil || normalized.Video == nil {
			return errors.New("当前视频模型能力参数无效")
		}
		input.Config.CapabilityConfig = normalized
		input.VideoCapability = normalized.Video
		generation.ApplyAutoDLVideoScreenSpec(input, normalized.Video)
		generation.ApplyFixedVideoResolution(input, normalized.Video)
		return generation.ValidateVideoTask(normalized.Video, *input)
	}
	item, err := s.Store.ChannelModelByKey(channelID, generation.ChannelModelKey(input.Config))
	if err != nil {
		return errors.New("当前系统渠道模型未配置或已停用")
	}
	profile, err := generation.DecodeModelCapabilityConfig(item.CapabilityConfigJSON)
	if err != nil || profile == nil || profile.Video == nil {
		return errors.New("当前视频模型尚未配置能力参数")
	}
	normalized, err := s.Normalize("video", string(item.Protocol), kernel.FirstNonEmpty(item.ProviderModelKey, item.ModelKey), profile)
	if err != nil || normalized == nil || normalized.Video == nil {
		return errors.New("当前视频模型能力参数无效")
	}
	input.VideoCapability = normalized.Video
	generation.ApplyAutoDLVideoScreenSpec(input, normalized.Video)
	generation.ApplyFixedVideoResolution(input, normalized.Video)
	return generation.ValidateVideoTask(normalized.Video, *input)
}
