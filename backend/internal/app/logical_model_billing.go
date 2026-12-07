package app

import (
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
)

// logicalModelBillingAmount keeps app callers on the domain-owned amount rule.
func logicalModelBillingAmount(logicalModel *model.LogicalModel, channelModel *model.ChannelModel, capability string, quantity int64, estimate tokenBillingEstimate, groupBPS int64) (int64, int64, error) {
	return logicalmodel.BillingAmount(logicalModel, channelModel, capability, quantity, quoteEstimateFromTokenBilling(estimate), groupBPS)
}
