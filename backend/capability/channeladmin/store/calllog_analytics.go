package store

import (
	"context"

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
	defer rows.Close()
	out := []api.CallLogModelStat{}
	for rows.Next() {
		var stat api.CallLogModelStat
		var avg sqldb.NullFloat64
		if err := rows.Scan(&stat.Model, &stat.Capability, &stat.Requests, &stat.Succeeded,
			&stat.Failed, &stat.UniqueUsers, &avg); err != nil {
			return nil, err
		}
		stat.AvgLatencyMS = int64(avg.Float64)
		stat.SuccessRate = successRate(stat.Succeeded, stat.Requests)
		out = append(out, stat)
	}
	return out, rows.Err()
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
	defer rows.Close()
	out := []api.CallLogUserStat{}
	for rows.Next() {
		var stat api.CallLogUserStat
		var lastSeen string
		if err := rows.Scan(&stat.UserID, &stat.Requests, &stat.Succeeded, &stat.Failed, &lastSeen); err != nil {
			return nil, err
		}
		stat.LastSeenAt = parseTS(lastSeen)
		stat.SuccessRate = successRate(stat.Succeeded, stat.Requests)
		out = append(out, stat)
	}
	return out, rows.Err()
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
		out = append(out, stat)
	}
	return out, rows.Err()
}
