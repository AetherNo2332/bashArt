package logicalmodel

import (
	"fmt"
	"strings"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/task"
)

func IntentFromTaskInput(input map[string]any, taskType string, operation string) Intent {
	capability := generation.NormalizeCapability(fmt.Sprint(input["mode"]))
	if capability == "" {
		capability = task.CapabilityFromTaskType(taskType)
	}
	intent := Intent{Capability: capability, Operation: strings.TrimSpace(operation), Inputs: map[string]int{}, Options: map[string]any{}}
	for inputType, key := range map[string]string{"image": "referenceImages", "video": "referenceVideos", "audio": "referenceAudios"} {
		if values, ok := input[key].([]any); ok {
			intent.Inputs[inputType] = len(values)
		}
	}
	if mask, exists := input["mask"]; exists && mask != nil {
		intent.Inputs["mask"] = 1
	}
	if !applyExplicitIntentOptions(input, capability, intent.Options) {
		applyConfigIntentOptions(input, capability, intent.Options)
	}
	return intent
}

func ResolveIntent(spec CapabilitySpec, intent Intent, defaults map[string]any) Intent {
	intent.Options = MergeIntentDefaults(intent.Options, defaults)
	return NormalizeImageSizeIntent(spec, intent)
}

func NormalizeImageSizeIntent(spec CapabilitySpec, intent Intent) Intent {
	if generation.NormalizeCapability(intent.Capability) != "image" || spec.ImageSize == nil || intent.Options == nil {
		return intent
	}
	value, ok := intent.Options["size"].(string)
	if !ok || strings.TrimSpace(value) == "" {
		return intent
	}
	tier := intentStringValue(intent.Options["imageResolution"])
	if _, hasIndependentResolution := spec.Options["imageResolution"]; hasIndependentResolution {
		if strings.EqualFold(tier, "auto") || strings.EqualFold(tier, "any") {
			tier = ""
		}
		if tier == "" {
			return intent
		}
	} else if spec.ImageParameters == nil {
		tier = intentStringValue(intent.Options["quality"])
	}
	normalized := generation.NewCapabilityView(spec, nil).SizeOf(value, tier, spec.ImageSize.Parameter == "size")
	if normalized == "" || normalized == strings.TrimSpace(value) {
		return intent
	}
	options := make(map[string]any, len(intent.Options))
	for key, option := range intent.Options {
		options[key] = option
	}
	options["size"] = normalized
	intent.Options = options
	return intent
}
func intentStringValue(value any) string {
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "<nil>" {
		return ""
	}
	return text
}

type RoutedModel struct {
	LogicalModel   model.LogicalModel
	Revision       model.LogicalModelRevision
	Route          model.LogicalModelRoute
	ChannelModel   model.ChannelModel
	CapabilitySpec CapabilitySpec
	PriceTier      *model.ChannelModelPriceTier
	Defaults       map[string]any
	// Intent 是已归一的公开生成意图（比例口径），与线路执行编码分离。
	Intent Intent
}

func applyExplicitIntentOptions(input map[string]any, capability string, target map[string]any) bool {
	options, ok := input["capabilityOptions"].(map[string]any)
	if !ok {
		return false
	}
	for key, value := range options {
		name := generation.CanonicalModelOptionName(capability, key)
		// auto/any 表示调用方不指定质量或图片分辨率；不能把它当作模型必须声明的
		// 枚举值，否则未列出 auto 的模型会被错误判定为参数不支持。
		if name == "quality" || name == "imageResolution" {
			if normalized, ok := value.(string); ok && (strings.EqualFold(strings.TrimSpace(normalized), "auto") || strings.EqualFold(strings.TrimSpace(normalized), "any")) {
				continue
			}
		}
		if capability == "image" {
			target[name] = value
		} else {
			target[name] = generation.NormalizeModelRequestOption(name, value)
		}
	}
	return true
}
func applyConfigIntentOptions(input map[string]any, capability string, target map[string]any) {
	if config, ok := input["config"].(map[string]any); ok {
		if capability == "image" {
			if parameters, ok := config["imageParameters"].(map[string]any); ok {
				for name, value := range parameters {
					target[name] = value
				}
				return
			}
		}
		for key, value := range config {
			switch key {
			case "channelId", "apiFormat", "interfaceType", "baseUrl", "apiKey", "secretKey", "headers", "model", "capabilityConfig":
				continue
			default:
				canonical := generation.CanonicalCapabilityOptionName(key)
				if generation.IsCapabilityOptionFor(capability, canonical) && value != nil && strings.TrimSpace(fmt.Sprint(value)) != "" {
					target[canonical] = generation.NormalizeModelRequestOption(canonical, value)
				}
			}
		}
	}
}
