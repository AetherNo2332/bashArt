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

// BackoffKey is the KV key of one order's retry window.
func BackoffKey(orderID string) string {
	return "bashart:billing:refund_backoff:" + orderID
}

const (
	backoffBase = 30 * time.Second
	backoffCeil = 30 * time.Minute
)

// Recoverable is the eligibility rule: the work behind the order failed or was
// canceled and no media was recovered. An absent incident is not evidence of
// failure, so it is not refundable.
func Recoverable(incident api.Incident) bool {
	switch strings.ToLower(strings.TrimSpace(incident.TaskStatus)) {
	case "failed", "canceled", "cancelled":
		return !incident.MediaRestored
	}
	return false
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

// Backoff is the next retry window: 30s for the first failure, doubling on each
// consecutive failure while the stored window is still in the future, capped at
// 30 minutes.
func Backoff(now, prior time.Time, found bool) time.Duration {
	if !found || prior.IsZero() || !prior.After(now) {
		return backoffBase
	}
	window := prior.Sub(now) * 2
	if window < backoffBase {
		return backoffBase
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
	if errors.Is(err, api.ErrStoreUnavailable) {
		return err
	}
	return fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
}
