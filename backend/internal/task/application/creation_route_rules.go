package application

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
)

type taskRouteSignals struct {
	logicalModelID    string
	systemChannel     bool
	customChannel     bool
	workflowInterface bool
}

// resolveExplicitTaskRouteKind enforces explicit routeKind declarations for workflow
// tasks instead of inferring workflow mode implicitly from config.interfaceType.
func resolveExplicitTaskRouteKind(req TaskIntent, input map[string]any) (string, error) {
	routeKind := strings.ToLower(strings.TrimSpace(req.RouteKind))
	signals := taskRouteSignals{
		logicalModelID:    strings.TrimSpace(req.LogicalModelID),
		systemChannel:     systemChannel(input),
		customChannel:     customChannel(input),
		workflowInterface: workflowProtocol(inputProtocol(input)),
	}
	if routeKind == "" {
		if !signals.systemChannel && signals.workflowInterface {
			return "", kernel.InvalidModelSelection("工作流任务必须显式声明 routeKind=workflow")
		}
		return "", nil
	}
	return validateDeclaredTaskRouteKind(routeKind, signals)
}

func validateDeclaredTaskRouteKind(routeKind string, s taskRouteSignals) (string, error) {
	switch routeKind {
	case "workflow":
		if s.logicalModelID != "" || s.systemChannel || !s.workflowInterface {
			return "", kernel.BadAuthRequest("工作流任务必须指定有效的工作流协议，且不能混用逻辑模型或系统渠道")
		}
		return "workflow", nil
	case "logical_model":
		if s.logicalModelID == "" || s.systemChannel || s.customChannel || s.workflowInterface {
			return "", kernel.InvalidModelSelection("逻辑模型路由声明与请求参数不匹配")
		}
		return "logical_model", nil
	case "system_channel":
		if s.logicalModelID != "" || !s.systemChannel {
			return "", kernel.InvalidModelSelection("系统渠道路由声明与请求参数不匹配")
		}
		return "system_channel", nil
	case "custom_channel":
		if s.logicalModelID != "" || s.systemChannel || s.workflowInterface || !s.customChannel {
			return "", kernel.InvalidModelSelection("自定义渠道路由声明与请求参数不匹配")
		}
		return "custom_channel", nil
	default:
		return "", kernel.BadAuthRequest("不支持的任务路由类型：" + routeKind)
	}
}

func applyRoutedProviderSelection(input map[string]any, routed *logicalmodel.RoutedModel) map[string]any {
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

func ApplyRoutedProviderSelection(raw json.RawMessage, routed *logicalmodel.RoutedModel) (json.RawMessage, error) {
	if routed == nil {
		return nil, ErrUnavailable
	}
	input, err := decodeObject(raw)
	if err != nil {
		return nil, err
	}
	return json.Marshal(applyRoutedProviderSelection(input, routed))
}
