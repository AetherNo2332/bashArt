// Package internal holds the order state machine: the legal transition matrix,
// the two money ceilings, the operations clocks and the ledger deltas of one
// order movement. Pure functions only — the facade owns the ports.
package internal

import (
	"errors"
	"fmt"
	"math/big"
	"time"

	"bashart/backend/capability/billing/api"
)

// Order statuses. They are stored verbatim in billing_orders.status.
const (
	StatusReserved  = "reserved"
	StatusRunning   = "running"
	StatusSettled   = "settled"
	StatusRefunded  = "refunded"
	StatusUncertain = "uncertain"
)

// Command kinds accepted by the one transition entry.
const (
	KindReserve   = "reserve"
	KindRunning   = "running"
	KindSettle    = "settle"
	KindRefund    = "refund"
	KindUncertain = "uncertain"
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

// CanTransition is the legal transition matrix of the order state machine.
// A refunded order accepts another partial refund while its cap allows it.
func CanTransition(from, to string) bool {
	switch from {
	case StatusReserved:
		return to == StatusRunning || to == StatusSettled || to == StatusUncertain || to == StatusRefunded
	case StatusRunning:
		return to == StatusSettled || to == StatusUncertain || to == StatusRefunded
	case StatusUncertain:
		return to == StatusSettled || to == StatusRefunded
	case StatusSettled:
		return to == StatusRefunded
	case StatusRefunded:
		return to == StatusRefunded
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
func ValidateReserve(userID, capability, idempotencyKey string, amount big.Int, chargeLimitSet bool, chargeLimit big.Int) error {
	switch {
	case userID == "":
		return Invalid("order: user_id is required")
	case capability == "":
		return Invalid("order: capability is required")
	case idempotencyKey == "":
		return Invalid("order: idempotency_key is required")
	case amount.Sign() <= 0:
		return Invalid("order: reserved amount must be positive")
	case chargeLimitSet && chargeLimit.Sign() <= 0:
		return Invalid("order: charge limit must be positive when it is set")
	}
	return nil
}

// CheckSettle enforces the two settlement ceilings: the held amount and, when
// configured, the charge limit. Either breach is a classified error and no
// ledger row is written.
func CheckSettle(order api.Order, actual big.Int) error {
	if actual.Sign() < 0 {
		return Invalid("order: settled amount must be >= 0")
	}
	if actual.Cmp(&order.ReservedMicrocredits) > 0 {
		return Insufficient("order: settled %s is above the held %s of %s",
			actual.String(), order.ReservedMicrocredits.String(), order.ID)
	}
	if order.ChargeLimitSet && actual.Cmp(&order.ChargeLimitMicrocredits) > 0 {
		return Insufficient("order: settled %s is above the charge limit %s of %s",
			actual.String(), order.ChargeLimitMicrocredits.String(), order.ID)
	}
	return nil
}

// CheckRefund enforces the cumulative refund invariant:
// refunded + amount <= reserved - actual.
func CheckRefund(order api.Order, amount big.Int) error {
	cap := new(big.Int).Sub(&order.ReservedMicrocredits, &order.ActualMicrocredits)
	cap.Sub(cap, &order.RefundedMicrocredits)
	if amount.Cmp(cap) > 0 {
		return RefundExceeds("order: refund %s is above the remaining %s of %s",
			amount.String(), cap.String(), order.ID)
	}
	return nil
}

// ReserveDeltas is the hold movement: available -R, reserved +R.
func ReserveDeltas(amount big.Int) (big.Int, big.Int) {
	var available, reserved big.Int
	available.Neg(&amount)
	reserved.Set(&amount)
	return available, reserved
}

// SettleDeltas is the charge movement: reserved -A, available untouched.
func SettleDeltas(actual big.Int) (big.Int, big.Int) {
	var available, reserved big.Int
	reserved.Neg(&actual)
	return available, reserved
}

// RefundDeltas is the release movement: reserved -X, available +X.
func RefundDeltas(amount big.Int) (big.Int, big.Int) {
	var available, reserved big.Int
	available.Set(&amount)
	reserved.Neg(&amount)
	return available, reserved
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

// NotFound classifies a missing order.
func NotFound(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrNotFound, fmt.Sprintf(format, args...))
}

// StoreError wraps a persistence failure in the capability's own sentinel.
func StoreError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, api.ErrStoreUnavailable) {
		return err
	}
	return fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
}
