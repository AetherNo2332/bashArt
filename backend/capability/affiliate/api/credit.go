// axis: affiliate.api.credit | root: CreditRequest

package api

import (
	billingapi "bashart/backend/capability/billing/api"
)

// The credit facts and the applied verdict are one invariant: one ledger credit
// per order reference. Billing owns the entry type ("referral_commission"), the
// account row and the ledger row; affiliate supplies only the credit facts. The
// shapes are declared once on billing's public commission-credit contract and
// aliased here so the affiliate seam keeps its own export names.

// CreditRequest is the ledger credit submitted to billing's public credit
// contract. Billing owns the entry type ("referral_commission"), the account
// row and the ledger row; affiliate supplies only the credit facts.
type CreditRequest = billingapi.CommissionCreditRequest

// CreditResult reports whether the ledger write applied a new entry.
type CreditResult = billingapi.CommissionCreditResult
