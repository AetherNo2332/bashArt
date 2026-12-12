// 模型能力规格（CapabilitySpec）的纯投影：把渠道能力配置收敛为路由/准入/报价
// 共用的输入约束与选项约束。这里只做数据投影，不读数据库、不决定路由。

package generation

import (
	"strings"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/protocol"
)

type CapabilityImageSizePreset = ImageSizePreset

type CapabilityImageSize struct {
	Parameter   string                      `json:"parameter,omitempty"`
	AllowCustom bool                        `json:"allowCustom,omitempty"`
	Presets     []CapabilityImageSizePreset `json:"presets,omitempty"`
}

type CapabilitySpec struct {
	ImageParameters []protocol.ImageParameter   `json:"imageParameters"`
	Version         int                         `json:"version"`
	Capability      string                      `json:"capability"`
	Operations      []string                    `json:"operations,omitempty"`
	Inputs          map[string]InputConstraint  `json:"inputs,omitempty"`
	Options         map[string]OptionConstraint `json:"options,omitempty"`
	ImageSize       *CapabilityImageSize        `json:"imageSize,omitempty"`
}

type InputConstraint struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

type OptionConstraint struct {
	Values []any    `json:"values,omitempty"`
	Min    *float64 `json:"min,omitempty"`
	Max    *float64 `json:"max,omitempty"`
	Step   *float64 `json:"step,omitempty"`
}

// videoProcessingFPSBands 与 VideoFPSBand 的返回值保持一致；处理类模型的
// fpsBand 是计费档位，不是用户可选参数。
var videoProcessingFPSBands = []string{"le30", "le60", "le120"}

// CapabilitySpecFromModelCapabilityConfig 将渠道模型的真实供应能力投影为路由能力规格。
// 渠道模型能力参数是唯一事实来源，前台模型供应线路直接引用该规格。
func CapabilitySpecFromModelCapabilityConfig(config *ModelCapabilityConfig, capability string) (CapabilitySpec, error) {
	spec := CapabilitySpec{Version: 1, Capability: capability, Inputs: map[string]InputConstraint{}, Options: map[string]OptionConstraint{}}
	// 音频模型当前没有可编辑的渠道能力 JSON，使用空能力规格表示“无额外路由约束”。
	if capability == "audio" {
		return spec, nil
	}
	if config == nil {
		return spec, missingCapabilityConfigError(capability)
	}
	switch capability {
	case "text":
		return capabilitySpecFromTextConfig(spec, config)
	case "image":
		return capabilitySpecFromImageConfig(spec, config)
	case "video":
		return capabilitySpecFromVideoConfig(spec, config)
	default:
		return spec, kernel.BadAuthRequest("未知模型能力类型")
	}
}

func missingCapabilityConfigError(capability string) error {
	switch capability {
	case "text":
		return kernel.BadAuthRequest("渠道文本模型尚未配置能力参数")
	case "image":
		return kernel.BadAuthRequest("渠道图片模型尚未配置能力参数")
	case "video":
		return kernel.BadAuthRequest("渠道视频模型尚未配置能力参数")
	default:
		return kernel.BadAuthRequest("渠道模型尚未配置能力参数")
	}
}

func capabilitySpecFromTextConfig(spec CapabilitySpec, config *ModelCapabilityConfig) (CapabilitySpec, error) {
	if config.Text == nil {
		return spec, kernel.BadAuthRequest("渠道文本模型尚未配置能力参数")
	}
	addInputConstraint(spec.Inputs, "image", 0, config.Text.References.MaxImages)
	addInputConstraint(spec.Inputs, "video", 0, config.Text.References.MaxVideos)
	return spec, nil
}

func capabilitySpecFromImageConfig(spec CapabilitySpec, config *ModelCapabilityConfig) (CapabilitySpec, error) {
	if config.Image == nil {
		return spec, kernel.BadAuthRequest("渠道图片模型尚未配置能力参数")
	}
	image := config.Image
	addInputConstraint(spec.Inputs, "image", 0, image.References.MaxImages)
	if image.References.MaskSupported {
		addInputConstraint(spec.Inputs, "mask", 0, 1)
	}
	if image.Size.Parameter != "none" {
		spec.Options["size"] = imageSizeOptionConstraint(image.Size)
		spec.ImageSize = capabilityImageSizeFromConfig(image.Size)
		if image.Parameters != nil && !image.Resolution.Supported {
			size := image.Size
			size.Presets = ActiveImageSizePresets(image)
			spec.ImageSize = capabilityImageSizeFromConfig(size)
		}
	}
	if image.Resolution.Supported {
		spec.Options["imageResolution"] = anyValues(image.Resolution.Values)
	}
	if image.Quality.Supported {
		spec.Options["quality"] = anyValues(image.Quality.Values)
	}
	if image.TransparentBackground.Supported {
		spec.Options["transparentBackground"] = boolValues(true)
	} else {
		spec.Options["transparentBackground"] = boolValues(false)
	}
	spec.Options["count"] = numericRange(1, float64(image.MaxOutputs), 1)
	if image.Parameters != nil {
		spec.Options = ImageParameterConstraints(image.Parameters)
		spec.ImageParameters = PublicImageParameters(image.Parameters)
	}
	return spec, nil
}

func capabilitySpecFromVideoConfig(spec CapabilitySpec, config *ModelCapabilityConfig) (CapabilitySpec, error) {
	if config.Video == nil {
		return spec, kernel.BadAuthRequest("渠道视频模型尚未配置能力参数")
	}
	video := config.Video
	spec.Operations = append([]string(nil), video.Operations...)
	addInputConstraint(spec.Inputs, "image", video.References.MinImages, video.References.MaxImages)
	addInputConstraint(spec.Inputs, "video", 0, video.References.MaxVideos)
	addInputConstraint(spec.Inputs, "audio", 0, video.References.MaxAudios)
	if video.Duration.Selection == "enum" {
		values := make([]any, 0, len(video.Duration.Values))
		for _, value := range video.Duration.Values {
			values = append(values, value)
		}
		spec.Options["videoSeconds"] = OptionConstraint{Values: values}
	} else {
		spec.Options["videoSeconds"] = numericRange(float64(video.Duration.Min), float64(video.Duration.Max), float64(video.Duration.Step))
	}
	if len(video.Ratios) > 0 {
		spec.Options["size"] = anyValues(video.Ratios)
	}
	if len(video.Resolutions) > 0 {
		spec.Options["vquality"] = anyValues(video.Resolutions)
	}
	if video.Processing != nil {
		// 处理类模型的 videoSeconds 是服务端测得的源时长，fpsBand 只用于价格档选择。
		spec.Options["videoSeconds"] = numericRange(1, float64(VideoProcessingMaxSourceSeconds(video.Processing)), 1)
		spec.Options["fpsBand"] = anyValues(videoProcessingFPSBands)
	}
	if video.GenerateAudio.Supported {
		spec.Options["videoGenerateAudio"] = boolValues(true)
	} else {
		spec.Options["videoGenerateAudio"] = boolValues(false)
	}
	if video.Watermark.Supported {
		spec.Options["videoWatermark"] = boolValues(true)
	} else {
		spec.Options["videoWatermark"] = boolValues(false)
	}
	return spec, nil
}

// imageSizeOptionConstraint 保留可见的标准尺寸/比例，同时用 * 表示允许自定义。
// * 不能替代标准值，否则管理端只能看到一个没有业务含义的通配符。
func imageSizeOptionConstraint(size ImageSizeConfig) OptionConstraint {
	values := make([]string, 0, len(size.Values)+1)
	seen := make(map[string]struct{}, len(size.Values)+1)
	for _, value := range size.Values {
		value = strings.TrimSpace(value)
		if value == "" || value == "*" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		values = append(values, value)
	}
	if size.AllowCustom {
		if len(values) == 0 {
			for _, value := range LegacyImageSizeValues() {
				seen[value] = struct{}{}
				values = append(values, value)
			}
		}
		values = append(values, "*")
	}
	return anyValues(values)
}

func capabilityImageSizeFromConfig(size ImageSizeConfig) *CapabilityImageSize {
	if size.Parameter == "" || size.Parameter == "none" {
		return nil
	}
	result := &CapabilityImageSize{Parameter: size.Parameter, AllowCustom: size.AllowCustom}
	for _, preset := range size.Presets {
		tier := strings.ToLower(strings.TrimSpace(preset.Tier))
		ratio := strings.TrimSpace(preset.Ratio)
		value := strings.TrimSpace(preset.Size)
		if ratio == "" || value == "" {
			continue
		}
		result.Presets = append(result.Presets, CapabilityImageSizePreset{
			Size: value, Tier: tier, Ratio: ratio, Width: preset.Width, Height: preset.Height,
		})
	}
	return result
}

func addInputConstraint(inputs map[string]InputConstraint, name string, min int, max int) {
	if min <= 0 && max <= 0 {
		return
	}
	inputs[name] = InputConstraint{Min: min, Max: max}
}

func anyValues(values []string) OptionConstraint {
	result := make([]any, 0, len(values))
	for _, value := range values {
		result = append(result, value)
	}
	return OptionConstraint{Values: result}
}

func boolValues(supportsTrue bool) OptionConstraint {
	values := []any{false}
	if supportsTrue {
		values = append(values, true)
	}
	return OptionConstraint{Values: values}
}

func numericRange(minimum float64, maximum float64, step float64) OptionConstraint {
	return OptionConstraint{Min: &minimum, Max: &maximum, Step: &step}
}
