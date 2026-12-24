package store

import (
	"context"
	"sort"
	"strings"

	"bashart/backend/capability/channeladmin/api"
	"bashart/backend/foundation/sqldb"
)

// analyticsGroupLimit bounds the top-N buckets returned by the model / user /
// failure rankings. It is an advisory read cap, not a structural threshold.
const analyticsGroupLimit = 50

// successRate returns succeeded/total as a 0..1 rate, nil when total is zero.
func successRate(succeeded, total int64) *float64 {
	if total <= 0 {
		return nil
	}
	rate := float64(succeeded) / float64(total)
	return &rate
}

// CallLogAnalytics aggregates the filtered call log into the admin analytics
// projection. It reads only api_call_logs; every slice is non-nil.
func (s *S) CallLogAnalytics(ctx context.Context, filter api.CallLogFilter) (api.CallLogAnalytics, error) {
	f := buildCallLogFilter(filter)
	out := api.CallLogAnalytics{
		From:     filter.From,
		To:       filter.To,
		Trend:    []api.CallLogTrendPoint{},
		Models:   []api.CallLogModelStat{},
		Users:    []api.CallLogUserStat{},
		Failures: []api.CallLogFailureStat{},
	}

	kpi, err := s.analyticsKPI(ctx, f)
	if err != nil {
		return api.CallLogAnalytics{}, err
	}
	out.KPI = kpi

	trend, err := s.analyticsTrend(ctx, f)
	if err != nil {
		return api.CallLogAnalytics{}, err
	}
	out.Trend = trend

	models, err := s.analyticsModels(ctx, f)
	if err != nil {
		return api.CallLogAnalytics{}, err
	}
	out.Models = models

	users, err := s.analyticsUsers(ctx, f)
	if err != nil {
		return api.CallLogAnalytics{}, err
	}
	out.Users = users

	failures, err := s.analyticsFailures(ctx, f)
	if err != nil {
		return api.CallLogAnalytics{}, err
	}
	out.Failures = failures
	return out, nil
}

func (s *S) analyticsKPI(ctx context.Context, f callLogFilter) (api.CallLogAnalyticsKPI, error) {
	statement := `SELECT COUNT(*),
		COALESCE(SUM(CASE WHEN status='succeeded' THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN status='failed' THEN 1 ELSE 0 END), 0),
		COALESCE(AVG(latency_ms), 0),
		COUNT(DISTINCT user_id)` + callLogFrom() + f.clause()
	rows, err := s.query(ctx, statement, f.args...)
	if err != nil {
		return api.CallLogAnalyticsKPI{}, err
	}
	if !rows.Next() {
		rows.Close()
		return api.CallLogAnalyticsKPI{}, rows.Err()
	}
	var kpi api.CallLogAnalyticsKPI
	var avg sqldb.NullFloat64
	if err := rows.Scan(&kpi.Total, &kpi.Succeeded, &kpi.Failed, &avg, &kpi.UniqueUsers); err != nil {
		rows.Close()
		return api.CallLogAnalyticsKPI{}, err
	}
	rows.Close()
	kpi.AvgLatencyMS = int64(avg.Float64)
	kpi.SuccessRate = successRate(kpi.Succeeded, kpi.Total)

	if kpi.Total > 0 {
		// P95 over the sorted latency sample: offset = (total-1)*95/100. The
		// KPI rows are closed before this second query so the single-connection
		// test pool is never held by an open rows handle.
		offset := (kpi.Total - 1) * 95 / 100
		p95Rows, err := s.query(ctx, `SELECT latency_ms`+callLogFrom()+f.clause()+
			` ORDER BY latency_ms ASC LIMIT 1 OFFSET ?`, append(f.args, offset)...)
		if err != nil {
			return api.CallLogAnalyticsKPI{}, err
		}
		defer p95Rows.Close()
		if p95Rows.Next() {
			if err := p95Rows.Scan(&kpi.P95LatencyMS); err != nil {
				return api.CallLogAnalyticsKPI{}, err
			}
		}
	}
	return kpi, nil
}

func (s *S) analyticsTrend(ctx context.Context, f callLogFilter) ([]api.CallLogTrendPoint, error) {
	statement := `SELECT substr(created_at, 1, 10), COUNT(*),
		COALESCE(SUM(CASE WHEN status='succeeded' THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN status='failed' THEN 1 ELSE 0 END), 0),
		COALESCE(AVG(latency_ms), 0)` + callLogFrom() + f.clause() + `
		GROUP BY substr(created_at, 1, 10)
		ORDER BY substr(created_at, 1, 10) ASC`
	rows, err := s.query(ctx, statement, f.args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []api.CallLogTrendPoint{}
	for rows.Next() {
		var point api.CallLogTrendPoint
		var avg sqldb.NullFloat64
		if err := rows.Scan(&point.Day, &point.Requests, &point.Succeeded, &point.Failed, &avg); err != nil {
			return nil, err
		}
		point.AvgLatencyMS = int64(avg.Float64)
		point.SuccessRate = successRate(point.Succeeded, point.Requests)
		out = append(out, point)
	}
	return out, rows.Err()
}

// modelBucketKey identifies one (model, capability) percentile bucket.
type modelBucketKey struct {
	model      string
	capability string
}

func (s *S) analyticsModels(ctx context.Context, f callLogFilter) ([]api.CallLogModelStat, error) {
	statement := `SELECT model, capability, COUNT(*),
		COALESCE(SUM(CASE WHEN status='succeeded' THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN status='failed' THEN 1 ELSE 0 END), 0),
		COUNT(DISTINCT user_id),
		COALESCE(AVG(latency_ms), 0)` + callLogFrom() + f.clause() + `
		GROUP BY model, capability
		ORDER BY COUNT(*) DESC, model ASC, capability ASC
		LIMIT ?`
	rows, err := s.query(ctx, statement, append(f.args, analyticsGroupLimit)...)
	if err != nil {
		return nil, err
	}
	out := []api.CallLogModelStat{}
	for rows.Next() {
		var stat api.CallLogModelStat
		var avg sqldb.NullFloat64
		if err := rows.Scan(&stat.Model, &stat.Capability, &stat.Requests, &stat.Succeeded,
			&stat.Failed, &stat.UniqueUsers, &avg); err != nil {
			rows.Close()
			return nil, err
		}
		stat.AvgLatencyMS = int64(avg.Float64)
		stat.SuccessRate = successRate(stat.Succeeded, stat.Requests)
		out = append(out, stat)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// One sample query covers every bucket's latencies; percentiles are
	// computed in Go so there is no one-query-per-bucket N+1. The aggregate
	// rows above are already closed before this second query opens.
	sample, err := s.analyticsModelLatencies(ctx, f)
	if err != nil {
		return nil, err
	}
	for i := range out {
		key := modelBucketKey{out[i].Model, out[i].Capability}
		out[i].P50LatencyMS = percentileLatency(sample[key], 50)
		out[i].P95LatencyMS = percentileLatency(sample[key], 95)
	}
	return out, nil
}

// analyticsModelLatencies collects every (model, capability) latency sample in
// the filtered window in one query.
func (s *S) analyticsModelLatencies(ctx context.Context, f callLogFilter) (map[modelBucketKey][]int64, error) {
	rows, err := s.query(ctx, `SELECT model, capability, latency_ms`+callLogFrom()+f.clause(), f.args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sample := map[modelBucketKey][]int64{}
	for rows.Next() {
		var key modelBucketKey
		var latency int64
		if err := rows.Scan(&key.model, &key.capability, &latency); err != nil {
			return nil, err
		}
		sample[key] = append(sample[key], latency)
	}
	return sample, rows.Err()
}

// percentileLatency returns the p-th percentile of latencies using the same
// nearest-rank rule as the KPI P95: offset = (n-1)*p/100 with integer division;
// an empty sample yields zero. The sample is copied before sorting so the
// caller's slice stays untouched.
func percentileLatency(latencies []int64, p int) int64 {
	if len(latencies) == 0 {
		return 0
	}
	sorted := append([]int64(nil), latencies...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	offset := (len(sorted) - 1) * p / 100
	return sorted[offset]
}

func (s *S) analyticsUsers(ctx context.Context, f callLogFilter) ([]api.CallLogUserStat, error) {
	statement := `SELECT user_id, COUNT(*),
		COALESCE(SUM(CASE WHEN status='succeeded' THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN status='failed' THEN 1 ELSE 0 END), 0),
		MAX(created_at)` + callLogFrom() + f.clause() + `
		GROUP BY user_id
		ORDER BY COUNT(*) DESC, user_id ASC
		LIMIT ?`
	rows, err := s.query(ctx, statement, append(f.args, analyticsGroupLimit)...)
	if err != nil {
		return nil, err
	}
	out := []api.CallLogUserStat{}
	for rows.Next() {
		var stat api.CallLogUserStat
		var lastSeen string
		if err := rows.Scan(&stat.UserID, &stat.Requests, &stat.Succeeded, &stat.Failed, &lastSeen); err != nil {
			rows.Close()
			return nil, err
		}
		stat.LastSeenAt = parseTS(lastSeen)
		stat.SuccessRate = successRate(stat.Succeeded, stat.Requests)
		out = append(out, stat)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// One query covers every user's (model, count) pairs; top models are picked
	// in Go so there is no one-query-per-user N+1.
	modelCounts, err := s.analyticsUserModelCounts(ctx, f)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].TopModels = topModels(modelCounts[out[i].UserID], api.AnalyticsUserTopModelLimit)
	}
	return out, nil
}

// userModelCount is one (user, model) request count in the filtered window.
type userModelCount struct {
	model string
	count int64
}

// analyticsUserModelCounts collects every (user, model) count in one query.
// Blank model rows are dropped: they carry no model to rank.
func (s *S) analyticsUserModelCounts(ctx context.Context, f callLogFilter) (map[string][]userModelCount, error) {
	rows, err := s.query(ctx, `SELECT user_id, model, COUNT(*)`+callLogFrom()+f.clause()+
		` GROUP BY user_id, model`, f.args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[string][]userModelCount{}
	for rows.Next() {
		var userID, model string
		var count int64
		if err := rows.Scan(&userID, &model, &count); err != nil {
			return nil, err
		}
		if strings.TrimSpace(model) == "" {
			continue
		}
		counts[userID] = append(counts[userID], userModelCount{model: model, count: count})
	}
	return counts, rows.Err()
}

// topModels ranks the user's model counts descending and breaks ties by model
// name ascending, returning at most limit entries. The result is a non-nil
// empty slice when there are no counts.
func topModels(counts []userModelCount, limit int) []string {
	out := make([]string, 0, len(counts))
	sorted := append([]userModelCount(nil), counts...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].count != sorted[j].count {
			return sorted[i].count > sorted[j].count
		}
		return sorted[i].model < sorted[j].model
	})
	for i := range sorted {
		if len(out) >= limit {
			break
		}
		out = append(out, sorted[i].model)
	}
	return out
}

func (s *S) analyticsFailures(ctx context.Context, f callLogFilter) ([]api.CallLogFailureStat, error) {
	// The failure ranking only covers failed calls; combine with the shared
	// filter through AND.
	failed := callLogFilter{where: append(append([]string{}, f.where...), "status = ?"), args: append(append([]any{}, f.args...), "failed")}
	statement := `SELECT model, capability, error_summary, COUNT(*), MAX(created_at)` + callLogFrom() + failed.clause() + `
		GROUP BY model, capability, error_summary
		ORDER BY COUNT(*) DESC, model ASC, capability ASC
		LIMIT ?`
	rows, err := s.query(ctx, statement, append(failed.args, analyticsGroupLimit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []api.CallLogFailureStat{}
	for rows.Next() {
		var stat api.CallLogFailureStat
		var lastSeen string
		if err := rows.Scan(&stat.Model, &stat.Capability, &stat.ErrorSummary, &stat.Count, &lastSeen); err != nil {
			return nil, err
		}
		stat.LastSeenAt = parseTS(lastSeen)
		// ErrorType is a deterministic Go-side derivation of ErrorSummary; the
		// stored summary is never rewritten and SQL holds no second rule.
		stat.ErrorType = deriveErrorType(stat.ErrorSummary)
		out = append(out, stat)
	}
	return out, rows.Err()
}

// deriveErrorType classifies one stored error summary into the closed api
// error-type vocabulary. It is the single declaration of the classification
// rule; SQL must not repeat it. Matching is case-insensitive and substring
// based; an empty or blank summary falls back to api.ErrorTypeOther.
func deriveErrorType(summary string) string {
	lower := strings.ToLower(strings.TrimSpace(summary))
	if lower == "" {
		return api.ErrorTypeOther
	}
	switch {
	case strings.Contains(lower, "timeout"),
		strings.Contains(lower, "timed out"),
		strings.Contains(lower, "deadline exceeded"),
		strings.Contains(lower, "504"):
		return api.ErrorTypeTimeout
	default:
		return api.ErrorTypeOther
	}
}
