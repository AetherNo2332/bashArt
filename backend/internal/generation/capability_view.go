// CapabilityView 是能力规格、默认值与出网协议的统一只读投影。
// 它把“逻辑模型产品约束 / 渠道能力 / 协议编码”收敛到同一组语义查询，
// 避免比例、像素、auto 与 presets 的判断散落在路由、准入、报价和适配器里。

package generation

import (
	"fmt"
	"maps"
	"strings"

	"yingce/backend/internal/model"
)

type CapabilityView struct {
	Spec     CapabilitySpec
	Defaults map[string]any
	Protocol string
}

// NewCapabilityView 从已解码的能力规格构建视图；defaults 会按浅拷贝隔离。
func NewCapabilityView(spec CapabilitySpec, defaults map[string]any, protocol ...string) CapabilityView {
	proto := ""
	if len(protocol) > 0 {
		proto = strings.TrimSpace(protocol[0])
	}
	return CapabilityView{
		Spec:     spec,
		Defaults: maps.Clone(defaults),
		Protocol: proto,
	}
}

// CapabilityViewFromModelConfig 从模型能力配置与能力类型构建 CapabilityView。
func CapabilityViewFromModelConfig(profile *ModelCapabilityConfig, capability string, protocol ...string) (CapabilityView, error) {
	normalizedCap := NormalizeCapability(capability)
	spec, err := CapabilitySpecFromModelCapabilityConfig(profile, normalizedCap)
	if err != nil {
		return CapabilityView{}, err
	}
	defaults := map[string]any{}
	ApplyChannelCapabilityDefaults(defaults, normalizedCap, profile)
	return NewCapabilityView(spec, defaults, protocol...), nil
}

// DefaultOptions 返回包含 ImageParameters 默认值与规格默认值的完整默认参数表。
func (v CapabilityView) DefaultOptions() map[string]any {
	out := map[string]any{}
	if v.Spec.Capability == "image" && v.Spec.ImageParameters != nil {
		for k, val := range ImageParameterDefaults(v.Spec.ImageParameters) {
			out[k] = val
		}
	}
	for k, val := range v.Defaults {
		out[k] = val
	}
	return out
}

// Accepts 判断指定能力参数是否被该能力视图接受（auto/any 与空值不构成约束冲突）。
func (v CapabilityView) Accepts(optionName string, value any) bool {
	return v.AcceptsWithOptions(optionName, value, v.DefaultOptions())
}

// AcceptsWithOptions 结合调用方给出的上下文参数（如 imageResolution / quality）校验参数是否被接受。
func (v CapabilityView) AcceptsWithOptions(optionName string, value any, options map[string]any) bool {
	canonical := CanonicalModelOptionName(v.Spec.Capability, optionName)
	if InactiveCapabilityOptionValue(canonical, value) {
		return true
	}
	if canonical == "size" && v.Spec.Capability == "image" && CapabilityImageSizePresetMatches(v.Spec, value, options) {
		return true
	}
	if v.Spec.Capability == "image" && v.Spec.ImageParameters != nil {
		for _, p := range v.Spec.ImageParameters {
			if p.Name == canonical && p.IsEnabled() {
				return p.Accepts(ImageParameterValue(p, value))
			}
		}
	}
	constraint, declared := v.Spec.Options[canonical]
	if !declared {
		return false
	}
	return MatchOptionConstraint(canonical, constraint, value)
}

// Presets 返回当前声明的图片尺寸预设；指定 tier 时优先筛选该分辨率档位，若无专属预设则返回全部。
func (v CapabilityView) Presets(tier ...string) []CapabilityImageSizePreset {
	if v.Spec.ImageSize == nil || len(v.Spec.ImageSize.Presets) == 0 {
		return nil
	}
	targetTier := ""
	if len(tier) > 0 {
		targetTier = strings.ToLower(strings.TrimSpace(tier[0]))
	}
	if targetTier == "" || targetTier == "auto" || targetTier == "any" {
		return append([]CapabilityImageSizePreset(nil), v.Spec.ImageSize.Presets...)
	}
	filtered := make([]CapabilityImageSizePreset, 0, len(v.Spec.ImageSize.Presets))
	for _, preset := range v.Spec.ImageSize.Presets {
		if strings.EqualFold(strings.TrimSpace(preset.Tier), targetTier) {
			filtered = append(filtered, preset)
		}
	}
	if len(filtered) > 0 {
		return filtered
	}
	return append([]CapabilityImageSizePreset(nil), v.Spec.ImageSize.Presets...)
}

// RatioOf 基于显式 presets 或规范比例文本解析尺寸对应的宽高比；不做宽高数值猜测。
func (v CapabilityView) RatioOf(size string, tier ...string) string {
	trimmed := strings.TrimSpace(size)
	if trimmed == "" || strings.EqualFold(trimmed, "auto") || strings.EqualFold(trimmed, "any") {
		return ""
	}
	if strings.Contains(trimmed, ":") {
		return NormalizeDeclaredImageRatio(trimmed)
	}
	if v.Spec.ImageSize == nil {
		return ""
	}
	targetTier := ""
	if len(tier) > 0 {
		targetTier = strings.TrimSpace(tier[0])
	}
	if preset, ok := DeclaredImageSizePreset(v.Spec.ImageSize.Presets, trimmed, targetTier, ""); ok {
		return strings.TrimSpace(preset.Ratio)
	}
	return ""
}

// SizeOf 基于显式 presets 与协议编码规则，把比例或尺寸解析为当前视图的规范值；
// pixelOutbound 为 true（或协议要求像素输出）时返回 preset.Size，否则按 parameter 语义返回。
func (v CapabilityView) SizeOf(ratioOrSize string, tier string, pixelOutbound ...bool) string {
	trimmed := strings.TrimSpace(ratioOrSize)
	if trimmed == "" || strings.EqualFold(trimmed, "auto") || strings.EqualFold(trimmed, "any") {
		return trimmed
	}
	if v.Spec.ImageSize == nil {
		return trimmed
	}
	wantPixels := v.Spec.ImageSize.Parameter == "size" ||
		(v.Spec.ImageSize.Parameter == "aspect_ratio" && strings.TrimSpace(v.Protocol) == string(model.ChannelInterfaceOpenAIImage))
	if len(pixelOutbound) > 0 {
		wantPixels = pixelOutbound[0]
	}
	preset, ok := DeclaredImageSizePreset(v.Spec.ImageSize.Presets, trimmed, strings.TrimSpace(tier), "")
	if !ok {
		return trimmed
	}
	if wantPixels {
		if s := strings.TrimSpace(preset.Size); s != "" {
			return s
		}
	}
	if r := strings.TrimSpace(preset.Ratio); r != "" {
		return r
	}
	return trimmed
}

// SupportsOperation 判断是否支持指定操作；未限制 Operations 时返回 true。
func (v CapabilityView) SupportsOperation(operation string) bool {
	normalized := NormalizeCapabilityValue(operation)
	if normalized == "" || len(v.Spec.Operations) == 0 {
		return true
	}
	return ContainsNormalized(v.Spec.Operations, normalized)
}

// SupportsInput 判断指定类型的参考素材数量是否在能力范围内。
func (v CapabilityView) SupportsInput(kind string, count int) bool {
	if count < 0 {
		return false
	}
	constraint, declared := v.Spec.Inputs[NormalizeCapabilityValue(kind)]
	if !declared {
		return count == 0
	}
	return count >= constraint.Min && count <= constraint.Max
}

// ApplyChannelCapabilityDefaults 只采用管理员保存的能力默认值，且仅填补客户端未表达的参数。
func ApplyChannelCapabilityDefaults(config map[string]any, capability string, profile *ModelCapabilityConfig) {
	setDefault := func(key string, value any) {
		if existing, exists := config[key]; !exists || existing == nil || strings.TrimSpace(fmt.Sprint(existing)) == "" {
			// providerConfig uses string-valued controls, including booleans and counts.
			config[key] = fmt.Sprint(value)
		}
	}
	switch NormalizeCapability(capability) {
	case "image":
		if profile == nil || profile.Image == nil {
			return
		}
		if profile.Image.Parameters != nil {
			for _, parameter := range profile.Image.Parameters {
				if parameter.IsEnabled() && parameter.Default != nil && IsCapabilityOptionFor("image", parameter.Name) {
					setDefault(parameter.Name, parameter.Default)
				}
			}
			return
		}
		if profile.Image.Size.Parameter != "none" {
			setDefault("size", profile.Image.Size.Default)
		}
		if profile.Image.Resolution.Supported {
			setDefault("imageResolution", profile.Image.Resolution.Default)
		}
		if profile.Image.Quality.Supported {
			setDefault("quality", profile.Image.Quality.Default)
		}
		setDefault("transparentBackground", profile.Image.TransparentBackground.Default)
		setDefault("count", 1)
	case "video":
		if profile == nil || profile.Video == nil {
			return
		}
		if VideoDurationSupported(profile.Video) {
			setDefault("videoSeconds", profile.Video.Duration.Default)
		}
		setDefault("size", profile.Video.DefaultRatio)
		setDefault("vquality", profile.Video.DefaultResolution)
		setDefault("videoGenerateAudio", profile.Video.GenerateAudio.Default)
		setDefault("videoWatermark", profile.Video.Watermark.Default)
	}
}
