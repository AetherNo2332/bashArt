// axis: affiliate.api.credit | root: CreditRequest

package api

import (
	"time"
)

// The credit facts and the applied verdict are one invariant: one ledger credit
// per order reference.

// CreditRequest is the ledger credit submitted to billing's public credit
// contract. Billing owns the entry type ("referral_commission"), the account
// row and the ledger row; affiliate supplies only the credit facts.
type CreditRequest struct {
	EntryID            string
	UserID             string
	OrderID            string
	ReferenceKey       string
	ActorUserID        string
	Memo               string
	AmountMicrocredits int64
	CreatedAt          time.Time
}

// CreditResult reports whether the ledger write applied a new entry.
type CreditResult struct {
	Applied bool
}
