package app

import (
	"yingce/backend/internal/billing"
	"yingce/backend/internal/model"
)

func validateCreditCostPricing(capability, billingMode string, cost model.CreditCostPricing) error {
	return billing.ValidateCreditCostPricing(capability, billingMode, cost)
}

func snapshotCreditCost(order *model.BillingOrder, tier *model.ChannelModelPriceTier, quantity int64, estimate tokenBillingEstimate) {
	videoFormulaTokens := int64(0)
	if estimate.Video != nil {
		videoFormulaTokens = estimate.Video.FormulaTokens
	}
	billing.SnapshotCreditCost(order, tier, quantity, videoFormulaTokens)
}

func billingCreditCost(order model.BillingOrder) (*int64, error) {
	return billing.BillingCreditCost(order)
}
