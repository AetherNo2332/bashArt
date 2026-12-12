package drama

import (
	"time"

	"yingce/backend/internal/model"
)

// A production's spend always follows the billing order's current status: a
// settled order counts its actual amount, a refunded order counts zero, and any
// other status counts the held amount and is shown as "冻结中". The
// drama_productions.spent_microcredits column is only a pipeline cache.

// BillingSettleGrace is how long a terminal task may take to settle or refund
// its order. Settlement normally follows the task immediately; when it is still
// pending after this window (settlement failure, manual review), the job records
// the held amount instead of staying in flight forever.
const BillingSettleGrace = 2 * time.Minute

// OrderSpend splits one order into the charged amount, the still-held amount,
// and whether the order reached a terminal state.
func OrderSpend(order model.BillingOrder) (charged int64, held int64, settled bool) {
	switch order.Status {
	case model.BillingStatusSettled:
		return order.ActualAmountMicrocredits, 0, true
	case model.BillingStatusRefunded:
		return 0, 0, true
	}
	return 0, order.AmountMicrocredits, false
}

// TaskFinishedAt is when a task reached its terminal state; older tasks without
// a completion time fall back to the last update.
func TaskFinishedAt(task *model.Task) time.Time {
	if task.CompletedAt != nil {
		return *task.CompletedAt
	}
	return task.UpdatedAt
}
