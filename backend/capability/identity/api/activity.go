// axis: identity.api.activity | root: ActivityMetricsReader

package api

import "context"

// ActivityScopeLoginActive is the explicit scope label of this read surface:
// it measures login-active users (a session minted on a successful login), not
// the legacy "real usage" active set that unions business-activity days, tasks
// and create-type API calls. The wire carries this label so a consumer cannot
// read the two口径 as the same metric.
const ActivityScopeLoginActive = "login_active"

// ActivityTrendDaysDefault is the trend window when the query omits it.
const ActivityTrendDaysDefault = 30

// ActivityTrendDaysMin / ActivityTrendDaysMax bound the caller-selected trend
// window. A value outside [min, max] is api.ErrInvalid; 0 means "use default".
const (
	ActivityTrendDaysMin = 1
	ActivityTrendDaysMax = 90
)

// UserActivityQuery selects the activity metric projection. TrendDays is the
// number of recent natural days the trend series covers; 0 means
// ActivityTrendDaysDefault.
// seam: identity/activity / ActivityMetricsReader 端口查询参数（handler 由 query 构造），不出 wire
type UserActivityQuery struct {
	TrendDays int
}

// ActivityMetricPeriod is one DAU / WAU / MAU figure plus the comparable
// previous period. Delta is current minus previous; RateBPS is the relative
// change in basis points, nil when the previous period was zero (no division
// by zero, no fabricated 0%).
type ActivityMetricPeriod struct {
	Current  int    `json:"current"`
	Previous int    `json:"previous"`
	Delta    int    `json:"delta"`
	RateBPS  *int64 `json:"rate_bps"`
}

// ActivityTrendDay is one bucket of the daily trend: ActiveUsers counts
// distinct active users that day, Logins sums the recorded login count. A
// missing calendar day is filled with explicit zeros by the caller; the store
// never fabricates history.
type ActivityTrendDay struct {
	Day         string `json:"day"`
	ActiveUsers int    `json:"active_users"`
	Logins      int    `json:"logins"`
}

// UserActivityMetricsResult is the read-only activity projection for the admin
// surface. AsOf is the UTC calendar date the windows are measured against.
type UserActivityMetricsResult struct {
	AsOf       string               `json:"as_of"`
	Scope      string               `json:"scope"`
	WindowDays int                  `json:"window_days"`
	DAU        ActivityMetricPeriod `json:"dau"`
	WAU        ActivityMetricPeriod `json:"wau"`
	MAU        ActivityMetricPeriod `json:"mau"`
	Trend      []ActivityTrendDay   `json:"trend"`
}

// ActivityMetricsReader is the administrator read-only port over the identity
// login-activity ledger. It never returns a store handle or another domain's
// rows; an empty ledger yields explicit zeros and a zero-filled trend, not an
// error.
type ActivityMetricsReader interface {
	UserActivityMetrics(ctx context.Context, query UserActivityQuery) (UserActivityMetricsResult, error)
}
