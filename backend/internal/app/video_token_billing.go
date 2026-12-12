package app

import "yingce/backend/internal/billing"

// VideoTokenEstimate separates the provider's pixel-frame estimate from our
// reservation margin. The formula snapshot can settle videos without provider usage.
type VideoTokenEstimate = billing.VideoTokenEstimate

// estimateArkVideoTokens 把视频 Token 估算装配成 app 拥有的计费聚合。
// 公式、尺寸与溢出判断在 internal/billing/video。
func estimateArkVideoTokens(input map[string]any) tokenBillingEstimate {
	detail, err := billing.EstimateArkVideoTokenUsage(input)
	if err != nil {
		return tokenBillingEstimate{Err: err}
	}
	return tokenBillingEstimate{OutputTokens: detail.ReservedTokens, Video: detail}
}
