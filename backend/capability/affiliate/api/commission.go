// axis: affiliate.api.commission | root: Commissioner

package api

import (
	"context"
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

// CommissionRequest records and credits one commission with an explicit rate.
// seam: affiliate/commission / 自有费率端口入参，不出 wire
type CommissionRequest struct {
	ReferrerUserID   string
	ReferredUserID   string
	OrderID          string
	BaseMicrocredits int64
	CommissionBPS    int64
}

// CommissionForOrderRequest resolves the binding of one paid user from the
// affiliate tables and credits the promoter once for the order.
// seam: affiliate/commission / 跨域佣金 sink 端口 DTO，不出 wire
type CommissionForOrderRequest struct {
	OrderID          string
	ReferredUserID   string
	BaseMicrocredits int64
}

// CommissionAmount is the computed commission and whether this call applied it
// (false on an idempotent replay of the same order).
// seam: affiliate/commission / Commissioner 端口出参，不出 wire
type CommissionAmount struct {
	Microcredits int64
	ReferenceKey string
	Applied      bool
}

// Commissioner owns the commission rule: floor(base * bps / 10000), one row and
// one ledger credit per order reference.
type Commissioner interface {
	Commission(ctx context.Context, req CommissionRequest) (CommissionAmount, error)
	CommissionForOrder(ctx context.Context, req CommissionForOrderRequest) (CommissionAmount, error)
}
