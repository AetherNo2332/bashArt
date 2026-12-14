// Package billing is the credit and payment capability: one quote formula, one
// credit ledger, one order state machine, one refund rule and one payment
// accounting path. The domain root is a thin aggregate; the invariants live in
// the flat subpackages.
package billing

import "bashart/backend/capability/billing/api"

// Public aliases only: no logic, no state, no branches (facade.go discipline).
type (
	Quoter       = api.Quoter
	OrderManager = api.OrderManager
	Wallet       = api.Wallet
	Pay          = api.Pay

	Quote        = api.Quote
	QuoteLine    = api.QuoteLine
	QuoteRequest = api.QuoteRequest
	Order        = api.Order
	Account      = api.Account
	LedgerEntry  = api.LedgerEntry
	Thresholds   = api.Thresholds
)

const (
	BillingReviewStaleAfter = api.BillingReviewStaleAfter
	AutoRefundRunningCutoff = api.AutoRefundRunningCutoff
)
