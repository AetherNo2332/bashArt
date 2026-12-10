package bootstrap

import (
	"yingce/backend/internal/billing"
	"yingce/backend/internal/model"
	"yingce/backend/internal/provider/videoprocessing"
	"yingce/backend/internal/transcode"
)

type referenceVideoUsage = billing.ReferenceVideoUsage

const CreditScale int64 = billing.CreditScale

type WalletSummary = billing.WalletSummary

type RedeemBatchPage = billing.RedeemBatchPage

type AdminRedeemCodeDetail = billing.AdminRedeemCodeDetail

type AdminRedeemCodePage = billing.AdminRedeemCodePage

type BillingOrderPage = billing.BillingOrderPage

type CreateRedeemBatchRequest = billing.CreateRedeemBatchRequest

type CreateRedeemBatchResult = billing.CreateRedeemBatchResult

type AdminCreditAdjustmentRequest = billing.AdminCreditAdjustmentRequest

type ResolveBillingRequest = billing.ResolveBillingRequest

type ResolveBillingBatchRequest = billing.ResolveBillingBatchRequest

type ResolveBillingBatchFailure = billing.ResolveBillingBatchFailure

type ResolveBillingBatchResult = billing.ResolveBillingBatchResult

type tokenBillingEstimate = billing.TokenEstimate

const maxChannelModelTokenPriceMicrocredits = int64(1_000_000) * CreditScale

var (
	validateTokenPrices        = billing.ValidateTokenPrices
	ValidateChannelModelPrice  = billing.ValidateChannelModelPrice
	ValidatePriceTierPrice     = billing.ValidatePriceTierPrice
	ComputePriceConfigured     = billing.ComputePriceConfigured
	ComputeTierPriceConfigured = billing.ComputeTierPriceConfigured
	HasValidPrice              = billing.HasValidPrice
	ValidateLogicalModelPrice  = billing.ValidateLogicalModelPrice
)

type CreditPolicy = billing.CreditPolicy

type PublicCreditPolicy = billing.PublicCreditPolicy

type BillingAutoRefundSetting = billing.BillingAutoRefundSetting

type NotificationSettings = billing.NotificationSettings

func referenceVideoUsageFromInput(input map[string]any) referenceVideoUsage {
	return referenceVideoUsage(billing.ReferenceVideoUsageFromInput(input, videoProcessingMetadataKey))
}

func referenceVideoResourceID(media map[string]any) string {
	return billing.ReferenceVideoResourceID(media)
}

func videoTokenEstimateWithoutReferences(estimate *VideoTokenEstimate) *VideoTokenEstimate {
	return billing.TokenEstimateWithoutReferences(estimate)
}

func referenceVideoBillingEstimate(item *model.ChannelModel, capability string, estimate tokenBillingEstimate) tokenBillingEstimate {
	var policy *billing.ReferenceVideoPolicy
	if item != nil {
		policy = &billing.ReferenceVideoPolicy{Enabled: item.ReferenceVideoBilling}
	}
	return billing.ApplyReferenceVideoBillingEstimate(policy, capability, estimate)
}

func referenceVideoPricedTier(tier *model.ChannelModelPriceTier) (*model.ChannelModelPriceTier, error) {
	return billing.ReferenceVideoPricedTier(tier)
}

func estimateTaskTokens(input map[string]any) tokenBillingEstimate {
	return tokenEstimateFromBilling(billing.EstimateTaskTokens(input))
}

func estimateTaskBillingTokens(input map[string]any, capability string) tokenBillingEstimate {
	return tokenEstimateFromBilling(billing.EstimateTaskBillingTokens(input, capability))
}

func estimateProxyTokens(body []byte) tokenBillingEstimate {
	return tokenEstimateFromBilling(billing.EstimateProxyTokens(body))
}

func estimatedTokens(value []byte) int64 {
	return billing.EstimatedTokens(value)
}

func maxOutputTokens(payload map[string]any) int64 {
	return billing.MaxOutputTokens(payload)
}

func tokenEstimateAmount(item *model.ChannelModel, estimate tokenBillingEstimate, multiplierBPS int64) (int64, error) {
	return billing.TokenEstimateAmount(item, tokenEstimateToBilling(estimate), multiplierBPS)
}

func billingQuantity(capability string, value any) int64 {
	return billing.BillingQuantity(capability, value)
}

func requestedBillingQuantity(capability string, config map[string]any) int64 {
	return billing.RequestedBillingQuantity(capability, config)
}

func tokenEstimateToBilling(value billing.TokenEstimate) billing.TokenEstimate { return value }

func tokenEstimateFromBilling(value billing.TokenEstimate) billing.TokenEstimate { return value }

func creditAmount(unitPrice int64, quantity int64, multiplierBPS int64) (int64, error) {
	return billing.CreditAmount(unitPrice, quantity, multiplierBPS)
}

func validateCreditCostPricing(capability, billingMode string, cost model.CreditCostPricing) error {
	return billing.ValidateCreditCostPricing(capability, billingMode, cost)
}

func snapshotCreditCost(order *model.BillingOrder, tier *model.ChannelModelPriceTier, quantity int64, estimate tokenBillingEstimate) {
	billing.SnapshotEstimateCreditCost(order, tier, quantity, estimate)
}

func billingCreditCost(order model.BillingOrder) (*int64, error) {
	return billing.BillingCreditCost(order)
}

const videoProcessingMetadataKey = videoprocessing.MetadataKey

var ErrPlaybackNotReady = transcode.ErrPlaybackNotReady

const playbackDirName = transcode.PlaybackDirName
const videoCodecH264 = string(transcode.CodecH264)
const videoCodecH265 = string(transcode.CodecH265)
const videoCodecAV1 = string(transcode.CodecAV1)
const videoCodecVP9 = string(transcode.CodecVP9)
const videoCodecMPEG4 = string(transcode.CodecMPEG4)
const playbackPersistAttempts = 3

type resourcePersister = transcode.ResourcePersister

var persistPlaybackResource = transcode.PersistPlaybackResource
var clipText = transcode.ClipText

func probeVideoCodec(path string) string { return string(transcode.ProbeCodec(path)) }
func codecFromMoov(raw []byte) string    { return string(transcode.CodecFromMoov(raw)) }

var validateVideoProcessingSourceSize = videoprocessing.ValidateSourceSize
