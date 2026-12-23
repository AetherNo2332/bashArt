// Package billing is the credit capability: one quote formula, one credit
// ledger, one order state machine and one refund rule. The top-up checkout,
// callback accounting and reconciliation belong to capability/payment. The
// domain root is a thin aggregate; the invariants live in the flat subpackages.
package billing

import "bashart/backend/capability/billing/api"

// Public aliases only: no logic, no state, no branches (facade.go discipline).
type (
	Quoter              = api.Quoter
	OrderManager        = api.OrderManager
	RetryPreparer       = api.RetryPreparer
	Wallet              = api.Wallet
	AdminRead           = api.AdminRead
	AdminAccountsReader = api.AdminAccountsReader
	CreditPolicyManager = api.CreditPolicyManager

	Quote               = api.Quote
	QuoteLine           = api.QuoteLine
	QuoteRequest        = api.QuoteRequest
	Order               = api.Order
	PrepareRetryRequest = api.PrepareRetryRequest
	Account             = api.Account
	LedgerEntry         = api.LedgerEntry
	Thresholds          = api.Thresholds
	CreditPolicy        = api.CreditPolicy

	LedgerQuery      = api.LedgerQuery
	LedgerPage       = api.LedgerPage
	RedeemBatch      = api.RedeemBatch
	RedeemBatchQuery = api.RedeemBatchQuery
	RedeemBatchPage  = api.RedeemBatchPage
	RedeemCode       = api.RedeemCode
	RedeemCodeQuery  = api.RedeemCodeQuery
	RedeemCodePage   = api.RedeemCodePage
)

const (
	BillingReviewStaleAfter = api.BillingReviewStaleAfter
	AutoRefundRunningCutoff = api.AutoRefundRunningCutoff
)
