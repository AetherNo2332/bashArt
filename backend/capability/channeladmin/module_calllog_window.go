package channeladmin

import (
	"fmt"
	"time"

	"bashart/backend/capability/channeladmin/api"
)

// normalizeCallLogWindow fills an empty From/To with the default near-30-day
// window (To = now UTC; From = To - 30*24h) and validates the span. It returns
// the normalized UTC boundaries and ErrInvalidCallLog when From > To or the
// span exceeds CallLogMaxWindow. The same function backs the list, stats,
// analytics and CSV export axes so there is one upper bound and one default.
func normalizeCallLogWindow(from, to, now time.Time) (time.Time, time.Time, error) {
	if to.IsZero() {
		to = now
	}
	if from.IsZero() {
		from = to.Add(-api.CallLogDefaultWindow)
	}
	if from.After(to) {
		return time.Time{}, time.Time{}, fmt.Errorf("%w: call log window starts after it ends", api.ErrInvalidCallLog)
	}
	if to.Sub(from) > api.CallLogMaxWindow {
		return time.Time{}, time.Time{}, fmt.Errorf("%w: call log window exceeds 366 days", api.ErrInvalidCallLog)
	}
	return from.UTC(), to.UTC(), nil
}
