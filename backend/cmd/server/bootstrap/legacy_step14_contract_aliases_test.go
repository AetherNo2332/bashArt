package bootstrap

// Compatibility names for legacy same-package tests. Rules remain in their owners.
import (
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/providercatalog"
)

type (
	modelHostLogicalWire         = logicalmodel.StateLogicalWire
	modelHostRevisionWire        = logicalmodel.StateRevisionWire
	modelHostRoutedWire          = logicalmodel.StateRoutedWire
	modelHostChannelWire         = logicalmodel.StateChannelWire
	modelHostTierWire            = logicalmodel.StateTierWire
	cachedLogicalModel           = logicalmodel.CachedLogicalModel
	cachedLogicalRoute           = logicalmodel.CachedLogicalRoute
	routeCatalogSnapshot         = logicalmodel.CatalogSnapshot
	CapabilityImageSize          = generation.CapabilityImageSize
	CapabilityImageSizePreset    = generation.CapabilityImageSizePreset
	ImageReferenceConfig         = generation.ImageReferenceConfig
	ImageResolutionConfig        = generation.ImageResolutionConfig
	ImageSizePreset              = generation.ImageSizePreset
	InputConstraint              = generation.InputConstraint
	LogicalModelRequest          = logicalmodel.LogicalModelRequest
	LogicalRouteRequest          = logicalmodel.LogicalRouteRequest
	OptionConstraint             = generation.OptionConstraint
	ParameterSupport             = generation.ParameterSupport
	PublicChannelCatalog         = providercatalog.PublicChannelCatalog
	PublicChannelModel           = providercatalog.PublicChannelModel
	TextCapabilityConfig         = generation.TextCapabilityConfig
	TextReferenceConfig          = generation.TextReferenceConfig
	VideoBooleanConfig           = generation.VideoBooleanConfig
	VideoDurationConfig          = generation.VideoDurationConfig
	VideoProcessingConfig        = generation.VideoProcessingConfig
	VideoReferenceConfig         = generation.VideoReferenceConfig
	VideoScreenSpecConfig        = generation.VideoScreenSpecConfig
	modelCapabilityArgumentError = generation.CapabilityArgumentError
)

const (
	DefaultVideoProcessingMaxSourceSeconds = generation.DefaultVideoProcessingMaxSourceSeconds
	DefaultVideoPromptMaxChars             = generation.DefaultVideoPromptMaxChars
	ModelCatalogSourceSystem               = providercatalog.ModelCatalogSourceSystem
	PublicModelAvailabilityInsufficient    = providercatalog.PublicModelAvailabilityInsufficient
	PublicModelAvailabilityNoData          = providercatalog.PublicModelAvailabilityNoData
	PublicModelAvailabilityReady           = providercatalog.PublicModelAvailabilityReady
	VideoProcessingFPSKeepSource           = generation.VideoProcessingFPSKeepSource
	VideoProcessingFPSUserSelect           = generation.VideoProcessingFPSUserSelect
	VideoProcessingOperationEnhance        = generation.VideoProcessingOperationEnhance
)

var (
	decodeModelHostJSON                     = logicalmodel.DecodeStateJSON
	decodeModelHostRouted                   = logicalmodel.DecodeRoutedState
	decodeModelHostCatalog                  = logicalmodel.DecodeCatalogState
	modelHostRoutedFromWire                 = logicalmodel.RoutedFromState
	modelHostChannelFromWire                = logicalmodel.ChannelModelFromState
	modelHostTierFromWire                   = logicalmodel.PriceTierFromState
	CapabilitySpecFromModelCapabilityConfig = generation.CapabilitySpecFromModelCapabilityConfig
	CapabilityViewFromModelConfig           = generation.CapabilityViewFromModelConfig
	DecodeModelCapabilityConfig             = generation.DecodeModelCapabilityConfig
	DefaultImageCapabilityConfig            = generation.DefaultImageCapabilityConfig
	DefaultModelCapabilityConfigForModel    = generation.DefaultModelCapabilityConfigForModel
	MarshalSystemChannelExport              = channeladmin.MarshalSystemChannelExport
	MatchCapability                         = logicalmodel.MatchCapability
	ModelRequestIntentFromTaskInput         = logicalmodel.IntentFromTaskInput
	activeImageSizePresets                  = generation.ActiveImageSizePresets
	applyImageParameterValues               = generation.ApplyImageParameterValues
	capabilityOptionValuesEqual             = generation.CapabilityOptionValuesEqual
	capabilitySpecWithPriceTiers            = logicalmodel.CapabilitySpecWithPriceTiers
	channelModelPriceTierForIntent          = logicalmodel.PriceTierForIntent
	containsCapabilityString                = generation.ContainsCapabilityString
	decodeLogicalDefaults                   = logicalmodel.DecodeLogicalDefaults
	imageParameterDefaults                  = generation.ImageParameterDefaults
	imagePriceParametersForChannel          = logicalmodel.ImagePriceParametersForChannel
	imageSizeValueForDeclaredPreset         = generation.ImageSizeValueForDeclaredPreset
	legacyImageSizeValues                   = generation.LegacyImageSizeValues
	logicalModelAvailabilityError           = logicalmodel.LogicalModelAvailabilityError
	logicalModelConfigurationError          = logicalmodel.LogicalModelConfigurationError
	matchSKUSelector                        = logicalmodel.MatchSKUSelector
	mergeIntentDefaults                     = logicalmodel.MergeIntentDefaults
	normalizeAdminPage                      = channeladmin.NormalizeAdminPage
	normalizeImageSizeIntent                = logicalmodel.NormalizeImageSizeIntent
	normalizeModelRequestOption             = generation.NormalizeModelRequestOption
	normalizeResolution                     = generation.NormalizeResolution
	projectImageParameters                  = generation.ProjectImageParameters
	quoteInput                              = logicalmodel.QuoteInput
	resolveImageParameterValues             = generation.ResolveImageParameterValues
	resolveImageTaskSize                    = generation.ResolveImageTaskSize
	skuSelectorForIntent                    = logicalmodel.SKUSelectorForIntent
	supportsLogicalModelTokenBilling        = logicalmodel.SupportsLogicalModelTokenBilling
	validateImageCapabilityConfig           = generation.ValidateImageCapabilityWithPresets
	validateImageParameterPriceSelector     = logicalmodel.ValidateImageParameterPriceSelector
	validateImagePresetSelection            = generation.ValidateImagePresetSelection
	validateImageSizePresetRequirement      = generation.ValidateImageSizePresetRequirement
	validateImageTask                       = generation.ValidateImageTask
	validateImageTaskWithResolvedSize       = generation.ValidateImageTaskWithResolvedSize
	validateProductSpecWithinRoutes         = logicalmodel.ValidateProductSpecWithinRoutes
	validateVideoProcessingConfig           = generation.ValidateVideoProcessingConfig
	validateVideoTask                       = generation.ValidateVideoTask
	validateReferenceVideoTierPrices        = channeladmin.ValidateReferenceVideoTierPrices
	videoDurationAllowed                    = generation.VideoDurationAllowed
	videoDurationAllowedLabel               = generation.VideoDurationAllowedLabel
	videoDurationSupportLabel               = generation.VideoDurationSupportLabel
	videoFPSBand                            = generation.VideoFPSBand
)

func step14QuoteEstimate(estimate tokenBillingEstimate) logicalmodel.QuoteEstimate {
	return logicalmodel.QuoteEstimate{
		InputTokens: estimate.InputTokens, OutputTokens: estimate.OutputTokens,
		Video: estimate.Video, ReferenceVideos: logicalmodel.ReferenceVideoUsage(estimate.ReferenceVideos),
		Err: estimate.Err,
	}
}

func quoteFromOrder(id string, order *model.BillingOrder, estimate tokenBillingEstimate) *logicalmodel.LogicalModelQuote {
	return logicalmodel.QuoteFromOrder(id, order, step14QuoteEstimate(estimate))
}

func quoteReferenceVideo(order *model.BillingOrder, estimate tokenBillingEstimate) *logicalmodel.QuoteReferenceVideo {
	return logicalmodel.BuildQuoteReferenceVideo(order, step14QuoteEstimate(estimate))
}
