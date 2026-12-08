package generation

import (
	"fmt"
	"strconv"
	"strings"

	"yingce/backend/internal/kernel"
)

// ValidateImageCapabilityConfig 校验图片模型能力声明，并就地归一化旧字段。
func ValidateImageCapabilityConfig(value *ImageCapabilityConfig) error {
	if err := normalizeImageResponseFormat(value); err != nil {
		return err
	}
	if err := validateImageReferenceLimits(value); err != nil {
		return err
	}
	if err := validateImageSizeParameter(value); err != nil {
		return err
	}
	if err := validateImageSizePresets(value); err != nil {
		return err
	}
	return validateImageQualityResolution(value)
}

func normalizeImageResponseFormat(value *ImageCapabilityConfig) error {
	if value.ResponseFormat.Supported {
		switch strings.ToLower(strings.TrimSpace(value.ResponseFormat.Default)) {
		case "", "auto":
			value.ResponseFormat.Default = "auto"
		case "b64_json", "url":
			value.ResponseFormat.Default = strings.ToLower(strings.TrimSpace(value.ResponseFormat.Default))
		default:
			return kernel.BadAuthRequest("图片响应格式默认值仅支持 auto、b64_json 或 url")
		}
	} else {
		value.ResponseFormat.Default = "auto"
	}
	return nil
}

func validateImageReferenceLimits(value *ImageCapabilityConfig) error {
	if value.References.PromptMaxChars < 1 || value.References.PromptMaxChars > 1000000 {
		return kernel.BadAuthRequest("提示词最大字符数必须在 1-1000000 之间")
	}
	if value.References.MaxImages < 0 || value.References.MaxImages > 100 || value.References.MaxImageBytes < 0 {
		return kernel.BadAuthRequest("图片引用限制无效")
	}
	if value.MaxOutputs < 1 || value.MaxOutputs > 100 {
		return kernel.BadAuthRequest("单次图片数量必须在 1-100 之间")
	}
	return nil
}

func validateImageSizeParameter(value *ImageCapabilityConfig) error {
	switch value.Size.Parameter {
	case "none":
		value.Size.Values = []string{}
		value.Size.Presets = nil
		value.Size.Default = "auto"
		value.Size.AllowCustom = false
	case "size", "aspect_ratio":
		if value.Parameters == nil && strings.TrimSpace(value.Size.Default) == "" {
			return kernel.BadAuthRequest("请配置默认图片尺寸或比例")
		}
		if !value.Size.AllowCustom && !ContainsCapabilityString(value.Size.Values, value.Size.Default) {
			return kernel.BadAuthRequest("默认图片尺寸必须属于支持值")
		}
	default:
		return kernel.BadAuthRequest("尺寸参数仅支持不发送、size 或 aspect_ratio")
	}
	return nil
}

func validateImageSizePresets(value *ImageCapabilityConfig) error {
	seenPresets := make(map[string]bool)
	for _, preset := range value.Size.Presets {
		if err := validateImagePresetTier(value, preset); err != nil {
			return err
		}
		w, h, err := imagePresetRatio(preset, value.Parameters == nil)
		if err != nil {
			return err
		}
		if err := validateImagePresetPixels(preset, value.Parameters == nil); err != nil {
			return err
		}
		if imagePresetRatioDrift(preset, w, h) {
			return kernel.BadAuthRequest("图片预设像素尺寸与宽高比不一致")
		}
		key := imagePresetKey(preset, w, h)
		if seenPresets[key] {
			return kernel.BadAuthRequest("图片尺寸预设重复")
		}
		seenPresets[key] = true
		requestValue := preset.Size
		if value.Size.Parameter == "aspect_ratio" {
			requestValue = preset.Ratio
		}
		if !ContainsCapabilityString(value.Size.Values, requestValue) {
			// 允许自定义尺寸的协议（如声明式 Seedream）可自动补齐缺失的预设像素，
			// 否则预设与支持值顺序不一致会误报 400。
			if value.Size.AllowCustom {
				value.Size.Values = append(value.Size.Values, requestValue)
			} else {
				return kernel.BadAuthRequest("图片预设必须包含在尺寸支持值中")
			}
		}
	}
	return nil
}

func validateImagePresetTier(value *ImageCapabilityConfig, preset ImageSizePreset) error {
	if value.Parameters == nil && preset.Tier != "1k" && preset.Tier != "1.5k" && preset.Tier != "2k" && preset.Tier != "4k" {
		return kernel.BadAuthRequest("图片分辨率档位仅支持 1K、1.5K、2K、4K")
	}
	if value.Parameters != nil && value.Resolution.Supported && !ContainsCapabilityString(value.Resolution.Values, preset.Tier) {
		return kernel.BadAuthRequest("像素映射使用了未启用的分辨率")
	}
	return nil
}

func imagePresetRatio(preset ImageSizePreset, legacy bool) (int, int, error) {
	parts := strings.Split(preset.Ratio, ":")
	if len(parts) != 2 {
		return 0, 0, kernel.BadAuthRequest("图片预设比例格式无效")
	}
	w, ew := strconv.Atoi(parts[0])
	h, eh := strconv.Atoi(parts[1])
	if ew != nil || eh != nil || w <= 0 || h <= 0 || w > 100000 || h > 100000 {
		return 0, 0, kernel.BadAuthRequest("图片预设比例无效")
	}
	if legacy && max(w, h) > min(w, h)*3 {
		return 0, 0, kernel.BadAuthRequest("图片预设比例无效")
	}
	return w, h, nil
}

func validateImagePresetPixels(preset ImageSizePreset, legacy bool) error {
	if preset.Width <= 0 || preset.Height <= 0 || max(preset.Width, preset.Height) > 100000 || preset.Size != fmt.Sprintf("%dx%d", preset.Width, preset.Height) {
		return kernel.BadAuthRequest("图片预设像素尺寸无效")
	}
	if !legacy {
		return nil
	}
	longSide, shortSide := max(preset.Width, preset.Height), min(preset.Width, preset.Height)
	if longSide > 3840 || longSide > shortSide*3 || preset.Width*preset.Height < 655360 || preset.Width*preset.Height > 8294400 {
		return kernel.BadAuthRequest("图片预设像素尺寸无效")
	}
	return nil
}

// imagePresetRatioDrift 容许像素取整误差，但不能将横屏尺寸标记成竖屏或其他比例。
func imagePresetRatioDrift(preset ImageSizePreset, w, h int) bool {
	difference := preset.Width*h - preset.Height*w
	if difference < 0 {
		difference = -difference
	}
	return difference*1000 > preset.Height*w*25
}

func imagePresetKey(preset ImageSizePreset, w, h int) string {
	a, b := w, h
	for b != 0 {
		a, b = b, a%b
	}
	return fmt.Sprintf("%s:%d:%d", preset.Tier, w/a, h/a)
}

func validateImageQualityResolution(value *ImageCapabilityConfig) error {
	if value.Quality.Supported {
		if value.Parameters == nil && (len(value.Quality.Values) == 0 || strings.TrimSpace(value.Quality.Default) == "" || !ContainsCapabilityString(value.Quality.Values, value.Quality.Default)) {
			return kernel.BadAuthRequest("请配置图片质量支持值和默认值")
		}
	} else {
		value.Quality.Values = []string{}
		value.Quality.Default = "auto"
	}
	if value.Resolution.Supported {
		if value.Parameters == nil && (len(value.Resolution.Values) == 0 || strings.TrimSpace(value.Resolution.Default) == "" || !ContainsCapabilityString(value.Resolution.Values, value.Resolution.Default)) {
			return kernel.BadAuthRequest("请配置图片分辨率支持值和默认值")
		}
	} else {
		value.Resolution.Values = []string{}
		value.Resolution.Default = "auto"
	}
	if !value.TransparentBackground.Supported {
		value.TransparentBackground.Default = false
	}
	return nil
}
