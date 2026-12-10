package provider

import (
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/provider/text"
	"yingce/backend/internal/providercatalog"
)

func NormalizeModelCapabilityConfig(capability, protocolID string, input *generation.ModelCapabilityConfig) (*generation.ModelCapabilityConfig, error) {
	return NormalizeModelCapabilityConfigForModel(capability, protocolID, "", input)
}
func NormalizeModelCapabilityConfigForModel(capability, protocolID, modelName string, input *generation.ModelCapabilityConfig, registries ...*protocol.Registry) (*generation.ModelCapabilityConfig, error) {
	var registry *protocol.Registry
	if len(registries) > 0 {
		registry = registries[0]
	}
	return NormalizeModelCapabilityConfigWith(capability, protocolID, modelName, input, registry, nil)
}

// NormalizeModelCapabilityConfigWith receives package I/O from the composition root.
func NormalizeModelCapabilityConfigWith(capability, protocolID, modelName string, input *generation.ModelCapabilityConfig, registry *protocol.Registry, screenSpec func(*generation.VideoCapabilityConfig, string) (*generation.VideoCapabilityConfig, error)) (*generation.ModelCapabilityConfig, error) {
	return generation.NormalizeModelCapabilityConfigWith(capability, protocolID, modelName, input, generation.CapabilityNormalization{
		Registry: registry, NormalizeThinking: func(value *generation.TextThinkingConfig, id string, max int) (*generation.TextThinkingConfig, error) {
			next, err := text.NormalizeConfig(value, text.WireForProtocol(id, registry), max)
			if validation, ok := err.(*text.ValidationError); ok {
				return nil, kernel.BadAuthRequest(validation.Message)
			}
			return next, err
		}, NormalizeScreenSpec: screenSpec,
	})
}
func NormalizedChannelModelCapability(item *model.ChannelModel, registries ...*protocol.Registry) (*generation.ModelCapabilityConfig, error) {
	var record *providercatalog.CapabilityRecord
	if item != nil {
		record = &providercatalog.CapabilityRecord{Capability: item.Capability, ConfigJSON: item.CapabilityConfigJSON, Protocol: string(item.Protocol), ProviderModelKey: item.ProviderModelKey, ModelKey: item.ModelKey}
	}
	return providercatalog.NormalizedChannelModelCapability(record, NormalizeModelCapabilityConfigForModel, registries...)
}
