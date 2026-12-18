// Package payment is the top-up checkout, provider callback accounting and
// T+1 reconciliation capability. Module holds one immutable facade and
// implements api.Pay and api.Maintenance by forwarding, so a use case never
// reaches an internal subpackage directly.
package payment

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"bashart/backend/capability/payment/api"
	"bashart/backend/capability/payment/internal"
)

// Module is the payment aggregate. It implements api.Pay and api.Maintenance;
// the read seam is the Payments port the maintenance close and retry loop use.
type Module struct {
	facade  *T
	payments api.Payments
	now     func() time.Time
	newID   func() (string, error)
	provider string
}

// New is the only constructor of the payment capability.
func New(deps api.Deps) (*Module, error) {
	facade, err := newT(deps)
	if err != nil {
		return nil, err
	}
	return &Module{
		facade:   facade,
		payments: deps.Payments,
		now:      deps.Now,
		newID:    deps.NewID,
		provider: deps.Provider,
	}, nil
}

// CreateOrder starts one top-up checkout.
func (m *Module) CreateOrder(ctx context.Context, userID, productID, idempotencyKey string) (api.PaymentOrder, error) {
	return m.facade.CreateOrder(ctx, userID, productID, idempotencyKey)
}

// HandleNotify credits a paid top-up exactly once. A retryable failure is also
// recorded in the durable notification inbox (or the existing row for the
// same event is updated), so the maintenance retry can replay the callback
// without the provider sending it again. A success writes no inbox row, and a
// definitive refusal (bad signature, malformed request, unknown order, illegal
// transition, refund/limit cap) is never retried. The original error is
// returned; only an inbox write failure replaces it with a classified store
// error.
func (m *Module) HandleNotify(ctx context.Context, notification api.Notification) (api.PaymentOrder, error) {
	order, err := m.facade.HandleNotify(ctx, notification)
	if err == nil {
		return order, nil
	}
	if !notifyRetryableError(err) {
		return api.PaymentOrder{}, err
	}
	provider, eventID := m.notificationInboxKey(notification)
	if provider == "" || eventID == "" {
		// No durable key to store the callback under; the provider can still
		// redeliver it. Return the original failure rather than inventing one.
		return api.PaymentOrder{}, err
	}
	at := m.now()
	previous, attemptsErr := m.payments.NotificationAttempts(ctx, provider, eventID)
	if attemptsErr != nil {
		return api.PaymentOrder{}, fmt.Errorf("%w: read notification attempts: %v", api.ErrStoreUnavailable, attemptsErr)
	}
	attempts := previous + 1
	nextAttemptAt, ok := NextNotifyAttempt(attempts, at)
	if !ok {
		nextAttemptAt = time.Time{}
	}
	stored := notification
	stored.Provider = provider
	stored.EventID = eventID
	id, idErr := m.newID()
	if idErr != nil {
		return api.PaymentOrder{}, idErr
	}
	if recordErr := m.payments.RecordNotificationFailure(ctx, id, stored, attempts, nextAttemptAt, notifyErrorText(err), at); recordErr != nil {
		return api.PaymentOrder{}, fmt.Errorf("%w: record failed notification: %v", api.ErrStoreUnavailable, recordErr)
	}
	return api.PaymentOrder{}, err
}

// Reconcile runs the T+1 comparison of one day.
func (m *Module) Reconcile(ctx context.Context, day string) (api.ReconcileReport, error) {
	return m.facade.Reconcile(ctx, day)
}

// ExportCSV renders the reconciliation rows of one day. Every field is
// sanitized so a spreadsheet cannot evaluate it as a formula.
func (m *Module) ExportCSV(ctx context.Context, day string) ([]byte, error) {
	report, err := m.facade.Reconcile(ctx, day)
	if err != nil {
		return nil, err
	}
	var builder strings.Builder
	writer := csv.NewWriter(&builder)
	rows := make([][]string, 0, len(report.Items)+1)
	rows = append(rows, []string{"day", "kind", "payment_order_id", "detail"})
	for _, item := range report.Items {
		parts := strings.SplitN(item, "|", 3)
		row := []string{report.Day, "", "", ""}
		for i := 0; i < len(parts) && i < 3; i++ {
			row[i+1] = parts[i]
		}
		rows = append(rows, row)
	}
	for _, row := range rows {
		for i := range row {
			row[i] = csvField(row[i])
		}
		if err := writer.Write(row); err != nil {
			return nil, fmt.Errorf("%w: csv row: %v", api.ErrStoreUnavailable, err)
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return nil, fmt.Errorf("%w: csv flush: %v", api.ErrStoreUnavailable, err)
	}
	return []byte(builder.String()), nil
}

// RetryPaymentNotifications replays the failed provider callbacks that are due
// at now, at most limit rows (a non-positive limit means the default batch).
// Each row goes directly to the facade's HandleNotify, not through
// Module.HandleNotify, so a failed retry updates the inbox exactly once. A
// success marks the row processed; a retryable failure advances the attempt
// count and next attempt time; a definitive refusal or the twentieth failed
// attempt retires the row as exhausted. A per-notification failure is recorded
// on its row and does not fail the sweep. The first return value is the number
// of rows processed to paid/closed; only a store failure aborts the sweep and
// is returned as an error.
func (m *Module) RetryPaymentNotifications(ctx context.Context, now time.Time, limit int) (int, error) {
	if limit <= 0 {
		limit = notifyRetryBatch
	}
	due, err := m.payments.DueNotifications(ctx, now, limit)
	if err != nil {
		return 0, fmt.Errorf("%w: due notifications: %v", api.ErrStoreUnavailable, err)
	}
	processed := 0
	for _, notification := range due {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return processed, ctxErr
		}
		_, handleErr := m.facade.HandleNotify(ctx, notification)
		if handleErr == nil {
			if markErr := m.payments.MarkNotificationProcessed(ctx, notification.Provider, notification.EventID); markErr != nil {
				return processed, fmt.Errorf("%w: mark notification processed: %v", api.ErrStoreUnavailable, markErr)
			}
			processed++
			continue
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return processed, ctxErr
		}
		attempts := notification.Attempts + 1
		nextAttemptAt, ok := NextNotifyAttempt(attempts, now)
		if !ok || !notifyRetryableError(handleErr) {
			nextAttemptAt = time.Time{}
		}
		id, idErr := m.newID()
		if idErr != nil {
			return processed, idErr
		}
		if recordErr := m.payments.RecordNotificationFailure(ctx, id, notification, attempts, nextAttemptAt, notifyErrorText(handleErr), now); recordErr != nil {
			return processed, fmt.Errorf("%w: record failed notification: %v", api.ErrStoreUnavailable, recordErr)
		}
	}
	return processed, nil
}

// CloseExpiredOrders closes unpaid top-up checkouts older than the payment
// window and returns their reserved stock. The store's Expired query selects
// oldest-first and the conditional Advance moves only a still-pending row, so a
// concurrent close or a late paid callback can never be overwritten.
func (m *Module) CloseExpiredOrders(ctx context.Context, now time.Time, limit int) (int, error) {
	rows, err := m.payments.Expired(ctx, now.Add(-internal.PendingPaymentTTL), limit)
	if err != nil {
		return 0, fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
	}
	closed := 0
	for _, row := range rows {
		updated := row
		updated.Status = internal.StatusClosed
		updated.StockReserved = false
		updated.UpdatedAt = now
		if _, err := m.payments.Advance(ctx, updated, internal.StatusPending); err != nil {
			if errors.Is(err, api.ErrIllegalTransition) {
				continue
			}
			return closed, fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
		}
		closed++
	}
	return closed, nil
}

// notifyRetryBatch is the default number of due notifications one retry sweep
// handles when the caller does not set a positive limit.
const notifyRetryBatch = 32

// notifyErrorLimit bounds the text kept in payment_notifications.last_error.
const notifyErrorLimit = 1024

// notificationInboxKey resolves the durable inbox key of a callback: the
// provider (configured provider when the callback does not name one) and the
// event id, or the provider order id when the callback carries no event id.
func (m *Module) notificationInboxKey(notification api.Notification) (provider, eventID string) {
	provider = strings.TrimSpace(notification.Provider)
	if provider == "" {
		provider = strings.TrimSpace(m.provider)
	}
	eventID = strings.TrimSpace(notification.EventID)
	if eventID == "" {
		eventID = strings.TrimSpace(notification.ProviderOrderID)
	}
	return provider, eventID
}

// notifyRetryableError classifies a callback failure: only the definitive
// refusals are final. A store outage and any unclassified upstream error stay
// retryable, so an ambiguous payment callback is never dropped.
func notifyRetryableError(err error) bool {
	for _, final := range []error{
		api.ErrInvalidRequest, api.ErrSignatureInvalid, api.ErrNotFound,
		api.ErrIllegalTransition, api.ErrLimitExceeded,
	} {
		if errors.Is(err, final) {
			return false
		}
	}
	return true
}

// notifyErrorText renders the last error for the inbox row, capped at 1024
// runes so one failure cannot bloat the row.
func notifyErrorText(err error) string {
	if err == nil {
		return ""
	}
	text := err.Error()
	if runes := []rune(text); len(runes) > notifyErrorLimit {
		text = string(runes[:notifyErrorLimit])
	}
	return text
}

// csvField neutralizes leading characters a spreadsheet would treat as a
// formula (=, +, -, @, tab, carriage return). Leading whitespace, BOM and
// control characters are stripped before the decision, and a field carrying a
// tab/CR/LF anywhere is quoted as well, so " =HYPERLINK(...)" or a
// BOM-prefixed payload cannot bypass the defense.
func csvField(value string) string {
	if value == "" {
		return value
	}
	candidate := strings.TrimLeftFunc(value, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r) || r == '\ufeff'
	})
	if candidate == "" {
		return value
	}
	switch candidate[0] {
	case '=', '+', '-', '@':
		return "'" + value
	}
	if strings.ContainsAny(value, "\t\r\n") {
		return "'" + value
	}
	return value
}
