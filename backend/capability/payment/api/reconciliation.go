// axis: payment.api.reconciliation-result | root: ResultKind
package api

// ResultKind is the closed vocabulary persisted on reconciliation items and
// accepted as the item kind filter. The declaration below is the single
// source of truth for both the Go validation and the generated TypeScript
// union; every production write site records its kind through one of these
// constants.
// tsdeclgen:enum render a TS literal union and const array.
type ResultKind string

const (
	// ResultKindMatched: the provider settlement matches the paid local order.
	ResultKindMatched ResultKind = "matched"
	// ResultKindMissingOrder: the provider settlement has no local order.
	ResultKindMissingOrder ResultKind = "missing_order"
	// ResultKindMissingLocal: a locally paid order is absent from the day's
	// provider settlements.
	ResultKindMissingLocal ResultKind = "missing_local"
	// ResultKindMissingCredit: the provider settled but the local order did not
	// reach the credited state.
	ResultKindMissingCredit ResultKind = "missing_credit"
	// ResultKindAmountMismatch: local and provider settled amounts differ.
	ResultKindAmountMismatch ResultKind = "amount_mismatch"
	// ResultKindCurrencyMismatch: local and provider currencies differ.
	ResultKindCurrencyMismatch ResultKind = "currency_mismatch"
	// ResultKindTradeNoMismatch: local and provider trade numbers differ.
	ResultKindTradeNoMismatch ResultKind = "trade_no_mismatch"
	// ResultKindStatusMismatch: the provider reports a non-paid status for a
	// settled-looking order.
	ResultKindStatusMismatch ResultKind = "status_mismatch"
)

// Reconciliation run lifecycle statuses. One business day owns at most one run
// row; its lifecycle is running -> done | failed, and a later claim of the same
// day starts a new attempt on that same row. Storage keeps the latest attempt
// per day only: a claim overwrites the previous batch, and a finish whose
// callback fails rolls back the finish writes without restoring the earlier
// attempt. The claim row commits in its own transaction, so a failed finish
// leaves a running claim in place that a later claim retakes after the lease
// expires.
const (
	// ReconciliationStatusRunning: the claim holds the day's lease and the run
	// has not reached a terminal state.
	ReconciliationStatusRunning = "running"
	// ReconciliationStatusDone: the attempt compared and recorded successfully.
	ReconciliationStatusDone = "done"
	// ReconciliationStatusFailed: the attempt ended in a classified failure.
	ReconciliationStatusFailed = "failed"
)

// ReconciliationFailureCode is the closed vocabulary persisted on a failed
// run. It names the failure class, never a raw stack trace or a sensitive
// provider value; the safe truncated detail lives on ReconciliationRun.FailureSummary.
type ReconciliationFailureCode string

const (
	// ReconciliationFailureProviderUnavailable: the provider settlements call
	// could not be made or did not answer.
	ReconciliationFailureProviderUnavailable ReconciliationFailureCode = "provider_unavailable"
	// ReconciliationFailureCompareFailed: the comparison itself was refused: an
	// over-cap settlement set or an invalid day/input.
	ReconciliationFailureCompareFailed ReconciliationFailureCode = "compare_failed"
	// ReconciliationFailureStoreFailed: a persistence read/write inside the run.
	ReconciliationFailureStoreFailed ReconciliationFailureCode = "store_failed"
	// ReconciliationFailureInternal: an unclassified wiring or driver failure.
	ReconciliationFailureInternal ReconciliationFailureCode = "internal"
)

// ReconciliationClaim is the lease and identity a claimant holds after a
// successful ClaimReconciliation. FinishReconciliation and FailReconciliation
// must present this exact claim: a mismatched run id or attempt count means an
// earlier claim's lease was taken over, and the terminal write must be refused
// rather than overwrite the newer attempt.
// seam: payment/reconciliation / 对账认领租约身份，内部端口
type ReconciliationClaim struct {
	RunID        string
	Day          string
	Provider     string
	AttemptCount int64
}
