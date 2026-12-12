package service

import (
	"yingce/backend/internal/announcement"
	"yingce/backend/internal/appearance"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/outbound"
	"yingce/backend/internal/payment"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/plugincenter"
	"yingce/backend/internal/policysettings/secret"
	projectapplication "yingce/backend/internal/project/application"
	"yingce/backend/internal/providercatalog"
	taskmod "yingce/backend/internal/task"
	workflowtools "yingce/backend/internal/tools/workflow"
)

const (
	TaskRouteLogicalModel  = taskmod.TaskRouteLogicalModel
	TaskRouteSystemChannel = taskmod.TaskRouteSystemChannel
	TaskRouteCustomChannel = taskmod.TaskRouteCustomChannel
	TaskRouteWorkflow      = taskmod.TaskRouteWorkflow

	CodeStorageReadOnly                = kernel.CodeStorageReadOnly
	ReasonStorageCapacity              = kernel.ReasonStorageCapacityExceeded
	ReasonStorageReadOnly              = kernel.ReasonStorageReadOnly
	ReasonDramaBudget                  = kernel.ReasonDramaBudgetExhausted
	ReasonDramaSegmentChanged          = kernel.ReasonDramaSegmentChanged
	ReasonDramaEpisodeConfirmRequired  = kernel.ReasonDramaEpisodeConfirmRequired
	ReasonAgentInterjectionRunFinished = kernel.ReasonAgentInterjectionRunFinished
	ReasonAgentInterjectionDelivered   = kernel.ReasonAgentInterjectionDelivered
	ReasonAgentRunStateBusy            = kernel.ReasonAgentRunStateBusy
	EncryptedSettingPrefix             = secret.EncryptedSettingPrefix
	MaxProfileAvatarBytes              = auth.MaxProfileAvatarBytes
	AgentAvatarBundleMaxBytes          = appearance.AgentAvatarBundleMaxBytes
	Live2DMaxBytes                     = appearance.Live2DMaxBytes
	AnnouncementImageMaxBytes          = announcement.AnnouncementImageMaxBytes
	AppearanceAssetDarkLogo            = appearance.AssetDarkLogo
	AppearanceAssetLogo                = appearance.AssetLogo
	AppearanceAssetPoster              = appearance.AssetPoster
	AppearanceAssetVideo               = appearance.AssetVideo
	AssetSourceCanvas                  = projectapplication.AssetSourceCanvas
	AssetSourceUploaded                = projectapplication.AssetSourceUploaded
	CodeBadGateway                     = kernel.CodeBadGateway
	CodeConflict                       = kernel.CodeConflict
	CodeForbidden                      = kernel.CodeForbidden
	CodeIdempotencyConflict            = kernel.CodeIdempotencyConflict
	CodeInternal                       = kernel.CodeInternal
	CodeInvalidArgument                = kernel.CodeInvalidArgument
	CodeNotFound                       = kernel.CodeNotFound
	CodeOK                             = kernel.CodeOK
	CodeQuotaExceeded                  = kernel.CodeQuotaExceeded
	CodeRateLimited                    = kernel.CodeRateLimited
	CodeTimeout                        = kernel.CodeTimeout
	CodeTooManyRequests                = kernel.CodeTooManyRequests
	CodeUnauthorized                   = kernel.CodeUnauthorized
	CodeUnavailable                    = kernel.CodeUnavailable
	CreditScale                        = billing.CreditScale
	CustomRelayHeadersHeader           = outbound.CustomRelayHeadersHeader
	DefaultOutboundUserAgent           = outbound.DefaultOutboundUserAgent
	DrawingEngineExcalidraw            = appearance.DrawingEngineExcalidraw
	DrawingEngineTldraw                = appearance.DrawingEngineTldraw
	ErrCodeInvalidModelSelection       = kernel.ErrCodeInvalidModelSelection
	ErrCodeModelCapabilityNotSupported = kernel.ErrCodeModelCapabilityNotSupported
	ErrCodeModelCatalogMismatch        = kernel.ErrCodeModelCatalogMismatch
	ErrCodeModelPriceNotConfigured     = kernel.ErrCodeModelPriceNotConfigured
	ErrCodeModelRouteUnavailable       = kernel.ErrCodeModelRouteUnavailable
	ErrCodeProviderRequestFailed       = kernel.ErrCodeProviderRequestFailed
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
	ModelCatalogSourceSystem           = providercatalog.ModelCatalogSourceSystem
	PaymentPluginAlipayPage            = payment.PluginAlipayPage
	PaymentPluginWeChatNative          = payment.PluginWeChatNative
	PaymentProviderAlipay              = payment.ProviderAlipay
	PaymentProviderWeChat              = payment.ProviderWeChat
	PluginAIArtCritique                = plugincenter.PluginAIArtCritique
	PluginConfigurationNone            = plugincenter.PluginConfigurationNone
	PluginConfigurationSystem          = plugincenter.PluginConfigurationSystem
	PluginConfigurationUser            = plugincenter.PluginConfigurationUser
	PluginEagleAssetConnector          = plugincenter.PluginEagleAssetConnector
	PluginKindApplication              = plugincenter.PluginKindApplication
	PluginKindPayment                  = plugincenter.PluginKindPayment
	PluginKindProtocol                 = plugincenter.PluginKindProtocol
	PluginMediaConversion              = plugincenter.PluginMediaConversion
	PluginOriginOfficial               = plugincenter.PluginOriginOfficial
	PluginOriginSystem                 = plugincenter.PluginOriginSystem
	PluginOriginUploaded               = plugincenter.PluginOriginUploaded
	PluginPortraitClearance            = plugincenter.PluginPortraitClearance
	PluginPromptOptimizer              = plugincenter.PluginPromptOptimizer
	PluginScopeSystem                  = plugincenter.PluginScopeSystem
	PluginScopeUser                    = plugincenter.PluginScopeUser
	ReasonBadGateway                   = kernel.ReasonBadGateway
	ReasonUpstreamDNSFailed            = kernel.ReasonUpstreamDNSFailed
	ReasonConflict                     = kernel.ReasonConflict
	ReasonProjectNameConflict          = kernel.ReasonProjectNameConflict
	ReasonFailedPrecondition           = kernel.ReasonFailedPrecondition
	ReasonForbidden                    = kernel.ReasonForbidden
	ReasonInternal                     = kernel.ReasonInternal
	ReasonInvalidArgument              = kernel.ReasonInvalidArgument
	ReasonNotFound                     = kernel.ReasonNotFound
	ReasonQuotaExceeded                = kernel.ReasonQuotaExceeded
	ReasonRateLimited                  = kernel.ReasonRateLimited
	ReasonTimeout                      = kernel.ReasonTimeout
	ReasonUnauthorized                 = kernel.ReasonUnauthorized
	ReasonUnavailable                  = kernel.ReasonUnavailable
	SessionCookieName                  = auth.SessionCookieName
	WorkflowPluginRunningHub           = workflowtools.WorkflowPluginRunningHub
)
