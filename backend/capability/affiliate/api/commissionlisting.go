// axis: affiliate.api.commission-listing | root: CommissionReader

package api

import (
	"context"
	"math/big"
	"time"
)

// CommissionRecord is one commission row (audit / admin listing DTO).
type CommissionRecord struct {
	ID                 string    `json:"id"`
	ReferrerUserID     string    `json:"referrer_user_id"`
	ReferredUserID     string    `json:"referred_user_id"`
	OrderID            string    `json:"order_id"`
	AmountMicrocredits big.Int   `json:"amount_microcredits"`
	ReferenceKey       string    `json:"reference_key"`
	CreatedAt          time.Time `json:"created_at"`
}

// CommissionQuery pages the admin commission listing. Page is 1-based; a zero
// Page or PageSize is normalized to 1 / DefaultPageSize.
type CommissionQuery struct {
	Page     int
	PageSize int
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
