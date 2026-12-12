package app

import (
	"yingce/backend/internal/billing"
	"yingce/backend/internal/model"
)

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

func (s *Service) MarkBillingRunning(orderID string) error {
	return billing.NewLifecycle(s.repo).MarkRunning(orderID)
}

func (s *Service) SettleBilling(orderID string, providerRequestID string) error {
	return billing.NewLifecycle(s.repo).Settle(orderID, providerRequestID)
}

func (s *Service) RefundBilling(orderID string, errorText string) error {
	return billing.NewLifecycle(s.repo).Refund(orderID, errorText)
}

func (s *Service) MarkBillingUncertain(orderID string, errorText string) error {
	return billing.NewLifecycle(s.repo).MarkUncertain(orderID, errorText)
}

func (s *Service) BillingFailureRequiresReview(orderID string, taskID string, err error) bool {
	return s.taskBilling().BillingFailureRequiresReview(orderID, taskID, err)
}

func newRedeemCode() (string, error) {
	return billing.NewRedeemCode()
}

func hashRedeemCode(code string) string {
	return billing.HashRedeemCode(code)
}

func tokenEstimateToBilling(estimate tokenBillingEstimate) billing.TokenEstimate {
	return billing.TokenEstimate{
		InputTokens:     estimate.InputTokens,
		OutputTokens:    estimate.OutputTokens,
		Video:           estimate.Video,
		ReferenceVideos: billing.ReferenceVideoUsage(estimate.ReferenceVideos),
		Err:             estimate.Err,
	}
}

func tokenEstimateFromBilling(estimate billing.TokenEstimate) tokenBillingEstimate {
	return tokenBillingEstimate{
		InputTokens:     estimate.InputTokens,
		OutputTokens:    estimate.OutputTokens,
		Video:           estimate.Video,
		ReferenceVideos: referenceVideoUsage(estimate.ReferenceVideos),
		Err:             estimate.Err,
	}
}
