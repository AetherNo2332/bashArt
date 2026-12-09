package billing

import (
	"yingce/backend/internal/model"
)

// ApplyReferenceVideoBillingEstimate applies the same reference-price policy to quotes and admission.
type ReferenceVideoPolicy struct{ Enabled bool }

func ApplyReferenceVideoBillingEstimate(policy *ReferenceVideoPolicy, capability string, estimate TokenEstimate) TokenEstimate {
	var item *model.ChannelModel
	if policy != nil {
		item = &model.ChannelModel{ReferenceVideoBilling: policy.Enabled}
	}
	video, replace := ReferenceVideoBillingEstimate(item, capability, estimate.Video)
	if replace {
		estimate.Video = video
		estimate.OutputTokens = video.ReservedTokens
	}
	return estimate
}
func SnapshotEstimateCreditCost(order *model.BillingOrder, tier *model.ChannelModelPriceTier, quantity int64, estimate TokenEstimate) {
	var formula int64
	if estimate.Video != nil {
		formula = estimate.Video.FormulaTokens
	}
	SnapshotCreditCost(order, tier, quantity, formula)
}
