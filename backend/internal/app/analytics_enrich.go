// 调用日志的费用估算与上游响应补全（请求 ID、视频 token、失败摘要）。
//
// 补全算法在 internal/analytics；app 只注入供应商错误语义，保持历史日志行为
// 与文案一致。

package app

import (
	"errors"

	"gorm.io/gorm"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
)

func (s *Service) estimateCallCost(log *model.ApiCallLog) {
	if log.Status == model.ApiCallStatusFailed && !log.UsageAvailable {
		return
	}
	pricing, err := s.repo.ModelPricing(log.ChannelID, log.Model, log.Capability)
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return
		}
		return
	}
	cost := int64(0)
	if log.Billable {
		cost = pricing.PerRequestMicros
	}
	cost += log.InputTokens * pricing.InputPerMillionMicros / 1_000_000
	cost += log.OutputTokens * pricing.OutputPerMillionMicros / 1_000_000
	cost += log.CachedTokens * pricing.CachedPerMillionMicros / 1_000_000
	cost += int64(log.MediaCount) * pricing.PerMediaMicros
	cost += int64(log.VideoSeconds) * pricing.PerVideoSecondMicros
	log.EstimatedCostMicros = cost
	log.CostAvailable = true
	log.Currency = pricing.Currency
}

func (s *Service) EnrichAPICallLog(log *model.ApiCallLog, responseBody []byte) {
	analytics.EnrichLog(log, responseBody, analytics.ProviderSemantics{
		FailureDetails: generation.FailureDetails,
		UserFacingError: func(statusCode int, body string) string {
			return generation.UserFacingErrorMessage(generation.HTTPError{StatusCode: statusCode, Body: body})
		},
	})
}
