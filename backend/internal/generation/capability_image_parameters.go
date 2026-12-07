// 图片参数合同的纯投影：协议声明的 ImageParameter 与旧字段（size/quality/resolution）
// 之间的单向换算，以及公开参数表、约束表、默认值与取值校验。

package generation

import (
	"fmt"
	"strconv"
	"strings"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/protocol"
)

// ProjectImageParameters 把已解析的图片参数表投影回旧字段；旧字段只是执行投影，
// 不是第二个可编辑来源。
func ProjectImageParameters(image *ImageCapabilityConfig) error {
	if err := protocol.ValidateImageParameters(image.Parameters); err != nil {
		return kernel.BadAuthRequest(err.Error())
	}
	image.Quality = ImageQualityConfig{Default: "auto", Values: []string{}}
	image.Resolution = ImageResolutionConfig{Default: "auto", Values: []string{}}
	image.TransparentBackground = VideoBooleanConfig{}
	image.ResolutionUsesQuality = false
	image.MaxOutputs = 1
	sizeEnabled := false
	for _, p := range image.Parameters {
		if !p.IsEnabled() {
			continue
		}
		if applyImageParameterProjection(image, p) {
			sizeEnabled = true
		}
	}
	if !sizeEnabled {
		image.Size = ImageSizeConfig{Parameter: "none", Default: "auto", Values: []string{}}
	} else {
		image.Size.Presets = projectImageSizePresets(image)
	}
	return nil
}

// applyImageParameterProjection 把单个启用参数写回旧字段；返回是否为 size 参数。
func applyImageParameterProjection(image *ImageCapabilityConfig, p protocol.ImageParameter) bool {
	values := make([]string, 0, len(p.Values))
	for _, value := range p.Values {
		values = append(values, fmt.Sprint(value))
	}
	initial := "auto"
	if p.Default != nil {
		initial = fmt.Sprint(p.Default)
	} else if len(values) > 0 {
		initial = values[0]
	}
	switch p.Name {
	case "size":
		image.Size.Parameter = imageSizeParameterEncoding(p, values)
		image.Size.Values, image.Size.Default = values, initial
		image.Size.AllowCustom = len(p.Values) == 0
		return true
	case "imageResolution":
		image.Resolution = ImageResolutionConfig{Supported: true, Values: values, Default: initial}
	case "quality":
		image.Quality = ImageQualityConfig{Supported: true, Values: values, Default: initial}
	case "transparentBackground":
		image.TransparentBackground = VideoBooleanConfig{Supported: true, Default: p.Default == true}
	case "count":
		if p.Max != nil {
			image.MaxOutputs = int(*p.Max)
		}
	}
	return false
}

// imageSizeParameterEncoding 判断 size 参数出网是像素还是比例；像素列表里出现比例时按比例处理。
func imageSizeParameterEncoding(p protocol.ImageParameter, values []string) string {
	if p.Encoding != "pixels" {
		return "aspect_ratio"
	}
	for _, value := range values {
		if strings.Contains(value, ":") {
			return "aspect_ratio"
		}
	}
	return "size"
}

// projectImageSizePresets 只保留当前尺寸值与分辨率档位都允许的预设。
func projectImageSizePresets(image *ImageCapabilityConfig) []ImageSizePreset {
	presets := make([]ImageSizePreset, 0, len(image.Size.Presets))
	for _, preset := range image.Size.Presets {
		value := preset.Ratio
		if image.Size.Parameter == "size" {
			value = preset.Size
		}
		if !image.Size.AllowCustom && !ContainsCapabilityString(image.Size.Values, value) {
			continue
		}
		if image.Resolution.Supported && len(image.Resolution.Values) > 0 && !ContainsCapabilityString(image.Resolution.Values, preset.Tier) {
			continue
		}
		presets = append(presets, preset)
	}
	return presets
}

// PublicImageParameters 去掉绑定与编码等内部字段，供前台读取。
func PublicImageParameters(parameters []protocol.ImageParameter) []protocol.ImageParameter {
	result := make([]protocol.ImageParameter, 0, len(parameters))
	for _, p := range parameters {
		p.Binding, p.Models = "", nil
		p.Encoding = ""
		result = append(result, p)
	}
	return result
}

// SingleImageSizeTier 返回唯一可用的分辨率档位。
// 停用分辨率时保留预设供编辑；执行只能使用一个显式默认档，多组且无默认不能按数组顺序猜。
func SingleImageSizeTier(image *ImageCapabilityConfig) (string, bool) {
	if image.Size.DefaultTier != "" {
		return image.Size.DefaultTier, true
	}
	for _, field := range image.Parameters {
		if field.Name == "imageResolution" && field.Default != nil && field.Default != "auto" {
			return fmt.Sprint(field.Default), true
		}
	}
	for _, preset := range image.Size.Presets {
		if preset.Size == image.Size.Default {
			return preset.Tier, true
		}
	}
	if len(image.Size.Presets) == 0 {
		return "", true
	}
	tier := image.Size.Presets[0].Tier
	for _, preset := range image.Size.Presets {
		if preset.Tier != tier {
			return "", false
		}
	}
	return tier, true
}

// ActiveImageSizePresets 返回当前生效档位下的预设；停用分辨率时只保留默认档。
func ActiveImageSizePresets(image *ImageCapabilityConfig) []ImageSizePreset {
	if image.Parameters == nil || image.Resolution.Supported {
		return image.Size.Presets
	}
	tier, ok := SingleImageSizeTier(image)
	if !ok {
		return nil
	}
	result := make([]ImageSizePreset, 0, len(image.Size.Presets))
	for _, preset := range image.Size.Presets {
		if preset.Tier == tier {
			result = append(result, preset)
		}
	}
	return result
}

// ImageParameterConstraints 把启用的图片参数投影为路由选项约束。
func ImageParameterConstraints(parameters []protocol.ImageParameter) map[string]OptionConstraint {
	result := map[string]OptionConstraint{}
	for _, p := range parameters {
		if !p.IsEnabled() {
			continue
		}
		constraint := OptionConstraint{Values: p.Values, Min: p.Min, Max: p.Max, Step: p.Step}
		if len(p.Values) > 0 {
			constraint.Min, constraint.Max, constraint.Step = nil, nil, nil
		}
		if len(p.Values) == 0 && p.Type == "boolean" {
			constraint.Values = []any{false, true}
		}
		if len(p.Values) == 0 && p.Type == "string" {
			constraint.Values = []any{"*"}
		}
		if len(p.Values) == 0 && (p.Type == "number" || p.Type == "integer") && (p.Min == nil || p.Max == nil) {
			constraint = OptionConstraint{Values: []any{"*"}}
		}
		result[p.Name] = constraint
	}
	return result
}

// ImageParameterDefaults 返回启用参数的声明默认值，保留声明写法。
func ImageParameterDefaults(parameters []protocol.ImageParameter) map[string]any {
	result := map[string]any{}
	for _, p := range parameters {
		if p.IsEnabled() && p.Default != nil {
			result[p.Name] = p.CanonicalValue(p.Default)
		}
	}
	return result
}

// ImageParameterValue 按参数类型把文本输入转成声明的标量类型。
func ImageParameterValue(p protocol.ImageParameter, value any) any {
	text, ok := value.(string)
	if !ok || p.Type == "string" {
		return value
	}
	switch p.Type {
	case "boolean":
		if v, err := strconv.ParseBool(text); err == nil {
			return v
		}
	case "number", "integer":
		if v, err := strconv.ParseFloat(text, 64); err == nil {
			return v
		}
	}
	return value
}
