package generation

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/protocol"
)

func ImageParameterUnsupportedMessage(p protocol.ImageParameter) string {
	message := "图片参数超出支持范围：" + p.Label
	if len(p.Values) > 0 {
		values := make([]string, 0, min(len(p.Values), 12))
		for _, value := range p.Values[:min(len(p.Values), 12)] {
			values = append(values, fmt.Sprint(value))
		}
		message += "；支持值：" + strings.Join(values, "、")
		if len(p.Values) > len(values) {
			message += "等"
		}
	} else if p.Min != nil || p.Max != nil {
		message += fmt.Sprintf("；范围：%s-%s", FormatImageParameterBound(p.Min), FormatImageParameterBound(p.Max))
	}
	if p.Default != nil {
		message += "；默认值：" + fmt.Sprint(p.Default)
	}
	if p.Binding == "aspectRatio" && p.Encoding == "pixels" {
		message += "；若使用比例，按 model_list 的 imageSize.presets 选择对应像素尺寸"
	}
	return message
}

func FormatImageParameterBound(value *float64) string {
	if value == nil {
		return "不限"
	}
	return strconv.FormatFloat(*value, 'f', -1, 64)
}

func ImageParameterAdmissionError(field, issue, message string) error {
	return kernel.NewModelError(kernel.ErrCodeModelCapabilityNotSupported, message).WithDetails(map[string]any{
		"field":   field,
		"issue":   issue,
		"message": message,
	})
}

func ResolveImageParameterValues(parameters []protocol.ImageParameter, values map[string]any) (map[string]any, error) {
	allowed := map[string]protocol.ImageParameter{}
	result := ImageParameterDefaults(parameters)
	for _, p := range parameters {
		if p.IsEnabled() {
			allowed[p.Name] = p
		}
	}
	for name, value := range values {
		p, ok := allowed[name]
		if !ok {
			return nil, ImageParameterAdmissionError(name, "unsupported_value", "当前图片模型未启用参数："+name)
		}
		value = ImageParameterValue(p, value)
		if !p.Accepts(value) {
			return nil, ImageParameterAdmissionError(p.Name, "unsupported_value", ImageParameterUnsupportedMessage(p))
		}
		// 校验通过后回填声明写法（2k → 2K），下游只接受声明值。
		value = p.CanonicalValue(value)
		if value != nil && value != "" {
			result[name] = value
		}
	}
	for _, p := range parameters {
		if p.IsEnabled() && p.Required && (result[p.Name] == nil || result[p.Name] == "") {
			return nil, ImageParameterAdmissionError(p.Name, "required", "请填写图片参数："+p.Label)
		}
	}
	return result, nil
}

func DeclaredImageParameterValues(config map[string]any, parameters []protocol.ImageParameter) map[string]any {
	values := map[string]any{}
	for _, p := range parameters {
		if !p.IsEnabled() {
			continue
		}
		if value, exists := config[p.Name]; exists && value != nil && strings.TrimSpace(fmt.Sprint(value)) != "" {
			values[p.Name] = value
		}
	}
	if extras, ok := config["imageParameters"].(map[string]any); ok {
		for name, value := range extras {
			values[name] = value
		}
	}
	if encoded, ok := config["imageParameters"].(string); ok && encoded != "" {
		var extras map[string]any
		if json.Unmarshal([]byte(encoded), &extras) == nil {
			for name, value := range extras {
				values[name] = value
			}
		} else {
			values["invalidImageParameters"] = encoded
		}
	}
	return values
}

func ApplyImageParameterValues(config *Config, profile *ImageCapabilityConfig) error {
	if profile == nil || profile.Parameters == nil {
		return nil
	}
	values := DeclaredImageParameterValues(map[string]any{
		"size": config.Size, "imageResolution": config.ImageResolution, "quality": config.Quality,
		"count": config.Count, "transparentBackground": config.TransparentBackground, "imageParameters": config.ImageParameters,
	}, profile.Parameters)
	for _, field := range profile.Parameters {
		if field.Name == "size" && !field.Accepts(values["size"]) {
			size, resolution := fmt.Sprint(values["size"]), config.ImageResolution
			if pixels := ResolveImageTaskSize(profile, config.InterfaceType, size, resolution); field.Encoding == "pixels" && field.Accepts(pixels) {
				values["size"] = pixels
			} else if ratio := ImageSizeRatioForDeclaredPreset(profile, size, resolution); ratio != "" && field.Accepts(ratio) {
				values["size"] = ratio
			}
		}
	}
	resolved, err := ResolveImageParameterValues(profile.Parameters, values)
	if err != nil {
		return err
	}
	config.ImageParameters = resolved
	text := func(name string) string {
		if value, exists := resolved[name]; exists {
			return fmt.Sprint(value)
		}
		return ""
	}
	config.Size, config.ImageResolution, config.Quality = text("size"), text("imageResolution"), text("quality")
	config.Count, config.TransparentBackground = text("count"), text("transparentBackground")
	if ImageSizePixelOutbound(profile, config.InterfaceType) {
		config.Size = ResolveImageTaskSize(profile, config.InterfaceType, config.Size, config.ImageResolution)
		if strings.Contains(config.Size, ":") {
			return kernel.BadAuthRequest("当前比例与分辨率缺少明确的像素尺寸映射")
		}
		// Free pixel parameters must carry the encoded value to the adapter;
		// ratio enums retain their declared value for plugin validation.
		for _, field := range profile.Parameters {
			if field.Name == "size" && field.Accepts(config.Size) {
				config.ImageParameters["size"] = config.Size
			}
		}
	}
	return nil
}
