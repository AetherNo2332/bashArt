package generation

import (
	"strings"

	"yingce/backend/internal/kernel"
)

// ValidateVideoCapabilityConfig 校验视频模型能力声明。
func ValidateVideoCapabilityConfig(value *VideoCapabilityConfig) error {
	if err := validateVideoReferenceLimits(value); err != nil {
		return err
	}
	if err := validateVideoDefaults(value); err != nil {
		return err
	}
	return ValidateVideoProcessingConfig(value.Processing)
}

func validateVideoReferenceLimits(value *VideoCapabilityConfig) error {
	if value.References.PromptMaxChars < 1 || value.References.PromptMaxChars > 1000000 {
		return kernel.BadAuthRequest("提示词最大字符数必须在 1-1000000 之间")
	}
	for name, number := range map[string]int{"最少图片引用数": value.References.MinImages, "最大图片引用数": value.References.MaxImages, "最大视频引用数": value.References.MaxVideos, "最大音频引用数": value.References.MaxAudios} {
		if number < 0 || number > 100 {
			return kernel.BadAuthRequest(name + "必须在 0-100 之间")
		}
	}
	if value.References.MinImages > value.References.MaxImages {
		return kernel.BadAuthRequest("最少图片引用数不能超过最大图片引用数")
	}
	if value.References.MaxImageBytes < 0 || value.References.MaxVideoBytes < 0 || value.References.MaxAudioBytes < 0 || value.References.MaxVideoDuration < 0 || value.References.MaxAudioDuration < 0 {
		return kernel.BadAuthRequest("引用素材限制不能小于 0")
	}
	return nil
}

func validateVideoDefaults(value *VideoCapabilityConfig) error {
	if err := ValidateVideoDuration(value.Duration); err != nil {
		return err
	}
	if len(value.Ratios) == 0 {
		if strings.TrimSpace(value.DefaultRatio) != "" {
			return kernel.BadAuthRequest("未配置画面比例时不能设置默认比例")
		}
	} else if strings.TrimSpace(value.DefaultRatio) == "" || !ContainsCapabilityString(value.Ratios, value.DefaultRatio) {
		return kernel.BadAuthRequest("默认画面比例必须属于支持值")
	}
	if len(value.Resolutions) == 0 {
		if strings.TrimSpace(value.DefaultResolution) != "" {
			return kernel.BadAuthRequest("未配置输出分辨率时不能设置默认分辨率")
		}
	} else if strings.TrimSpace(value.DefaultResolution) == "" || !ContainsCapabilityString(value.Resolutions, value.DefaultResolution) {
		return kernel.BadAuthRequest("默认输出分辨率必须属于支持值")
	}
	if len(value.Operations) == 0 || strings.TrimSpace(value.DefaultOperation) == "" || !ContainsCapabilityString(value.Operations, value.DefaultOperation) {
		return kernel.BadAuthRequest("请至少配置一个生成模式，并选择默认模式")
	}
	return nil
}
