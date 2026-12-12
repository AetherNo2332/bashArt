package application

import (
	"maps"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
)

func (r *SystemSelection) resolveSystemChannelModelSelection(access *logicalmodel.Access, input map[string]any, taskType string, operation string, prep ...*Preparation) (map[string]any, error) {
	config, channel, channelModel, state, err := r.loadSystemChannelSelection(access, input)
	if err != nil {
		return input, err
	}

	nextConfig := systemConfig(input, config, channelModel.Capability)
	capabilityConfig, err := r.normalizedCapability(channelModel, state)
	if err != nil {
		return input, kernel.InvalidModelSelection("指定的模型能力配置无效，请联系管理员")
	}
	legacyImageResolutionTier, err := normalizeSystemScreen(channelModel, capabilityConfig, nextConfig)
	if err != nil {
		return input, err
	}
	// 只有真实能力配置声明过的参数才能进入路由意图。客户端 config 可能保留
	// 旧模型的质量/分辨率值；若直接重新汇总，会把已关闭的参数误报为“不支持”。
	capabilitySpec, err := systemCapabilitySpec(channelModel, capabilityConfig)
	if err != nil {
		return input, err
	}
	generation.ApplyChannelCapabilityDefaults(nextConfig, channelModel.Capability, capabilityConfig)
	if err := resolveSystemImageParameters(input, nextConfig, capabilityConfig, capabilitySpec); err != nil {
		return input, err
	}
	intent := systemSelectionIntent(input, nextConfig, channelModel.Capability, capabilitySpec, taskType, operation)
	if err := validateSystemIntent(channelModel, capabilitySpec, intent); err != nil {
		return input, err
	}

	pricingIntent := systemPricingIntent(channelModel, capabilityConfig, nextConfig, intent, legacyImageResolutionTier)
	priceTier, err := systemPriceTier(channelModel, capabilitySpec, pricingIntent, intent)
	if err != nil {
		return input, err
	}

	applySystemProviderSelection(nextConfig, channel, channelModel, priceTier)
	recordPreparedSystemChannel(*channel, channelModel, state, prep...)
	return input, nil
}

// Canonical options are shared by routing, billing and the provider request.
func systemSelectionIntent(input, nextConfig map[string]any, capability string, capabilitySpec *generation.CapabilitySpec, taskType, operation string) logicalmodel.Intent {
	input["config"] = nextConfig
	var declaredOptions map[string]generation.OptionConstraint
	if capabilitySpec != nil {
		declaredOptions = capabilitySpec.Options
	}
	input["capabilityOptions"] = capabilityOptionsFromConfig(capability, nextConfig, declaredOptions)

	intent := logicalmodel.IntentFromTaskInput(input, taskType, operation)
	if capabilitySpec != nil && generation.NormalizeCapability(intent.Capability) == "image" {
		intent = logicalmodel.NormalizeImageSizeIntent(*capabilitySpec, intent)
		input["capabilityOptions"] = maps.Clone(intent.Options)
		for key, value := range intent.Options {
			if generation.IsProviderCapabilityOption(key) {
				nextConfig[key] = providerConfigOptionValue(value)
			}
		}
	}
	return intent
}

func applySystemProviderSelection(nextConfig map[string]any, channel *model.ModelChannel, channelModel *model.ChannelModel, priceTier *model.ChannelModelPriceTier) {
	nextConfig["channelId"] = channel.ID
	nextConfig["model"] = channelModel.ModelKey
	nextConfig["channelModelKey"] = channelModel.ModelKey
	nextConfig["priceTierId"] = priceTier.ID
	nextConfig["providerModelKey"] = kernel.FirstNonEmpty(priceTier.ProviderModelKey, channelModel.ProviderModelKey, channelModel.ModelKey)
	nextConfig["interfaceType"], nextConfig["apiFormat"] = string(channelModel.Protocol), generation.ChannelAPIFormatForProtocol(channel.APIFormat, channelModel.Protocol)
}
