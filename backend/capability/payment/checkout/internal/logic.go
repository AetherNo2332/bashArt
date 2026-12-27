// Package internal holds the payment rules: the status vocabulary, the size and
// count caps, the reconciliation classifier and the CSV row format. Pure
// functions, no port.
package internal

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/payment/api"
)

// Checkout statuses stored in payment_orders.status.
const (
	StatusPending = "pending"
	StatusPaid    = "paid"
	StatusClosed  = "closed"
	StatusFailed  = "failed"
)

// Product kinds stored in topup_products.kind. Empty means credits for rows
// written before the D10 columns existed.
const (
	ProductKindCredits = "credits"
	ProductKindStorage = "storage"
)

// Ledger vocabulary written by this package.
const (
	EntryPaymentTopup = "payment_topup"
	ReferencePayment  = "payment:"
)

// GrantSourcePayment marks the storage grant ledger row issued by a completed
// payment order (the storagequota GrantSourcePayment vocabulary).
const GrantSourcePayment = "payment"

// GrantCreatedByPayment marks a storage grant issued by a completed payment
// order: the payment system is the issuer, the provider/channel is recorded
// on the grant note.
const GrantCreatedByPayment = "payment"

// Reconciliation item kinds are aliases to the closed vocabulary owned by
// api.ResultKind; the declaration lives there so the Go validation and the
// generated TypeScript union share one source.
const (
	KindMatched          = string(api.ResultKindMatched)
	KindMissingOrder     = string(api.ResultKindMissingOrder)
	KindMissingLocal     = string(api.ResultKindMissingLocal)
	KindMissingCredit    = string(api.ResultKindMissingCredit)
	KindAmountMismatch   = string(api.ResultKindAmountMismatch)
	KindCurrencyMismatch = string(api.ResultKindCurrencyMismatch)
	KindTradeNoMismatch  = string(api.ResultKindTradeNoMismatch)
	KindStatusMismatch   = string(api.ResultKindStatusMismatch)
)

// Notification retry contract: the payment worker retries a failed callback
// every 15 seconds, at most 20 attempts in total. The retry loop itself is a
// maintenance concern; this package owns the durable counter and this pure
// schedule.
const (
	NotifyRetryInterval = 15 * time.Second
	MaxNotifyAttempts   = 20
)

// PendingPaymentTTL is the lifetime of an unpaid checkout: after it the
// maintenance close expires the order and returns its reserved stock.
const PendingPaymentTTL = 30 * time.Minute

// ValidateCreate checks the checkout request shape.
func ValidateCreate(userID, productID, idempotencyKey string) error {
	switch {
	case strings.TrimSpace(userID) == "":
		return Invalid("payment: user_id is required")
	case strings.TrimSpace(productID) == "":
		return Invalid("payment: product_id is required")
	case strings.TrimSpace(idempotencyKey) == "":
		return Invalid("payment: idempotency_key is required")
	}
	return nil
}

// ValidateNotification refuses an oversize or unidentified callback before the
// signature check.
func ValidateNotification(notification api.Notification, maxBytes int) error {
	switch {
	case len(notification.Raw) > maxBytes:
		return Invalid("payment: notification body is %d bytes, above the %d cap", len(notification.Raw), maxBytes)
	case notification.ProviderOrderID == "" && notification.EventID == "":
		return Invalid("payment: notification carries neither a provider order id nor an event id")
	}
	return nil
}

// ValidateParsed checks the normalized callback the gateway adapter produced.
func ValidateParsed(parsed api.Notification) error {
	switch {
	case parsed.Provider == "":
		return Invalid("payment: the gateway did not report a provider")
	case parsed.ProviderOrderID == "":
		return Invalid("payment: the gateway did not report a provider order id")
	}
	return nil
}

// ValidatePaidEvidence is the paid-callback gate: the provider must have
// collected exactly the order amount in the order currency and must report a
// non-empty trade number. It never trusts the order's own claimed status.
func ValidatePaidEvidence(order api.PaymentOrder, parsed api.Notification) error {
	switch {
	case strings.TrimSpace(parsed.TradeNo) == "":
		return Invalid("payment: paid notification for order %s carries no trade_no", order.ID)
	case parsed.PaidCents != order.AmountCents:
		return Invalid("payment: paid %d cents does not match order %s amount %d cents", parsed.PaidCents, order.ID, order.AmountCents)
	case parsed.Currency != order.Currency:
		return Invalid("payment: paid currency %q does not match order %s currency %q", parsed.Currency, order.ID, order.Currency)
	}
	return nil
}

// NextNotifyAttempt returns the next retry instant for a notification that has
// already failed attempts times. ok is false once the 20-attempt budget is
// exhausted, so a callback can never be retried forever.
func NextNotifyAttempt(attempts int, now time.Time) (next time.Time, ok bool) {
	if attempts < 0 {
		attempts = 0
	}
	if attempts >= MaxNotifyAttempts {
		return time.Time{}, false
	}
	return now.Add(NotifyRetryInterval), true
}

// Expired reports whether a pending checkout has outlived its window.
func Expired(order api.PaymentOrder, now time.Time) bool {
	if order.Status != StatusPending || order.CreatedAt.IsZero() {
		return false
	}
	return !now.Before(order.CreatedAt.Add(PendingPaymentTTL))
}

// ValidateDay requires an ISO calendar day, which is what the T+1 report keys
// on.
func ValidateDay(day string) error {
	parsed, err := time.Parse("2006-01-02", strings.TrimSpace(day))
	if err != nil {
		return Invalid("payment: day must be YYYY-MM-DD")
	}
	if parsed.IsZero() {
		return Invalid("payment: day must be a real date")
	}
	return nil
}

// Classify turns one provider settlement into a reconciliation row. The second
// result reports whether the row is a mismatch.
func Classify(order api.PaymentOrder, settlement api.PaymentOrder) (string, bool) {
	switch {
	case order.ID == "":
		return Item(KindMissingOrder, "", settlement.ProviderOrderID+" has no local order"), true
	case order.Status != StatusPaid:
		return Item(KindMissingCredit, order.ID, fmt.Sprintf("provider settled %d cents but the order is %s", settlement.AmountCents, order.Status)), true
	case order.AmountCents != settlement.AmountCents:
		return Item(KindAmountMismatch, order.ID, fmt.Sprintf("local %d cents, provider %d cents", order.AmountCents, settlement.AmountCents)), true
	case settlement.Currency != "" && order.Currency != "" && settlement.Currency != order.Currency:
		return Item(KindCurrencyMismatch, order.ID, fmt.Sprintf("local currency %s, provider currency %s", order.Currency, settlement.Currency)), true
	case settlement.TradeNo != "" && order.TradeNo != "" && settlement.TradeNo != order.TradeNo:
		return Item(KindTradeNoMismatch, order.ID, fmt.Sprintf("local trade_no %s, provider trade_no %s", order.TradeNo, settlement.TradeNo)), true
	case settlement.Status != "" && settlement.Status != StatusPaid:
		return Item(KindStatusMismatch, order.ID, "provider status "+settlement.Status), true
	default:
		return Item(KindMatched, order.ID, fmt.Sprintf("%d cents", settlement.AmountCents)), false
	}
}

// Item renders one reconciliation row. Rows are "kind|payment_order_id|detail"
// so the CSV export and the database share one format.
func Item(kind, paymentOrderID, detail string) string {
	return kind + "|" + paymentOrderID + "|" + sanitizeDetail(detail)
}

// sanitizeDetail keeps the pipe separator unambiguous.
func sanitizeDetail(detail string) string {
	return strings.ReplaceAll(strings.ReplaceAll(detail, "|", "/"), "\n", " ")
}

// ValidateGatewayOrder refuses a provider answer that names a different
// provider order than the one that was asked about, or that reports a status
// the capability does not know. It is the query-path counterpart of the
// callback evidence gate: the provider may only confirm or deny this order,
// never redirect the accounting onto another one.
func ValidateGatewayOrder(order api.PaymentOrder, settled api.PaymentOrder) error {
	switch {
	case settled.ProviderOrderID != "" && settled.ProviderOrderID != order.ProviderOrderID:
		return Invalid("payment: provider answered for order %q while order %s is %q",
			settled.ProviderOrderID, order.ID, order.ProviderOrderID)
	case settled.Provider != "" && settled.Provider != order.Provider:
		return Invalid("payment: provider answered as %q while order %s belongs to %q",
			settled.Provider, order.ID, order.Provider)
	}
	switch settled.Status {
	case "", StatusPending, StatusPaid, StatusClosed, StatusFailed:
		return nil
	default:
		return Invalid("payment: provider reported unknown status %q for order %s", settled.Status, order.ID)
	}
}

// Invalid classifies a caller mistake.
func Invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrInvalidRequest, fmt.Sprintf(format, args...))
}

// LimitExceeded classifies a size or count cap.
func LimitExceeded(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrLimitExceeded, fmt.Sprintf(format, args...))
}

// NotFound classifies a missing product or payment order.
func NotFound(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrNotFound, fmt.Sprintf(format, args...))
}

// GatewayUnavailable classifies a provider call that could not be made or did
// not answer. The order is left untouched: an unknown channel state is never
// treated as "not paid".
func GatewayUnavailable(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, api.ErrGatewayUnavailable) {
		return err
	}
	return fmt.Errorf("%w: %v", api.ErrGatewayUnavailable, err)
}

// StoreError wraps a persistence failure in the capability's own sentinel.
func StoreError(err error) error {
	if err == nil {
		return nil
	}
	for _, sentinel := range []error{
		api.ErrStoreUnavailable, api.ErrInvalidRequest, api.ErrLimitExceeded,
		api.ErrNotFound, api.ErrIllegalTransition, api.ErrSignatureInvalid,
		api.ErrGatewayUnavailable, api.ErrReconciliationRunning, api.ErrReconciliationFenced,
	} {
		if errors.Is(err, sentinel) {
			return err
		}
	}
	return fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
}

// maxFailureSummaryLen caps the stored failure detail so a provider or driver
// message cannot bloat the run header or leak a long sensitive payload. It
// matches the notification last_error cap (1024 runes) so the two diagnostic
// columns follow one truncation convention.
const maxFailureSummaryLen = 1024

// ReconciliationFailureClass maps a compare/run error onto the closed failure
// vocabulary. It never stores a raw stack trace or a sensitive provider value:
// the summary is a truncated, newline-stripped error message.
func ReconciliationFailureClass(err error) (code, summary string) {
	switch {
	case errors.Is(err, api.ErrGatewayUnavailable):
		code = string(api.ReconciliationFailureProviderUnavailable)
	case errors.Is(err, api.ErrStoreUnavailable):
		code = string(api.ReconciliationFailureStoreFailed)
	case errors.Is(err, api.ErrInvalidRequest), errors.Is(err, api.ErrLimitExceeded):
		code = string(api.ReconciliationFailureCompareFailed)
	default:
		code = string(api.ReconciliationFailureInternal)
	}
	return code, safeFailureSummary(err)
}

// safeFailureSummary reduces an error to a short single-line detail suitable
// for the failure_summary column. It truncates by runes, so a multibyte message
// is never sliced mid-character.
func safeFailureSummary(err error) string {
	if err == nil {
		return ""
	}
	msg := strings.ReplaceAll(strings.ReplaceAll(err.Error(), "\n", " "), "\r", " ")
	if runes := []rune(msg); len(runes) > maxFailureSummaryLen {
		msg = string(runes[:maxFailureSummaryLen])
	}
	return msg
}
