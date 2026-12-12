package generation

import (
	"fmt"
	"strconv"
	"strings"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func ApplyFixedVideoResolution(input *Input, profile *VideoCapabilityConfig) {

	if input == nil || profile == nil || len(profile.Resolutions) != 1 {

		return

	}

	if resolution := VideoResolutionNameRequest(profile, profile.Resolutions[0]); resolution != "" {

		input.Config.VQuality = resolution

	}

}

func ValidateVideoTask(profile *VideoCapabilityConfig, input Input) error {

	if profile == nil {

		return kernel.BadAuthRequest("当前视频模型能力参数无效")

	}

	if err := ValidateModelPromptLength("视频", input.Prompt, profile.References.PromptMaxChars); err != nil {

		return err

	}

	if err := validateVideoReferenceCounts(profile, input); err != nil {
		return err
	}

	if err := validateVideoReferenceMedia(profile, input); err != nil {
		return err
	}

	return validateVideoTaskOptions(profile, input)

}

func validateVideoReferenceCounts(profile *VideoCapabilityConfig, input Input) error {

	if len(input.ReferenceImages) > profile.References.MaxImages || len(input.ReferenceVideos) > profile.References.MaxVideos || len(input.ReferenceAudios) > profile.References.MaxAudios {

		return NewCapabilityArgumentError("referenceNodeIds", "item_count", kernel.BadAuthRequest("参考素材数量超过当前模型限制"))

	}

	if model.IsVolcengineArkVideoProtocol(model.ChannelInterfaceType(input.Config.InterfaceType)) && len(input.ReferenceAudios) > 0 && len(input.ReferenceImages) == 0 && len(input.ReferenceVideos) == 0 {

		return NewCapabilityArgumentError("referenceNodeIds", "invalid_combination", kernel.BadAuthRequest("火山方舟全模态参考不支持纯音频或文本+音频，请同时添加参考图片或参考视频"))

	}

	if len(input.ReferenceImages) < profile.References.MinImages {

		return NewCapabilityArgumentError("referenceNodeIds", "item_count", kernel.BadAuthRequest(fmt.Sprintf("当前视频模型至少需要 %d 张参考图", profile.References.MinImages)))

	}

	return nil

}

func validateVideoReferenceMedia(profile *VideoCapabilityConfig, input Input) error {

	for _, media := range input.ReferenceImages {

		if profile.References.MaxImageBytes > 0 && media.Bytes > profile.References.MaxImageBytes {

			return NewCapabilityArgumentError("referenceNodeIds", "unsupported_value", kernel.BadAuthRequest("参考图片文件超过当前模型大小限制"))

		}

	}

	for _, media := range input.ReferenceVideos {

		if profile.References.MaxVideoBytes > 0 && media.Bytes > profile.References.MaxVideoBytes {

			return NewCapabilityArgumentError("referenceNodeIds", "unsupported_value", kernel.BadAuthRequest("参考视频文件超过当前模型大小限制"))

		}

		if profile.References.MaxVideoDuration > 0 && media.DurationMs > int64(profile.References.MaxVideoDuration)*1000 {

			return NewCapabilityArgumentError("referenceNodeIds", "unsupported_value", kernel.BadAuthRequest("参考视频时长超过当前模型限制"))

		}

	}

	for _, media := range input.ReferenceAudios {

		if profile.References.MaxAudioBytes > 0 && media.Bytes > profile.References.MaxAudioBytes {

			return NewCapabilityArgumentError("referenceNodeIds", "unsupported_value", kernel.BadAuthRequest("参考音频文件超过当前模型大小限制"))

		}

		if profile.References.MaxAudioDuration > 0 && media.DurationMs > int64(profile.References.MaxAudioDuration)*1000 {

			return NewCapabilityArgumentError("referenceNodeIds", "unsupported_value", kernel.BadAuthRequest("参考音频时长超过当前模型限制"))

		}

	}

	return nil

}

func validateVideoTaskOptions(profile *VideoCapabilityConfig, input Input) error {

	seconds, err := strconv.Atoi(strings.TrimSpace(input.Config.VideoSeconds))

	if err != nil {

		return NewCapabilityArgumentError("durationSeconds", "unsupported_value", kernel.BadAuthRequest(fmt.Sprintf("视频时长不在当前模型支持范围内（%s）", VideoDurationAllowedLabel(profile.Duration))))

	}

	if !VideoDurationAllowed(profile.Duration, seconds) {

		return NewCapabilityArgumentError("durationSeconds", "unsupported_value", kernel.BadAuthRequest(fmt.Sprintf("视频时长 %d 秒不在当前模型支持范围内（%s）", seconds, VideoDurationAllowedLabel(profile.Duration))))

	}

	if input.Config.Size != "" && !VideoRatioAllowed(profile.Ratios, input.Config.Size) {

		return NewCapabilityArgumentError("size", "unsupported_value", kernel.BadAuthRequest("画面比例不在当前模型支持范围内"))

	}

	if len(profile.Resolutions) > 0 && !IsAutomaticVideoResolution(input.Config.VQuality) && VideoResolutionNameRequest(profile, input.Config.VQuality) == "" {

		return NewCapabilityArgumentError("quality", "unsupported_value", kernel.BadAuthRequest("输出分辨率不在当前模型支持范围内"))

	}

	operation := MetadataString(input.Metadata, "videoEditOperation")

	if operation == "" {

		if len(input.ReferenceImages) > 0 {

			operation = "image_to_video"

		} else {

			operation = profile.DefaultOperation

		}

	}

	if !ContainsCapabilityString(profile.Operations, operation) {

		return NewCapabilityArgumentError("logicalModelId", "unsupported_value", kernel.BadAuthRequest("当前视频模型不支持该生成模式"))

	}

	return nil

}
