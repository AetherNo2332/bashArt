package billing

import (
	"math"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type ChannelQuoteInput struct {
	ID, UserID, TaskID, IdempotencyKey, ChannelID, ModelKey, Capability, Scene string
	PricedAt                                                                   time.Time
	Item                                                                       *model.ChannelModel
	Tier                                                                       *model.ChannelModelPriceTier
	RequestedQuantity                                                          int64
	Estimate                                                                   TokenEstimate
	Prices                                                                     func(*model.ChannelModelPriceTier) (Pricing, TierCreditPrices, error)
}

func QuoteChannel(input ChannelQuoteInput) (*model.BillingOrder, error) {
	item, tier := input.Item, input.Tier
	if item == nil || tier == nil || input.Prices == nil {
		return nil, kernel.NewAppError(503, "计费报价依赖未配置")
	}
	tokenEstimate := input.Estimate
	capability, requestedQuantity, pricedAt := input.Capability, input.RequestedQuantity, input.PricedAt
	userID, taskID, idempotencyKey := input.UserID, input.TaskID, input.IdempotencyKey
	channelID, modelKey, scene := input.ChannelID, input.ModelKey, input.Scene
	// 视频 Token 的成本用量按上游公式（含参考视频）计算，不受用户侧参考视频计费开关影响；
	// 按秒成本数量与售价数量一致（见 snapshotCreditCost）。
	costEstimate := tokenEstimate
	references := ReferenceVideoUsage{}
	if capability == "video" && item.Capability == "video" {
		references = tokenEstimate.ReferenceVideos
		tokenEstimate = referenceEstimate(item, capability, tokenEstimate)
	}
	referenceBilled := BillsReferenceVideo(item, tier, references)
	quantity, referenceMillis, err := BillingOrderQuantity(item, tier, capability, requestedQuantity, tokenEstimate, referenceBilled, references)
	if err != nil {
		return nil, err
	}
	pricedTier := tier
	if referenceBilled {
		if pricedTier, err = ReferenceVideoPricedTier(tier); err != nil {
			return nil, err
		}
		// 时长未知时公式按 15 秒上限预估；预估值不写进账单快照，流水只记参考视频个数。
		if tier.BillingMode == "token" && tokenEstimate.Video != nil && !tokenEstimate.Video.ReferenceDurationEstimated {
			referenceMillis = int64(math.Round(tokenEstimate.Video.ReferenceSeconds * 1000))
		}
	}
	pricing, prices, err := input.Prices(pricedTier)
	if err != nil {
		return nil, err
	}
	multiplierBPS := pricing.MultiplierBPS
	amount, tokenRules, err := QuoteBillingUsage(pricedAt, pricing, prices, item, tier, tokenEstimate, quantity)
	if err != nil {
		return nil, err
	}
	var videoFormulaTokens int64
	if tier.BillingMode == "token" && tokenEstimate.Video != nil {
		videoFormulaTokens = tokenEstimate.Video.FormulaTokens
	}
	order, err := NewBillingOrderDraft(BillingOrderDraftInput{
		ID: input.ID, UserID: userID, IdempotencyKey: idempotencyKey,
		ChannelID: channelID, ChannelModelID: item.ID, Model: modelKey, Capability: capability, Scene: scene,
		Quote: OrderQuote{
			BillingMode:                      tier.BillingMode,
			PriceVersion:                     item.PriceVersion,
			UnitPriceMicrocredits:            prices.Unit,
			MultiplierBasisPoints:            multiplierBPS,
			Quantity:                         quantity,
			AmountMicrocredits:               amount,
			InputTokenPriceMicrocredits:      prices.Input,
			OutputTokenPriceMicrocredits:     prices.Output,
			CachedTokenPriceMicrocredits:     prices.Cached,
			CacheWriteTokenPriceMicrocredits: prices.CacheWrite,
			PriceTierID:                      tier.ID,
			PriceTierVersion:                 tier.PriceVersion,
			PriceSelectorJSON:                tier.SelectorJSON,
			UserGroup:                        pricing.GroupCode,
			PriceCurrency:                    pricing.Currency,
			CurrencyRateMicrocredits:         pricing.RateMicrocredits,
			VideoFormulaTokens:               videoFormulaTokens,
			ReferenceVideoCount:              references.Count,
			ReferenceVideoMillis:             referenceMillis,
			ReferenceVideoBilled:             referenceBilled,
			TokenPriceRules:                  tokenRules,
		},
		CostTier:      tier,
		CostQuantity:  requestedQuantity,
		TokenEstimate: costEstimate,
	})
	if err != nil {
		return nil, err
	}
	order.TaskID = taskID
	return order, nil
}
func referenceEstimate(item *model.ChannelModel, capability string, estimate TokenEstimate) TokenEstimate {
	video, replace := ReferenceVideoBillingEstimate(item, capability, estimate.Video)
	if replace {
		estimate.Video = video
		estimate.OutputTokens = video.ReservedTokens
	}
	return estimate
}
