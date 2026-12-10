package analytics

import "yingce/backend/internal/model"

func (s *Application) AdminAnalytics(actor *model.User, query Query) (*Overview, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	filter := NormalizeFilter(query)
	tasks, err := s.deps.Overview.AnalyticsTasks(filter)
	if err != nil {
		return nil, err
	}
	logs, err := s.deps.Overview.AnalyticsAPICallLogs(filter)
	if err != nil {
		return nil, err
	}
	taskFacts := tasks
	if filter.ChannelID != "" {
		taskFacts = TasksWithLoggedRequests(taskFacts, logs)
	}
	// 请求类指标只看 create；财务仍按全部日志找订单的首条可计费调用，口径见 FinancialRecords。
	activityFilter := filter
	rollingFrom := filter.To.AddDate(0, 0, -30)
	if rollingFrom.Before(activityFilter.From) {
		activityFilter.From = rollingFrom
	}
	activities, err := s.deps.Overview.AnalyticsActivities(activityFilter)
	if err != nil {
		return nil, err
	}
	rollingTasks := tasks
	rollingLogs := logs
	if activityFilter.From.Before(filter.From) {
		rollingTasks, err = s.deps.Overview.AnalyticsTasks(activityFilter)
		if err != nil {
			return nil, err
		}
		if HasCreationDimensionFilter(filter) {
			rollingLogs, err = s.deps.Overview.AnalyticsAPICallLogs(activityFilter)
			if err != nil {
				return nil, err
			}
		}
	}
	rollingTaskFacts := rollingTasks
	if filter.ChannelID != "" {
		rollingTaskFacts = TasksWithLoggedRequests(rollingTaskFacts, rollingLogs)
	}
	users, err := s.deps.Overview.Users()
	if err != nil {
		return nil, err
	}
	totalBalance, err := s.deps.Overview.TotalCreditBalance()
	if err != nil {
		return nil, err
	}
	queued, err := s.deps.Overview.CurrentQueuedTaskCount()
	if err != nil {
		return nil, err
	}
	result := BuildOverview(filter, OverviewSnapshot{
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
	ApplyFinance(result, records)
	result.KPI.CurrentQueuedTasks = queued
	return result, nil
}
