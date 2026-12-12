package channeladmin

import (
	"encoding/json"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/outbound"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/provider"
)

type OutboundHeader = outbound.OutboundHeader
type AuthError = kernel.AppError
type providerHTTPError = provider.HTTPError
type providerError = provider.UpstreamError
type ImageCapabilityConfig = generation.ImageCapabilityConfig
type VideoCapabilityConfig = generation.VideoCapabilityConfig

var uniqueNonEmpty = kernel.UniqueNonEmpty
var DecodeModelCapabilityConfig = generation.DecodeModelCapabilityConfig
var ParseOutboundHeadersJSON = outbound.ParseOutboundHeadersJSONForAPI
var NormalizeOutboundHeaders = outbound.NormalizeOutboundHeadersForAPI
var ApplyOutboundHeaders = outbound.ApplyOutboundHeaders
var ValidateOutboundURL = outbound.ValidateOutboundURLForAPI
var apiURL = provider.APIURL
var providerUserFacingErrorMessage = provider.UserFacingErrorMessage
var imageParameterDefaults = generation.ImageParameterDefaults
var applyImageParameterValues = generation.ApplyImageParameterValues
var videoDurationSupported = generation.VideoDurationSupported
var normalizeLegacyImageResolutionConfig = generation.NormalizeLegacyImageResolutionConfig
var containsCapabilityString = generation.ContainsCapabilityString
var legacyImageResolutionProtocol = generation.LegacyImageResolutionProtocol
var normalizeModelRequestOption = generation.NormalizeModelRequestOption

func (s *Runtime) appendAdminAudit(actor *model.User, action, targetType, targetID, summary string, metadata any) error {
	if actor == nil {
		return kernel.Unauthorized("请先登录")
	}
	raw, err := jsonMarshalMetadata(metadata)
	if err != nil {
		return err
	}
	return s.ports.Store.AppendChannelAudit(AuditRecord{ActorID: actor.ID, Action: action, TargetType: targetType, TargetID: targetID, Summary: summary, Metadata: raw})
}
func jsonMarshalMetadata(value any) (json.RawMessage, error) {
	if value == nil {
		return nil, nil
	}
	return json.Marshal(value)
}

func (s *Runtime) validateCreditCostPricing(capability, mode string, cost model.CreditCostPricing) error {
	return s.ports.Pricing.ValidateCreditCostPricing(capability, mode, cost)
}
func (s *Runtime) validateTokenPrices(capability string, input, output, cached, write int64) error {
	return s.ports.Pricing.ValidateTokenPrices(capability, input, output, cached, write)
}

func (s *Runtime) validateImageParameterPriceSelector(parameters []protocol.ImageParameter, selector map[string]string) error {
	raw, err := json.Marshal(selector)
	if err != nil {
		return err
	}
	schema, err := json.Marshal(parameters)
	if err != nil {
		return err
	}
	updated, err := s.ports.Pricing.ValidateImagePriceSelector(schema, raw)
	if err != nil {
		return err
	}
	var values map[string]string
	if err := decodeSnapshot(updated, &values); err != nil {
		return err
	}
	clear(selector)
	for key, value := range values {
		selector[key] = value
	}
	return nil
}
