// Package internal holds the wallet's pure rules: the ledger chain check, the
// income filter resolution and the redeem-code format. No port, no clock, no
// state — every function here is table-driveable.
package internal

import (
	"errors"
	"fmt"
	"math/big"
	"strings"

	"bashart/backend/capability/billing/api"
)

// Entry types written by this capability. They are the vocabulary of the
// ledger; the "income" aggregate is defined below and nowhere else.
const (
	EntryTypeRedeem             = "redeem"
	EntryTypeAdminGrant         = "admin_grant"
	EntryTypeAdminAdjustment    = "admin_adjustment"
	EntryTypeSignupBonus        = "signup_bonus"
	EntryTypeCheckinBonus       = "checkin_bonus"
	EntryTypePaymentTopup       = "payment_topup"
	EntryTypeReferralCommission = "referral_commission"
	EntryTypeOrderReserve       = "order_reserve"
	EntryTypeOrderSettle        = "order_settle"
	EntryTypeOrderRefund        = "order_refund"
)

// Reference key prefixes. The unique index on reference_key is the capability's
// concurrency guarantee: a replay cannot apply twice.
const (
	ReferenceRedeem     = "redeem:"
	ReferenceAdminGrant = "admin_grant:"
)

// IncomeEntryType is the aggregate filter value documented in api.
const IncomeEntryType = "income"

const (
	maxRedeemBatch  = 5000
	redeemCodeLen   = 32
	maxPageLimit    = 100
	defaultPageSize = 50
)

// IncomeTypes is the income aggregate: every entry type that adds value to the
// account. It is a function (not a package-level map) because this capability
// forbids mutable package state.
func IncomeTypes() []string {
	return []string{
		EntryTypeRedeem,
		EntryTypeAdminGrant,
		EntryTypeAdminAdjustment,
		EntryTypeSignupBonus,
		EntryTypeCheckinBonus,
		EntryTypePaymentTopup,
		EntryTypeReferralCommission,
	}
}

// IsIncome reports whether entryType belongs to the income aggregate.
func IsIncome(entryType string) bool {
	for _, candidate := range IncomeTypes() {
		if candidate == entryType {
			return true
		}
	}
	return false
}

// ResolveFilter turns the caller's entryType into the concrete type list the
// store filters on. nil means "every type"; the income aggregate never leaks an
// expense type.
func ResolveFilter(entryType string) []string {
	trimmed := strings.TrimSpace(entryType)
	switch {
	case trimmed == "":
		return nil
	case trimmed == IncomeEntryType:
		return IncomeTypes()
	default:
		return []string{trimmed}
	}
}

// Deltas derives the (available, reserved) movement of one entry from its type
// and magnitude. An unknown type is rejected: an entry that cannot be explained
// must never move a balance.
func Deltas(entryType string, amount big.Int) (big.Int, big.Int, error) {
	var available, reserved big.Int
	switch entryType {
	case EntryTypeRedeem, EntryTypeAdminGrant, EntryTypeAdminAdjustment,
		EntryTypeSignupBonus, EntryTypeCheckinBonus, EntryTypePaymentTopup,
		EntryTypeReferralCommission:
		available.Set(&amount)
	case EntryTypeOrderReserve:
		available.Neg(&amount)
		reserved.Set(&amount)
	case EntryTypeOrderSettle:
		reserved.Neg(&amount)
	case EntryTypeOrderRefund:
		available.Set(&amount)
		reserved.Neg(&amount)
	default:
		return big.Int{}, big.Int{}, Invalid("wallet: unknown ledger entry type %q", entryType)
	}
	return available, reserved, nil
}

// VerifyChain re-verifies the snapshot chain of one ledger page (newest first):
// the newest snapshot must equal the account, and every older row must be
// explained exactly by the newer one minus its own movement.
func VerifyChain(account api.Account, entries []api.LedgerEntry) error {
	if len(entries) == 0 {
		return nil
	}
	newest := entries[0]
	if newest.AvailableAfterMicrocredits.Cmp(&account.AvailableMicrocredits) != 0 ||
		newest.ReservedAfterMicrocredits.Cmp(&account.ReservedMicrocredits) != 0 {
		return Invalid("wallet: ledger imbalance: newest snapshot does not match the account of %s", account.UserID)
	}
	available := new(big.Int).Set(&newest.AvailableAfterMicrocredits)
	reserved := new(big.Int).Set(&newest.ReservedAfterMicrocredits)
	for i := 0; i < len(entries); i++ {
		entry := entries[i]
		availableDelta, reservedDelta, err := Deltas(entry.EntryType, entry.AmountMicrocredits)
		if err != nil {
			return err
		}
		previousAvailable := new(big.Int).Sub(available, &availableDelta)
		previousReserved := new(big.Int).Sub(reserved, &reservedDelta)
		if previousAvailable.Sign() < 0 || previousReserved.Sign() < 0 {
			return Invalid("wallet: ledger imbalance: entry %s leaves a negative balance", entry.ID)
		}
		if i+1 < len(entries) {
			previous := entries[i+1]
			if previous.AvailableAfterMicrocredits.Cmp(previousAvailable) != 0 ||
				previous.ReservedAfterMicrocredits.Cmp(previousReserved) != 0 {
				return Invalid("wallet: ledger imbalance: entry %s does not chain into %s", previous.ID, entry.ID)
			}
		}
		available = previousAvailable
		reserved = previousReserved
	}
	return nil
}

// NormalizePage applies the one pagination rule of the wallet.
func NormalizePage(limit, offset int) (int, int, error) {
	switch {
	case limit < 0:
		return 0, 0, Invalid("wallet: limit must be >= 0")
	case limit == 0:
		limit = defaultPageSize
	case limit > maxPageLimit:
		return 0, 0, LimitExceeded("wallet: limit %d is above the %d ceiling", limit, maxPageLimit)
	}
	if offset < 0 {
		return 0, 0, Invalid("wallet: offset must be >= 0")
	}
	return limit, offset, nil
}

// ValidateUserID rejects an empty identity.
func ValidateUserID(userID string) error {
	if strings.TrimSpace(userID) == "" {
		return Invalid("wallet: user_id is required")
	}
	return nil
}

// ValidateBatch applies the redeem-batch bounds: 1..5000 codes, positive value.
func ValidateBatch(count int, amount big.Int) error {
	switch {
	case count <= 0:
		return Invalid("wallet: batch count must be >= 1")
	case count > maxRedeemBatch:
		return LimitExceeded("wallet: batch count %d is above the %d ceiling", count, maxRedeemBatch)
	case amount.Sign() <= 0:
		return Invalid("wallet: batch amount must be positive")
	}
	return nil
}

// Code derives a 32-character redeem code from a minted identifier. It is
// deterministic so the batch generator is testable with a fake id source.
func Code(raw string) (string, error) {
	var b strings.Builder
	for _, r := range strings.ToLower(raw) {
		if (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') {
			b.WriteRune(r)
		}
		if b.Len() == redeemCodeLen {
			break
		}
	}
	if b.Len() != redeemCodeLen {
		return "", Invalid("wallet: id source cannot mint a %d character code", redeemCodeLen)
	}
	return b.String(), nil
}

// NormalizeCode validates a presented redeem code (case-insensitive hex).
func NormalizeCode(code string) (string, error) {
	trimmed := strings.ToLower(strings.TrimSpace(code))
	if trimmed == "" {
		return "", Invalid("wallet: redeem code is required")
	}
	if len(trimmed) != redeemCodeLen {
		return "", Invalid("wallet: redeem code must be %d characters", redeemCodeLen)
	}
	for _, r := range trimmed {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return "", Invalid("wallet: redeem code must be hexadecimal")
		}
	}
	return trimmed, nil
}

// MaskCode keeps a code out of logs while staying debuggable.
func MaskCode(code string) string {
	if len(code) <= 6 {
		return "***"
	}
	return code[:3] + "***" + code[len(code)-3:]
}

// Invalid classifies a caller mistake.
func Invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrInvalidRequest, fmt.Sprintf(format, args...))
}

// LimitExceeded classifies a size or count cap.
func LimitExceeded(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrLimitExceeded, fmt.Sprintf(format, args...))
}

// StoreError wraps a persistence failure in the capability's own sentinel so
// callers never parse SQL driver strings.
func StoreError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, api.ErrStoreUnavailable) {
		return err
	}
	return fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
}
