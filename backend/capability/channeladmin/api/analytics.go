package api

import (
	"context"
	"time"
)

// CallLogAnalyticsKPI is the top-level aggregate over the filtered call log.
// SuccessRate is nil when there are no requests; average and P95 latency are
// zero when the window is empty.
type CallLogAnalyticsKPI struct {
	Total        int64    `json:"total"`
	Succeeded    int64    `json:"succeeded"`
	Failed       int64    `json:"failed"`
	SuccessRate  *float64 `json:"success_rate"`
	AvgLatencyMS int64    `json:"avg_latency_ms"`
	P95LatencyMS int64    `json:"p95_latency_ms"`
	UniqueUsers  int64    `json:"unique_users"`
}

// CallLogTrendPoint is one UTC-day bucket in the analytics trend.
type CallLogTrendPoint struct {
	Day          string   `json:"day"`
	Requests     int64    `json:"requests"`
	Succeeded    int64    `json:"succeeded"`
	Failed       int64    `json:"failed"`
	SuccessRate  *float64 `json:"success_rate"`
	AvgLatencyMS int64    `json:"avg_latency_ms"`
}

// CallLogModelStat aggregates one (model, capability) bucket.
type CallLogModelStat struct {
	Model        string   `json:"model"`
	Capability   string   `json:"capability"`
	Requests     int64    `json:"requests"`
	Succeeded    int64    `json:"succeeded"`
	Failed       int64    `json:"failed"`
	SuccessRate  *float64 `json:"success_rate"`
	UniqueUsers  int64    `json:"unique_users"`
	AvgLatencyMS int64    `json:"avg_latency_ms"`
}

// CallLogUserStat aggregates one user bucket.
type CallLogUserStat struct {
	UserID      string    `json:"user_id"`
	Requests    int64     `json:"requests"`
	Succeeded   int64     `json:"succeeded"`
	Failed      int64     `json:"failed"`
	SuccessRate *float64  `json:"success_rate"`
	LastSeenAt  time.Time `json:"last_seen_at"`
}

// CallLogFailureStat aggregates one failure (model, capability, error summary)
// bucket among failed calls.
type CallLogFailureStat struct {
	Model        string    `json:"model"`
	Capability   string    `json:"capability"`
	ErrorSummary string    `json:"error_summary"`
	Count        int64     `json:"count"`
	LastSeenAt   time.Time `json:"last_seen_at"`
}

// CallLogAnalytics is the read-only aggregate projection over api_call_logs.
// It never reads another domain's tables. Every slice is non-nil: empty
// results serialize as [] rather than null.
type CallLogAnalytics struct {
	From     time.Time            `json:"from"`
	To       time.Time            `json:"to"`
	KPI      CallLogAnalyticsKPI  `json:"kpi"`
	Trend    []CallLogTrendPoint  `json:"trend"`
	Models   []CallLogModelStat   `json:"models"`
	Users    []CallLogUserStat    `json:"users"`
	Failures []CallLogFailureStat `json:"failures"`
}

// CallLogAnalyticsReader is the admin analytics read axis.
type CallLogAnalyticsReader interface {
	CallLogAnalytics(ctx context.Context, filter CallLogFilter) (CallLogAnalytics, error)
}

// CallLogAnalyticsStore is the persistence port for the analytics aggregate.
// It is a narrow extension of Store so the existing in-memory fakes keep
// compiling; the module type-asserts this port before calling it.
type CallLogAnalyticsStore interface {
	CallLogAnalytics(ctx context.Context, filter CallLogFilter) (CallLogAnalytics, error)
}
