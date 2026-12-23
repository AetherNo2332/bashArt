// axis: drama.billing | root: Decision

// Package billing owns the Drama cost-item and reconciliation invariants. It
// never computes a price: amounts are observations returned by capability/task
// and capability/billing. It decides when a result must be deferred (billing
// not settled or a tail frame is still being produced), when a work must pause
// for insufficient balance, and when a receipt belongs to the current input.
package billing

import (
	"fmt"

	"bashart/backend/modules/drama/api"
)

// Decisions returned by Decide.
const (
	ActionContinue = "continue"
	ActionDefer    = "defer"
	ActionComplete = "complete"
	ActionFail     = "fail"
	ActionPause    = "pause"
	ActionRetry    = "retry"
)

// Observation is the trusted task/billing state used for reconciliation.
type Observation struct {
	TaskStatus            string
	BillingStatus         string
	TailFramePending      bool
	AvailableMicrocredits int64
	QuotedMicrocredits    int64
}

// Decision is the reconciliation outcome for one result.
type Decision struct {
	Action string
	Reason string
}

// Decide reconciles a completed task with its billing state. An unsettled
// order or a pending tail frame defers the result without failing the job; a
// settled succeeded task completes; a terminal failed/canceled task completes
// as failed once billing is no longer in flight.
func Decide(obs Observation) (Decision, error) {
	switch obs.TaskStatus {
	case "", "queued", "dispatching", "running":
		return Decision{Action: ActionContinue}, nil
	case "succeeded":
		if obs.TailFramePending {
			return Decision{Action: ActionDefer, Reason: "tail_frame_pending"}, nil
		}
		if obs.BillingStatus != "settled" {
			return Decision{Action: ActionDefer, Reason: "billing_not_settled"}, nil
		}
		return Decision{Action: ActionComplete, Reason: "settled"}, nil
	case "failed", "canceled":
		switch obs.BillingStatus {
		case "refunded", "settled":
			return Decision{Action: ActionFail, Reason: obs.BillingStatus}, nil
		default:
			return Decision{Action: ActionDefer, Reason: "billing_not_settled"}, nil
		}
	}
	return Decision{}, fmt.Errorf("%w: unknown task status %q", api.ErrInvalid, obs.TaskStatus)
}

// CheckBalance reports ErrInsufficientBalance when the quoted amount exceeds
// the available balance. The values are read from billing/task; no arithmetic
// price derivation happens here.
func CheckBalance(available, quoted int64) error {
	if quoted > available {
		return fmt.Errorf("%w: available %d, quoted %d", api.ErrInsufficientBalance, available, quoted)
	}
	return nil
}

// NextState projects the billing item state from an observation. Unknown
// observations leave the item in awaiting settlement instead of guessing.
func NextState(current string, obs Observation) string {
	switch obs.BillingStatus {
	case "settled":
		return api.BillingSettled
	case "refunded":
		return api.BillingRefunded
	case "uncertain":
		return api.BillingUncertain
	}
	switch obs.TaskStatus {
	case "succeeded":
		return api.BillingAwaiting
	case "failed", "canceled":
		return api.BillingAwaiting
	case "running", "dispatching":
		return api.BillingAwaiting
	}
	if current == "" {
		return api.BillingSubmitted
	}
	return current
}

// ReceiptApplies is the late-receipt rule: a receipt only applies to the job
// input hash it was produced for. A receipt for an older input never
// overwrites the changed input.
func ReceiptApplies(jobInputHash, receiptInputHash string) bool {
	return jobInputHash != "" && jobInputHash == receiptInputHash
}

// RetryAllowed reports whether a failed job may be retried. Succeeded and
// running jobs are not retried (no double dispatch, no double charge).
func RetryAllowed(state string) bool {
	return state == api.JobFailed || state == api.JobCanceled
}
