package analytics

import (
	"errors"
	"time"

	"yingce/backend/internal/model"
)

// ErrCreditCostPortMissing 表示调用方没有注入积分成本解析函数；需要成本时必须
// 显式失败，不能静默按 0 计费。
var ErrCreditCostPortMissing = errors.New("analytics: credit cost resolver is not configured")

// CreditCostFunc 解析一个已结算订单的冻结成本快照。返回 *int64 以区分“明确 0
// 成本”和“成本未知”；analytics 不 import billing。
type CreditCostFunc func(model.BillingOrder) (*int64, error)

// Dependencies 是调用方注入的域回调：积分成本、供应商失败详情和用户可读错误。
// 缺失成本回调时，任何需要成本聚合的路径都会返回 ErrCreditCostPortMissing。
type Dependencies struct {
	CreditCost      CreditCostFunc
	FailureDetails  func(payload map[string]any) (code string, message string)
	UserFacingError func(statusCode int, body string) string
}

// Query 是管理端统计与明细查询的原始输入；空区间和时间格式由 NormalizeFilter 归一。
type Query struct {
	From       string
	To         string
	UserID     string
	Model      string
	ChannelID  string
	Capability string
}

// Filter 是归一化后的只读时间窗与维度过滤条件。
//
// 该类型是 analytics 自有的查询合同，不依赖 repository 类型；调用方负责把
// Filter 再映射到具体的仓储查询参数。
type Filter struct {
	From       time.Time
	To         time.Time
	UserID     string
	Model      string
	ChannelID  string
	Capability string
}

// Finance 是一个统计维度上的已结算订单财务汇总。
type Finance struct {
	SettledOrders       int      `json:"settledOrders"`
	CostedOrders        int      `json:"costedOrders"`
	RevenueMicrocredits int64    `json:"revenueMicrocredits"`
	CostMicrocredits    int64    `json:"costMicrocredits"`
	ProfitMicrocredits  *int64   `json:"profitMicrocredits"`
	ProfitMargin        *float64 `json:"profitMargin"`
}

// Overview 是管理端运营概览的响应合同。
type Overview struct {
	From     time.Time    `json:"from"`
	To       time.Time    `json:"to"`
	KPI      KPI          `json:"kpi"`
	Trend    []TrendPoint `json:"trend"`
	Models   []ModelRow   `json:"models"`
	Users    []UserRow    `json:"users"`
	Failures []FailureRow `json:"failures"`
}

// KPI 是概览顶部的汇总指标。
type KPI struct {
	ActiveUsers              int     `json:"activeUsers"`
	DAU                      int     `json:"dau"`
	WAU                      int     `json:"wau"`
	MAU                      int     `json:"mau"`
	GenerationTasks          int     `json:"generationTasks"`
	UpstreamRequests         int     `json:"upstreamRequests"`
	SuccessRate              float64 `json:"successRate"`
	P95DurationMs            int64   `json:"p95DurationMs"`
	CurrentQueuedTasks       int64   `json:"currentQueuedTasks"`
	Finance                  Finance `json:"finance"`
	TotalBalanceMicrocredits int64   `json:"totalBalanceMicrocredits"`
}

// TrendPoint 是单日趋势点。成功率在分母为 0 时为 null：没有请求或任务的日子
// 不能画成 0%。
type TrendPoint struct {
	Day                  string   `json:"day"`
	Tasks                int      `json:"tasks"`
	Requests             int      `json:"requests"`
	ActiveUsers          int      `json:"activeUsers"`
	RequestSuccessRate   *float64 `json:"requestSuccessRate"`
	ConsumedMicrocredits int64    `json:"consumedMicrocredits"`
}

// ModelRow 是按模型和能力聚合的统计行。
type ModelRow struct {
	Model              string   `json:"model"`
	Capability         string   `json:"capability"`
	Tasks              int      `json:"tasks"`
	Requests           int      `json:"requests"`
	UniqueUsers        int      `json:"uniqueUsers"`
	TaskSuccessRate    *float64 `json:"taskSuccessRate"`
	RequestSuccessRate *float64 `json:"requestSuccessRate"`
	P50DurationMs      int64    `json:"p50DurationMs"`
	P95DurationMs      int64    `json:"p95DurationMs"`
	InputTokens        int64    `json:"inputTokens"`
	OutputTokens       int64    `json:"outputTokens"`
	CachedTokens       int64    `json:"cachedTokens"`
	UsageAvailable     bool     `json:"usageAvailable"`
	MediaCount         int      `json:"mediaCount"`
	VideoSeconds       int      `json:"videoSeconds"`
	Finance            Finance  `json:"finance"`
}

// UserRow 是按用户聚合的统计行。
type UserRow struct {
	UserID        string `json:"userId"`
	Name          string `json:"name"`
	ActiveDays    int    `json:"activeDays"`
	Tasks         int    `json:"tasks"`
	AgentMessages int    `json:"agentMessages"`
	CanvasDays    int    `json:"canvasDays"`
	Assets        int    `json:"assets"`
	Resources     int    `json:"resources"`
	CommonModel   string `json:"commonModel"`
}

// FailureRow 是按失败分类和模型聚合的失败行。
type FailureRow struct {
	Type       string    `json:"type"`
	Model      string    `json:"model"`
	Count      int       `json:"count"`
	LastError  string    `json:"lastError"`
	LastSeenAt time.Time `json:"lastSeenAt"`
}

// LogQuery 是管理端 API 调用日志列表与导出的查询条件。
type LogQuery struct {
	AnalyticsQuery Query
	RecordType     string
	Keyword        string
	Status         string
	IDs            []string
	Page           int
	Limit          int
}

// LogPage 是管理端 API 调用日志的分页响应。
type LogPage struct {
	Logs  []model.ApiCallLog `json:"logs"`
	Total int64              `json:"total"`
	Page  int                `json:"page"`
	Limit int                `json:"pageSize"`
}

// FinancialRecord 是一个已结算订单的首条可计费调用及其收入/成本。
type FinancialRecord struct {
	Log     model.ApiCallLog
	Revenue int64
	Cost    *int64
}

// TaskFact 是聚合所需的只读任务快照。Capability 由调用方从任务类型投影，
// analytics 不 import internal/task。
type TaskFact struct {
	ID         string
	UserID     string
	Model      string
	Capability string
	Status     model.TaskStatus
	CreatedAt  time.Time
}

// OverviewSnapshot 是一次概览聚合的只读输入。Logs/RollingLogs 保存窗口内全部
// 调用，BuildOverview 内部再按 create 收敛请求指标。
type OverviewSnapshot struct {
	Tasks        []TaskFact
	RollingTasks []TaskFact
	RollingLogs  []model.ApiCallLog
	Logs         []model.ApiCallLog
	Activities   []model.UserDailyActivity
	Users        []model.User
}

// UserRef 是日志展示所需的用户名称，不包含任何凭据。
type UserRef struct {
	DisplayName string
	Username    string
}

// TaskRef 是日志展示所需的任务状态与媒体预览，不含任务输入或凭据。
type TaskRef struct {
	UserID      string
	Status      model.TaskStatus
	MediaStage  string
	PreviewURL  string
	PreviewKind string
}

// Decoration 是 API 调用日志展示层的只读引用集合；调用方负责从仓储加载。
type Decoration struct {
	ChannelNames map[string]string
	Users        map[string]UserRef
	Tasks        map[string]TaskRef
	Orders       map[string]model.BillingOrder
}
