// 运营统计的聚合计算：概览 KPI、趋势、模型与用户排行、失败归类、财务汇总。
//
// 全部是对调用方已查询出的任务、活动与上游调用日志做内存聚合的纯规则；
// 本文件不访问仓储，也不 import internal/task。

package analytics

import (
	"sort"
	"strings"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// contentModerationErrorCode 镜像 task.ContentModerationErrorCode。analytics 不
// import internal/task，因此在这里保留同一个稳定错误码用于失败归类。
const contentModerationErrorCode = "sensitive_words_detected"

// NormalizeFilter 把管理端原始查询归一为固定时间窗与维度白名单。
func NormalizeFilter(query Query) Filter {
	now := time.Now().UTC()
	to := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, time.UTC)
	from := to.AddDate(0, 0, -30)
	if parsed, ok := parseAnalyticsTime(query.From); ok {
		from = parsed
	}
	if parsed, ok := parseAnalyticsTime(query.To); ok {
		to = parsed
		if len(strings.TrimSpace(query.To)) == len("2006-01-02") {
			to = to.AddDate(0, 0, 1)
		}
	}
	if !to.After(from) {
		to = from.AddDate(0, 0, 1)
	}
	if to.Sub(from) > 366*24*time.Hour {
		from = to.AddDate(-1, 0, 0)
	}
	return Filter{From: from, To: to, UserID: strings.TrimSpace(query.UserID), Model: strings.TrimSpace(query.Model), ChannelID: strings.TrimSpace(query.ChannelID), Capability: NormalizeCapability(query.Capability)}
}

func parseAnalyticsTime(value string) (time.Time, bool) {
	value = strings.TrimSpace(value)
	for _, layout := range []string{time.RFC3339, "2006-01-02"} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed.UTC(), true
		}
	}
	return time.Time{}, false
}

// NormalizeCapability 只接受已知能力类型，空值和未知值都归一为空串。
func NormalizeCapability(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "text", "image", "video", "audio":
		return strings.ToLower(strings.TrimSpace(value))
	default:
		return ""
	}
}

// BuildOverview 把只读快照聚合为概览响应。请求类指标只计 create；财务另按
// 全部日志找订单首条可计费调用，口径见 FinancialRecords。
func BuildOverview(filter Filter, snapshot OverviewSnapshot) *Overview {
	logs := UpstreamCreateLogs(snapshot.Logs)
	rollingLogs := UpstreamCreateLogs(snapshot.RollingLogs)
	result := &Overview{From: filter.From, To: filter.To, Trend: []TrendPoint{}, Models: []ModelRow{}, Users: []UserRow{}, Failures: []FailureRow{}}
	result.KPI.GenerationTasks = len(snapshot.Tasks)
	result.KPI.UpstreamRequests = len(logs)
	result.KPI.SuccessRate = successRateLogs(logs)
	durations := make([]int64, 0, len(logs))
	activeUsers := map[string]bool{}
	if !HasCreationDimensionFilter(filter) {
		for _, activity := range snapshot.Activities {
			if activity.Day.Before(filter.From) || !activity.Day.Before(filter.To) || !MeaningfulActivity(activity) {
				continue
			}
			activeUsers[activity.UserID] = true
		}
	}
	for _, task := range snapshot.Tasks {
		activeUsers[task.UserID] = true
	}
	for _, log := range logs {
		activeUsers[log.UserID] = true
	}
	result.KPI.ActiveUsers = len(activeUsers)
	rollingActivities := snapshot.Activities
	if HasCreationDimensionFilter(filter) {
		rollingActivities = nil
	}
	result.KPI.DAU = rollingActiveUsers(rollingActivities, snapshot.RollingTasks, rollingLogs, filter.To.AddDate(0, 0, -1), filter.To)
	result.KPI.WAU = rollingActiveUsers(rollingActivities, snapshot.RollingTasks, rollingLogs, filter.To.AddDate(0, 0, -7), filter.To)
	result.KPI.MAU = rollingActiveUsers(rollingActivities, snapshot.RollingTasks, rollingLogs, filter.To.AddDate(0, 0, -30), filter.To)
	for _, log := range logs {
		durations = append(durations, log.DurationMs)
	}
	result.KPI.P95DurationMs = Percentile(durations, 0.95)
	result.Trend = BuildTrend(filter, snapshot.Tasks, logs, snapshot.Activities)
	result.Models = BuildModels(snapshot.Tasks, logs)
	result.Users = BuildUsers(filter, snapshot.Tasks, logs, snapshot.Activities, snapshot.Users)
	result.Failures = BuildFailures(logs)
	return result
}

// BuildTrend 生成按自然日补齐的趋势序列。
func BuildTrend(filter Filter, tasks []TaskFact, logs []model.ApiCallLog, activities []model.UserDailyActivity) []TrendPoint {
	points := map[string]*TrendPoint{}
	for day := time.Date(filter.From.Year(), filter.From.Month(), filter.From.Day(), 0, 0, 0, 0, time.UTC); day.Before(filter.To); day = day.AddDate(0, 0, 1) {
		key := day.Format("2006-01-02")
		points[key] = &TrendPoint{Day: key}
	}
	requestTotals := map[string]int{}
	requestSuccess := map[string]int{}
	activeByDay := map[string]map[string]bool{}
	for _, task := range tasks {
		key := task.CreatedAt.UTC().Format("2006-01-02")
		if point := points[key]; point != nil {
			point.Tasks++
			addActiveUser(activeByDay, key, task.UserID)
		}
	}
	for _, log := range logs {
		key := log.CreatedAt.UTC().Format("2006-01-02")
		if point := points[key]; point != nil {
			point.Requests++
			switch log.Status {
			case model.ApiCallStatusSucceeded:
				requestTotals[key]++
				requestSuccess[key]++
			case model.ApiCallStatusFailed:
				requestTotals[key]++
			}
			addActiveUser(activeByDay, key, log.UserID)
		}
	}
	if !HasCreationDimensionFilter(filter) {
		for _, activity := range activities {
			key := activity.Day.UTC().Format("2006-01-02")
			if points[key] == nil || !MeaningfulActivity(activity) {
				continue
			}
			addActiveUser(activeByDay, key, activity.UserID)
		}
	}
	keys := make([]string, 0, len(points))
	for key := range points {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	result := make([]TrendPoint, 0, len(keys))
	for _, key := range keys {
		point := points[key]
		point.ActiveUsers = len(activeByDay[key])
		point.RequestSuccessRate = OptionalRatio(requestSuccess[key], requestTotals[key])
		result = append(result, *point)
	}
	return result
}

func addActiveUser(byDay map[string]map[string]bool, key string, userID string) {
	if byDay[key] == nil {
		byDay[key] = map[string]bool{}
	}
	byDay[key][userID] = true
}

// BuildModels 按模型与能力聚合任务、请求、用量和成功率。
func BuildModels(tasks []TaskFact, logs []model.ApiCallLog) []ModelRow {
	type accumulator struct {
		row            ModelRow
		users          map[string]bool
		taskSuccess    int
		taskTotal      int
		requestSuccess int
		requestTotal   int
		durations      []int64
	}
	items := map[string]*accumulator{}
	get := func(modelName string, capability string) *accumulator {
		if modelName == "" {
			modelName = "未识别"
		}
		key := modelName + "\x00" + capability
		if items[key] == nil {
			items[key] = &accumulator{row: ModelRow{Model: modelName, Capability: capability}, users: map[string]bool{}}
		}
		return items[key]
	}
	for _, task := range tasks {
		item := get(task.Model, task.Capability)
		item.row.Tasks++
		item.users[task.UserID] = true
		if task.Status != model.TaskStatusCancelled {
			item.taskTotal++
			if task.Status == model.TaskStatusSucceeded {
				item.taskSuccess++
			}
		}
	}
	for _, log := range logs {
		item := get(log.Model, log.Capability)
		item.row.Requests++
		item.users[log.UserID] = true
		item.durations = append(item.durations, log.DurationMs)
		switch log.Status {
		case model.ApiCallStatusSucceeded:
			item.requestTotal++
			item.requestSuccess++
		case model.ApiCallStatusFailed:
			item.requestTotal++
		}
		if log.UsageAvailable {
			item.row.UsageAvailable = true
			item.row.InputTokens += log.InputTokens
			item.row.OutputTokens += log.OutputTokens
			item.row.CachedTokens += log.CachedTokens
		}
		item.row.MediaCount += log.MediaCount
		item.row.VideoSeconds += log.VideoSeconds
	}
	result := make([]ModelRow, 0, len(items))
	for _, item := range items {
		item.row.UniqueUsers = len(item.users)
		item.row.TaskSuccessRate = OptionalRatio(item.taskSuccess, item.taskTotal)
		item.row.RequestSuccessRate = OptionalRatio(item.requestSuccess, item.requestTotal)
		item.row.P50DurationMs = Percentile(item.durations, 0.5)
		item.row.P95DurationMs = Percentile(item.durations, 0.95)
		result = append(result, item.row)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Tasks == result[j].Tasks {
			return result[i].Requests > result[j].Requests
		}
		return result[i].Tasks > result[j].Tasks
	})
	return result
}

// BuildUsers 按用户聚合活动、任务和常用模型。
func BuildUsers(filter Filter, tasks []TaskFact, logs []model.ApiCallLog, activities []model.UserDailyActivity, users []model.User) []UserRow {
	names := map[string]string{}
	for _, user := range users {
		names[user.ID] = kernel.FirstNonEmpty(user.DisplayName, user.Username)
	}
	rows := map[string]*UserRow{}
	models := map[string]map[string]int{}
	get := func(userID string) *UserRow {
		if rows[userID] == nil {
			rows[userID] = &UserRow{UserID: userID, Name: kernel.FirstNonEmpty(names[userID], userID)}
		}
		return rows[userID]
	}
	if !HasCreationDimensionFilter(filter) {
		for _, activity := range activities {
			if activity.Day.Before(filter.From) || !activity.Day.Before(filter.To) || !MeaningfulActivity(activity) {
				continue
			}
			row := get(activity.UserID)
			row.ActiveDays++
			row.AgentMessages += activity.AgentMessageCount
			if activity.CanvasActive {
				row.CanvasDays++
			}
			row.Assets += activity.AssetCount
			row.Resources += activity.ResourceCount
		}
	}
	for _, task := range tasks {
		if models[task.UserID] == nil {
			models[task.UserID] = map[string]int{}
		}
		models[task.UserID][task.Model]++
		get(task.UserID).Tasks++
	}
	if HasCreationDimensionFilter(filter) {
		activeDays := map[string]map[string]bool{}
		for _, log := range logs {
			get(log.UserID)
			if activeDays[log.UserID] == nil {
				activeDays[log.UserID] = map[string]bool{}
			}
			activeDays[log.UserID][log.CreatedAt.UTC().Format("2006-01-02")] = true
		}
		for userID, days := range activeDays {
			get(userID).ActiveDays = len(days)
		}
	}
	result := make([]UserRow, 0, len(rows))
	for userID, row := range rows {
		bestCount := 0
		for modelName, count := range models[userID] {
			if modelName != "" && count > bestCount {
				row.CommonModel, bestCount = modelName, count
			}
		}
		result = append(result, *row)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Tasks == result[j].Tasks {
			return result[i].ActiveDays > result[j].ActiveDays
		}
		return result[i].Tasks > result[j].Tasks
	})
	return result
}

// BuildFailures 按失败分类与模型聚合失败请求，保留最近一次错误摘要。
func BuildFailures(logs []model.ApiCallLog) []FailureRow {
	items := map[string]*FailureRow{}
	for _, log := range logs {
		if log.Status != model.ApiCallStatusFailed {
			continue
		}
		typeName := classifyAPICallError(log)
		modelName := kernel.FirstNonEmpty(log.Model, "未识别")
		key := typeName + "\x00" + modelName
		if items[key] == nil {
			items[key] = &FailureRow{Type: typeName, Model: modelName}
		}
		item := items[key]
		item.Count++
		if log.CreatedAt.After(item.LastSeenAt) {
			item.LastSeenAt = log.CreatedAt
			item.LastError = kernel.TruncateRunes(log.Error, 180)
		}
	}
	result := make([]FailureRow, 0, len(items))
	for _, item := range items {
		result = append(result, *item)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Count > result[j].Count })
	return result
}

func classifyAPICallError(log model.ApiCallLog) string {
	value := strings.ToLower(log.Error)
	switch {
	case log.ErrorCode == contentModerationErrorCode:
		return "内容审核"
	case strings.Contains(value, "timeout"), strings.Contains(value, "超时"), log.StatusCode == 408, log.StatusCode == 504, log.StatusCode == 524:
		return "超时"
	case log.StatusCode == 401 || log.StatusCode == 403 || strings.Contains(value, "unauthorized"):
		return "鉴权失败"
	case log.StatusCode == 429 || strings.Contains(value, "rate limit"):
		return "限流"
	case log.StatusCode >= 400 && log.StatusCode < 500:
		return "请求参数"
	case log.StatusCode >= 500:
		return "上游服务"
	case value != "":
		return "网络或客户端"
	default:
		return "未知错误"
	}
}

// MeaningfulActivity 判定一条日活记录是否代表真实使用。
func MeaningfulActivity(activity model.UserDailyActivity) bool {
	return activity.TaskCount > 0 || activity.AgentMessageCount > 0 || activity.CanvasActive || activity.AssetCount > 0 || activity.ResourceCount > 0
}

func rollingActiveUsers(activities []model.UserDailyActivity, tasks []TaskFact, logs []model.ApiCallLog, from time.Time, to time.Time) int {
	users := map[string]bool{}
	for _, activity := range activities {
		if !activity.Day.Before(from) && activity.Day.Before(to) && MeaningfulActivity(activity) {
			users[activity.UserID] = true
		}
	}
	for _, task := range tasks {
		if !task.CreatedAt.Before(from) && task.CreatedAt.Before(to) {
			users[task.UserID] = true
		}
	}
	for _, log := range logs {
		if !log.CreatedAt.Before(from) && log.CreatedAt.Before(to) {
			users[log.UserID] = true
		}
	}
	return len(users)
}

func successRateLogs(logs []model.ApiCallLog) float64 {
	succeeded, failed := 0, 0
	for _, log := range logs {
		if log.Status == model.ApiCallStatusSucceeded {
			succeeded++
		} else if log.Status == model.ApiCallStatusFailed {
			failed++
		}
	}
	return ratio(succeeded, succeeded+failed)
}

func ratio(value int, total int) float64 {
	if total == 0 {
		return 0
	}
	return float64(value) * 100 / float64(total)
}

// OptionalRatio 区分“没有样本”和“成功率为 0”，前者返回 nil。
func OptionalRatio(value int, total int) *float64 {
	if total == 0 {
		return nil
	}
	result := ratio(value, total)
	return &result
}

// UpstreamCreateLogs 只保留发往上游的生成请求。图片、视频的轮询结果已合并进
// create 根记录；轮询、下载、上传、本地保存等阶段若再计入，会重复放大请求数并
// 拉低成功率与 P95。
func UpstreamCreateLogs(logs []model.ApiCallLog) []model.ApiCallLog {
	result := make([]model.ApiCallLog, 0, len(logs))
	for _, log := range logs {
		if log.RequestKind == "create" {
			result = append(result, log)
		}
	}
	return result
}

// Percentile 返回按最近秩取整的百分位，空切片返回 0。
func Percentile(values []int64, quantile float64) int64 {
	if len(values) == 0 {
		return 0
	}
	items := append([]int64(nil), values...)
	sort.Slice(items, func(i, j int) bool { return items[i] < items[j] })
	index := int(float64(len(items)-1)*quantile + 0.5)
	return items[index]
}

// HasCreationDimensionFilter 表示查询使用了模型/渠道/能力维度过滤。
func HasCreationDimensionFilter(filter Filter) bool {
	return filter.Model != "" || filter.ChannelID != "" || filter.Capability != ""
}

// TasksWithLoggedRequests 只保留在调用日志中出现过请求的任务，用于渠道维度过滤。
func TasksWithLoggedRequests(tasks []TaskFact, logs []model.ApiCallLog) []TaskFact {
	ids := map[string]bool{}
	for _, log := range logs {
		if log.TaskID != "" {
			ids[log.TaskID] = true
		}
	}
	result := make([]TaskFact, 0, len(tasks))
	for _, task := range tasks {
		if ids[task.ID] {
			result = append(result, task)
		}
	}
	return result
}

// FinancialRecords 把已结算订单归到首条可计费调用：重试、轮询不能重复计入收入，
// 历史订单使用下单价格快照，缺失成本时不反查当前价格。
func FinancialRecords(logs []model.ApiCallLog, orders map[string]model.BillingOrder, dependencies Dependencies) (map[string]FinancialRecord, error) {
	byOrder := make(map[string]model.ApiCallLog)
	for _, log := range logs {
		order, exists := orders[log.BillingOrderID]
		if !log.Billable || !exists || order.UserID != log.UserID || order.ChannelID != log.ChannelID || order.Status != model.BillingStatusSettled {
			continue
		}
		switch log.RequestKind {
		case "poll", "download", "upload", "workflow-schema", "cancel-query", "cancel":
			continue
		}
		previous, exists := byOrder[order.ID]
		if !exists || log.CreatedAt.Before(previous.CreatedAt) || (log.CreatedAt.Equal(previous.CreatedAt) && log.ID < previous.ID) {
			byOrder[order.ID] = log
		}
	}
	records := make(map[string]FinancialRecord, len(byOrder))
	for id, log := range byOrder {
		order := orders[id]
		cost, err := resolveCreditCost(dependencies, order)
		if err != nil {
			return nil, err
		}
		records[log.ID] = FinancialRecord{Log: log, Revenue: order.ActualAmountMicrocredits, Cost: cost}
	}
	return records, nil
}

// resolveCreditCost 是成本回调的唯一入口：未注入时 fail closed，已注入时直接转发，
// 避免装饰和财务聚合各自复制一套 nil 判断。
func resolveCreditCost(dependencies Dependencies, order model.BillingOrder) (*int64, error) {
	if dependencies.CreditCost == nil {
		return nil, ErrCreditCostPortMissing
	}
	return dependencies.CreditCost(order)
}

// AddFinancialRecord 把一个订单的实收和成本累加到财务汇总；只有全部订单都有
// 成本时才给出利润和利润率。
func AddFinancialRecord(finance *Finance, record FinancialRecord) {
	finance.SettledOrders++
	finance.RevenueMicrocredits += record.Revenue
	if record.Cost != nil {
		finance.CostedOrders++
		finance.CostMicrocredits += *record.Cost
	}
	finance.ProfitMicrocredits, finance.ProfitMargin = nil, nil
	if finance.CostedOrders == finance.SettledOrders {
		profit := finance.RevenueMicrocredits - finance.CostMicrocredits
		finance.ProfitMicrocredits = &profit
		if finance.RevenueMicrocredits > 0 {
			margin := float64(profit) * 100 / float64(finance.RevenueMicrocredits)
			finance.ProfitMargin = &margin
		}
	}
}

// ApplyFinance 把订单财务汇总挂到 KPI、趋势和模型行；趋势按订单首条可计费调用的
// 日期归属，与 KPI 同一口径。
func ApplyFinance(overview *Overview, records map[string]FinancialRecord) {
	rows := make(map[[2]string]*Finance, len(overview.Models))
	for index := range overview.Models {
		row := &overview.Models[index]
		rows[[2]string{row.Model, row.Capability}] = &row.Finance
	}
	points := make(map[string]*TrendPoint, len(overview.Trend))
	for index := range overview.Trend {
		points[overview.Trend[index].Day] = &overview.Trend[index]
	}
	for _, record := range records {
		AddFinancialRecord(&overview.KPI.Finance, record)
		if point := points[record.Log.CreatedAt.UTC().Format("2006-01-02")]; point != nil {
			point.ConsumedMicrocredits += record.Revenue
		}
		if row := rows[[2]string{kernel.FirstNonEmpty(record.Log.Model, "未识别"), record.Log.Capability}]; row != nil {
			AddFinancialRecord(row, record)
		}
	}
}
