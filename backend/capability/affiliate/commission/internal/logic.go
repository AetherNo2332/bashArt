// Package internal holds the pure commission rules: request validation, the
// one reference key per order and the floor(base * bps / 10000) arithmetic. No
// port, no clock, no IO.
package internal

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"bashart/backend/capability/affiliate/api"
)

// Reference is the one commission reference key of an order: a replay of the
// same order cannot credit the promoter twice.
func Reference(orderID string) string { return api.ReferencePrefix + orderID }

// Eligible is the shared eligibility predicate used by both the commission
// entry axis and the user-side read axes. It is a pure function of the policy
// snapshot and the approved verdict: the policy must be enabled, and in
// assigned mode the account must be an approved promoter. ModeAll accepts every
// account; a nil promoter port resolves to approved=false (fail closed).
func Eligible(settings api.Settings, approved bool) bool {
	if !settings.Enabled {
		return false
	}
	if settings.Mode == api.ModeAssigned {
		return approved
	}
	return true
}

// Commission is floor(base * bps / 10000) in microcredits. The intermediate
// product is checked for int64 overflow: a base whose product with the rate
// would exceed int64 is an invalid request rather than a silent wrap or
// truncation.
func Commission(base int64, bps int64) (int64, error) {
	if base < 0 {
		return 0, Invalid("affiliate: base amount must be >= 0")
	}
	if bps < 0 || bps > api.MaxCommissionBPS {
		return 0, Invalid("affiliate: commission bps must be between 0 and %d", api.MaxCommissionBPS)
	}
	if bps == 0 {
		return 0, nil
	}
	if base > math.MaxInt64/bps {
		return 0, Invalid("affiliate: commission amount overflows int64")
	}
	product := base * bps
	if product < 0 {
		return 0, Invalid("affiliate: commission amount overflows int64")
	}
	return product / api.BasisPointsDenominator, nil
}

// ValidateCommission checks an explicit-rate commission request.
func ValidateCommission(req api.CommissionRequest) error {
	switch {
	case strings.TrimSpace(req.ReferrerUserID) == "":
		return Invalid("affiliate: referrer_user_id is required")
	case strings.TrimSpace(req.ReferredUserID) == "":
		return Invalid("affiliate: referred_user_id is required")
	case strings.TrimSpace(req.OrderID) == "":
		return Invalid("affiliate: order_id is required")
	case req.ReferrerUserID == req.ReferredUserID:
		return Invalid("affiliate: a user cannot commission their own order")
	case req.CommissionBPS < 0 || req.CommissionBPS > api.MaxCommissionBPS:
		return Invalid("affiliate: commission bps must be between 0 and %d", api.MaxCommissionBPS)
	case req.BaseMicrocredits < 0:
		return Invalid("affiliate: base amount must be >= 0")
	}
	return nil
}

// ValidateForOrder checks a binding-resolved commission request.
func ValidateForOrder(req api.CommissionForOrderRequest) error {
	switch {
	case strings.TrimSpace(req.OrderID) == "":
		return Invalid("affiliate: order_id is required")
	case strings.TrimSpace(req.ReferredUserID) == "":
		return Invalid("affiliate: referred_user_id is required")
	case req.BaseMicrocredits < 0:
		return Invalid("affiliate: base amount must be >= 0")
	}
	return nil
}

// Invalid classifies a caller mistake.
func Invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrInvalidRequest, fmt.Sprintf(format, args...))
}

// StoreError wraps a failure in the capability's own sentinel while keeping an
// already-classified error intact.
func StoreError(err error) error {
	if err == nil {
		return nil
	}
	for _, sentinel := range []error{api.ErrStoreUnavailable, api.ErrInvalidRequest, api.ErrNotFound} {
		if errors.Is(err, sentinel) {
			return err
		}
	}
	return fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
}
