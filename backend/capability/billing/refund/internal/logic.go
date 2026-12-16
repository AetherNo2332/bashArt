// Package internal holds the refund rule: which evidence allows a release, the
// remaining-cap arithmetic and the exponential retry window. Pure functions.
package internal

import (
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"bashart/backend/capability/billing/api"
)

// In-flight statuses: a refund is about an order whose work has not concluded.
func InFlightStatuses() []string {
	return []string{"reserved", "running", "uncertain"}
}

// MaxScan bounds one scan.
const MaxScan = 500

// ScanPageSize is the page size of the (created_at, id) cursored scan.
const ScanPageSize = 100

// BackoffKey is the KV key of one order's retry window.
func BackoffKey(orderID string) string {
	return "bashart:billing:refund_backoff:" + orderID
}

// AutoRefundKey is the whole-refund idempotency key of the automatic refund
// path. One order can be whole-refunded at most once, so the order id is the
// stable retry identity: a scan retry reuses the same key instead of minting a
// new refund.
func AutoRefundKey(orderID string) string {
	return "auto:" + orderID
}

const (
	backoffBase = 2 * time.Minute
	backoffCeil = time.Hour
)

// Recoverable is the eligibility rule: the work behind the order failed or was
// canceled, no media was recovered, the failure was not a result-persistence
// failure and the upstream provider did not report success. An absent incident
// is not evidence of failure, so it is not refundable.
func Recoverable(incident api.Incident) bool {
	if incident.MediaRestored || incident.ResultPersistenceFailed || incident.ProviderSucceeded {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(incident.TaskStatus)) {
	case "failed", "canceled", "cancelled":
		return true
	}
	return false
}

// Eligible is the D3 status clock: reserved and uncertain orders need no
// minimum age (the failed/cancelled evidence is the gate), while a running
// order must have been untouched for at least the capability's AutoRefundCutoff.
// A disabled switch suppresses every status.
func Eligible(status string, updatedAt, now time.Time, thresholds api.Thresholds) bool {
	if thresholds.AutoRefundDisabled {
		return false
	}
	switch status {
	case "reserved", "uncertain":
		return true
	case "running":
		if updatedAt.IsZero() {
			return false
		}
		return now.Sub(updatedAt) >= thresholds.AutoRefundCutoff
	default:
		return false
	}
}

// Remaining is the part of the hold that may still be released:
// reserved - actual - refunded.
func Remaining(order api.Order) *big.Int {
	remaining := new(big.Int).Sub(&order.ReservedMicrocredits, &order.ActualMicrocredits)
	return remaining.Sub(remaining, &order.RefundedMicrocredits)
}

// CheckCap rejects a refund above the remaining hold.
func CheckCap(order api.Order, amount big.Int) error {
	if amount.Sign() <= 0 {
		return Invalid("refund: amount must be positive")
	}
	remaining := Remaining(order)
	if amount.Cmp(remaining) > 0 {
		return RefundExceeds("refund: %s is above the remaining %s of %s", amount.String(), remaining.String(), order.ID)
	}
	return nil
}

// ValidateRequest checks the refund request shape.
func ValidateRequest(orderID string, amount big.Int) error {
	if strings.TrimSpace(orderID) == "" {
		return Invalid("refund: order_id is required")
	}
	if amount.Sign() <= 0 {
		return Invalid("refund: amount must be positive")
	}
	return nil
}

// Thresholds resolves the refund clock of one capability.
func Thresholds(resolve func(capability string) api.Thresholds, capability string) api.Thresholds {
	if resolve == nil {
		return api.Thresholds{}.Normalized()
	}
	return resolve(capability).Normalized()
}

// Backoff is the retry window of the given consecutive failure attempt
// (1-based): 2m for the first failure, doubling on each consecutive failure and
// capped at 1h. The attempt count is persisted by the backoff port, so a
// window that has elapsed does not reset the next delay to the base.
func Backoff(attempt int) time.Duration {
	if attempt <= 1 {
		return backoffBase
	}
	window := backoffBase
	for i := 1; i < attempt; i++ {
		if window >= backoffCeil/2 {
			return backoffCeil
		}
		window *= 2
	}
	if window > backoffCeil {
		return backoffCeil
	}
	return window
}

// Invalid classifies a caller mistake.
func Invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrInvalidRequest, fmt.Sprintf(format, args...))
}

// RefundExceeds classifies a refund above the remaining hold.
func RefundExceeds(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrRefundExceeds, fmt.Sprintf(format, args...))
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
		api.ErrNotFound, api.ErrIllegalTransition, api.ErrRefundExceeds,
		api.ErrInsufficientCredits, api.ErrSignatureInvalid,
	} {
		if errors.Is(err, sentinel) {
			return err
		}
	}
	return fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
}
