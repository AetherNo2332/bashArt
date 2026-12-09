package generation

import (
	"strings"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func ImageSizeRatioForDeclaredPreset(profile *ImageCapabilityConfig, size string, quality string) string {
	if profile == nil {
		return ""
	}
	value := strings.TrimSpace(size)
	if value == "" || !strings.ContainsAny(value, "xX") {
		return ""
	}
	if preset, ok := DeclaredImageSizePreset(profile.Size.Presets, value, ImagePresetSelectionTier(profile, quality), ImagePresetDefaultTier(profile)); ok {
		return strings.TrimSpace(preset.Ratio)
	}
	return ""
}

func ImageResolutionTier(quality string) string {
	switch strings.ToLower(strings.TrimSpace(quality)) {
	case "1k", "low":
		return "1k"
	case "1.5k":
		return "1.5k"
	case "2k", "medium":
		return "2k"
	case "4k", "high":
		return "4k"
	default:
		return ""
	}
}

func DeclaredImageResolutionTier(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1k", "1.5k", "2k", "4k":
		return strings.ToLower(strings.TrimSpace(value))
	default:
		return ""
	}
}

func ImagePresetSelectionTier(profile *ImageCapabilityConfig, value string) string {
	if profile.Parameters != nil {
		if profile.Resolution.Supported && ContainsCapabilityString(profile.Resolution.Values, value) {
			return value
		}
		if !profile.Resolution.Supported {
			if tier, ok := SingleImageSizeTier(profile); ok {
				return tier
			}
		}
		return ""
	}
	if tier := DeclaredImageResolutionTier(value); tier != "" {
		return tier
	}
	if profile.Resolution.Supported || (profile.Quality.Supported && profile.ResolutionUsesQuality) {
		return ImageResolutionTier(value)
	}
	for _, quality := range profile.Quality.Values {
		if DeclaredImageResolutionTier(quality) != "" {
			return ImageResolutionTier(value)
		}
	}
	return ""
}

func ImagePresetDefaultTier(profile *ImageCapabilityConfig) string {
	if profile.Resolution.Supported {
		return ImagePresetSelectionTier(profile, profile.Resolution.Default)
	}
	return ImagePresetSelectionTier(profile, profile.Quality.Default)
}

func ResolveImageTaskSize(profile *ImageCapabilityConfig, interfaceType string, size string, quality string) string {
	if profile == nil {
		return size
	}
	value := strings.TrimSpace(size)
	if value == "" || strings.EqualFold(value, "auto") {
		return size
	}
	preset, ok := DeclaredImageSizePreset(ActiveImageSizePresets(profile), value, ImagePresetSelectionTier(profile, quality), ImagePresetDefaultTier(profile))
	if !ok {
		return size
	}
	if ImageSizePixelOutbound(profile, interfaceType) {
		return preset.Size
	}
	if profile.Size.Parameter == "aspect_ratio" {
		return strings.TrimSpace(preset.Ratio)
	}
	return size
}

func ImageSizePixelOutbound(profile *ImageCapabilityConfig, protocol string) bool {
	if profile == nil {
		return false
	}
	if profile.Parameters != nil {
		for _, p := range profile.Parameters {
			if p.Name == "size" && p.IsEnabled() {
				return p.Encoding == "pixels"
			}
		}
		return false
	}
	if profile.Size.Parameter == "size" {
		return true
	}
	return profile.Size.Parameter == "aspect_ratio" && strings.TrimSpace(protocol) == string(model.ChannelInterfaceOpenAIImage)
}

func ImageSizeClientSubmitsRatio(profile *ImageCapabilityConfig) bool {
	if profile.Size.Parameter == "aspect_ratio" || profile.Size.AllowCustom {
		return true
	}
	if strings.Contains(profile.Size.Default, ":") {
		return true
	}
	for _, value := range profile.Size.Values {
		if strings.Contains(value, ":") {
			return true
		}
	}
	return false
}

func ImageSizePresetMissingExact(profile *ImageCapabilityConfig, protocol string) bool {
	return ImageSizePixelOutbound(profile, protocol) && len(profile.Size.Presets) == 0 && ImageSizeClientSubmitsRatio(profile)
}

func ImageSizePresetMissing(profile *ImageCapabilityConfig, protocol string) bool {
	if !ImageSizePresetMissingExact(profile, protocol) {
		return false
	}
	if profile.Parameters != nil {
		return true
	}
	return len(ImageSizeDeclaredTiers(profile)) > 0
}

func ImageSizeDeclaredTiers(profile *ImageCapabilityConfig) []string {
	tiers := make([]string, 0, 3)
	seen := make(map[string]bool, 3)
	add := func(value string) {
		tier := ImageResolutionTier(value)
		if tier == "" || seen[tier] {
			return
		}
		seen[tier] = true
		tiers = append(tiers, tier)
	}
	if profile.Quality.Supported {
		for _, value := range profile.Quality.Values {
			add(value)
		}
	}
	add(profile.Quality.Default)
	return tiers
}

func ImageSizeDeclaredRatios(profile *ImageCapabilityConfig) []string {
	ratios := make([]string, 0, len(profile.Size.Values))
	seen := make(map[string]bool, len(profile.Size.Values)+1)
	add := func(value string) {
		if !strings.Contains(value, ":") {
			return
		}
		ratio := NormalizeImageAspectRatio(value)
		if ratio == "" || seen[ratio] {
			return
		}
		seen[ratio] = true
		ratios = append(ratios, ratio)
	}
	add(profile.Size.Default)
	for _, value := range profile.Size.Values {
		add(value)
	}
	return ratios
}

func FillMissingImageSizePresets(profile *ImageCapabilityConfig, protocol string) bool {
	if !ImageSizePresetMissingExact(profile, protocol) {
		return false
	}
	tiers := ImageSizeDeclaredTiers(profile)
	ratios := ImageSizeDeclaredRatios(profile)
	if len(tiers) == 0 || len(ratios) == 0 {
		return false
	}
	presets := make([]ImageSizePreset, 0, len(tiers)*len(ratios))
	for _, tier := range tiers {
		for _, ratio := range ratios {
			if preset, ok := OpenAIImageDefaultPixelSize(ratio, tier); ok {
				presets = append(presets, preset)
			}
		}
	}
	if len(presets) == 0 {
		return false
	}
	profile.Size.Presets = presets
	if profile.Size.Parameter == "size" {
		// parameter=size 的线路要求预设像素值同时出现在支持值里（validateImageCapabilityConfig），
		// 与前端 imageSizeConfigWithPresets 的做法一致。
		for _, preset := range presets {
			if !ContainsCapabilityString(profile.Size.Values, preset.Size) {
				profile.Size.Values = append(profile.Size.Values, preset.Size)
			}
		}
	}
	return true
}

func ValidateImagePresetSelection(profile *ImageCapabilityConfig, quality, ratio string) error {
	if profile.Size.Parameter != "aspect_ratio" || profile.Size.AllowCustom || len(profile.Size.Presets) == 0 || ratio == "auto" {
		return nil
	}
	tier := ImagePresetSelectionTier(profile, quality)
	if tier == "" {
		return nil
	}
	for _, preset := range profile.Size.Presets {
		if preset.Tier == tier && preset.Ratio == ratio {
			return nil
		}
	}
	return NewCapabilityArgumentError("size", "unsupported_value", kernel.BadAuthRequest("当前分辨率不支持所选图片宽高比"))
}
