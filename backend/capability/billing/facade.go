// Package billing is the credit capability: one quote formula, one credit
// ledger, one order state machine and one refund rule. The top-up checkout,
// callback accounting and reconciliation belong to capability/payment. The
// domain root is a thin aggregate; the invariants live in the flat subpackages.
package billing

import "bashart/backend/capability/billing/api"

// Public aliases only: no logic, no state, no branches (facade.go discipline).
type (
	Quoter                     = api.Quoter
	OrderManager               = api.OrderManager
	Wallet                     = api.Wallet
	BillingAdminRead           = api.BillingAdminRead
	AdminAccountsReader        = api.AdminAccountsReader
	AdminOrderMetricsReader    = api.AdminOrderMetricsReader
	BillingAdminOverviewReader = api.BillingAdminOverviewReader

	BillingQuote = api.BillingQuote
	QuoteLine    = api.QuoteLine
	QuoteRequest = api.QuoteRequest
	Order        = api.Order
	Account      = api.Account
	LedgerEntry  = api.LedgerEntry
	Thresholds   = api.Thresholds

	LedgerQuery      = api.LedgerQuery
	LedgerPage       = api.LedgerPage
	RedeemBatch      = api.RedeemBatch
	RedeemBatchQuery = api.RedeemBatchQuery
	RedeemBatchPage  = api.RedeemBatchPage
	RedeemCode       = api.RedeemCode
	RedeemCodeQuery  = api.RedeemCodeQuery
	RedeemCodePage   = api.RedeemCodePage

	OrderMetricsQuery      = api.OrderMetricsQuery
	OrderMetricsResult     = api.OrderMetricsResult
	OrderMetricsBucket     = api.OrderMetricsBucket
	OrderMetricsGroup      = api.OrderMetricsGroup
	OrderMetricsModelGroup = api.OrderMetricsModelGroup
)

const (
	BillingReviewStaleAfter = api.BillingReviewStaleAfter
	AutoRefundRunningCutoff = api.AutoRefundRunningCutoff
)
