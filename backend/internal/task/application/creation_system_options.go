package application

import (
	"fmt"
	"maps"
	"strings"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
)

func systemConfig(input, config map[string]any, capability string) map[string]any {
	nextConfig := make(map[string]any, len(config)+6)
	for key, value := range config {
		switch key {
		case "channelId", "channelModelKey", "priceTierId", "providerModelKey", "apiFormat", "interfaceType", "baseUrl", "apiKey", "secretKey", "headers", "model", "capabilityConfig":
			continue
		default:
			nextConfig[key] = value
		}
	}
	// capabilityOptions 是路由、校验和计价共同使用的请求规格；存在时必须覆盖 config 中的同名字段，
	// 不能让两份客户端数据分别驱动计费与真实上游请求。
	if options, ok := input["capabilityOptions"].(map[string]any); ok {
		for key, value := range options {
			canonical := generation.CanonicalModelOptionName(capability, key)
			if generation.IsCapabilityOptionFor(capability, canonical) {
				nextConfig[canonical] = value
			}
		}
	}

	return nextConfig
}
func normalizeSystemScreen(channelModel *model.ChannelModel, capabilityConfig *generation.ModelCapabilityConfig, nextConfig map[string]any) (string, error) {
	if generation.LegacyImageResolutionProtocol(string(channelModel.Protocol)) && capabilityConfig != nil && capabilityConfig.Image != nil && capabilityConfig.Image.Resolution.Supported {
		legacyQuality := strings.ToLower(strings.TrimSpace(optionString(nextConfig, "quality")))
		if legacyQuality != "" && legacyQuality != "<nil>" && legacyQuality != "auto" && legacyQuality != "any" && !generation.ContainsCapabilityString(capabilityConfig.Image.Resolution.Values, legacyQuality) {
			return "", kernel.ModelCapabilityNotSupported("所选模型不支持当前图片分辨率：" + legacyQuality)
		}
	}
	legacyImageResolutionTier := generation.NormalizeLegacyImageResolutionRequest(string(channelModel.Protocol), capabilityConfig, nextConfig)
	if capabilityConfig != nil && capabilityConfig.Video != nil && capabilityConfig.Video.FixedScreenSpec != nil {
		videoInput := generation.Input{Config: generation.Config{
			Size: optionString(nextConfig, "size"), VQuality: optionString(nextConfig, "vquality"),
		}}
		generation.ApplyAutoDLVideoScreenSpec(&videoInput, capabilityConfig.Video)
		nextConfig["size"], nextConfig["vquality"] = videoInput.Config.Size, videoInput.Config.VQuality
	}
	return legacyImageResolutionTier, nil
}
func resolveSystemImageParameters(input, nextConfig map[string]any, capabilityConfig *generation.ModelCapabilityConfig, capabilitySpec *generation.CapabilitySpec) error {
	if capabilityConfig != nil && capabilityConfig.Image != nil && capabilityConfig.Image.Parameters != nil {
		parameters := capabilityConfig.Image.Parameters
		values := generation.DeclaredImageParameterValues(nextConfig, parameters)
		if explicit, ok := input["capabilityOptions"].(map[string]any); ok {
			values = explicit
		}
		if value, ok := values["size"]; ok && capabilitySpec != nil && generation.CapabilityImageSizePresetMatches(*capabilitySpec, value, values) {
			values = maps.Clone(values)
			if encoded := generation.ImageSizeValueForDeclaredPreset(capabilityConfig.Image, fmt.Sprint(value), stringValue(values["imageResolution"])); encoded != "" {
				values["size"] = encoded
			}
		}
		resolved, parameterErr := generation.ResolveImageParameterValues(parameters, values)
		if parameterErr != nil {
			return parameterErr
		}
		nextConfig["imageParameters"] = resolved
		for _, p := range parameters {
			if value, ok := resolved[p.Name]; ok && generation.IsCapabilityOptionFor("image", p.Name) {
				nextConfig[p.Name] = providerConfigOptionValue(value)
			}
		}
		for _, name := range []string{"size", "quality", "imageResolution", "transparentBackground"} {
			if _, ok := resolved[name]; !ok {
				delete(nextConfig, name)
			}
		}
	}
	return nil
}
func systemPricingIntent(channelModel *model.ChannelModel, capabilityConfig *generation.ModelCapabilityConfig, nextConfig map[string]any, intent logicalmodel.Intent, legacyImageResolutionTier string) logicalmodel.Intent {
	if generation.NormalizeCapability(channelModel.Capability) != "image" {
		return intent
	}
	if capabilityConfig != nil && capabilityConfig.Image != nil && capabilityConfig.Image.Parameters != nil {
		return intent
	}
	pricingOptions := make(map[string]any, len(intent.Options)+2)
	for k, v := range intent.Options {
		pricingOptions[k] = v
	}
	applySystemPricingQuality(pricingOptions, nextConfig, capabilityConfig, legacyImageResolutionTier)
	applySystemPricingDimensions(pricingOptions, nextConfig)
	intent.Options = pricingOptions
	return intent
}

func applySystemPricingDimensions(options, config map[string]any) {
	for _, key := range []string{"imageResolution", "size"} {
		value := strings.ToLower(strings.TrimSpace(fmt.Sprint(config[key])))
		if value != "" && value != "<nil>" && value != "auto" {
			options[key] = value
		}
	}
}

func applySystemPricingQuality(options, nextConfig map[string]any, c *generation.ModelCapabilityConfig, tier string) {
	if tier != "" {
		options["quality"] = strings.ToLower(tier)
		return
	}
	if c != nil && c.Image != nil && c.Image.Resolution.Supported {
		return
	}
	quality := strings.ToLower(strings.TrimSpace(fmt.Sprint(nextConfig["quality"])))
	if quality != "" && quality != "<nil>" && quality != "auto" && quality != "any" {
		options["quality"] = quality
		return
	}
	if options["quality"] == nil || options["quality"] == "" || options["quality"] == "auto" {
		options["quality"] = "1k"
	}
}
