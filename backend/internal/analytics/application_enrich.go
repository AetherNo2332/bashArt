package analytics

import (
	stdlog "log"
	"time"
	"yingce/backend/internal/model"
)

func (s *Application) EstimateCallCost(log *model.ApiCallLog) {
	if err := s.ready(); err != nil {
		stdlog.Printf("estimate call cost unavailable: %v", err)
		return
	}
	if log == nil {
		return
	}
	if log.Status == model.ApiCallStatusFailed && !log.UsageAvailable {
		return
	}
	pricing, err := s.deps.Pricing.ModelPricing(log.ChannelID, log.Model, log.Capability)
	if err != nil {
		return
	}
	if pricing == nil {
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

func (s *Application) EnrichAPICallLog(log *model.ApiCallLog, responseBody []byte) {
	if err := s.ready(); err != nil {
		stdlog.Printf("enrich call log unavailable: %v", err)
		return
	}
	EnrichLog(log, responseBody, s.dependencies())
}

func (s *Application) RecordActivity(userID string, event string, count int) {
	if err := s.ready(); err != nil {
		stdlog.Printf("record user activity unavailable: %v", err)
		return
	}
	if err := s.deps.Activity.RecordUserActivity(userID, event, count, time.Now()); err != nil {
		stdlog.Printf("record user activity failed: event=%s count=%d error=%v", event, count, err)
	}
}

func (s *Application) RecordResourceActivity(userID, kind string, count int) {
	s.RecordActivity(userID, kind, count)
}
