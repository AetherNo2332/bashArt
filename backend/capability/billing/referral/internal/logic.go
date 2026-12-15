// Package internal holds the referral rules: code normalization, the commission
// arithmetic and the one reference key per commission. Pure functions.
package internal

import (
	"errors"
	"fmt"
	"math/big"
	"strings"

	"bashart/backend/capability/billing/api"
)

// EntryReferralCommission is the ledger vocabulary of this package.
const EntryReferralCommission = "referral_commission"

const (
	referencePrefix        = "referral_commission:"
	basisPointsDenominator = int64(10_000)
	maxCommissionBPS       = int64(10_000)
)

// Reference is the one commission reference key of an order: a replay of the
// same order cannot credit the referrer twice.
func Reference(orderID string) string { return referencePrefix + orderID }

// NormalizeCode trims and lowers a referral code.
func NormalizeCode(code string) string { return strings.ToLower(strings.TrimSpace(code)) }

// Commission is floor(base * bps / 10000) in microcredits.
func Commission(base big.Int, bps int64) (big.Int, error) {
	if base.Sign() < 0 {
		return big.Int{}, Invalid("referral: base amount must be >= 0")
	}
	if bps < 0 || bps > maxCommissionBPS {
		return big.Int{}, Invalid("referral: commission bps must be between 0 and %d", maxCommissionBPS)
	}
	value := new(big.Int).Mul(&base, big.NewInt(bps))
	value.Quo(value, big.NewInt(basisPointsDenominator))
	return *value, nil
}

// ValidateBind checks the binding request.
func ValidateBind(code, referredUserID string) error {
	switch {
	case strings.TrimSpace(code) == "":
		return Invalid("referral: code is required")
	case strings.TrimSpace(referredUserID) == "":
		return Invalid("referral: referred_user_id is required")
	}
	return nil
}

// ValidateCommission checks the commission request.
func ValidateCommission(referrerUserID, referredUserID, orderID string, base big.Int, bps int64) error {
	switch {
	case referrerUserID == "":
		return Invalid("referral: referrer_user_id is required")
	case referredUserID == "":
		return Invalid("referral: referred_user_id is required")
	case orderID == "":
		return Invalid("referral: order_id is required")
	case referrerUserID == referredUserID:
		return Invalid("referral: a user cannot commission their own order")
	case bps < 0 || bps > maxCommissionBPS:
		return Invalid("referral: commission bps must be between 0 and %d", maxCommissionBPS)
	case base.Sign() < 0:
		return Invalid("referral: base amount must be >= 0")
	}
	return nil
}

// Invalid classifies a caller mistake.
func Invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrInvalidRequest, fmt.Sprintf(format, args...))
}

// NotFound classifies an unknown referral code.
func NotFound(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrNotFound, fmt.Sprintf(format, args...))
}

// StoreError wraps a persistence failure in the capability's own sentinel.
func StoreError(err error) error {
	if err == nil {
		return nil
	}
	for _, sentinel := range []error{
		api.ErrStoreUnavailable, api.ErrInvalidRequest, api.ErrLimitExceeded,
		api.ErrNotFound, api.ErrIllegalTransition, api.ErrRefundExceeds,
		api.ErrInsufficientCredits, api.ErrSignatureInvalid,
	} {
		if errors.Is(err, sentinel) {
			return err
		}
	}
	return fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
}
