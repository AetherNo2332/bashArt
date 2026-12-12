package channeladmin

import (
	"encoding/json"
	"time"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/provider/text"
	"yingce/backend/internal/providercatalog"
)

func (s *Runtime) normalizeModelCapabilityConfig(capability, protocolID string, input *generation.ModelCapabilityConfig) (*generation.ModelCapabilityConfig, error) {
	return s.normalizeModelCapabilityConfigForModel(capability, protocolID, "", input)
}

func (s *Runtime) normalizeModelCapabilityConfigForModel(capability, protocolID, modelName string, input *generation.ModelCapabilityConfig, registries ...*protocol.Registry) (*generation.ModelCapabilityConfig, error) {
	var registry *protocol.Registry
	if len(registries) > 0 {
		registry = registries[0]
	}
	return generation.NormalizeModelCapabilityConfigWith(capability, protocolID, modelName, input, generation.CapabilityNormalization{
		Registry: registry,
		NormalizeThinking: func(value *generation.TextThinkingConfig, protocolID string, maxTokens int) (*generation.TextThinkingConfig, error) {
			return normalizeThinking(value, text.WireForProtocol(protocolID, registry), maxTokens)
		},
		NormalizeScreenSpec: s.normalizeAutoDLVideoScreenSpec,
	})
}

func (s *Runtime) normalizedChannelModelCapability(channelModel *model.ChannelModel, registries ...*protocol.Registry) (*generation.ModelCapabilityConfig, error) {
	var record *providercatalog.CapabilityRecord
	if channelModel != nil {
		record = &providercatalog.CapabilityRecord{Capability: channelModel.Capability, ConfigJSON: channelModel.CapabilityConfigJSON, Protocol: string(channelModel.Protocol), ProviderModelKey: channelModel.ProviderModelKey, ModelKey: channelModel.ModelKey}
	}
	return providercatalog.NormalizedChannelModelCapability(record, s.normalizeModelCapabilityConfigForModel, registries...)
}

func applyChannelModelReferenceVideoBilling(item *model.ChannelModel, enabled *bool, capability string, tiers []model.ChannelModelPriceTier) error {
	if enabled != nil {
		item.ReferenceVideoBilling = *enabled
	}
	if capability != "video" {
		item.ReferenceVideoBilling = false
	}
	return validateReferenceVideoTierPrices(item.ReferenceVideoBilling, tiers)
}

func (s *Runtime) syncChannelModelNames(channel *model.ModelChannel) error {
	return s.repo.SyncChannelModelNames(channel.ID, time.Now())
}

func (s *Runtime) normalizeAutoDLVideoScreenSpec(profile *generation.VideoCapabilityConfig, modelName string) (*generation.VideoCapabilityConfig, error) {
	raw, err := json.Marshal(profile)
	if err != nil {
		return nil, err
	}
	updated, err := s.ports.ScreenSpec.NormalizeVideoScreenSpec(raw, modelName)
	if err != nil {
		return nil, err
	}
	var result *generation.VideoCapabilityConfig
	if err := decodeSnapshot(updated, &result); err != nil {
		return nil, err
	}
	if result == nil {
		return nil, ErrRuntimeUnavailable
	}
	return result, nil
}

func normalizeThinking(value *generation.TextThinkingConfig, wire string, maxTokens int) (*generation.TextThinkingConfig, error) {
	out, err := text.NormalizeConfig(value, wire, maxTokens)
	if validation, ok := err.(*text.ValidationError); ok {
		return nil, kernel.BadAuthRequest(validation.Message)
	}
	return out, err
}
