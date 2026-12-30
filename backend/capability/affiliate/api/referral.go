// axis: affiliate.api.referral | root: OverviewReader

package api

import (
	"context"
	"time"
)

// ReferralStats aggregates one promoter's referral activity derived from the
// affiliate-owned bindings and commissions rows. PaidInviteeCount counts
// referred users with at least one commission row; TotalCommissionMicrocredits
// is the sum of commission amounts. The base order amount lives in payment and
// is not duplicated here.
type ReferralStats struct {
	ReferredCount               int64 `json:"referred_count"`
	PaidInviteeCount            int64 `json:"paid_invitee_count"`
	CommissionCount             int64 `json:"commission_count"`
	TotalCommissionMicrocredits int64 `json:"total_commission_microcredits"`
	// RechargeAmountCents is the collected principal of the invitee orders,
	// aggregated from the payment read-only port at read time. It is never
	// stored in an affiliate-owned column; a missing projection leaves zero.
	RechargeAmountCents int64 `json:"recharge_amount_cents"`
}

// ReferralOverview is the caller's promoter profile, the policy snapshot and
// the aggregated referral stats. BoundPromoter is who referred this user,
// empty when unbound.
type ReferralOverview struct {
	Code          string        `json:"code"`
	Enabled       bool          `json:"enabled"`
	Mode          string        `json:"mode"`
	RateBPS       int64         `json:"rate_bps"`
	BoundPromoter string        `json:"bound_promoter"`
	Stats         ReferralStats `json:"stats"`
}

// ReferralInvitee is one user bound under the caller's code with their
// commission summary.
type ReferralInvitee struct {
	ReferredUserID         string    `json:"referred_user_id"`
	ReferredName           string    `json:"referred_name"`
	CreatedAt              time.Time `json:"created_at"`
	CommissionCount        int64     `json:"commission_count"`
	CommissionMicrocredits int64     `json:"commission_microcredits"`
}

// ReferralInviteeQuery pages the invitee list. Page is 1-based; a zero Page or
// PageSize is normalized to 1 / DefaultPageSize.
type ReferralInviteeQuery struct {
	Page     int `json:"page,omitempty"`
	PageSize int `json:"page_size,omitempty"`
}

// ReferralInviteePage is one page of invitees.
type ReferralInviteePage struct {
	Invitees []ReferralInvitee `json:"invitees"`
	Total    int64             `json:"total"`
	Page     int               `json:"page"`
	PageSize int               `json:"page_size"`
}

// OverviewReader exposes the user-side affiliate read surface: the promoter
// overview, the invitee list and the caller's own commission records.
type OverviewReader interface {
	// Overview returns the caller's promoter profile, policy snapshot and stats.
	Overview(ctx context.Context, userID string) (ReferralOverview, error)
	// Invitees pages the users bound under the caller's code.
	Invitees(ctx context.Context, userID string, query ReferralInviteeQuery) (ReferralInviteePage, error)
	// OwnCommissions pages the caller's own commission records.
	OwnCommissions(ctx context.Context, userID string, query CommissionQuery) (CommissionPage, error)
}
