// 管理端统计的 app 侧适配：把仓储查询参数与分析包自有的 Filter/TaskFact 互转。
//
// 聚合规则本身在 internal/analytics；这里只保留跨层映射，避免协议类型泄漏。

package app

import (
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
)

// analyticsDependencies 是 app 侧唯一注入点：analytics 不 import billing/
// generation，成本与供应商错误语义都由这里提供。
func analyticsDependencies() analytics.Dependencies {
	return analytics.Dependencies{
		CreditCost:     billing.BillingCreditCost,
		FailureDetails: generation.FailureDetails,
		UserFacingError: func(statusCode int, body string) string {
			return generation.UserFacingErrorMessage(generation.HTTPError{StatusCode: statusCode, Body: body})
		},
	}
}

func normalizeAnalyticsFilter(query AnalyticsQuery) repository.AnalyticsFilter {
	return analyticsRepositoryFilter(analytics.NormalizeFilter(query))
}

func analyticsRepositoryFilter(filter analytics.Filter) repository.AnalyticsFilter {
	return repository.AnalyticsFilter{
		From:       filter.From,
		To:         filter.To,
		UserID:     filter.UserID,
		Model:      filter.Model,
		ChannelID:  filter.ChannelID,
		Capability: filter.Capability,
	}
}

// analyticsTaskFacts 把任务实体投影为聚合所需的只读快照；能力类型仍由 task
// 模块唯一判定，避免 analytics 反向 import task。
func analyticsTaskFacts(tasks []model.Task) []analytics.TaskFact {
	facts := make([]analytics.TaskFact, 0, len(tasks))
	for _, task := range tasks {
		facts = append(facts, analytics.TaskFact{
			ID:         task.ID,
			UserID:     task.UserID,
			Model:      task.Model,
			Capability: capabilityFromTaskType(task.Type),
			Status:     task.Status,
			CreatedAt:  task.CreatedAt,
		})
	}
	return facts
}

func normalizeCapability(value string) string {
	return analytics.NormalizeCapability(value)
}

// percentile / providerResponsePayloads / firstInt64Value 的实现在 analytics；
// 这些旧名仍被其他 app 文件引用，保留单行转发。
func percentile(values []int64, quantile float64) int64 {
	return analytics.Percentile(values, quantile)
}

func providerResponsePayloads(body []byte) []map[string]any {
	return analytics.ProviderResponsePayloads(body)
}

func firstInt64Value(values map[string]any, keys ...string) (int64, bool) {
	return analytics.FirstInt64Value(values, keys...)
}

func capabilityFromTaskType(taskType string) string {
	return taskmod.CapabilityFromTaskType(taskType)
}
