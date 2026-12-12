package application

import (
	"encoding/json"
	"strings"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
)

func (r *SystemSelection) loadSystemChannelSelection(access *logicalmodel.Access, input map[string]any) (map[string]any, *model.ModelChannel, *model.ChannelModel, json.RawMessage, error) {
	config, ok := input["config"].(map[string]any)
	if !ok {
		return nil, nil, nil, nil, kernel.InvalidModelSelection("缺少模型配置")
	}

	channelID := strings.TrimSpace(stringValue(config["channelId"]))
	modelKey := strings.TrimPrefix(strings.TrimSpace(stringValue(config["model"])), "models/")

	if channelID == "" || modelKey == "" {
		return nil, nil, nil, nil, kernel.InvalidModelSelection("必须指定系统渠道和模型")
	}

	channel, err := r.store.SystemChannel(channelID)
	if err != nil {
		return nil, nil, nil, nil, kernel.InvalidModelSelection("指定的渠道不存在")
	}
	if channel == nil || !channel.Enabled || channel.Scope != model.ChannelScopeSystem {
		return nil, nil, nil, nil, kernel.InvalidModelSelection("指定的渠道不可用")
	}
	if access == nil || access.AllowsChannel == nil || !access.AllowsChannel(channelID) {
		return nil, nil, nil, nil, kernel.ModelCatalogMismatch("当前账号分组无权使用该模型，请刷新后重新选择")
	}

	channelModel, state, err := r.channelModel(channelID, modelKey)
	if err != nil {
		return nil, nil, nil, nil, kernel.InvalidModelSelection("指定的模型不存在")
	}
	if !channelModel.Enabled {
		return nil, nil, nil, nil, kernel.InvalidModelSelection("指定的模型已停用")
	}
	if channelModel.Protocol == "" {
		return nil, nil, nil, nil, kernel.InvalidModelSelection("指定的模型未配置请求协议")
	}

	return config, channel, channelModel, state, nil
}
func systemCapabilitySpec(channelModel *model.ChannelModel, capabilityConfig *generation.ModelCapabilityConfig) (*generation.CapabilitySpec, error) {
	var capabilitySpec *generation.CapabilitySpec
	if generation.NormalizeCapability(channelModel.Capability) != "audio" {
		spec, specErr := generation.CapabilitySpecFromModelCapabilityConfig(capabilityConfig, channelModel.Capability)
		if specErr != nil {
			return nil, kernel.InvalidModelSelection("指定的模型能力配置无效，请联系管理员")
		}
		capabilitySpec = &spec
	}

	return capabilitySpec, nil
}
func validateSystemIntent(channelModel *model.ChannelModel, capabilitySpec *generation.CapabilitySpec, intent logicalmodel.Intent) error {
	if generation.NormalizeCapability(intent.Capability) != generation.NormalizeCapability(channelModel.Capability) {
		return kernel.ModelCapabilityNotSupported("所选模型与任务能力不匹配")
	}
	if generation.NormalizeCapability(channelModel.Capability) != "audio" {
		if capabilitySpec == nil {
			return kernel.InvalidModelSelection("指定的模型能力配置无效，请联系管理员")
		}
		if match := logicalmodel.MatchCapability(*capabilitySpec, intent); !match.Matched {
			return logicalmodel.CapabilityMismatchError(match)
		}
	}

	return nil
}
func systemPriceTier(channelModel *model.ChannelModel, capabilitySpec *generation.CapabilitySpec, pricingIntent, intent logicalmodel.Intent) (*model.ChannelModelPriceTier, error) {
	var pricingSpecs []generation.CapabilitySpec
	if capabilitySpec != nil {
		pricingSpecs = append(pricingSpecs, *capabilitySpec)
	}
	priceTier := logicalmodel.PriceTierForIntent(*channelModel, pricingIntent, pricingSpecs...)
	if priceTier == nil {
		priceTier = logicalmodel.PriceTierForIntent(*channelModel, intent, pricingSpecs...)
	}
	if priceTier == nil || !billing.ValidatePriceTierPrice(priceTier, channelModel.Capability, channelModel.Protocol) {
		return nil, kernel.ModelPriceNotConfigured("指定的模型未配置当前规格的有效价格")
	}

	return priceTier, nil
}
