package logicalmodel

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
)

func applyRuntimeProviderSelection(input map[string]any, routed *RoutedModel) map[string]any {

	config, _ := input["config"].(map[string]any)

	nextConfig := make(map[string]any, len(config)+2)

	for key, value := range config {

		switch key {

		case "channelId", "channelModelKey", "priceTierId", "providerModelKey", "apiFormat", "interfaceType", "baseUrl", "apiKey", "secretKey", "headers", "model", "capabilityConfig":

			continue

		default:

			nextConfig[key] = value

		}

	}

	for key, value := range routed.Defaults {

		canonical := generation.CanonicalModelOptionName(routed.Intent.Capability, key)

		if !generation.IsProviderCapabilityOption(canonical) {

			continue

		}

		if existing, exists := nextConfig[canonical]; !exists || existing == nil || strings.TrimSpace(fmt.Sprint(existing)) == "" {

			nextConfig[canonical] = providerConfigOptionValue(value)

		}

	}

	// 路由匹配和真实请求必须使用同一组参数；逻辑能力参数覆盖空的页面配置，但不携带供应链字段。

	if options, ok := input["capabilityOptions"].(map[string]any); ok {

		for key, value := range options {

			canonical := generation.CanonicalModelOptionName(routed.Intent.Capability, key)

			if generation.IsProviderCapabilityOption(canonical) {

				nextConfig[canonical] = providerConfigOptionValue(value)

			}

		}

	}

	nextConfig["channelId"] = routed.ChannelModel.ChannelID

	nextConfig["model"] = routed.ChannelModel.ModelKey

	nextConfig["channelModelKey"] = routed.ChannelModel.ModelKey

	// 协议必须以服务端记录为唯一权威：受管逻辑模型流程的客户端只表达创作参数，不携带

	// interfaceType；缺失会让依赖协议的尺寸换算（比例 → 像素）静默跳过，把 16:9 这类比例

	// 原样发给只认 WIDTHxHEIGHT 的上游（OpenAI Images 直接拒绝）。

	nextConfig["interfaceType"] = string(routed.ChannelModel.Protocol)

	providerModelKey := routed.ChannelModel.ProviderModelKey

	if routed.PriceTier != nil {

		nextConfig["priceTierId"] = routed.PriceTier.ID

		providerModelKey = kernel.FirstNonEmpty(routed.PriceTier.ProviderModelKey, providerModelKey)

	}

	nextConfig["providerModelKey"] = kernel.FirstNonEmpty(providerModelKey, routed.ChannelModel.ModelKey)

	if routed.Intent.Capability == "image" && routed.CapabilitySpec.ImageParameters != nil {

		nextConfig["imageParameters"] = maps.Clone(routed.Intent.Options)

		for _, key := range []string{"size", "quality", "imageResolution", "transparentBackground", "count"} {

			delete(nextConfig, key)

			if value, exists := routed.Intent.Options[key]; exists {

				nextConfig[key] = providerConfigOptionValue(value)

			}

		}

	}

	input["config"] = nextConfig

	return input

}

func providerConfigOptionValue(value any) string {

	switch typed := value.(type) {

	case string:

		return typed

	case json.Number:

		return typed.String()

	default:

		return fmt.Sprint(value)

	}

}
