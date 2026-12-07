package payment

import (
	"errors"

	"yingce/backend/internal/kernel"
)

// Domain sentinel errors identify the rule that rejected a payment operation.
// User-facing status and message stay on the returned *kernel.AppError; attach
// the sentinel as its Cause so callers can branch without parsing strings.
var (
	// ErrOrderNotPayable marks an order whose current status forbids the
	// requested user action (checkout redirect, refresh, close).
	ErrOrderNotPayable = errors.New("payment order is not payable")
	// ErrCheckoutUnavailable marks an order without a usable checkout snapshot.
	ErrCheckoutUnavailable = errors.New("payment checkout is unavailable")
	// ErrUnknownProvider marks a provider id missing from the registry.
	ErrUnknownProvider = errors.New("unknown payment provider")
	// ErrProviderNotEnabled marks a provider whose plugin or configuration is
	// disabled; order creation must fail closed instead of falling back.
	ErrProviderNotEnabled = errors.New("payment provider is not enabled or configured")
	// ErrProviderConfigMissing marks a missing provider configuration version or
	// manifest entry.
	ErrProviderConfigMissing = errors.New("payment provider configuration is missing")
	// ErrSignatureRejected marks a callback whose signature or payload the
	// provider adapter refused.
	ErrSignatureRejected = errors.New("payment notification verification failed")
	// ErrNotificationOrderMissing marks a callback that cannot be matched to a
	// local order or pinned configuration version.
	ErrNotificationOrderMissing = errors.New("payment notification order is missing")
	// ErrEvidenceMismatch marks provider evidence whose amount, currency,
	// merchant order number or trade number disagrees with the local snapshot.
	ErrEvidenceMismatch = errors.New("payment evidence does not match the order")
	// ErrOrderStateConflict marks a pinned provider configuration that no
	// longer matches the order.
	ErrOrderStateConflict = errors.New("payment order state changed")
	// ErrIdempotencyConflict marks a reused idempotency key with a different
	// product, provider or explicit payment method.
	ErrIdempotencyConflict = errors.New("payment idempotency key conflicts with the request")
	// ErrProductUnavailable marks a disabled or missing top-up product.
	ErrProductUnavailable = errors.New("topup product is not available")
	// ErrTooManyActiveOrders marks the per-user unpaid order cap.
	ErrTooManyActiveOrders = errors.New("too many active payment orders")
	// ErrPaymentMethodUnavailable marks a requested method the provider does
	// not currently expose.
	ErrPaymentMethodUnavailable = errors.New("payment method is not available")
	// ErrNotificationNotPaid marks a verified callback that does not report a
	// successful payment.
	ErrNotificationNotPaid = errors.New("payment notification is not a successful payment")
	// ErrReconciliationRunning marks an export requested while the run is still
	// writing its items.
	ErrReconciliationRunning = errors.New("payment reconciliation is running")
	// ErrReconciliationAmountMismatch marks a bill or query amount that differs
	// from the local charge snapshot.
	ErrReconciliationAmountMismatch = errors.New("payment reconciliation amount mismatch")
	// ErrReconciliationUnbalanced marks a reconciliation run whose differences
	// could not be resolved; callers must persist the differences.
	ErrReconciliationUnbalanced = errors.New("payment reconciliation has unresolved differences")
)

// validation wraps an existing kernel.AppError with a domain sentinel cause.
// The returned error keeps the original HTTP status and message byte for byte.
func validation(sentinel error, err *kernel.AppError) *kernel.AppError {
	if err == nil {
		return nil
	}
	if err.Cause == nil {
		err.Cause = sentinel
	}
	return err
}
