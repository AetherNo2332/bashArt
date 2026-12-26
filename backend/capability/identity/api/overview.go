// axis: identity.api.admin-overview | root: UserOverviewReader

package api

import "context"

// UserOverviewTotals is the read-only account-fact summary the administrator
// overview aggregates. Every count comes from the users table identity owns;
// the reader never reads another domain's rows or the business-activity ledger.
//
// ActiveUsers / DisabledUsers split the accounts by lifecycle status; Admins
// counts active administrators only. Login-active user figures (DAU/WAU/MAU)
// are owned by the ActivityMetricsReader over the login-activity ledger and are
// deliberately not repeated here.
type UserOverviewTotals struct {
	TotalUsers    int `json:"total_users"`
	ActiveUsers   int `json:"active_users"`
	DisabledUsers int `json:"disabled_users"`
	Admins        int `json:"admins"`
}

// UserOverviewReader is the administrator overview read-only port over the
// account facts owned by identity. It returns explicit zeros for an empty
// account table; a read failure is reported as unavailable, never fabricated
// as a zero summary.
type UserOverviewReader interface {
	// UserOverviewTotals aggregates the account lifecycle counts owned by
	// identity for the overview strip.
	UserOverviewTotals(ctx context.Context) (UserOverviewTotals, error)
}
