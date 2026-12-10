package generation

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func ValidateImageCapabilityWithPresets(value *ImageCapabilityConfig) error {

	if err := ValidateImageCapabilityConfig(value); err != nil {

		return err

	}

	defaultTier := value.Quality.Default

	if value.Resolution.Supported {

		defaultTier = value.Resolution.Default

	}

	if err := ValidateImagePresetSelection(value, defaultTier, value.Size.Default); err != nil {

		return kernel.BadAuthRequest("默认图片分辨率与宽高比不在已配置的组合中")

	}

	return nil

}

func ApplyModelSpecificImageCapability(profile *ImageCapabilityConfig, _ string, _ string, _ string) *ImageCapabilityConfig {

	return profile

}

func ValidateImageTask(profile *ImageCapabilityConfig, input Input) error {

	if profile == nil {

		return nil

	}

	if profile.Parameters != nil {

		if _, err := ResolveImageParameterValues(profile.Parameters, input.Config.ImageParameters); err != nil {

			return err

		}

	}

	if err := validateImageTaskPrompt(input); err != nil {
		return err
	}

	if err := validateImageTaskReferences(profile, input); err != nil {
		return err
	}

	if err := validateImageTaskSize(profile, input); err != nil {
		return err
	}

	if err := validateImageTaskQuality(profile, input); err != nil {
		return err
	}

	count, err := strconv.Atoi(strings.TrimSpace(input.Config.Count))

	if err == nil && count > profile.MaxOutputs {

		return NewCapabilityArgumentError("count", "unsupported_value", kernel.BadAuthRequest(fmt.Sprintf("当前图片模型单次最多生成 %d 张", profile.MaxOutputs)))

	}

	return nil

}

func validateImageTaskPrompt(input Input) error {
	modelName := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(input.Config.Model)), "models/")

	if input.Config.InterfaceType == string(model.ChannelInterfaceGrokImage) && modelName == "grok-imagine-image-quality" {

		const maxPromptBytes = 8000

		promptBytes := len(taskPrompt(input.Config, input.Prompt))

		if promptBytes > maxPromptBytes {

			return kernel.BadAuthRequest(fmt.Sprintf("Grok 图片完整提示词为 %d UTF-8 字节，超过上游 %d 字节限制。系统不会自动删改；请精简当前输入、连线文本、角色卡、画风或模板内容后重试", promptBytes, maxPromptBytes))

		}

	}

	return nil

}

func validateImageTaskReferences(profile *ImageCapabilityConfig, input Input) error {
	if len(input.ReferenceImages) > profile.References.MaxImages {

		return NewCapabilityArgumentError("referenceNodeIds", "item_count", kernel.BadAuthRequest(fmt.Sprintf("当前图片模型最多支持 %d 张参考图", profile.References.MaxImages)))

	}

	for _, media := range input.ReferenceImages {

		if profile.References.MaxImageBytes > 0 && media.Bytes > profile.References.MaxImageBytes {

			return NewCapabilityArgumentError("referenceNodeIds", "unsupported_value", kernel.BadAuthRequest("参考图片文件超过当前模型大小限制"))

		}

	}

	if input.Mask != nil && !profile.References.MaskSupported {

		return NewCapabilityArgumentError("logicalModelId", "unsupported_value", kernel.BadAuthRequest("当前图片模型不支持蒙版编辑"))

	}

	return nil

}

func validateImageTaskSize(profile *ImageCapabilityConfig, input Input) error {

	modelName := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(input.Config.Model)), "models/")

	quality := strings.TrimSpace(input.Config.Quality)

	resolution := strings.TrimSpace(input.Config.ImageResolution)

	if profile.Resolution.Supported && resolution != "" && !strings.EqualFold(resolution, "auto") && !strings.EqualFold(resolution, "any") && !ContainsCapabilityString(profile.Resolution.Values, resolution) {

		return NewCapabilityArgumentError("imageResolution", "unsupported_value", kernel.BadAuthRequest("图片分辨率不在当前模型支持范围内"))

	}

	selectionTier := quality

	if profile.Resolution.Supported {

		selectionTier = resolution

	}

	// 比例型线路会在任务输入边界把画布比例换算成 preset 像素值（OpenAI Images 只收

	// WIDTHxHEIGHT）。换算结果必须继续通过同一套尺寸与分辨率校验。

	resolvedRatio := ImageSizeRatioForDeclaredPreset(profile, input.Config.Size, QualityForImageValidation(selectionTier, profile.Resolution.Default))

	if profile.Size.Parameter != "none" && !profile.Size.AllowCustom && strings.TrimSpace(input.Config.Size) != "" &&

		!ContainsCapabilityString(profile.Size.Values, input.Config.Size) && resolvedRatio == "" {

		return NewCapabilityArgumentError("size", "unsupported_value", kernel.BadAuthRequest("图片尺寸不在当前模型支持范围内"))

	}

	if profile.Parameters == nil && profile.Size.Parameter == "size" && profile.Size.AllowCustom && strings.HasPrefix(modelName, "gpt-image-2") && !ContainsCapabilityString(profile.Size.Values, input.Config.Size) {

		if err := ValidateGPTImage2CustomSize(input.Config.Size); err != nil {

			return NewCapabilityArgumentError("size", "unsupported_value", err)

		}

	}

	return nil

}

func validateImageTaskQuality(profile *ImageCapabilityConfig, input Input) error {

	quality := strings.TrimSpace(input.Config.Quality)
	selectionTier := quality
	if profile.Resolution.Supported {
		selectionTier = strings.TrimSpace(input.Config.ImageResolution)
	}

	resolvedRatio := ImageSizeRatioForDeclaredPreset(profile, input.Config.Size, QualityForImageValidation(selectionTier, profile.Resolution.Default))

	if profile.Quality.Supported && len(profile.Quality.Values) > 0 && quality != "" && !strings.EqualFold(quality, "auto") && !strings.EqualFold(quality, "any") && !ContainsCapabilityString(profile.Quality.Values, quality) {

		return NewCapabilityArgumentError("quality", "unsupported_value", kernel.BadAuthRequest("图片质量不在当前模型支持范围内"))

	}

	if err := ValidateImagePresetSelection(profile, QualityForImageValidation(selectionTier, kernel.FirstNonEmpty(profile.Resolution.Default, profile.Quality.Default)), kernel.FirstNonEmpty(resolvedRatio, input.Config.Size, profile.Size.Default)); err != nil {

		return err

	}

	return nil

}

// ValidateImageTaskWithResolvedSize shares admission and canonical input writeback.
var ValidateImageTaskWithResolvedSize = validateImageTaskWithResolvedSize

func validateImageTaskWithResolvedSize(input map[string]any, taskInput *Input, profile *ImageCapabilityConfig) error {

	if profile.Parameters != nil {

		if err := ApplyImageParameterValues(&taskInput.Config, profile); err != nil {

			return err

		}

		if config, ok := input["config"].(map[string]any); ok {

			config["imageParameters"] = taskInput.Config.ImageParameters

			config["size"], config["quality"], config["imageResolution"] = taskInput.Config.Size, taskInput.Config.Quality, taskInput.Config.ImageResolution

			config["count"], config["transparentBackground"] = taskInput.Config.Count, taskInput.Config.TransparentBackground

		}

		return ValidateImageTask(profile, *taskInput)

	}

	if ImageSizeResolutionAfterValidation(profile, taskInput.Config.InterfaceType) {

		if err := ValidateImageTask(profile, *taskInput); err != nil {

			return err

		}

		applyImageSizeResolution(input, taskInput, profile)

		return nil

	}

	applyImageSizeResolution(input, taskInput, profile)

	return ValidateImageTask(profile, *taskInput)

}

func QualityForImageValidation(quality string, fallback string) string {

	if strings.EqualFold(quality, "auto") || strings.EqualFold(quality, "any") {

		return fallback

	}

	return kernel.FirstNonEmpty(quality, fallback)

}

func ImageSizeValueForDeclaredPreset(profile *ImageCapabilityConfig, size string, quality string) string {

	if profile == nil {

		return ""

	}

	preset, ok := DeclaredImageSizePreset(profile.Size.Presets, size, quality, ImagePresetDefaultTier(profile))

	if !ok {

		return ""

	}

	if profile.Size.Parameter == "size" {

		return strings.TrimSpace(preset.Size)

	}

	return strings.TrimSpace(preset.Ratio)

}

func ImageSizePresetReadyError(profile *ImageCapabilityConfig, protocol string) error {

	if !ImageSizePresetMissing(profile, protocol) {

		return nil

	}

	return kernel.BadAuthRequest("当前线路缺少像素尺寸换算表，无法把所选比例与档位换算成上游要求的像素尺寸；请在管理端为该线路的每个档位配置像素预设")

}

func ValidateImageSizePresetRequirement(capability string, protocol string, profile *ModelCapabilityConfig) error {

	if NormalizeCapability(capability) != "image" || profile == nil {

		return nil

	}

	if image := profile.Image; image != nil && image.Parameters != nil && ImageSizePixelOutbound(image, protocol) {

		if !image.Resolution.Supported && len(image.Size.Presets) > 0 {

			if _, ok := SingleImageSizeTier(image); !ok || len(ActiveImageSizePresets(image)) == 0 {

				return kernel.BadAuthRequest("关闭分辨率前请设置默认尺寸档位")

			}

		}

		hasRatios := false

		for _, ratio := range image.Size.Values {

			if !strings.Contains(ratio, ":") {

				continue

			}

			hasRatios = true

			if _, ok := DeclaredImageSizePreset(image.Size.Presets, ratio, "", ""); !ok {

				return kernel.BadAuthRequest(fmt.Sprintf("请配置比例 %s 对应的像素尺寸", ratio))

			}

		}

		// Each tier owns its available ratios; the cartesian product is not required.

		if hasRatios && image.Resolution.Supported {

			for _, tier := range image.Resolution.Values {

				found := false

				for _, preset := range image.Size.Presets {

					if preset.Tier == tier {

						found = true

						break

					}

				}

				if !found {

					return kernel.BadAuthRequest(fmt.Sprintf("请为分辨率 %s 至少配置一个比例", tier))

				}

			}

		}

	}

	if !ImageSizePresetMissing(profile.Image, protocol) {

		return nil

	}

	return kernel.BadAuthRequest("该线路按像素尺寸出网但未配置像素预设：请为每个分辨率档位填写对应的像素尺寸，否则实际出图尺寸会与所选档位不一致")

}

func ImageSizeResolutionEnabled(profile *ImageCapabilityConfig, interfaceType string) bool {

	return ImageSizePixelOutbound(profile, interfaceType) && len(profile.Size.Presets) > 0

}

func ImageSizeResolutionAfterValidation(profile *ImageCapabilityConfig, interfaceType string) bool {

	return profile != nil && profile.Size.Parameter != "size" && ImageSizeResolutionEnabled(profile, interfaceType)

}

func applyImageSizeResolution(input map[string]any, taskInput *Input, profile *ImageCapabilityConfig) {

	tier := taskInput.Config.Quality

	if profile.Resolution.Supported {

		tier = taskInput.Config.ImageResolution

	}

	resolved := ResolveImageTaskSize(profile, taskInput.Config.InterfaceType, taskInput.Config.Size, tier)

	if resolved == taskInput.Config.Size {

		return

	}

	taskInput.Config.Size = resolved

	if config, ok := input["config"].(map[string]any); ok {

		config["size"] = resolved

	}

}

func ValidateGPTImage2CustomSize(value string) error {

	value = strings.ToLower(strings.TrimSpace(strings.ReplaceAll(value, "×", "x")))

	if value == "" || value == "auto" {

		return nil

	}

	parts := strings.Split(value, "x")

	if len(parts) != 2 {

		return errors.New("自定义图片尺寸请使用宽x高，例如 3840x1920")

	}

	width, widthErr := strconv.Atoi(parts[0])

	height, heightErr := strconv.Atoi(parts[1])

	if widthErr != nil || heightErr != nil || width <= 0 || height <= 0 {

		return errors.New("图片尺寸必须是正整数")

	}

	if width%16 != 0 || height%16 != 0 {

		return errors.New("图片尺寸宽高必须是 16 的倍数")

	}

	if max(width, height) > 3840 {

		return errors.New("图片尺寸最长边不能超过 3840px")

	}

	if max(width, height) > min(width, height)*3 {

		return errors.New("图片宽高比不能超过 3:1")

	}

	pixels := int64(width) * int64(height)

	if pixels < 655360 || pixels > 8294400 {

		return errors.New("图片总像素需在 655360 到 8294400 之间")

	}

	return nil

}
