// Package api is the only public surface of capability/affiliate: the
// affiliate policy keys, the value types, the outward contract interfaces and
// the error classification. It exports no functions, no entities and no store
// types.
package api

import (
	"context"
	"math/big"
	"time"
)

// Policy keys owned by this capability. They are registered in the
// policysettings catalogue by assembly/ and read through the injected Policy
// port; affiliate never grows its own configuration table.
const (
	// SettingKeyEnabled gates commission earning. Missing or malformed fails
	// closed to disabled.
	SettingKeyEnabled = "affiliate.enabled"
	// SettingKeyMode selects eligibility: "all" (every account may promote) or
	// "assigned" (only identity's is_promoter accounts may earn commission).
	SettingKeyMode = "affiliate.mode"
	// SettingKeyRateBPS is the default commission basis points used when a
	// promoter profile carries no per-promoter override.
	SettingKeyRateBPS = "affiliate.rate_bps"
)

// Setting mode vocabulary.
const (
	ModeAll      = "all"
	ModeAssigned = "assigned"
)

// Commission rule constants. The ledger entry type and the reference-key
// vocabulary belong to billing's wallet and are not repeated here.
const (
	// BasisPointsDenominator is the denominator of a basis-point rate.
	BasisPointsDenominator = int64(10_000)
	// MaxCommissionBPS is the hard ceiling of a commission rate (100%).
	MaxCommissionBPS = int64(10_000)
	// MaxRateBPS is the admin-configurable ceiling of the default rate (50%).
	MaxRateBPS = int64(5_000)
	// DefaultRateBPS is the seeded default rate when policysettings seeds run.
	DefaultRateBPS = int64(1_000)
	// ReferencePrefix is the idempotency reference prefix of one order's
	// commission. Replaying the same order cannot credit twice.
	ReferencePrefix = "referral_commission:"
	// DefaultPageSize and MaxPageSize bound the admin commission listing.
	DefaultPageSize = 20
	MaxPageSize     = 100
)

// Settings is the affiliate policy snapshot read from policysettings.
type Settings struct {
	Enabled bool   `json:"enabled"`
	Mode    string `json:"mode"`
	RateBPS int64  `json:"rate_bps"`
}

// BindRequest binds one referred user to an affiliate code.
type BindRequest struct {
	Code           string
	ReferredUserID string
}

// CommissionRequest records and credits one commission with an explicit rate.
type CommissionRequest struct {
	ReferrerUserID   string
	ReferredUserID   string
	OrderID          string
	BaseMicrocredits big.Int
	CommissionBPS    int64
}

// CommissionForOrderRequest resolves the binding of one paid user from the
// affiliate tables and credits the promoter once for the order.
type CommissionForOrderRequest struct {
	OrderID          string
	ReferredUserID   string
	BaseMicrocredits big.Int
}

// CommissionAmount is the computed commission and whether this call applied it
// (false on an idempotent replay of the same order).
type CommissionAmount struct {
	Microcredits big.Int
	ReferenceKey string
	Applied      bool
}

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
	AmountMicrocredits big.Int
	CreatedAt          time.Time
}

// CreditResult reports whether the ledger write applied a new entry.
type CreditResult struct {
	Applied bool
}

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

// ReferralStats aggregates one promoter's referral activity derived from the
// affiliate-owned bindings and commissions rows. PaidInviteeCount counts
// referred users with at least one commission row; TotalCommissionMicrocredits
// is the sum of commission amounts. The base order amount lives in payment and
// is not duplicated here.
type ReferralStats struct {
	ReferredCount               int64   `json:"referred_count"`
	PaidInviteeCount            int64   `json:"paid_invitee_count"`
	CommissionCount             int64   `json:"commission_count"`
	TotalCommissionMicrocredits big.Int `json:"total_commission_microcredits"`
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
	CreatedAt              time.Time `json:"created_at"`
	CommissionCount        int64     `json:"commission_count"`
	CommissionMicrocredits big.Int   `json:"commission_microcredits"`
}

// ReferralInviteeQuery pages the invitee list. Page is 1-based; a zero Page or
// PageSize is normalized to 1 / DefaultPageSize.
type ReferralInviteeQuery struct {
	Page     int
	PageSize int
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

// Binder owns the binding invariant: one user binds to at most one promoter,
// repeating the same bind is idempotent, self-bind and conflicting rebinds are
// refused.
type Binder interface {
	Bind(ctx context.Context, req BindRequest) (string, error)
}

// Commissioner owns the commission rule: floor(base * bps / 10000), one row and
// one ledger credit per order reference.
type Commissioner interface {
	Commission(ctx context.Context, req CommissionRequest) (CommissionAmount, error)
	CommissionForOrder(ctx context.Context, req CommissionForOrderRequest) (CommissionAmount, error)
}

// SettingsReader exposes the policy snapshot.
type SettingsReader interface {
	Settings(ctx context.Context) (Settings, error)
}

// CommissionReader pages commission records for the admin surface.
type CommissionReader interface {
	ListCommissions(ctx context.Context, query CommissionQuery) (CommissionPage, error)
}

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
