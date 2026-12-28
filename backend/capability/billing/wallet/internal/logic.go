// Package internal holds the wallet's pure rules: the ledger chain check, the
// income filter resolution and the redeem-code format. No port, no clock, no
// state — every function here is table-driveable.
package internal

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/billing/api"
	"bashart/backend/capability/billing/pricing"
)

// Entry types written by this capability. They are the vocabulary of the
// ledger; the "income" aggregate is defined below and nowhere else.
const (
	EntryTypeRedeem             = "redeem"
	EntryTypeAdminGrant         = "admin_grant"
	EntryTypeAdminAdjustment    = "admin_adjustment"
	EntryTypeSignupBonus        = api.EntryTypeSignupBonus
	EntryTypeCheckinBonus       = api.EntryTypeCheckinBonus
	EntryTypePaymentTopup       = api.EntryTypePaymentTopup
	EntryTypeReferralCommission = "referral_commission"
	EntryTypeOrderReserve       = "order_reserve"
	EntryTypeOrderSettle        = "order_settle"
	EntryTypeOrderRefund        = "order_refund"
	EntryTypePaymentReversal    = api.EntryTypePaymentTopupReversal
)

// Reference key prefixes. The unique index on reference_key is the capability's
// concurrency guarantee: a replay cannot apply twice.
const (
	ReferenceRedeem             = "redeem:"
	ReferenceAdminGrant         = "admin_grant:"
	ReferenceReferralCommission = "referral_commission:"
	ReferenceSignupBonus        = "signup:"
	ReferenceCheckinBonus       = "checkin:"
	ReferencePaymentReversal    = "payment_reversal:"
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

// Deltas derives the canonical (available, reserved) movement of one entry from
// its type and magnitude. An unknown type is rejected: an entry that cannot be
// explained must never move a balance.
//
// For order_settle Deltas is the plain below-the-hold convention (available 0,
// reserved -amount). A real settlement may supplement above the hold and a
// restore charges available directly, so every ledger row stores the exact
// signed deltas it applied; VerifyChain checks those stored deltas (see
// checkStoredDelta) rather than re-deriving the split from the type. Deltas
// stays the vocabulary of the non-settlement types and the reference rule for
// the plain settlement shape.
func Deltas(entryType string, amount int64) (int64, int64, error) {
	var available, reserved int64
	switch entryType {
	case EntryTypeRedeem, EntryTypeAdminGrant, EntryTypeAdminAdjustment,
		EntryTypeSignupBonus, EntryTypeCheckinBonus, EntryTypePaymentTopup,
		EntryTypeReferralCommission:
		available = amount
	case EntryTypeOrderReserve:
		available = -amount
		reserved = amount
	case EntryTypeOrderSettle:
		reserved = -amount
	case EntryTypeOrderRefund:
		available = amount
		reserved = -amount
	case EntryTypePaymentReversal:
		available = -amount
	default:
		return 0, 0, Invalid("wallet: unknown ledger entry type %q", entryType)
	}
	return available, reserved, nil
}

// VerifyChain re-verifies the snapshot chain of one ledger page (newest first):
// the newest snapshot must equal the account, and every older row must be
// explained exactly by the newer one minus the signed movement stored on that
// row (AvailableDeltaMicrocredits / ReservedDeltaMicrocredits).
//
// The stored delta is the authority for order_settle rows. Their split depends
// on the order state at write time (min(A,R) released from the hold, the
// supplement charged from available; a restore charges available directly after
// the whole refund returned the hold), so no type+amount rule can reconstruct
// it. The stored delta still has to be a valid settlement movement: both
// buckets only fall and the total fall equals the charged amount. Every other
// entry type must carry exactly the canonical Deltas shape. The chain no longer
// guesses a split from adjacent snapshots and no longer keys off reference
// suffixes, so a supplement settlement or restore on the page boundary is as
// exact as any other row.
func VerifyChain(account api.Account, entries []api.LedgerEntry) error {
	if len(entries) == 0 {
		return nil
	}
	newest := entries[0]
	if newest.AvailableAfterMicrocredits != account.AvailableMicrocredits ||
		newest.ReservedAfterMicrocredits != account.ReservedMicrocredits {
		return Invalid("wallet: ledger imbalance: newest snapshot does not match the account of %s", account.UserID)
	}
	available := newest.AvailableAfterMicrocredits
	reserved := newest.ReservedAfterMicrocredits
	for i := 0; i < len(entries); i++ {
		entry := entries[i]
		availableDelta := entry.AvailableDeltaMicrocredits
		reservedDelta := entry.ReservedDeltaMicrocredits
		if err := checkStoredDelta(entry, availableDelta, reservedDelta); err != nil {
			return err
		}
		previousAvailable := available - availableDelta
		previousReserved := reserved - reservedDelta
		if previousAvailable < 0 || previousReserved < 0 {
			return Invalid("wallet: ledger imbalance: entry %s leaves a negative balance", entry.ID)
		}
		if i+1 < len(entries) {
			previous := entries[i+1]
			if previous.AvailableAfterMicrocredits != previousAvailable ||
				previous.ReservedAfterMicrocredits != previousReserved {
				return Invalid("wallet: ledger imbalance: entry %s does not chain into %s", previous.ID, entry.ID)
			}
		}
		available = previousAvailable
		reserved = previousReserved
	}
	return nil
}

// checkStoredDelta enforces the movement vocabulary on the stored deltas.
//
// Every entry type except order_settle must carry exactly the canonical Deltas
// shape of its type (order_reserve -R/+R, order_refund +X/-X, income +amount/0,
// ...). An order_settle row may have any non-positive split whose total fall is
// the charged amount: the exact stored split is what the chain verifies, and
// the split rules (hold release, supplement, restore) are the order package's
// business. An unknown entry type is still rejected, never trusted as data.
func checkStoredDelta(entry api.LedgerEntry, availableDelta, reservedDelta int64) error {
	expectedAvailable, expectedReserved, err := Deltas(entry.EntryType, entry.AmountMicrocredits)
	if err != nil {
		return err
	}
	if entry.EntryType == EntryTypeOrderSettle {
		total := availableDelta + reservedDelta
		if availableDelta > 0 || reservedDelta > 0 || total != -entry.AmountMicrocredits {
			return Invalid("wallet: ledger imbalance: settlement entry %s carries an invalid stored delta", entry.ID)
		}
		return nil
	}
	if availableDelta != expectedAvailable || reservedDelta != expectedReserved {
		return Invalid("wallet: ledger imbalance: entry %s carries a stored delta that does not match its type", entry.ID)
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

// ValidateCommissionCredit checks one commission credit submitted through the
// billing public contract: a payee, an idempotent reference key bound to the
// order, a positive amount and an entry id.
func ValidateCommissionCredit(req api.CommissionCreditRequest) error {
	switch {
	case strings.TrimSpace(req.EntryID) == "":
		return Invalid("wallet: commission entry id is required")
	case strings.TrimSpace(req.UserID) == "":
		return Invalid("wallet: commission user_id is required")
	case strings.TrimSpace(req.OrderID) == "":
		return Invalid("wallet: commission order_id is required")
	case strings.TrimSpace(req.ReferenceKey) == "":
		return Invalid("wallet: commission reference_key is required")
	case !strings.HasPrefix(req.ReferenceKey, ReferenceReferralCommission):
		return Invalid("wallet: commission reference_key must start with %q", ReferenceReferralCommission)
	case req.AmountMicrocredits <= 0:
		return Invalid("wallet: commission amount must be positive")
	}
	return nil
}

// BonusEntryType resolves the bonus entry type from the reference-key prefix.
// The two marketing grant types are deliberately split so the U5 recharge
// total (payment_topup only) can never count them.
func BonusEntryType(referenceKey string) (string, error) {
	switch {
	case strings.HasPrefix(referenceKey, ReferenceSignupBonus):
		return EntryTypeSignupBonus, nil
	case strings.HasPrefix(referenceKey, ReferenceCheckinBonus):
		return EntryTypeCheckinBonus, nil
	default:
		return "", Invalid("wallet: bonus reference_key must start with %q or %q", ReferenceSignupBonus, ReferenceCheckinBonus)
	}
}

// ValidateBonusCredit checks the bonus grant facts before the entry is built.
// The amount must be positive and the referenceKey prefix must select one of
// the two bonus entry types.
func ValidateBonusCredit(req api.BonusCreditRequest) error {
	switch {
	case strings.TrimSpace(req.EntryID) == "":
		return Invalid("wallet: bonus entry id is required")
	case strings.TrimSpace(req.UserID) == "":
		return Invalid("wallet: bonus user_id is required")
	case strings.TrimSpace(req.ReferenceKey) == "":
		return Invalid("wallet: bonus reference_key is required")
	case req.AmountMicrocredits <= 0:
		return Invalid("wallet: bonus amount must be positive")
	}
	if _, err := BonusEntryType(req.ReferenceKey); err != nil {
		return err
	}
	return nil
}

// ValidateReversalEntry checks one top-up reversal submitted through the
// billing public contract: a payee, the reversed order, an actor and audit
// reason, an idempotent reference key bound to the order, and a positive amount.
// The reversal deducts the whole credited magnitude back; no partial reversal
// exists, so a zero or negative amount is rejected.
func ValidateReversalEntry(req api.ReversalEntry) error {
	switch {
	case strings.TrimSpace(req.UserID) == "":
		return Invalid("wallet: reversal user_id is required")
	case strings.TrimSpace(req.OrderID) == "":
		return Invalid("wallet: reversal order_id is required")
	case strings.TrimSpace(req.ReferenceKey) == "":
		return Invalid("wallet: reversal reference_key is required")
	case !strings.HasPrefix(req.ReferenceKey, ReferencePaymentReversal):
		return Invalid("wallet: reversal reference_key must start with %q", ReferencePaymentReversal)
	case strings.TrimSpace(req.ActorUserID) == "":
		return Invalid("wallet: reversal actor_user_id is required")
	case strings.TrimSpace(req.Reason) == "":
		return Invalid("wallet: reversal reason is required")
	case req.AmountMicrocredits <= 0:
		return Invalid("wallet: reversal amount must be positive")
	}
	if err := pricing.CheckNonNegativeMicrocredits(req.AmountMicrocredits); err != nil {
		return Invalid("wallet: reversal amount: %v", err)
	}
	return nil
}

func ValidateGrantMicrocredits(amount int64) error {
	return pricing.CheckSignedMicrocredits(amount)
}

// ValidateBatch applies the redeem-batch bounds: 1..5000 codes, positive value.
func ValidateBatch(count int, amount int64) error {
	if count <= 0 {
		return Invalid("wallet: batch count must be >= 1")
	}
	if count > maxRedeemBatch {
		return LimitExceeded("wallet: batch count %d is above the %d ceiling", count, maxRedeemBatch)
	}
	if amount <= 0 {
		return Invalid("wallet: batch amount must be positive")
	}
	if err := pricing.CheckNonNegativeMicrocredits(amount); err != nil {
		return Invalid("wallet: batch amount: %v", err)
	}
	return nil
}

// ValidateExpiry applies the optional redeem-batch expiry: the zero time means
// the batch never expires, while a non-zero instant must be strictly after
// now. A past (or equal) instant is rejected instead of publishing a batch
// that is already expired and therefore unclaimable.
func ValidateExpiry(expiresAt, now time.Time) error {
	if expiresAt.IsZero() {
		return nil
	}
	if !expiresAt.After(now) {
		return Invalid("wallet: expires_at must be in the future")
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

// MaskSuffix renders the display-only tail of a redeem code for ledger memos.
// After the claim the full plaintext is no longer available (only its hash and
// suffix are stored), so the memo carries the masked suffix and nothing else.
func MaskSuffix(suffix string) string {
	if suffix == "" {
		return "***"
	}
	return "****" + suffix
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
	for _, sentinel := range []error{
		api.ErrStoreUnavailable, api.ErrInvalidRequest, api.ErrLimitExceeded,
		api.ErrNotFound, api.ErrIllegalTransition, api.ErrRefundExceeds,
		api.ErrInsufficientCredits, api.ErrRedeemCodeExpired,
		api.ErrReferenceKeyConflict,
	} {
		if errors.Is(err, sentinel) {
			return err
		}
	}
	return fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
}
