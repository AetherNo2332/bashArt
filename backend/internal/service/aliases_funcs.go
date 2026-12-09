package service

import (
	"yingce/backend/internal/app"
	"yingce/backend/internal/appearance"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/outbound"
	"yingce/backend/internal/payment"
	"yingce/backend/internal/platform"
	projectapplication "yingce/backend/internal/project/application"
	"yingce/backend/internal/provider"
	providertext "yingce/backend/internal/provider/text"
	timelineapplication "yingce/backend/internal/timeline/application"
	workflowapplication "yingce/backend/internal/tools/workflow/application"
	"yingce/backend/internal/transcode"
)

var (
	NormalizeModelCapabilityConfig             = provider.NormalizeModelCapabilityConfig
	NormalizeModelCapabilityConfigForModel     = provider.NormalizeModelCapabilityConfigForModel
	StorageCapacityExceeded                    = kernel.StorageCapacityExceeded
	RenderFFmpegBinary                         = timelineapplication.RenderFFmpegBinary
	ProbeHasAudioStream                        = timelineapplication.ProbeHasAudioStream
	ErrTaskPrincipalUnavailable                = app.ErrTaskPrincipalUnavailable
	ErrTaskPrincipalAccount                    = app.ErrTaskPrincipalAccount
	ErrPlaybackNotReady                        = transcode.ErrPlaybackNotReady
	AllowedPrivateUpstreamHost                 = outbound.AllowedPrivateUpstreamHost
	AppearanceAssetMaxBytes                    = appearance.AssetMaxBytes
	ApplyDefaultOutboundHeaders                = outbound.ApplyDefaultOutboundHeaders
	ApplyOutboundHeaders                       = outbound.ApplyOutboundHeaders
	BadAuthRequest                             = kernel.BadAuthRequest
	CapabilitySpecFromModelCapabilityConfig    = generation.CapabilitySpecFromModelCapabilityConfig
	ChannelAPIURL                              = provider.APIURL
	ChannelAPIURLForProtocol                   = provider.APIURLForProtocol
	ChannelSlotFailureDetails                  = platform.ChannelSlotFailureDetails
	ComputePriceConfigured                     = billing.ComputePriceConfigured
	ComputeTierPriceConfigured                 = billing.ComputeTierPriceConfigured
	CustomRelayHTTPClient                      = outbound.CustomRelayHTTPClient
	DecodeCapabilitySpec                       = generation.DecodeCapabilitySpec
	DecodeModelCapabilityConfig                = generation.DecodeModelCapabilityConfig
	DecodeRelayOutboundHeaders                 = outbound.DecodeRelayOutboundHeadersForAPI
	DefaultImageCapabilityConfig               = generation.DefaultImageCapabilityConfig
	DefaultModelCapabilityConfig               = generation.DefaultModelCapabilityConfig
	DefaultModelCapabilityConfigForModel       = generation.DefaultModelCapabilityConfigForModel
	EncodeOutboundHeadersJSON                  = outbound.EncodeOutboundHeadersJSONForAPI
	EnsureChatCompletionStreamUsageRequest     = providertext.EnsureChatCompletionStreamUsageRequest
	Forbidden                                  = kernel.Forbidden
	FormatModelError                           = kernel.FormatModelError
	GetModelErrorCode                          = kernel.GetModelErrorCode
	HasValidPrice                              = billing.HasValidPrice
	InvalidModelSelection                      = kernel.InvalidModelSelection
	IsModelError                               = kernel.IsModelError
	IsProjectNotFound                          = projectapplication.IsProjectNotFound
	MatchCapability                            = logicalmodel.MatchCapability
	ModelCapabilityNotSupported                = kernel.ModelCapabilityNotSupported
	ModelCatalogMismatch                       = kernel.ModelCatalogMismatch
	ModelPriceNotConfigured                    = kernel.ModelPriceNotConfigured
	ModelRequestIntentFromTaskInput            = logicalmodel.IntentFromTaskInput
	ModelRouteUnavailable                      = kernel.ModelRouteUnavailable
	New                                        = app.New
	NewAppError                                = kernel.NewAppError
	NewModelError                              = kernel.NewModelError
	NormalizeCapabilitySpec                    = generation.NormalizeCapabilitySpec
	NormalizeOutboundHeaders                   = outbound.NormalizeOutboundHeadersForAPI
	NotFound                                   = kernel.NotFound
	OutboundHTTPClient                         = outbound.OutboundHTTPClient
	OutboundHTTPClientWithProxy                = outbound.OutboundHTTPClientWithProxy
	ParseOutboundHeadersJSON                   = outbound.ParseOutboundHeadersJSONForAPI
	PaymentNotificationResponseFor             = payment.PaymentNotificationResponseFor
	PaymentNotificationResponseForWithRegistry = payment.NotificationResponseForWithRegistry
	ProviderRequestFailed                      = kernel.ProviderRequestFailed
	QuotaExceeded                              = kernel.QuotaExceeded
	RateLimited                                = kernel.RateLimited
	ReasonForStatus                            = kernel.ReasonForStatus
	SanitizeAPICallPayload                     = platform.SanitizeAPICallPayload
	StreamUsageOptionRejectedResponse          = providertext.StreamUsageOptionRejectedResponse
	SystemProxyChatCompletionPath              = provider.SystemProxyChatCompletionPath
	Unauthorized                               = kernel.Unauthorized
	ValidateCapabilitySpec                     = generation.ValidateCapabilitySpec
	ValidateChannelModelPrice                  = billing.ValidateChannelModelPrice
	ValidateCustomRelayURL                     = outbound.ValidateCustomRelayURLForAPI
	ValidateProxyURL                           = outbound.ValidateProxyURLForAPI
	ValidateLogicalModelPrice                  = billing.ValidateLogicalModelPrice
	ValidateOutboundHost                       = outbound.ValidateOutboundHostForAPI
	ValidateOutboundURL                        = outbound.ValidateOutboundURLForAPI
	ValidatePriceTierPrice                     = billing.ValidatePriceTierPrice
	ValidateThinkingLevelRequest               = providertext.ValidateThinkingLevelRequest
	ValidateWorkflowProviderConfigRaw          = workflowapplication.ValidateWorkflowProviderConfigRaw
	WrapAppError                               = kernel.WrapAppError
)
