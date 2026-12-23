// axis: affiliate.api.admin | root: AdminPromoterReader

package api

import (
	"context"
)

// AdminPromoterSummary is the administrator projection of one promoter's
// affiliate facts. It reads only affiliate-owned tables and the policy
// snapshot; identity's is_promoter flag stays owned by identity and is not
// duplicated here.
type AdminPromoterSummary struct {
	UserID  string        `json:"user_id"`
	Code    string        `json:"code"`
	RateBPS int64         `json:"rate_bps"`
	Enabled bool          `json:"enabled"`
	Mode    string        `json:"mode"`
	Stats   ReferralStats `json:"stats"`
}

// AdminPromoterReader is the administrator read axis for one promoter's
// affiliate facts. It never reads identity's users table.
type AdminPromoterReader interface {
	AdminPromoter(ctx context.Context, userID string) (AdminPromoterSummary, error)
}
