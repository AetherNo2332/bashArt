package billing

import "yingce/backend/internal/model"

type UnifiedQuoteInput struct {
	ID, UserID, TaskID, IdempotencyKey, Capability, Scene string
	LogicalModel                                          *model.LogicalModel
	ChannelModel                                          *model.ChannelModel
	Pricing                                               Pricing
	Estimate                                              TokenEstimate
	Quantity, RevisionVersion                             int64
	AmountMicrocredits, BilledQuantity                    int64
	CostTier                                              *model.ChannelModelPriceTier
}

func QuoteUnified(input UnifiedQuoteInput) (*model.BillingOrder, error) {
	logicalModel, channelModel, pricing := input.LogicalModel, input.ChannelModel, input.Pricing
	capability, costTier := input.Capability, input.CostTier
	if logicalModel == nil || channelModel == nil {
		return nil, ErrUnavailable
	}
	groupBPS := pricing.MultiplierBPS
	tokenEstimate := input.Estimate
	amount, quantity := input.AmountMicrocredits, input.BilledQuantity
	var videoFormulaTokens int64
	if tokenEstimate.Video != nil {
		videoFormulaTokens = tokenEstimate.Video.FormulaTokens
	}
	order, err := NewBillingOrderDraft(BillingOrderDraftInput{
		ID: input.ID, UserID: input.UserID, IdempotencyKey: input.IdempotencyKey,
		ChannelID: channelModel.ChannelID, ChannelModelID: channelModel.ID,
		Model: logicalModel.Code, Capability: capability, Scene: input.Scene,
		Quote: OrderQuote{
			BillingMode:                      logicalModel.BillingMode,
			PriceVersion:                     input.RevisionVersion,
			UnitPriceMicrocredits:            logicalModel.UnitPriceMicrocredits,
			MultiplierBasisPoints:            groupBPS,
			Quantity:                         quantity,
			AmountMicrocredits:               amount,
			InputTokenPriceMicrocredits:      logicalModel.InputPriceMicrocredits,
			OutputTokenPriceMicrocredits:     logicalModel.OutputPriceMicrocredits,
			CachedTokenPriceMicrocredits:     logicalModel.CachedPriceMicrocredits,
			CacheWriteTokenPriceMicrocredits: logicalModel.CacheWritePriceMicrocredits,
			UserGroup:                        pricing.GroupCode,
			PriceCurrency:                    pricing.Currency,
			CurrencyRateMicrocredits:         pricing.RateMicrocredits,
			VideoFormulaTokens:               videoFormulaTokens,
		},
		TokenEstimate: tokenEstimate,
		CostTier:      costTier,
		CostQuantity:  input.Quantity,
	})
	if err != nil {
		return nil, err
	}
	order.TaskID = input.TaskID
	return order, nil
}
