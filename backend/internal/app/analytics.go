package app

import (
	"log"
	"strings"
	"time"

	"yingce/backend/internal/analytics"
	"yingce/backend/internal/model"
)

// 管理端统计的对外类型是 analytics 的稳定别名；app 只保留查询编排与权限校验。
type AnalyticsQuery = analytics.Query
type AnalyticsOverview = analytics.Overview
type AnalyticsKPI = analytics.KPI
type AnalyticsTrendPoint = analytics.TrendPoint
type AnalyticsModelRow = analytics.ModelRow
type AnalyticsUserRow = analytics.UserRow
type AnalyticsFailureRow = analytics.FailureRow
type APICallLogQuery = analytics.LogQuery
type APICallLogPage = analytics.LogPage

type ModelPricingRequest struct {
	ChannelID              string `json:"channelId"`
	Model                  string `json:"model"`
	Capability             string `json:"capability"`
	Currency               string `json:"currency"`
	InputPerMillionMicros  int64  `json:"inputPerMillionMicros"`
	OutputPerMillionMicros int64  `json:"outputPerMillionMicros"`
	CachedPerMillionMicros int64  `json:"cachedPerMillionMicros"`
	PerRequestMicros       int64  `json:"perRequestMicros"`
	PerMediaMicros         int64  `json:"perMediaMicros"`
	PerVideoSecondMicros   int64  `json:"perVideoSecondMicros"`
}

func (s *Service) AdminAnalytics(actor *model.User, query AnalyticsQuery) (*AnalyticsOverview, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	filter := analytics.NormalizeFilter(query)
	repositoryFilter := analyticsRepositoryFilter(filter)
	tasks, err := s.repo.AnalyticsTasks(repositoryFilter)
	if err != nil {
		return nil, err
	}
	logs, err := s.repo.AnalyticsAPICallLogs(repositoryFilter)
	if err != nil {
		return nil, err
	}
	taskFacts := analyticsTaskFacts(tasks)
	if filter.ChannelID != "" {
		taskFacts = analytics.TasksWithLoggedRequests(taskFacts, logs)
	}
	// 请求类指标只看 create；财务仍按全部日志找订单的首条可计费调用，口径见 analytics.FinancialRecords。
	activityFilter := filter
	rollingFrom := filter.To.AddDate(0, 0, -30)
	if rollingFrom.Before(activityFilter.From) {
		activityFilter.From = rollingFrom
	}
	activities, err := s.repo.AnalyticsActivities(analyticsRepositoryFilter(activityFilter))
	if err != nil {
		return nil, err
	}
	rollingTasks := tasks
	rollingLogs := logs
	if activityFilter.From.Before(filter.From) {
		rollingTasks, err = s.repo.AnalyticsTasks(analyticsRepositoryFilter(activityFilter))
		if err != nil {
			return nil, err
		}
		if analytics.HasCreationDimensionFilter(filter) {
			rollingLogs, err = s.repo.AnalyticsAPICallLogs(analyticsRepositoryFilter(activityFilter))
			if err != nil {
				return nil, err
			}
		}
	}
	rollingTaskFacts := analyticsTaskFacts(rollingTasks)
	if filter.ChannelID != "" {
		rollingTaskFacts = analytics.TasksWithLoggedRequests(rollingTaskFacts, rollingLogs)
	}
	users, err := s.repo.Users()
	if err != nil {
		return nil, err
	}
	totalBalance, err := s.repo.TotalCreditBalance()
	if err != nil {
		return nil, err
	}
	queued, err := s.repo.CurrentQueuedTaskCount()
	if err != nil {
		return nil, err
	}
	result := analytics.BuildOverview(filter, analytics.OverviewSnapshot{
		Tasks:        taskFacts,
		RollingTasks: rollingTaskFacts,
		RollingLogs:  rollingLogs,
		Logs:         logs,
		Activities:   activities,
		Users:        users,
	})
	result.KPI.TotalBalanceMicrocredits = totalBalance
	records, err := s.analyticsFinancialRecords(logs)
	if err != nil {
		return nil, err
	}
	analytics.ApplyFinance(result, records)
	result.KPI.CurrentQueuedTasks = queued
	return result, nil
}

func (s *Service) AdminModelPricings(actor *model.User) ([]model.ModelPricing, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	return s.repo.ModelPricings()
}

func (s *Service) SaveModelPricing(actor *model.User, id string, req ModelPricingRequest) (*model.ModelPricing, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	req.Model = strings.TrimSpace(req.Model)
	req.Capability = normalizeCapability(req.Capability)
	req.Currency = strings.ToUpper(strings.TrimSpace(req.Currency))
	if req.Model == "" || req.Capability == "" {
		return nil, BadAuthRequest("请填写模型并选择能力类型")
	}
	if req.Currency == "" {
		req.Currency = "USD"
	}
	if len(req.Currency) > 12 || hasNegativePricing(req) {
		return nil, BadAuthRequest("价格配置格式无效")
	}
	pricing := &model.ModelPricing{ID: newID(), CreatedAt: time.Now()}
	if id != "" {
		current, err := s.repo.ModelPricingByID(id)
		if err != nil {
			return nil, err
		}
		pricing = current
	}
	pricing.ChannelID = strings.TrimSpace(req.ChannelID)
	pricing.Model = req.Model
	pricing.Capability = req.Capability
	pricing.Currency = req.Currency
	pricing.InputPerMillionMicros = req.InputPerMillionMicros
	pricing.OutputPerMillionMicros = req.OutputPerMillionMicros
	pricing.CachedPerMillionMicros = req.CachedPerMillionMicros
	pricing.PerRequestMicros = req.PerRequestMicros
	pricing.PerMediaMicros = req.PerMediaMicros
	pricing.PerVideoSecondMicros = req.PerVideoSecondMicros
	pricing.UpdatedAt = time.Now()
	if err := s.repo.Save(pricing); err != nil {
		return nil, err
	}
	return pricing, nil
}

func (s *Service) DeleteModelPricing(actor *model.User, id string) error {
	if err := s.RequireAdmin(actor); err != nil {
		return err
	}
	return s.repo.DeleteModelPricing(id)
}

func hasNegativePricing(req ModelPricingRequest) bool {
	return req.InputPerMillionMicros < 0 || req.OutputPerMillionMicros < 0 || req.CachedPerMillionMicros < 0 || req.PerRequestMicros < 0 || req.PerMediaMicros < 0 || req.PerVideoSecondMicros < 0
}

func (s *Service) recordActivity(userID string, event string, count int) {
	if err := s.repo.RecordUserActivity(userID, event, count, time.Now()); err != nil {
		log.Printf("record user activity failed: event=%s count=%d error=%v", event, count, err)
	}
}

func (s *Service) RecordResourceActivity(userID, kind string, count int) {
	s.recordActivity(userID, kind, count)
}
