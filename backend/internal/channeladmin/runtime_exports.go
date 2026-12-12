package channeladmin

import (
	"encoding/json"
	"net/http"
	"net/url"
	"time"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/outbound"
	"yingce/backend/internal/protocol"
)

func (s *Runtime) SyncChannelModelNames(channelID string) error {
	if s == nil || s.repo == nil {
		return ErrRuntimeUnavailable
	}
	return s.repo.SyncChannelModelNames(channelID, time.Now())
}

func (s *Runtime) NormalizeChannelModelPriceTiersRaw(raw json.RawMessage, capability string, protocolID model.ChannelInterfaceType, fallback string) (json.RawMessage, error) {
	if s == nil || s.repo == nil {
		return nil, ErrRuntimeUnavailable
	}
	var req ChannelModelRequest
	if err := decodeSnapshot(raw, &req); err != nil {
		return nil, err
	}
	tiers, err := s.normalizeChannelModelPriceTiers(req, capability, protocolID, fallback)
	if err != nil {
		return nil, err
	}
	// Tiers contain json-hidden cost and selector truth; use the same store wire.
	raw, err = encodeModels([]model.ChannelModel{{PriceTiers: tiers}})
	return raw, err
}

func (s *Runtime) ValidateChannelModelTierCapabilitiesRaw(raw json.RawMessage, config, capability, protocolID string) error {
	if s == nil || nilRuntimePort(s.ports.Pricing) {
		return ErrRuntimeUnavailable
	}
	rows, err := decodeModels(raw, nil)
	if err != nil {
		return err
	}
	if len(rows) != 1 {
		return ErrRuntimeUnavailable
	}
	return s.validateChannelModelTierCapabilities(rows[0].PriceTiers, config, capability, protocolID)
}

func (s *Runtime) NormalizedChannelModelCapabilityRaw(raw json.RawMessage, registry *protocol.Registry) (json.RawMessage, error) {
	if s == nil || s.protocolRegistry() == nil {
		return nil, ErrRuntimeUnavailable
	}
	var snapshot *modelSnapshot
	if err := decodeSnapshot(raw, &snapshot); err != nil {
		return nil, err
	}
	var item *model.ChannelModel
	if snapshot != nil {
		record := snapshot.record()
		item = &record
	}
	config, err := s.normalizedChannelModelCapability(item, registry)
	if err != nil {
		return nil, err
	}
	return json.Marshal(config)
}

func (s *Runtime) ValidateChannelOutboundURL(value string) (*url.URL, error) {
	return outbound.ValidateOutboundURLForAPI(value)
}

func (s *Runtime) OutboundHTTPClientForChannel(timeout time.Duration, _ *url.URL, proxyURL string) *http.Client {
	return outbound.OutboundHTTPClientWithProxy(timeout, proxyURL)
}

func ChannelFromRequest(req ChannelInput, channel model.ModelChannel) (model.ModelChannel, error) {
	return (&Service{}).channelFromRequest(req, channel)
}

var MergeChannelRequest = mergeChannelRequest
var ValidateChannelSortOrder = validateChannelSortOrder
var ChannelModelCatalogKey = channelModelCatalogKey
var ProtocolCapabilityFromMetadata = protocolCapabilityFromMetadata
var SupportsTokenBilling = supportsTokenBilling
var NormalizeChannelModelTierResolution = normalizeChannelModelTierResolution

var DecodeCapability = generation.DecodeModelCapabilityConfig

var ValidateReferenceVideoTierPrices = validateReferenceVideoTierPrices

func (s *Runtime) NormalizeCapabilityRaw(capability, protocolID, modelKey string, raw json.RawMessage) (json.RawMessage, error) {
	if s == nil || s.protocolRegistry() == nil {
		return nil, ErrRuntimeUnavailable
	}
	var input *generation.ModelCapabilityConfig
	if err := decodeSnapshot(raw, &input); err != nil {
		return nil, err
	}
	result, err := s.normalizeModelCapabilityConfigForModel(capability, protocolID, modelKey, input, s.protocolRegistry())
	if err != nil {
		return nil, err
	}
	return json.Marshal(result)
}

func (s *Runtime) NormalizeTierSelectorRaw(capability string, raw json.RawMessage) (json.RawMessage, error) {
	var req ChannelModelPriceTierRequest
	if err := decodeSnapshot(raw, &req); err != nil {
		return nil, err
	}
	selector, resolution, seconds, err := s.normalizeChannelModelTierSelector(capability, req)
	if err != nil {
		return nil, err
	}
	return json.Marshal(struct {
		Selector     map[string]string
		Resolution   string
		VideoSeconds int
	}{selector, resolution, seconds})
}
