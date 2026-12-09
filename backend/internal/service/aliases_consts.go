package service

import (
	"yingce/backend/internal/app"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/platform"
)

const (
	AgentAvatarBundleMaxBytes          = app.AgentAvatarBundleMaxBytes
	Live2DMaxBytes                     = app.Live2DMaxBytes
	AnnouncementImageMaxBytes          = app.AnnouncementImageMaxBytes
	AppearanceAssetDarkLogo            = app.AppearanceAssetDarkLogo
	AppearanceAssetLogo                = app.AppearanceAssetLogo
	AppearanceAssetPoster              = app.AppearanceAssetPoster
	AppearanceAssetVideo               = app.AppearanceAssetVideo
	AssetSourceCanvas                  = app.AssetSourceCanvas
	AssetSourceUploaded                = app.AssetSourceUploaded
	CodeBadGateway                     = app.CodeBadGateway
	CodeConflict                       = app.CodeConflict
	CodeForbidden                      = app.CodeForbidden
	CodeIdempotencyConflict            = app.CodeIdempotencyConflict
	CodeInternal                       = app.CodeInternal
	CodeInvalidArgument                = app.CodeInvalidArgument
	CodeNotFound                       = app.CodeNotFound
	CodeOK                             = app.CodeOK
	CodeQuotaExceeded                  = app.CodeQuotaExceeded
	CodeRateLimited                    = app.CodeRateLimited
	CodeTimeout                        = app.CodeTimeout
	CodeTooManyRequests                = app.CodeTooManyRequests
	CodeUnauthorized                   = app.CodeUnauthorized
	CodeUnavailable                    = app.CodeUnavailable
	CreditScale                        = app.CreditScale
	CustomRelayHeadersHeader           = app.CustomRelayHeadersHeader
	DefaultOutboundUserAgent           = app.DefaultOutboundUserAgent
	DrawingEngineExcalidraw            = app.DrawingEngineExcalidraw
	DrawingEngineTldraw                = app.DrawingEngineTldraw
	ErrCodeInvalidModelSelection       = app.ErrCodeInvalidModelSelection
	ErrCodeModelCapabilityNotSupported = app.ErrCodeModelCapabilityNotSupported
	ErrCodeModelCatalogMismatch        = app.ErrCodeModelCatalogMismatch
	ErrCodeModelPriceNotConfigured     = app.ErrCodeModelPriceNotConfigured
	ErrCodeModelRouteUnavailable       = app.ErrCodeModelRouteUnavailable
	ErrCodeProviderRequestFailed       = app.ErrCodeProviderRequestFailed
	FeatureCredits                     = platform.FeatureCredits
	FeatureCustomChannels              = platform.FeatureCustomChannels
	FeatureFrontendModels              = platform.FeatureFrontendModels
	FeatureImageWorkbench              = platform.FeatureImageWorkbench
	FeaturePluginCenter                = platform.FeaturePluginCenter
	FeatureShortDrama                  = platform.FeatureShortDrama
	FeatureShortplay                   = platform.FeatureShortplay
	FeatureSystemPlugins               = platform.FeatureSystemPlugins
	FeatureInspirationSources          = platform.FeatureInspirationSources
	FeatureTaskCenter                  = platform.FeatureTaskCenter
	FeatureTimelineTranscription       = platform.FeatureTimelineTranscription
	FeatureVideoWorkbench              = platform.FeatureVideoWorkbench
	FeatureEcommerce                   = platform.FeatureEcommerce
	FeatureEcommerceVideo              = platform.FeatureEcommerceVideo
	ModelCatalogSourceSystem           = app.ModelCatalogSourceSystem
	PaymentPluginAlipayPage            = app.PaymentPluginAlipayPage
	PaymentPluginWeChatNative          = app.PaymentPluginWeChatNative
	PaymentProviderAlipay              = app.PaymentProviderAlipay
	PaymentProviderWeChat              = app.PaymentProviderWeChat
	PluginAIArtCritique                = app.PluginAIArtCritique
	PluginConfigurationNone            = app.PluginConfigurationNone
	PluginConfigurationSystem          = app.PluginConfigurationSystem
	PluginConfigurationUser            = app.PluginConfigurationUser
	PluginEagleAssetConnector          = app.PluginEagleAssetConnector
	PluginKindApplication              = app.PluginKindApplication
	PluginKindPayment                  = app.PluginKindPayment
	PluginKindProtocol                 = app.PluginKindProtocol
	PluginMediaConversion              = app.PluginMediaConversion
	PluginOriginOfficial               = app.PluginOriginOfficial
	PluginOriginSystem                 = app.PluginOriginSystem
	PluginOriginUploaded               = app.PluginOriginUploaded
	PluginPortraitClearance            = app.PluginPortraitClearance
	PluginPromptOptimizer              = app.PluginPromptOptimizer
	PluginScopeSystem                  = app.PluginScopeSystem
	PluginScopeUser                    = app.PluginScopeUser
	ReasonBadGateway                   = app.ReasonBadGateway
	ReasonUpstreamDNSFailed            = app.ReasonUpstreamDNSFailed
	ReasonConflict                     = app.ReasonConflict
	ReasonProjectNameConflict          = app.ReasonProjectNameConflict
	ReasonFailedPrecondition           = app.ReasonFailedPrecondition
	ReasonForbidden                    = app.ReasonForbidden
	ReasonInternal                     = app.ReasonInternal
	ReasonInvalidArgument              = app.ReasonInvalidArgument
	ReasonNotFound                     = app.ReasonNotFound
	ReasonQuotaExceeded                = app.ReasonQuotaExceeded
	ReasonRateLimited                  = app.ReasonRateLimited
	ReasonTimeout                      = app.ReasonTimeout
	ReasonUnauthorized                 = app.ReasonUnauthorized
	ReasonUnavailable                  = app.ReasonUnavailable
	SessionCookieName                  = auth.SessionCookieName
	WorkflowPluginRunningHub           = app.WorkflowPluginRunningHub
)
