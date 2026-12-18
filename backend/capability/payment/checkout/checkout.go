// Package checkout owns the top-up checkout, the provider callback accounting
// and the T+1 reconciliation: the order lifecycle, the once-only ledger credit
// and the durable notification inbox. It declares its own narrow ports; the
// module root wires the api.Deps ports onto these local interfaces.
package checkout

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"bashart/backend/capability/payment/api"
	"bashart/backend/capability/payment/checkout/internal"
)

// payments is the payment_orders and notification-inbox persistence seam the
// checkout facade owns. Methods mirror the api.Payments port without naming it.
type payments interface {
	Create(ctx context.Context, order api.PaymentOrder) (api.PaymentOrder, bool, error)
	Find(ctx context.Context, provider, providerOrderID string) (api.PaymentOrder, error)
	Advance(ctx context.Context, order api.PaymentOrder, expectedStatus string) (api.PaymentOrder, error)
	PaidOn(ctx context.Context, day string) ([]api.PaymentOrder, error)
	Expired(ctx context.Context, before time.Time, limit int) ([]api.PaymentOrder, error)
	NotificationAttempts(ctx context.Context, provider, eventID string) (int, error)
	RecordNotificationFailure(ctx context.Context, id string, notification api.Notification, attempts int, nextAttemptAt time.Time, lastError string, at time.Time) error
	DueNotifications(ctx context.Context, now time.Time, limit int) ([]api.Notification, error)
	MarkNotificationProcessed(ctx context.Context, provider, eventID string) error
}

// shop reads the top-up product catalogue.
type shop interface {
	Product(ctx context.Context, productID string) (api.Product, error)
}

// gateway is the payment provider ABI seam (signature verification, checkout
// creation, settlement pulls). The concrete adapter owns transport and retry;
// this capability owns the accounting.
type gateway interface {
	Open(ctx context.Context, order api.PaymentOrder) (providerOrderID, payURL string, err error)
	Parse(ctx context.Context, notification api.Notification) (api.Notification, error)
	Settlements(ctx context.Context, day string) ([]api.PaymentOrder, error)
}

// patrol answers the per-user in-flight count and records the reconciliation.
type patrol interface {
	ActivePayments(ctx context.Context, userID string) (int64, error)
	RecordReconciliation(ctx context.Context, report api.ReconcileReport) error
}

// creditor is the idempotent ledger landing point owned by billing.
type creditor interface {
	CreditTopup(ctx context.Context, credit api.TopupCredit) (api.CreditResult, error)
}

// commissions records the referral commission after a paid credits order.
type commissions interface {
	RecordCommission(ctx context.Context, request api.CommissionRequest) error
}

// Deps is the checkout facade's dependency statement: six narrow ports plus
// the injected pure functions and provider name. There is no option bag and no
// post-construction injection.
type Deps struct {
	Payments    payments
	Shop        shop
	Gateway     gateway
	Patrol      patrol
	Creditor    creditor
	Commissions commissions

	// Now is injected so every timestamp is deterministic in tests.
	Now func() time.Time
	// NewID mints order, entry and notification identities (UUIDv7 in prod).
	NewID func() (string, error)
	// Provider is the active payment provider name. It is configuration, read
	// once by assembly/ and injected — never a process environment lookup.
	Provider string
}

// T is the checkout facade. It holds no state beyond the immutable Deps.
type T struct {
	payments    payments
	shop        shop
	gateway     gateway
	patrol      patrol
	creditor    creditor
	commissions commissions
	provider    string
	now         func() time.Time
	newID       func() (string, error)
}

// New validates the ports and freezes them.
func New(deps Deps) (*T, error) {
	if deps.Payments == nil || deps.Shop == nil || deps.Gateway == nil || deps.Patrol == nil || deps.Creditor == nil || deps.Commissions == nil {
		return nil, internal.Invalid("payment: Deps.Payments, Shop, Gateway, Patrol, Creditor and Commissions are required")
	}
	if deps.Now == nil || deps.NewID == nil {
		return nil, internal.Invalid("payment: Deps.Now and Deps.NewID are required")
	}
	if deps.Provider == "" {
		return nil, internal.Invalid("payment: Deps.Provider is required")
	}
	return &T{
		payments:    deps.Payments,
		shop:        deps.Shop,
		gateway:     deps.Gateway,
		patrol:      deps.Patrol,
		creditor:    deps.Creditor,
		commissions: deps.Commissions,
		provider:    deps.Provider,
		now:         deps.Now,
		newID:       deps.NewID,
	}, nil
}

// CreateOrder starts one checkout and reserves one stock unit.
func (t *T) CreateOrder(ctx context.Context, userID, productID, idempotencyKey string) (api.PaymentOrder, error) {
	if err := internal.ValidateCreate(userID, productID, idempotencyKey); err != nil {
		return api.PaymentOrder{}, err
	}
	product, err := t.shop.Product(ctx, productID)
	if err != nil {
		return api.PaymentOrder{}, internal.StoreError(err)
	}
	if product.ID == "" {
		return api.PaymentOrder{}, internal.NotFound("payment: product %s does not exist", productID)
	}
	if !product.Active {
		return api.PaymentOrder{}, internal.NotFound("payment: product %s is not on sale", productID)
	}
	// The storage entitlement write belongs to capability/assets and needs a
	// cross-capability grant port (additive, expiring grants). Until that port
	// exists a storage product is refused before any order or stock is written
	// rather than charging the user for an entitlement nobody grants.
	switch product.Kind {
	case "", internal.ProductKindCredits:
	case internal.ProductKindStorage:
		return api.PaymentOrder{}, internal.Invalid("payment: storage product %s is not on sale until the assets storage-grant port is wired", productID)
	default:
		return api.PaymentOrder{}, internal.Invalid("payment: product %s has unknown kind %q", productID, product.Kind)
	}
	active, err := t.patrol.ActivePayments(ctx, userID)
	if err != nil {
		return api.PaymentOrder{}, internal.StoreError(err)
	}
	if active >= api.MaxActiveOrdersPerUser {
		return api.PaymentOrder{}, internal.LimitExceeded("payment: %s already has %d orders in flight (max %d)",
			userID, active, api.MaxActiveOrdersPerUser)
	}
	id, err := t.newID()
	if err != nil {
		return api.PaymentOrder{}, err
	}
	now := t.now().UTC()
	draft := api.PaymentOrder{
		ID:             id,
		UserID:         userID,
		ProductID:      productID,
		Provider:       t.provider,
		AmountCents:    product.PriceCents,
		Currency:       product.Currency,
		Status:         internal.StatusPending,
		IdempotencyKey: idempotencyKey,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	draft.CreditedMicrocredits = product.Microcredits
	stored, created, err := t.payments.Create(ctx, draft)
	if err != nil {
		return api.PaymentOrder{}, internal.StoreError(err)
	}
	if !created {
		return stored, nil
	}
	providerOrderID, payURL, err := t.gateway.Open(ctx, stored)
	if err != nil {
		return api.PaymentOrder{}, err
	}
	stored.ProviderOrderID = providerOrderID
	stored.PayURL = payURL
	stored.UpdatedAt = t.now().UTC()
	updated, err := t.payments.Advance(ctx, stored, internal.StatusPending)
	if err != nil {
		return api.PaymentOrder{}, internal.StoreError(err)
	}
	return updated, nil
}

// HandleNotify credits a paid top-up exactly once and closes an unpaid one. A
// retryable failure is also recorded in the durable notification inbox (or the
// existing row for the same event is updated), so the maintenance retry can
// replay the callback without the provider sending it again. A success writes
// no inbox row; a definitive refusal (bad signature, malformed request, unknown
// order, illegal transition, refund/limit cap) is never retried. The original
// error is returned; only an inbox write failure replaces it with a classified
// store error.
func (t *T) HandleNotify(ctx context.Context, notification api.Notification) (api.PaymentOrder, error) {
	order, err := t.handleNotify(ctx, notification)
	if err == nil {
		return order, nil
	}
	if !notifyRetryableError(err) {
		return api.PaymentOrder{}, err
	}
	provider, eventID := t.notificationInboxKey(notification)
	if provider == "" || eventID == "" {
		// No durable key to store the callback under; the provider can still
		// redeliver it. Return the original failure rather than inventing one.
		return api.PaymentOrder{}, err
	}
	at := t.now()
	previous, attemptsErr := t.payments.NotificationAttempts(ctx, provider, eventID)
	if attemptsErr != nil {
		return api.PaymentOrder{}, fmt.Errorf("%w: read notification attempts: %v", api.ErrStoreUnavailable, attemptsErr)
	}
	attempts := previous + 1
	nextAttemptAt, ok := internal.NextNotifyAttempt(attempts, at)
	if !ok {
		nextAttemptAt = time.Time{}
	}
	stored := notification
	stored.Provider = provider
	stored.EventID = eventID
	id, idErr := t.newID()
	if idErr != nil {
		return api.PaymentOrder{}, idErr
	}
	if recordErr := t.payments.RecordNotificationFailure(ctx, id, stored, attempts, nextAttemptAt, notifyErrorText(err), at); recordErr != nil {
		return api.PaymentOrder{}, fmt.Errorf("%w: record failed notification: %v", api.ErrStoreUnavailable, recordErr)
	}
	return api.PaymentOrder{}, err
}

// handleNotify is the accounting half of the callback: evidence gate, once-only
// ledger credit, referral commission and order close. The retry sweep calls this
// directly so a failed retry updates the inbox exactly once.
func (t *T) handleNotify(ctx context.Context, notification api.Notification) (api.PaymentOrder, error) {
	if err := internal.ValidateNotification(notification, api.MaxNotifyBodyBytes); err != nil {
		return api.PaymentOrder{}, err
	}
	parsed, err := t.gateway.Parse(ctx, notification)
	if err != nil {
		return api.PaymentOrder{}, err
	}
	if err := internal.ValidateParsed(parsed); err != nil {
		return api.PaymentOrder{}, err
	}
	order, err := t.payments.Find(ctx, parsed.Provider, parsed.ProviderOrderID)
	if err != nil {
		return api.PaymentOrder{}, internal.StoreError(err)
	}
	if order.ID == "" {
		return api.PaymentOrder{}, internal.NotFound("payment: provider order %s is unknown", parsed.ProviderOrderID)
	}
	switch parsed.Status {
	case internal.StatusPaid:
		return t.credit(ctx, order, parsed)
	case internal.StatusClosed, internal.StatusFailed:
		return t.close(ctx, order)
	default:
		return order, nil
	}
}

// Reconcile compares one day of provider settlements with the stored orders.
func (t *T) Reconcile(ctx context.Context, day string) (api.ReconcileReport, error) {
	day = strings.TrimSpace(day)
	if err := internal.ValidateDay(day); err != nil {
		return api.ReconcileReport{}, err
	}
	settlements, err := t.gateway.Settlements(ctx, day)
	if err != nil {
		return api.ReconcileReport{}, err
	}
	if len(settlements) > api.MaxExportRows {
		return api.ReconcileReport{}, internal.LimitExceeded("payment: %d provider settlements exceed the %d-row cap; narrow the day window", len(settlements), api.MaxExportRows)
	}
	runID, err := t.newID()
	if err != nil {
		return api.ReconcileReport{}, err
	}
	report := api.ReconcileReport{
		Day:   day,
		RunID: runID,
		Items: make([]string, 0, len(settlements)),
	}
	seenProviderOrders := make(map[string]bool, len(settlements))
	for _, settlement := range settlements {
		order, findErr := t.payments.Find(ctx, t.provider, settlement.ProviderOrderID)
		if findErr != nil && !errors.Is(findErr, api.ErrNotFound) {
			// A store failure must abort the run: continuing would mark the
			// provider row missing_order and also let the local-to-provider
			// pass flag the same order missing_local.
			return api.ReconcileReport{}, internal.StoreError(findErr)
		}
		seenProviderOrders[strings.TrimSpace(settlement.ProviderOrderID)] = true
		item, mismatch := internal.Classify(order, settlement)
		report.Items = append(report.Items, item)
		if mismatch {
			report.Mismatched++
		}
	}
	// The local-to-provider direction: a locally paid order of the day that the
	// provider settlements never mention is a mismatch of its own.
	paidLocals, err := t.payments.PaidOn(ctx, day)
	if err != nil {
		return api.ReconcileReport{}, internal.StoreError(err)
	}
	for _, local := range paidLocals {
		if seenProviderOrders[strings.TrimSpace(local.ProviderOrderID)] {
			continue
		}
		report.Items = append(report.Items, internal.Item(internal.KindMissingLocal, local.ID,
			"local paid order is absent from the provider settlements"))
		report.Mismatched++
	}
	report.Checked = int64(len(report.Items))
	if err := t.patrol.RecordReconciliation(ctx, report); err != nil {
		return api.ReconcileReport{}, internal.StoreError(err)
	}
	return report, nil
}

// RetryPaymentNotifications replays the failed provider callbacks that are due
// at now, at most limit rows (a non-positive limit means the default batch).
// Each row goes directly to the accounting HandleNotify, so a failed retry
// updates the inbox exactly once. A success marks the row processed; a retryable
// failure advances the attempt count and next attempt time; a definitive refusal
// or the exhausted attempt count retires the row. A per-notification failure is
// recorded on its row and does not fail the sweep. The first return value is the
// number of rows processed to paid/closed; only a store failure aborts the
// sweep and is returned as an error.
func (t *T) RetryPaymentNotifications(ctx context.Context, now time.Time, limit int) (int, error) {
	if limit <= 0 {
		limit = notifyRetryBatch
	}
	due, err := t.payments.DueNotifications(ctx, now, limit)
	if err != nil {
		return 0, fmt.Errorf("%w: due notifications: %v", api.ErrStoreUnavailable, err)
	}
	processed := 0
	for _, notification := range due {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return processed, ctxErr
		}
		_, handleErr := t.handleNotify(ctx, notification)
		if handleErr == nil {
			if markErr := t.payments.MarkNotificationProcessed(ctx, notification.Provider, notification.EventID); markErr != nil {
				return processed, fmt.Errorf("%w: mark notification processed: %v", api.ErrStoreUnavailable, markErr)
			}
			processed++
			continue
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return processed, ctxErr
		}
		attempts := notification.Attempts + 1
		nextAttemptAt, ok := internal.NextNotifyAttempt(attempts, now)
		if !ok || !notifyRetryableError(handleErr) {
			nextAttemptAt = time.Time{}
		}
		id, idErr := t.newID()
		if idErr != nil {
			return processed, idErr
		}
		if recordErr := t.payments.RecordNotificationFailure(ctx, id, notification, attempts, nextAttemptAt, notifyErrorText(handleErr), now); recordErr != nil {
			return processed, fmt.Errorf("%w: record failed notification: %v", api.ErrStoreUnavailable, recordErr)
		}
	}
	return processed, nil
}

// CloseExpiredOrders closes unpaid top-up checkouts older than the payment
// window and returns their reserved stock. The store's Expired query selects
// oldest-first and the conditional Advance moves only a still-pending row, so a
// concurrent close or a late paid callback can never be overwritten.
func (t *T) CloseExpiredOrders(ctx context.Context, now time.Time, limit int) (int, error) {
	rows, err := t.payments.Expired(ctx, now.Add(-internal.PendingPaymentTTL), limit)
	if err != nil {
		return 0, fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
	}
	closed := 0
	for _, row := range rows {
		updated := row
		updated.Status = internal.StatusClosed
		updated.StockReserved = false
		updated.UpdatedAt = now
		if _, err := t.payments.Advance(ctx, updated, internal.StatusPending); err != nil {
			if errors.Is(err, api.ErrIllegalTransition) {
				continue
			}
			return closed, fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
		}
		closed++
	}
	return closed, nil
}

// credit credits the top-up through the billing ledger exactly once and marks
// the order paid. The paid callback must prove the amount, currency and trade
// number. The ledger landing and the order advance are separate steps: the
// reference key payment:<orderID> makes the credit idempotent, so a retried
// callback repairs a transient failure without double-crediting. After a
// successful credit the referral commission is attempted through the
// commission seam; the commission is idempotent per order, so a retried
// callback repairs a transient commission failure as well.
func (t *T) credit(ctx context.Context, order api.PaymentOrder, parsed api.Notification) (api.PaymentOrder, error) {
	if err := internal.ValidatePaidEvidence(order, parsed); err != nil {
		return api.PaymentOrder{}, err
	}
	tradeNo := strings.TrimSpace(parsed.TradeNo)
	if order.Status == internal.StatusPaid {
		if order.TradeNo != "" && order.TradeNo != tradeNo {
			return api.PaymentOrder{}, internal.Invalid("payment: order %s is already paid under trade_no %q, refusing trade_no %q", order.ID, order.TradeNo, tradeNo)
		}
		if err := t.commission(ctx, order); err != nil {
			return api.PaymentOrder{}, err
		}
		return order, nil
	}
	if order.Status != internal.StatusPending {
		return api.PaymentOrder{}, internal.Invalid("payment: order %s is %s and cannot be credited from a paid callback", order.ID, order.Status)
	}
	now := t.now().UTC()
	credit := api.TopupCredit{
		UserID:             order.UserID,
		OrderID:            order.ID,
		ReferenceKey:       internal.ReferencePayment + order.ID,
		AmountMicrocredits: order.CreditedMicrocredits,
		Memo:               "payment " + order.Provider + " " + order.ProviderOrderID,
	}
	if _, err := t.creditor.CreditTopup(ctx, credit); err != nil {
		if errors.Is(err, api.ErrInvalidRequest) {
			return api.PaymentOrder{}, err
		}
		return api.PaymentOrder{}, internal.StoreError(err)
	}
	updated := order
	updated.Status = internal.StatusPaid
	updated.TradeNo = tradeNo
	updated.PaidCents = parsed.PaidCents
	updated.UpdatedAt = now
	stored, err := t.payments.Advance(ctx, updated, internal.StatusPending)
	if err != nil {
		// A concurrent delivery may have won the transition. If the winner paid
		// this order with the same trade number, this is the idempotent replay;
		// otherwise the caller gets the classified refusal.
		if errors.Is(err, api.ErrIllegalTransition) {
			current, findErr := t.payments.Find(ctx, updated.Provider, updated.ProviderOrderID)
			if findErr == nil && current.ID != "" && current.Status == internal.StatusPaid && current.TradeNo == tradeNo {
				if commissionErr := t.commission(ctx, current); commissionErr != nil {
					return api.PaymentOrder{}, commissionErr
				}
				return current, nil
			}
			return api.PaymentOrder{}, internal.Invalid("payment: order %s is no longer pending; the paid callback was refused", order.ID)
		}
		return api.PaymentOrder{}, internal.StoreError(err)
	}
	if err := t.commission(ctx, stored); err != nil {
		return api.PaymentOrder{}, err
	}
	return stored, nil
}

// commission hands one paid credits order to the commission seam. It runs after
// the paid state and the top-up credit are committed, so a commission failure
// never un-credits the top-up; the callback retry re-runs this idempotent step.
func (t *T) commission(ctx context.Context, order api.PaymentOrder) error {
	req := api.CommissionRequest{
		ReferredUserID:  order.UserID,
		OrderID:         order.ID,
		BaseMicrocredits: order.CreditedMicrocredits,
		ReferenceKey:    internal.ReferencePayment + order.ID,
	}
	if err := t.commissions.RecordCommission(ctx, req); err != nil {
		if errors.Is(err, api.ErrStoreUnavailable) || errors.Is(err, api.ErrInvalidRequest) || errors.Is(err, api.ErrNotFound) {
			return err
		}
		return internal.StoreError(err)
	}
	return nil
}

// close closes an unpaid order and returns its stock unit.
func (t *T) close(ctx context.Context, order api.PaymentOrder) (api.PaymentOrder, error) {
	if order.Status != internal.StatusPending {
		return order, nil
	}
	updated := order
	updated.Status = internal.StatusClosed
	updated.StockReserved = false
	updated.UpdatedAt = t.now().UTC()
	stored, err := t.payments.Advance(ctx, updated, internal.StatusPending)
	if err != nil {
		return api.PaymentOrder{}, internal.StoreError(err)
	}
	return stored, nil
}

// RenderCSV renders the reconciliation rows of one report as CSV: every field
// is sanitized so a spreadsheet cannot evaluate it as a formula.
func (t *T) RenderCSV(report api.ReconcileReport) []byte {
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
		_ = writer.Write(row)
	}
	writer.Flush()
	return []byte(builder.String())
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

// notifyRetryBatch is the default number of due notifications one retry sweep
// handles when the caller does not set a positive limit.
const notifyRetryBatch = 32

// notifyErrorLimit bounds the text kept in payment_notifications.last_error.
const notifyErrorLimit = 1024

// notificationInboxKey resolves the durable inbox key of a callback: the
// provider (configured provider when the callback does not name one) and the
// event id, or the provider order id when the callback carries no event id.
func (t *T) notificationInboxKey(notification api.Notification) (provider, eventID string) {
	provider = strings.TrimSpace(notification.Provider)
	if provider == "" {
		provider = strings.TrimSpace(t.provider)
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
