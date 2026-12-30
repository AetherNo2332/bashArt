// axis: affiliate.api.commission-listing | root: CommissionReader

package api

import (
	"context"
	"time"
)

// CommissionRecord is one commission row (audit / admin listing DTO).
// OrderCreditsMicrocredits and RateBPS are write-time snapshots of the order
// credits and the applied rate; RechargeCents is the order principal projected
// from the payment read-only port at read time and is not persisted here.
type CommissionRecord struct {
	ID                       string    `json:"id"`
	ReferrerUserID           string    `json:"referrer_user_id"`
	ReferredUserID           string    `json:"referred_user_id"`
	ReferrerName             string    `json:"referrer_name"`
	ReferredName             string    `json:"referred_name"`
	OrderID                  string    `json:"order_id"`
	OrderCreditsMicrocredits int64     `json:"order_credits_microcredits"`
	RateBPS                  int64     `json:"rate_bps"`
	AmountMicrocredits       int64     `json:"amount_microcredits"`
	RechargeCents            int64     `json:"recharge_cents"`
	ReferenceKey             string    `json:"reference_key"`
	CreatedAt                time.Time `json:"created_at"`
}

// CommissionQuery pages the admin commission listing. Page is 1-based; a zero
// Page or PageSize is normalized to 1 / DefaultPageSize.
type CommissionQuery struct {
	Page     int `json:"page,omitempty"`
	PageSize int `json:"page_size,omitempty"`
}

// CommissionPage is one page of commission records.
type CommissionPage struct {
	Commissions []CommissionRecord `json:"commissions"`
	Total       int64              `json:"total"`
	Page        int                `json:"page"`
	PageSize    int                `json:"page_size"`
}

// CommissionReader pages commission records for the admin surface.
type CommissionReader interface {
	ListCommissions(ctx context.Context, query CommissionQuery) (CommissionPage, error)
}
