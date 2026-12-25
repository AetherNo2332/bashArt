package identity

import (
	"context"
	"fmt"
	"time"

	"bashart/backend/capability/identity/api"
)

// activityDayLayout is the UTC natural-day wire/ledger date format. Fixed width
// keeps lexicographic order equal to chronological order.
const activityDayLayout = "2006-01-02"

func activityDay(t time.Time) string { return t.UTC().Format(activityDayLayout) }

// recordLoginActivity best-effort records one successful login against the
// activity ledger. The login session has already committed when this runs; a
// ledger failure must not roll back or fail the login. The missing day simply
// shows up as absent on the next read. This capability root has no in-process
// logger, so the failure is absorbed here instead of printed (the same
// best-effort posture as the signup hook and the audit append).
func (m *Module) recordLoginActivity(ctx context.Context, userID string) {
	if m.deps.Activity == nil {
		return
	}
	now := m.deps.Now().UTC()
	if err := m.deps.Activity.RecordLogin(ctx, userID, activityDay(now), now); err != nil {
		_ = err
	}
}

// UserActivityMetrics implements the administrator read-only activity port. The
// windows are measured against the injected clock's UTC natural day:
//
//	DAU current  [asof-1d, asof]   previous [asof-2d, asof-1d]
//	WAU current  [asof-7d, asof]   previous [asof-14d, asof-7d]
//	MAU current  [asof-30d, asof]  previous [asof-60d, asof-30d]
//
// All day ranges are inclusive on the YYYY-MM-DD string boundary. The trend
// covers the most recent N natural days ending on asof; absent days are
// zero-filled, no future day is appended, and an empty ledger yields explicit
// zeros rather than an error.
func (m *Module) UserActivityMetrics(ctx context.Context, query api.UserActivityQuery) (api.UserActivityMetricsResult, error) {
	trendDays, err := normalizeTrendDays(query.TrendDays)
	if err != nil {
		return api.UserActivityMetricsResult{}, err
	}
	now := m.deps.Now().UTC()
	asOf := now.Truncate(24 * time.Hour)
	result := api.UserActivityMetricsResult{
		AsOf:       activityDay(asOf),
		Scope:      api.ActivityScopeLoginActive,
		WindowDays: trendDays,
	}

	if m.deps.Activity == nil {
		result.Trend = zeroTrend(asOf, trendDays)
		return result, nil
	}

	dau, err := m.activityPeriod(ctx,
		asOf.AddDate(0, 0, -1), asOf,
		asOf.AddDate(0, 0, -2), asOf.AddDate(0, 0, -1))
	if err != nil {
		return result, err
	}
	wau, err := m.activityPeriod(ctx,
		asOf.AddDate(0, 0, -7), asOf,
		asOf.AddDate(0, 0, -14), asOf.AddDate(0, 0, -7))
	if err != nil {
		return result, err
	}
	mau, err := m.activityPeriod(ctx,
		asOf.AddDate(0, 0, -30), asOf,
		asOf.AddDate(0, 0, -60), asOf.AddDate(0, 0, -30))
	if err != nil {
		return result, err
	}
	result.DAU, result.WAU, result.MAU = dau, wau, mau

	start := asOf.AddDate(0, 0, -(trendDays - 1))
	rows, err := m.deps.Activity.DailyActivity(ctx, activityDay(start), activityDay(asOf))
	if err != nil {
		return result, classify(api.ErrUnavailable, err)
	}
	result.Trend = fillTrend(start, asOf, rows)
	return result, nil
}

// activityPeriod counts distinct active users in the current and previous
// inclusive day windows and derives the delta and basis-point change. RateBPS
// stays nil when the previous period was zero (no division by zero, no
// fabricated 0%).
func (m *Module) activityPeriod(ctx context.Context, curStart, curEnd, prevStart, prevEnd time.Time) (api.ActivityMetricPeriod, error) {
	current, err := m.deps.Activity.CountActiveUsersInWindow(ctx, activityDay(curStart), activityDay(curEnd))
	if err != nil {
		return api.ActivityMetricPeriod{}, classify(api.ErrUnavailable, err)
	}
	previous, err := m.deps.Activity.CountActiveUsersInWindow(ctx, activityDay(prevStart), activityDay(prevEnd))
	if err != nil {
		return api.ActivityMetricPeriod{}, classify(api.ErrUnavailable, err)
	}
	period := api.ActivityMetricPeriod{Current: current, Previous: previous, Delta: current - previous}
	if previous > 0 {
		bps := int64((current - previous) * 10000 / previous)
		period.RateBPS = &bps
	}
	return period, nil
}

// normalizeTrendDays resolves the requested trend window: 0 is the default, an
// out-of-range value is ErrInvalid.
func normalizeTrendDays(days int) (int, error) {
	if days == 0 {
		return api.ActivityTrendDaysDefault, nil
	}
	if days < api.ActivityTrendDaysMin || days > api.ActivityTrendDaysMax {
		return 0, fmt.Errorf("%w: trend days must be between %d and %d",
			api.ErrInvalid, api.ActivityTrendDaysMin, api.ActivityTrendDaysMax)
	}
	return days, nil
}

// zeroTrend builds an explicit zero-filled series for the ledger-free path.
func zeroTrend(asOf time.Time, trendDays int) []api.ActivityTrendDay {
	return fillTrend(asOf.AddDate(0, 0, -(trendDays-1)), asOf, nil)
}

// fillTrend walks the inclusive [start, asOf] day series and merges the store
// rows by day; a calendar day with no ledger row keeps explicit zero counts.
func fillTrend(start, asOf time.Time, rows []api.ActivityTrendDay) []api.ActivityTrendDay {
	byDay := make(map[string]api.ActivityTrendDay, len(rows))
	for _, row := range rows {
		byDay[row.Day] = row
	}
	out := make([]api.ActivityTrendDay, 0, int(asOf.Sub(start).Hours()/24)+1)
	for day := start; !day.After(asOf); day = day.AddDate(0, 0, 1) {
		key := activityDay(day)
		if row, ok := byDay[key]; ok {
			out = append(out, row)
			continue
		}
		out = append(out, api.ActivityTrendDay{Day: key})
	}
	return out
}
