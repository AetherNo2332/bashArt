package channeladmin

import (
	"strconv"
	"strings"
	"yingce/backend/internal/kernel"
	protocolcontract "yingce/backend/internal/protocol"
)

func (s *Runtime) normalizeChannelModelTierSelector(capability string, input ChannelModelPriceTierRequest, parameters ...[]protocolcontract.ImageParameter) (map[string]string, string, int, error) {
	if capability == "image" && len(parameters) > 0 && parameters[0] != nil {
		return s.normalizeParameterTierSelector(input, parameters[0])
	}
	selector := make(map[string]string, len(input.Selector)+3)
	for rawKey, rawValue := range input.Selector {
		key := strings.TrimSpace(rawKey)
		value := strings.TrimSpace(rawValue)
		if key == "" || value == "" {
			continue
		}
		var skip bool
		var err error
		key, value, skip, err = normalizeTierSelectorField(capability, key, value)
		if err != nil {
			return nil, "", 0, err
		}
		if skip {
			continue
		}
		if existing, exists := selector[key]; exists && existing != value {
			return nil, "", 0, kernel.BadAuthRequest("价格档存在重复规格条件：" + key)
		}
		selector[key] = value
	}
	if err := completeTierSelector(capability, input, selector); err != nil {
		return nil, "", 0, err
	}
	resolution := "*"
	if value := selector["vquality"]; value != "" {
		resolution = value
	}
	videoSeconds := 0
	if value := selector["videoSeconds"]; value != "" {
		videoSeconds, _ = strconv.Atoi(value)
	}
	return selector, resolution, videoSeconds, nil
}

func normalizeTierSelectorField(capability, key, value string) (string, string, bool, error) {
	switch key {
	case "operation":
		value = strings.ToLower(value)
	case "quality", "imageResolution", "size":
		value = strings.ToLower(value)
		if value == "auto" || value == "any" {
			value = "*"
		}
	case "resoluton":
		// Normalize the historical misspelling at the input boundary.
		key = "imageResolution"
		value = strings.ToLower(strings.TrimSpace(value))
		if value == "auto" || value == "any" {
			value = "*"
		}
	case "vquality":
		value = normalizeChannelModelTierResolution(value)
	case "resolution":
		// 兼容图片价格档的标准字段，以及历史接口误拼写 resoluton。
		key = "resolution"
		value = strings.ToLower(strings.TrimSpace(value))
	case "videoSeconds":
		return normalizeSelectorCount(key, value, "视频价格档时长必须是非负整数")
	case "imageCount":
		return normalizeSelectorCount(key, value, "参考图片数量必须是非负整数")
	case "videoGenerateAudio", "fpsBand":
		return normalizeVideoSelectorField(capability, key, value)
	default:
		if capability != "image" {
			return "", "", false, kernel.BadAuthRequest("价格档不支持规格字段：" + key)
		}
	}
	return key, value, false, nil
}

func (s *Runtime) normalizeParameterTierSelector(input ChannelModelPriceTierRequest, parameters []protocolcontract.ImageParameter) (map[string]string, string, int, error) {
	if input.VideoSeconds != 0 || input.Resolution != "" && input.Resolution != "*" {
		return nil, "", 0, kernel.BadAuthRequest("图片价格不接受视频规格")
	}
	selector := make(map[string]string, len(input.Selector))
	for name, value := range input.Selector {
		name, value = strings.TrimSpace(name), strings.TrimSpace(value)
		if name == "" || value == "" || value == "*" {
			continue
		}
		if _, exists := selector[name]; exists {
			return nil, "", 0, kernel.BadAuthRequest("价格档存在重复规格条件：" + name)
		}
		selector[name] = value
	}
	if err := s.validateImageParameterPriceSelector(parameters, selector); err != nil {
		return nil, "", 0, err
	}
	return selector, "*", 0, nil
}

func completeTierSelector(capability string, input ChannelModelPriceTierRequest, selector map[string]string) error {
	if capability == "video" {
		if _, exists := selector["vquality"]; !exists {
			if resolution := normalizeChannelModelTierResolution(input.Resolution); resolution != "*" {
				selector["vquality"] = resolution
			}
		}
		if _, exists := selector["videoSeconds"]; !exists && input.VideoSeconds > 0 {
			selector["videoSeconds"] = strconv.Itoa(input.VideoSeconds)
		}
	} else if input.Resolution != "" && normalizeChannelModelTierResolution(input.Resolution) != "*" {
		return kernel.BadAuthRequest("非视频模型不能使用视频分辨率价格档")
	} else if input.VideoSeconds != 0 {
		return kernel.BadAuthRequest("非视频模型不能使用视频时长价格档")
	}
	return validateTierSelectorCapability(capability, selector)
}

func normalizeSelectorCount(key, value, message string) (string, string, bool, error) {
	count, err := strconv.Atoi(value)
	if err != nil || count < 0 {
		return "", "", false, kernel.BadAuthRequest(message)
	}
	if count == 0 {
		return key, value, true, nil
	}
	return key, strconv.Itoa(count), false, nil
}
func normalizeVideoSelectorField(capability, key, value string) (string, string, bool, error) {
	switch key {
	case "videoGenerateAudio":
		if capability != "video" {
			return "", "", false, kernel.BadAuthRequest("只有视频模型可以按是否生成音频配置价格档")
		}
		value = strings.ToLower(value)
		if value == "*" {
			return key, value, true, nil
		}
		if value != "true" && value != "false" {
			return "", "", false, kernel.BadAuthRequest("视频价格档音频条件必须为 true、false 或 *")
		}
	case "fpsBand":
		if capability != "video" {
			return "", "", false, kernel.BadAuthRequest("只有视频模型可以按帧率档配置价格档")
		}
		value = strings.ToLower(value)
		if value == "*" {
			return key, value, true, nil
		}
		if value != "le30" && value != "le60" && value != "le120" {
			return "", "", false, kernel.BadAuthRequest("视频价格档帧率条件必须为 le30、le60、le120 或 *")
		}
	}
	return key, value, false, nil
}

func validateTierSelectorCapability(capability string, selector map[string]string) error {
	for _, key := range []string{"quality", "size"} {
		if _, exists := selector[key]; exists && capability != "image" {
			return kernel.BadAuthRequest("只有图片模型可以按 " + key + " 配置价格档")
		}
	}
	if _, exists := selector["vquality"]; exists && capability != "video" {
		return kernel.BadAuthRequest("只有视频模型可以按分辨率配置价格档")
	}
	if _, exists := selector["resolution"]; exists && capability != "image" {
		return kernel.BadAuthRequest("只有图片模型可以按分辨率配置价格档")
	}
	if _, exists := selector["videoSeconds"]; exists && capability != "video" {
		return kernel.BadAuthRequest("只有视频模型可以按时长配置价格档")
	}
	if _, exists := selector["imageCount"]; exists && capability != "video" {
		return kernel.BadAuthRequest("只有视频模型可以按参考图片数量配置价格档")
	}
	return nil
}
