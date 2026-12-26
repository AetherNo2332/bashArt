package api

import (
	"context"
	"time"
)

// Error-type vocabulary for failure grouping. ErrorType is derived on the Go
// side from the stored error_summary; error_summary itself is never rewritten,
// and the classification rule lives in a single Go declaration (no second
// copy in SQL).
const (
	// ErrorTypeTimeout covers upstream / gateway timeout failures.
	ErrorTypeTimeout = "timeout"
	// ErrorTypeOther is the closed fallback for every other failure class.
	ErrorTypeOther = "other"
)

// AnalyticsUserTopModelLimit bounds how many most-called models one user
// bucket reports in TopModels. It is the single source for the per-user top-N.
const AnalyticsUserTopModelLimit = 3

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

// CallLogModelStat aggregates one (model, capability) bucket. P50/P95 are the
// bucket latency percentiles over the same filtered window as the rest of the
// aggregate.
//
// Sample: every row of this (model, capability) bucket in the filtered window.
// No per-bucket sample cap is imposed; the window itself is bounded upstream by
// the analytics time-span validation.
//
// Rank rule (nearest-rank, identical to the KPI P95): sort the sample
// ascending and pick the element at offset (n-1)*p/100 using integer division;
// an empty sample reports zero.
type CallLogModelStat struct {
	Model        string   `json:"model"`
	Capability   string   `json:"capability"`
	Requests     int64    `json:"requests"`
	Succeeded    int64    `json:"succeeded"`
	Failed       int64    `json:"failed"`
	SuccessRate  *float64 `json:"success_rate"`
	UniqueUsers  int64    `json:"unique_users"`
	AvgLatencyMS int64    `json:"avg_latency_ms"`
	P50LatencyMS int64    `json:"p50_latency_ms"`
	P95LatencyMS int64    `json:"p95_latency_ms"`
}

// CallLogUserStat aggregates one user bucket. TopModels lists the models this
// user called most often in the filtered window, up to
// AnalyticsUserTopModelLimit entries. Models are ranked by request count
// descending; ties break by model name ascending for a deterministic result.
// The slice is always a non-nil empty slice when the user has no model calls.
type CallLogUserStat struct {
	UserID      string    `json:"user_id"`
	Requests    int64     `json:"requests"`
	Succeeded   int64     `json:"succeeded"`
	Failed      int64     `json:"failed"`
	SuccessRate *float64  `json:"success_rate"`
	LastSeenAt  time.Time `json:"last_seen_at"`
	TopModels   []string  `json:"top_models"`
	// UserDisplayName is the read-time display name projected through the
	// optional UserNames port; empty (omitted) when unknown or unwired.
	UserDisplayName string `json:"user_display_name,omitempty"`
}

// CallLogFailureStat aggregates one failure (model, capability, errorType,
// errorSummary) bucket among failed calls. ErrorType is the deterministic
// Go-side derivation of ErrorSummary; it only drives grouping and never
// rewrites the stored summary.
type CallLogFailureStat struct {
	Model        string    `json:"model"`
	Capability   string    `json:"capability"`
	ErrorType    string    `json:"error_type"`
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
