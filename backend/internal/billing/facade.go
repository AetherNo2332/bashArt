package billing

import (
	"yingce/backend/internal/billing/video"
	"yingce/backend/internal/model"
)

// VideoTokenEstimate is the video Token estimate DTO.
type VideoTokenEstimate = video.VideoTokenEstimate

// Dimensions is the billed pixel size of a video estimate.
type Dimensions = video.Dimensions

// ReferenceVideoUsage describes the reference videos attached to a request.
type ReferenceVideoUsage = video.ReferenceVideoUsage

// EstimateArkVideoTokenUsage computes the video Token estimate for a task input.
func EstimateArkVideoTokenUsage(input map[string]any) (*VideoTokenEstimate, error) {
	return video.EstimateArkVideoTokenUsage(input)
}

// VideoReferenceMillis sums the reference-video durations declared on the input.
func VideoReferenceMillis(raw any) (int64, bool, error) {
	return video.VideoReferenceMillis(raw)
}

// ArkVideoBillingDimensions resolves the billed pixel size of a request.
func ArkVideoBillingDimensions(resolution string, ratio string, modelName string) (Dimensions, bool, error) {
	return video.ArkVideoBillingDimensions(resolution, ratio, modelName)
}

// VideoPixelDimensions parses an explicit "WxH" size.
func VideoPixelDimensions(size string) (Dimensions, bool) {
	return video.VideoPixelDimensions(size)
}

// VideoScaledDimensions derives dimensions from a generic resolution tier.
func VideoScaledDimensions(resolution string, ratio string) (Dimensions, bool, error) {
	return video.VideoScaledDimensions(resolution, ratio)
}

// ReferenceVideoUsageFromInput reads reference videos from task input.
func ReferenceVideoUsageFromInput(input map[string]any, processingKey string) ReferenceVideoUsage {
	return video.ReferenceVideoUsageFromInput(input, processingKey)
}

// ReferenceVideoResourceID extracts the stored resource ID from a reference.
func ReferenceVideoResourceID(media map[string]any) string {
	return video.ReferenceVideoResourceID(media)
}

// TokenEstimateWithoutReferences recomputes the estimate for generated duration only.
func TokenEstimateWithoutReferences(estimate *VideoTokenEstimate) *VideoTokenEstimate {
	return video.TokenEstimateWithoutReferences(estimate)
}

// ReferenceVideoBillingEstimate applies the model's reference-video billing switch.
func ReferenceVideoBillingEstimate(item *model.ChannelModel, capability string, estimate *VideoTokenEstimate) (*VideoTokenEstimate, bool) {
	return video.ReferenceVideoBillingEstimate(item, capability, estimate)
}

// ReferenceVideoPricedTier returns the tier a reference-video request uses.
func ReferenceVideoPricedTier(tier *model.ChannelModelPriceTier) (*model.ChannelModelPriceTier, error) {
	return video.ReferenceVideoPricedTier(tier)
}
