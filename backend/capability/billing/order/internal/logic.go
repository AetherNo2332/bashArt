// Package internal holds the order state machine: the legal transition matrix,
// the two money ceilings, the operations clocks and the ledger deltas of one
// order movement. Pure functions only — the facade owns the ports. Money is
// int64 microcredits; arithmetic that can overflow is checked for fail-closed
// bounds using the pricing facade's shared checked helpers.
package internal

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/billing/api"
	"bashart/backend/capability/billing/pricing"
)

// Order statuses. They are stored verbatim in billing_orders.status.
const (
	StatusReserved  = "reserved"
	StatusRunning   = "running"
	StatusSettled   = "settled"
	StatusRefunded  = "refunded"
	StatusUncertain = "uncertain"
	// StatusWaived is the terminal administrator recovery decision "forgive":
	// the refund stands and the order is neither charged nor reopened. It is an
	// explicit admin edge out of refunded, deliberately not part of
	// CanTransition (like CanRestore).
	StatusWaived = "waived"
)

// Billing modes stored verbatim in billing_orders.billing_mode. They alias the
// pricing facade so the stored vocabulary, the quote vocabulary and the legacy
// fixed_request alias have one source. An empty mode means token, which keeps
// old callers and migrated rows on the safe default.
const (
	BillingModeToken     = pricing.BillingModeToken
	BillingModePerSecond = pricing.BillingModePerSecond
	BillingModeFixed     = pricing.BillingModeFixed
)

// Command kinds accepted by the one transition entry.
const (
	KindReserve       = "reserve"
	KindRunning       = "running"
	KindSettle        = "settle"
	KindRefund        = "refund"
	KindRestore       = "restore"
	KindRestoreCharge = "restore-charge"
	KindWaive         = "waive"
	KindUncertain     = "uncertain"
)

// Ledger entry types written by this package.
const (
	EntryOrderReserve = "order_reserve"
	EntryOrderSettle  = "order_settle"
	EntryOrderRefund  = "order_refund"
)

// MaxScan bounds one patrol or refund scan.
const MaxScan = 500

// InFlightStatuses are the statuses the patrol and the refund scan look at.
func InFlightStatuses() []string {
	return []string{StatusReserved, StatusRunning, StatusUncertain}
}

// CanTransition is the legal transition matrix of the ordinary order state
// machine. A settled order is terminal: the difference refund is written
// inside Settle and keeps the status settled, so there is no settled ->
// refunded edge. A refunded order has no ordinary outgoing edge either
// (restoration is an explicit admin operation, not a transition of this table).
func CanTransition(from, to string) bool {
	switch from {
	case StatusReserved:
		return to == StatusRunning || to == StatusSettled || to == StatusUncertain || to == StatusRefunded
	case StatusRunning:
		return to == StatusSettled || to == StatusUncertain || to == StatusRefunded
	case StatusUncertain:
		return to == StatusSettled || to == StatusRefunded
	}
	return false
}

// RequireTransition rejects every transition the matrix does not allow.
func RequireTransition(from, to string) error {
	if CanTransition(from, to) {
		return nil
	}
	return Illegal("order: transition %s -> %s is not allowed", from, to)
}

// CanRestore is the explicit administrator reversal edge: Restore may move only
// a whole-refunded order to settled (a settled order is the idempotent replay
// handled before the gate). It is deliberately not part of CanTransition: no
// ordinary transition leaves refunded.
func CanRestore(from string) bool {
	return from == StatusRefunded
}

// CanWaive is the explicit administrator forgiveness edge: Waive may move only
// a whole-refunded order to the terminal waived status (a waived order is the
// idempotent replay handled before the gate). It is deliberately not part of
// CanTransition: no ordinary transition leaves refunded.
func CanWaive(from string) bool {
	return from == StatusRefunded
}

// Thresholds resolves the clocks of one capability, defaulting when the
// injected resolver is nil or leaves a field unset.
func Thresholds(resolve func(capability string) api.Thresholds, capability string) api.Thresholds {
	if resolve == nil {
		return api.Thresholds{}.Normalized()
	}
	return resolve(capability).Normalized()
}

// Stale reports whether the order crossed its capability's patrol clock.
func Stale(order api.Order, now time.Time, thresholds api.Thresholds) bool {
	if order.UpdatedAt.IsZero() {
		return false
	}
	return now.Sub(order.UpdatedAt) >= thresholds.ReviewStaleAfter
}

// ValidateReserve checks the reserve request before any row is written.
func ValidateReserve(userID, capability, idempotencyKey string, amount int64, chargeLimitSet bool, chargeLimit int64) error {
	if userID == "" {
		return Invalid("order: user_id is required")
	}
	if capability == "" {
		return Invalid("order: capability is required")
	}
	if idempotencyKey == "" {
		return Invalid("order: idempotency_key is required")
	}
	if amount <= 0 {
		return Invalid("order: reserved amount must be positive")
	}
	if err := pricing.CheckNonNegativeMicrocredits(amount); err != nil {
		return Invalid("order: reserved amount: %v", err)
	}
	if chargeLimitSet && chargeLimit <= 0 {
		return Invalid("order: charge limit must be positive when it is set")
	}
	if chargeLimitSet {
		if err := pricing.CheckNonNegativeMicrocredits(chargeLimit); err != nil {
			return Invalid("order: charge limit: %v", err)
		}
	}
	return nil
}

// CheckSettle enforces the two ceilings of an operator-declared settlement
// (AdminResolve): the held amount and, when configured, the charge limit.
// Usage-based settlements use PlanSettle, whose token mode may supplement above
// the hold and truncate at the charge limit instead.
func CheckSettle(order api.Order, actual int64) error {
	if actual < 0 {
		return Invalid("order: settled amount must be >= 0")
	}
	if err := pricing.CheckNonNegativeMicrocredits(actual); err != nil {
		return Invalid("order: settled amount: %v", err)
	}
	if actual > order.ReservedMicrocredits {
		return Insufficient("order: settled %d is above the held %d of %s",
			actual, order.ReservedMicrocredits, order.ID)
	}
	if order.ChargeLimitSet && actual > order.ChargeLimitMicrocredits {
		return Insufficient("order: settled %d is above the charge limit %d of %s",
			actual, order.ChargeLimitMicrocredits, order.ID)
	}
	return nil
}

// CheckRefund enforces the whole-refund invariant: a refund returns the entire
// remaining hold R-A-F in one movement. A smaller amount is a partial refund
// and is refused with ErrInvalidRequest; a larger amount exceeds the remainder
// and is refused with ErrRefundExceeds. Both leave the order untouched.
func CheckRefund(order api.Order, amount int64) error {
	if err := pricing.CheckNonNegativeMicrocredits(amount); err != nil {
		return Invalid("order: refund amount: %v", err)
	}
	remaining := order.ReservedMicrocredits - order.ActualMicrocredits - order.RefundedMicrocredits
	// A supplement-settled order can have A > R; the clamp keeps a negative
	// remainder from turning into an accidental credit. In-flight orders always
	// have A = F = 0, so their whole hold is the remainder.
	if remaining < 0 {
		remaining = 0
	}
	if amount > remaining {
		return RefundExceeds("order: refund %d is above the remaining %d of %s",
			amount, remaining, order.ID)
	}
	if amount < remaining {
		return Invalid("order: partial refunds are not supported: %d is below the whole remaining %d of %s",
			amount, remaining, order.ID)
	}
	return nil
}

// AddChecked sums two microcredit balances with the shared fail-closed int64
// bound check. The facade delegates here so it never takes a sibling pricing
// import; internal may import pricing.
func AddChecked(a, b int64) (int64, error) {
	return pricing.CheckedAdd(a, b)
}

// SettleMovement is the complete money outcome of one settlement:
//
//	Actual         charged amount A
//	Refund         max(R-A, 0), written as an order_refund ledger row
//	Supplement     max(A-R, 0), taken from available
//	AvailableDelta available movement of the order_settle row (-supplement)
//	ReservedDelta  reserved movement of the order_settle row (-min(A, R))
//
// The order_settle row plus, when Refund > 0, the order_refund row always
// release the whole hold: ReservedDelta - Refund == -R.
type SettleMovement struct {
	Actual         int64
	Refund         int64
	Supplement     int64
	AvailableDelta int64
	ReservedDelta  int64
}

// movementFor derives the money split from a hold and a settled actual. It is
// the single place where min/max(A, R) is decided.
func movementFor(reserved, actual int64) SettleMovement {
	var out SettleMovement
	out.Actual = actual
	switch {
	case actual < reserved:
		out.Refund = reserved - actual
		out.ReservedDelta = -actual
	case actual == reserved:
		out.ReservedDelta = -actual
	default:
		out.Supplement = actual - reserved
		out.ReservedDelta = -reserved
	}
	out.AvailableDelta = -out.Supplement
	return out
}

// NormalizeBillingMode resolves the stored billing mode: empty means token, the
// legacy fixed_request alias canonicalizes to fixed, and an unknown mode is
// refused before an order can be written. The spelling rules come from the
// pricing facade so a quote's canonical mode is always storable unchanged.
func NormalizeBillingMode(mode string) (string, error) {
	if strings.TrimSpace(mode) == "" {
		return BillingModeToken, nil
	}
	if canonical, ok := pricing.CanonicalBillingMode(mode); ok {
		return canonical, nil
	}
	return "", Invalid("order: unknown billing mode %q", mode)
}

// NormalizeMultiplier resolves the stored multiplier: zero means 1.0x, a
// negative multiplier is refused and so is any value above the pricing
// facade's shared MaxMultiplierBPS ceiling.
func NormalizeMultiplier(bps int64) (int64, error) {
	if bps < 0 {
		return 0, Invalid("order: multiplier_bps must be >= 0")
	}
	if bps == 0 {
		return pricing.DefaultMultiplierBPS, nil
	}
	if bps > pricing.MaxMultiplierBPS {
		return 0, Invalid("order: multiplier_bps %d is above the %d ceiling", bps, pricing.MaxMultiplierBPS)
	}
	return bps, nil
}

// PlanSettle turns measured usage into the money movement of a settlement.
// It never reads config: the order's recorded prices, multiplier and charge
// limit are the whole input.
//
//   - token: text is four-tier (output + billable input + cached + cache-write),
//     video is output-only; the total is multiplied by multiplierBPS/10000 with
//     one floor division. ChargeLimitSet && actual > limit truncates to limit.
//   - per_second: ceil(ActualDurationMillis/1000) * UnitPrice * bps/10000;
//     ChargeLimitSet && actual > limit is a "requires review" error.
//   - fixed: actual = Reserved; ChargeLimitSet && actual > limit is an error.
//
// A token order whose usage_available is false fails closed: unknown usage is
// never treated as zero.
func PlanSettle(order api.Order, req api.SettleRequest) (SettleMovement, error) {
	if req.InputTokens < 0 || req.OutputTokens < 0 || req.CachedTokens < 0 || req.CacheWriteTokens < 0 {
		return SettleMovement{}, Invalid("order: usage token counts must be >= 0")
	}
	if req.ActualDurationMillis < 0 {
		return SettleMovement{}, Invalid("order: actual_duration_ms must be >= 0")
	}
	if req.Quantity < 0 {
		return SettleMovement{}, Invalid("order: actual quantity must be >= 0")
	}
	if err := ValidateSnapshot(order); err != nil {
		return SettleMovement{}, err
	}
	mode := order.BillingMode
	if mode == "" {
		mode = BillingModeToken
	}
	var actual int64
	switch mode {
	case BillingModeToken:
		if !order.UsageAvailable {
			return SettleMovement{}, Invalid("order: usage is not available for %s: refusing to settle a legacy order without recorded usage", order.ID)
		}
		if order.Capability != "video" {
			// Every tier that measured usage actually consumed must have a
			// frozen price. A zero tier price is a missing price, not a free
			// tier: settling it would charge zero silently.
			billableInput := req.InputTokens - req.CachedTokens - req.CacheWriteTokens
			if billableInput > 0 && order.InputTokenPriceMicrocredits <= 0 {
				return SettleMovement{}, Invalid("order: input token usage has no frozen input token price")
			}
			if req.CachedTokens > 0 && order.CachedTokenPriceMicrocredits <= 0 {
				return SettleMovement{}, Invalid("order: cached token usage has no frozen cached token price")
			}
			if req.CacheWriteTokens > 0 && order.CacheWriteTokenPriceMicrocredits <= 0 {
				return SettleMovement{}, Invalid("order: cache-write token usage has no frozen cache-write token price")
			}
		}
		if req.OutputTokens > 0 && order.OutputTokenPriceMicrocredits <= 0 {
			return SettleMovement{}, Invalid("order: output token usage has no frozen output token price")
		}
		cost, err := tokenUsageCost(order, req)
		if err != nil {
			return SettleMovement{}, err
		}
		actual = cost
		if order.ChargeLimitSet && actual > order.ChargeLimitMicrocredits {
			actual = order.ChargeLimitMicrocredits
		}
	case BillingModePerSecond:
		if req.ActualDurationMillis <= 0 {
			return SettleMovement{}, Invalid("order: per_second settlement requires a positive actual duration")
		}
		// The same CeilSeconds rule as Quote's per_second quantity: it divides
		// and rounds up instead of adding 999, so a duration near MaxInt64
		// cannot overflow into a negative "seconds" value.
		seconds := pricing.CeilSeconds(req.ActualDurationMillis)
		raw, err := pricing.CheckedMul(order.UnitPriceMicrocredits, seconds)
		if err != nil {
			return SettleMovement{}, err
		}
		actual, err = pricing.ApplyMultiplier(raw, order.MultiplierBPS)
		if err != nil {
			return SettleMovement{}, err
		}
		if order.ChargeLimitSet && actual > order.ChargeLimitMicrocredits {
			return SettleMovement{}, Insufficient("order: per_second settlement %d is above the charge limit %d of %s; requires review",
				actual, order.ChargeLimitMicrocredits, order.ID)
		}
	case BillingModeFixed:
		actual = order.ReservedMicrocredits
		if order.ChargeLimitSet && actual > order.ChargeLimitMicrocredits {
			return SettleMovement{}, Insufficient("order: fixed settlement %d is above the charge limit %d of %s; requires review",
				actual, order.ChargeLimitMicrocredits, order.ID)
		}
	default:
		return SettleMovement{}, Invalid("order: unknown billing mode %q", mode)
	}
	if actual < 0 {
		return SettleMovement{}, Invalid("order: settled amount must be >= 0")
	}
	return movementFor(order.ReservedMicrocredits, actual), nil
}

// PlanDeclaredSettle is the explicit operator override used only by
// AdminResolve action "settle". The amount is declared by the operator rather
// than computed from measured usage: billing mode formulas (token tiers,
// per_second, fixed) are not consulted, usage_available is not required, and
// the facade marks the order's usage snapshot untrusted (UsageAvailable=false).
// This is the only declared settlement bypass; normal settlement must go
// through PlanSettle. The declared amount must still fit the hold and the
// charge limit (CheckSettle; no supplement above the hold), and the difference
// to the hold is refunded exactly like a usage settlement.
func PlanDeclaredSettle(order api.Order, actual int64) (SettleMovement, error) {
	if err := CheckSettle(order, actual); err != nil {
		return SettleMovement{}, err
	}
	return movementFor(order.ReservedMicrocredits, actual), nil
}

// PlanRestore recomputes the actual of a refunded order from the usage in req.
// It uses the same billing-mode formulas and charge-limit rules as PlanSettle
// (token tiers, video output-only, per_second duration, fixed hold, token
// truncation), but refuses to guess when the formula has no input: a token
// order whose usage snapshot is untrusted (UsageAvailable=false) and a
// per_second order without a positive actual duration cannot be restored. The
// returned movement's Refund is max(R-A, 0), the value Refunded takes after
// the restore; its Supplement/ReservedDelta fields describe a settlement and
// are not used by Restore (the hold was already released, so the whole Actual
// is charged from available).
func PlanRestore(order api.Order, req api.SettleRequest) (SettleMovement, error) {
	mode := order.BillingMode
	if mode == "" {
		mode = BillingModeToken
	}
	switch mode {
	case BillingModeToken:
		if !order.UsageAvailable {
			return SettleMovement{}, Invalid("order: usage is not available for %s: refusing to restore a legacy order without recorded usage", order.ID)
		}
	case BillingModePerSecond:
		if req.ActualDurationMillis <= 0 {
			return SettleMovement{}, Invalid("order: restore of per_second order %s needs a positive actual_duration_ms", order.ID)
		}
	}
	return PlanSettle(order, req)
}

// ValidateSnapshot rejects a negative price snapshot before it can become a
// negative charge. Reserve calls it before writing an order (so a negative
// price cannot create an unsettleable hold) and PlanSettle calls it again on
// the stored snapshot.
func ValidateSnapshot(order api.Order) error {
	if order.MultiplierBPS < 0 {
		return Invalid("order: multiplier_bps must be >= 0")
	}
	if order.MultiplierBPS > pricing.MaxMultiplierBPS {
		return Invalid("order: multiplier_bps %d is above the %d ceiling", order.MultiplierBPS, pricing.MaxMultiplierBPS)
	}
	prices := []int64{
		order.InputTokenPriceMicrocredits,
		order.OutputTokenPriceMicrocredits,
		order.CachedTokenPriceMicrocredits,
		order.CacheWriteTokenPriceMicrocredits,
		order.UnitPriceMicrocredits,
	}
	for _, price := range prices {
		if price < 0 {
			return Invalid("order: price snapshot contains a negative value")
		}
	}
	return nil
}

// tokenUsageCost is the token formula before any charge-limit clamp. Video
// bills output tokens only; every other capability uses all four tiers with the
// billable input floored at zero. Multiplication and summation are checked for
// int64 overflow.
func tokenUsageCost(order api.Order, req api.SettleRequest) (int64, error) {
	var raw int64
	addLine := func(quantity, unit int64) error {
		line, err := pricing.CheckedMul(quantity, unit)
		if err != nil {
			return err
		}
		next, err := pricing.CheckedAdd(raw, line)
		if err != nil {
			return err
		}
		raw = next
		return nil
	}
	if order.Capability == "video" {
		if err := addLine(req.OutputTokens, order.OutputTokenPriceMicrocredits); err != nil {
			return 0, err
		}
	} else {
		billableInput := req.InputTokens - req.CachedTokens - req.CacheWriteTokens
		if billableInput < 0 {
			billableInput = 0
		}
		if err := addLine(req.OutputTokens, order.OutputTokenPriceMicrocredits); err != nil {
			return 0, err
		}
		if err := addLine(billableInput, order.InputTokenPriceMicrocredits); err != nil {
			return 0, err
		}
		if err := addLine(req.CachedTokens, order.CachedTokenPriceMicrocredits); err != nil {
			return 0, err
		}
		if err := addLine(req.CacheWriteTokens, order.CacheWriteTokenPriceMicrocredits); err != nil {
			return 0, err
		}
	}
	return pricing.ApplyMultiplier(raw, order.MultiplierBPS)
}

// ReserveDeltas is the hold movement: available -R, reserved +R.
func ReserveDeltas(amount int64) (int64, int64) {
	return -amount, amount
}

// RefundDeltas is the release movement: reserved -X, available +X.
func RefundDeltas(amount int64) (int64, int64) {
	return amount, -amount
}

// Reference is the unique ledger reference key of one order movement.
func Reference(orderID, entryType string) string {
	phase := "unknown"
	switch entryType {
	case EntryOrderReserve:
		phase = "reserve"
	case EntryOrderSettle:
		phase = "settle"
	case EntryOrderRefund:
		phase = "refund"
	}
	return "order:" + orderID + ":" + phase
}

// SettleRefundReference is the ledger reference of the difference refund
// written by a settlement. It is distinct from the whole-order refund
// reference ("order:<id>:refund:<key>"), so both can coexist for one order.
func SettleRefundReference(orderID string) string {
	return "order:" + orderID + ":settle-refund"
}

// RefundReference is the unique ledger reference of a whole-order refund. The
// caller-supplied idempotency key is part of the reference, so two different
// keys can never move the ledger twice and a replay of one key is a no-op at
// the ledger's unique index.
func RefundReference(orderID, idempotencyKey string) string {
	return "order:" + orderID + ":refund:" + idempotencyKey
}

// RestoreReference is the unique ledger reference of a restore. It is distinct
// from the normal settle reference, so a refunded-then-restored order carries
// both its original restore and its later settlements without colliding.
func RestoreReference(orderID string) string {
	return "order:" + orderID + ":restore"
}

// RestoreChargeReference is the unique ledger reference of an admin restore-
// charge (D-1). It is distinct from RestoreReference so an order can carry
// both a usage restore and a declared restore-charge without colliding. The
// caller-supplied referenceKey is appended when present: the programmatic
// recovery seam keys the replay boundary on it, while the audited HTTP entry
// leaves it empty and keeps the fixed suffix.
func RestoreChargeReference(orderID, referenceKey string) string {
	base := "order:" + orderID + ":restore-charge"
	if referenceKey == "" {
		return base
	}
	return base + ":" + referenceKey
}

// Invalid classifies a caller mistake.
func Invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrInvalidRequest, fmt.Sprintf(format, args...))
}

// Insufficient classifies a spend above an allowed ceiling.
func Insufficient(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrInsufficientCredits, fmt.Sprintf(format, args...))
}

// RefundExceeds classifies a refund above the held remainder.
func RefundExceeds(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrRefundExceeds, fmt.Sprintf(format, args...))
}

// Illegal classifies an illegal state transition.
func Illegal(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrIllegalTransition, fmt.Sprintf(format, args...))
}

// CanPrepareRetry reports whether an order's hold is still intact and can be
// re-armed in place for a task retry without writing any ledger movement.
func CanPrepareRetry(status string) bool {
	return status == StatusReserved || status == StatusRunning
}

// RetryNotAllowed classifies a PrepareRetry refusal when the order is not in
// reserved or running status.
func RetryNotAllowed(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrRetryNotAllowed, fmt.Sprintf(format, args...))
}

// NotFound classifies a missing order.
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
		api.ErrNotFound, api.ErrIllegalTransition, api.ErrRetryNotAllowed, api.ErrRefundExceeds,
		api.ErrInsufficientCredits,
	} {
		if errors.Is(err, sentinel) {
			return err
		}
	}
	return fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
}
