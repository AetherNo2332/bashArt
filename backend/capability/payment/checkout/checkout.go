// axis: payment.checkout | root: T

// Package checkout runs the top-up checkout, the provider callback accounting
// and the T+1 reconciliation: the order lifecycle, the once-only ledger credit
// and the durable notification inbox. It declares its own narrow ports; the
// module root wires the api.Deps ports onto these local interfaces.
package checkout

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	affiliateapi "bashart/backend/capability/affiliate/api"
	billingapi "bashart/backend/capability/billing/api"
	"bashart/backend/capability/payment/api"
	"bashart/backend/capability/payment/checkout/internal"
	storagequotaapi "bashart/backend/capability/storagequota/api"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/tx"
)

// payments is the payment_orders and notification-inbox persistence seam the
// checkout facade owns. Methods mirror the api.Payments port without naming it.
type payments interface {
	Create(ctx context.Context, order api.PaymentOrder) (api.PaymentOrder, bool, error)
	Find(ctx context.Context, provider, providerOrderID string) (api.PaymentOrder, error)
	FindByID(ctx context.Context, orderID string) (api.PaymentOrder, error)
	Advance(ctx context.Context, order api.PaymentOrder, expectedStatus string) (api.PaymentOrder, error)
	AdvanceThen(ctx context.Context, order api.PaymentOrder, expectedStatus string, then func(tx.Tx) error) (api.PaymentOrder, error)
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
// creation, settlement pulls, single-order query). The concrete adapter owns
// transport and retry; this capability owns the accounting.
type gateway interface {
	Open(ctx context.Context, order api.PaymentOrder) (providerOrderID, payURL string, err error)
	Parse(ctx context.Context, notification api.Notification) (api.Notification, error)
	Settlements(ctx context.Context, day string) ([]api.PaymentOrder, error)
	Query(ctx context.Context, order api.PaymentOrder) (api.PaymentOrder, error)
	Close(ctx context.Context, order api.PaymentOrder) error
}

// patrol answers the per-user in-flight count and owns the reconciliation run
// claim/lease/finish/fail state machine.
type patrol interface {
	ActivePayments(ctx context.Context, userID string) (int64, error)
	ClaimReconciliation(ctx context.Context, day, provider, runID string) (api.ReconciliationClaim, error)
	FinishReconciliation(ctx context.Context, claim api.ReconciliationClaim, report api.ReconcileReport, then func(tx.Tx) error) error
	FailReconciliation(ctx context.Context, claim api.ReconciliationClaim, failureCode, failureSummary string) error
}

// creditor is the idempotent ledger landing point owned by billing.
type creditor interface {
	CreditTopup(ctx context.Context, credit billingapi.TopupEntry) (billingapi.TopupResult, error)
}

// commissions records the affiliate commission after a paid credits order.
type commissions interface {
	RecordCommission(ctx context.Context, request affiliateapi.CommissionForOrderRequest) error
}

// storageGrant is the idempotent storage-capacity ledger seam owned by
// capability/storagequota. A nil seam means storage products stay refused at
// checkout.
type storageGrant interface {
	IssueStorageGrant(ctx context.Context, grant storagequotaapi.IssueGrantRequest) (api.StorageGrantResult, error)
}

// Deps is the checkout facade's dependency statement: six narrow ports plus
// the governance audit sink and the injected pure functions and provider name.
// There is no option bag and no post-construction injection.
type Deps struct {
	Payments    payments
	Shop        shop
	Gateway     gateway
	Patrol      patrol
	Creditor    creditor
	Commissions commissions
	// StorageGrant is the storage-capacity ledger seam; optional, see api.Deps.
	StorageGrant storageGrant
	// Audit receives the governance entry of an administrator write inside the
	// write's own transaction. Required: an administrator write must never run
	// unaudited, so New refuses a nil sink instead of skipping the append.
	Audit auditmodel.Sink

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
	payments     payments
	shop         shop
	gateway      gateway
	patrol       patrol
	creditor     creditor
	commissions  commissions
	storageGrant storageGrant
	audit        auditmodel.Sink
	provider     string
	now          func() time.Time
	newID        func() (string, error)
}

// New validates the ports and freezes them.
func New(deps Deps) (*T, error) {
	if deps.Payments == nil || deps.Shop == nil || deps.Gateway == nil || deps.Patrol == nil || deps.Creditor == nil || deps.Commissions == nil {
		return nil, internal.Invalid("payment: Deps.Payments, Shop, Gateway, Patrol, Creditor and Commissions are required")
	}
	if deps.Audit == nil {
		return nil, internal.Invalid("payment: Deps.Audit is required (an administrator write is always audited)")
	}
	if deps.Now == nil || deps.NewID == nil {
		return nil, internal.Invalid("payment: Deps.Now and Deps.NewID are required")
	}
	if deps.Provider == "" {
		return nil, internal.Invalid("payment: Deps.Provider is required")
	}
	return &T{
		payments:     deps.Payments,
		shop:         deps.Shop,
		gateway:      deps.Gateway,
		patrol:       deps.Patrol,
		creditor:     deps.Creditor,
		commissions:  deps.Commissions,
		storageGrant: deps.StorageGrant,
		audit:        deps.Audit,
		provider:     deps.Provider,
		now:          deps.Now,
		newID:        deps.NewID,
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
	// A storage product grants capacity through the storagequota ledger seam,
	// which assembly injects. With no seam the storage product is refused before
	// any order or stock is written rather than charging the user for an
	// entitlement nobody grants.
	switch product.Kind {
	case "", internal.ProductKindCredits:
	case internal.ProductKindStorage:
		if t.storageGrant == nil {
			return api.PaymentOrder{}, internal.Invalid("payment: storage product %s is not on sale until the storagequota grant port is wired", productID)
		}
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
		ProductName:    product.Name,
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
// ledger credit, affiliate commission and order close. The retry sweep calls this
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
		return t.credit(ctx, order, parsed, nil)
	case internal.StatusClosed, internal.StatusFailed:
		return t.close(ctx, order, nil)
	default:
		return order, nil
	}
}

// Reconcile compares one day of provider settlements with the stored orders.
// It takes the day's claim, compares, and closes the claim through the shared
// finish/fail state machine; a concurrent live run refuses up front instead of
// computing a competing batch.
func (t *T) Reconcile(ctx context.Context, day string) (api.ReconcileReport, error) {
	claim, err := t.claimReconciliation(ctx, day, "")
	if err != nil {
		return api.ReconcileReport{}, err
	}
	report, err := t.compare(ctx, claim.Day, claim.Provider, claim.RunID)
	if err != nil {
		t.failReconciliation(ctx, claim, err)
		return api.ReconcileReport{}, err
	}
	if err := t.patrol.FinishReconciliation(ctx, claim, report, nil); err != nil {
		return api.ReconcileReport{}, internal.StoreError(err)
	}
	return report, nil
}

// claimReconciliation validates the day, resolves the provider, mints the run
// identity and atomically takes the day's single run slot. The returned claim
// is what the finish/fail terminal writes must present.
func (t *T) claimReconciliation(ctx context.Context, day, provider string) (api.ReconciliationClaim, error) {
	day = strings.TrimSpace(day)
	if err := internal.ValidateDay(day); err != nil {
		return api.ReconciliationClaim{}, err
	}
	provider = strings.TrimSpace(provider)
	if provider == "" {
		provider = t.provider
	}
	runID, err := t.newID()
	if err != nil {
		return api.ReconciliationClaim{}, err
	}
	return t.patrol.ClaimReconciliation(ctx, day, provider, runID)
}

// failReconciliation best-effort records the held claim as failed. If the
// failure-state write itself fails, the original classified cause stays the
// reported error: the lease lapses on its own and a later claim may retake the
// day, and the caller must not be shown a second masking error.
func (t *T) failReconciliation(ctx context.Context, claim api.ReconciliationClaim, cause error) {
	code, summary := internal.ReconciliationFailureClass(cause)
	_ = t.patrol.FailReconciliation(ctx, claim, code, summary)
}

// compare is the classification half of a reconciliation: pull the provider
// settlements, classify them against the local orders and attach the claim's
// run identity. It writes nothing, so the scheduled Reconcile and the audited
// administrator run share exactly one set of rules. provider selects which
// channel's settlements are pulled; the stored report carries it on the run
// header.
func (t *T) compare(ctx context.Context, day, provider, runID string) (api.ReconcileReport, error) {
	day = strings.TrimSpace(day)
	provider = strings.TrimSpace(provider)
	if provider == "" {
		provider = t.provider
	}
	settlements, err := t.gateway.Settlements(ctx, day)
	if err != nil {
		return api.ReconcileReport{}, err
	}
	if len(settlements) > api.MaxExportRows {
		return api.ReconcileReport{}, internal.LimitExceeded("payment: %d provider settlements exceed the %d-row cap; narrow the day window", len(settlements), api.MaxExportRows)
	}
	report := api.ReconcileReport{
		Day:      day,
		Provider: provider,
		RunID:    runID,
		Items:    make([]string, 0, len(settlements)),
	}
	seenProviderOrders := make(map[string]bool, len(settlements))
	for _, settlement := range settlements {
		order, findErr := t.payments.Find(ctx, provider, settlement.ProviderOrderID)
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
		if local.Provider != "" && local.Provider != provider {
			continue
		}
		if seenProviderOrders[strings.TrimSpace(local.ProviderOrderID)] {
			continue
		}
		report.Items = append(report.Items, internal.Item(internal.KindMissingLocal, local.ID,
			"local paid order is absent from the provider settlements"))
		report.Mismatched++
	}
	report.Checked = int64(len(report.Items))
	return report, nil
}

// AdminRunReconciliation is the audited administrator reconciliation of one
// day. It takes the same claim as the scheduled run, reuses the comparison
// unchanged, and records the run header, its items and the governance entry in
// one transaction: an audit append failure rolls the whole run back. A rerun of
// the same day starts a new attempt on the day's single row (latest attempt per
// day), so there is no second batch and no second audit beyond the attempt that
// replaced the first.
func (t *T) AdminRunReconciliation(ctx context.Context, actorUserID, day, provider string) (api.ReconcileReport, error) {
	actor, err := internal.ValidateActor(actorUserID)
	if err != nil {
		return api.ReconcileReport{}, err
	}
	claim, err := t.claimReconciliation(ctx, day, provider)
	if err != nil {
		return api.ReconcileReport{}, err
	}
	report, err := t.compare(ctx, claim.Day, claim.Provider, claim.RunID)
	if err != nil {
		t.failReconciliation(ctx, claim, err)
		return api.ReconcileReport{}, err
	}
	entry, err := internal.AuditEntry(actor, internal.ActionAdminReconciliationRun,
		internal.TargetTypeReconciliationRun, report.RunID,
		fmt.Sprintf("admin reconciliation run of %s (%d checked, %d mismatched)", report.Day, report.Checked, report.Mismatched),
		map[string]string{
			"day":        report.Day,
			"checked":    strconv.FormatInt(report.Checked, 10),
			"mismatched": strconv.FormatInt(report.Mismatched, 10),
			"provider":   report.Provider,
		}, t.now(), t.newID)
	if err != nil {
		t.failReconciliation(ctx, claim, err)
		return api.ReconcileReport{}, err
	}
	if err := t.patrol.FinishReconciliation(ctx, claim, report, t.auditThen(ctx, entry)); err != nil {
		return api.ReconcileReport{}, internal.StoreError(err)
	}
	return report, nil
}

// AdminQueryOrder asks the provider for one order's current state and applies
// the callback rules to whatever it reports: paid evidence goes through the
// once-only credit, closed/failed evidence through the close rule, and an
// unchanged provider view changes nothing. A terminal order never reaches the
// provider. A provider that cannot be asked fails closed with
// ErrGatewayUnavailable and leaves the order exactly as it was.
func (t *T) AdminQueryOrder(ctx context.Context, actorUserID, orderID string) (api.PaymentOrder, error) {
	actor, order, err := t.adminOrder(ctx, actorUserID, orderID)
	if err != nil {
		return api.PaymentOrder{}, err
	}
	if order.Status != internal.StatusPending {
		return order, nil
	}
	settled, err := t.gateway.Query(ctx, order)
	if err != nil {
		return api.PaymentOrder{}, internal.GatewayUnavailable(err)
	}
	if err := internal.ValidateGatewayOrder(order, settled); err != nil {
		return api.PaymentOrder{}, err
	}
	switch settled.Status {
	case internal.StatusPaid:
		return t.credit(ctx, order, notificationFor(order, settled),
			t.orderAuditThen(ctx, actor, internal.ActionAdminOrderQuery, order, internal.StatusPaid, settled.TradeNo))
	case internal.StatusClosed, internal.StatusFailed:
		return t.close(ctx, order,
			t.orderAuditThen(ctx, actor, internal.ActionAdminOrderQuery, order, internal.StatusClosed, ""))
	default:
		// The provider still reports pending, or does not know this order: no
		// state change, so nothing is credited, closed or audited.
		return order, nil
	}
}

// AdminCloseOrder closes one unpaid order. It never closes an order whose
// channel state is unknown: the provider is asked first, paid evidence credits
// the order instead, and only an explicit "not paid / unknown to the provider"
// closes it locally and releases its stock. A terminal order is returned
// unchanged.
func (t *T) AdminCloseOrder(ctx context.Context, actorUserID, orderID string) (api.PaymentOrder, error) {
	actor, order, err := t.adminOrder(ctx, actorUserID, orderID)
	if err != nil {
		return api.PaymentOrder{}, err
	}
	if order.Status != internal.StatusPending {
		return order, nil
	}
	settled, err := t.gateway.Query(ctx, order)
	if err != nil {
		// Fail closed: an unreachable provider may have collected this order, so
		// a local close would drop a payment.
		return api.PaymentOrder{}, internal.GatewayUnavailable(err)
	}
	if err := internal.ValidateGatewayOrder(order, settled); err != nil {
		return api.PaymentOrder{}, err
	}
	switch settled.Status {
	case internal.StatusPaid:
		return t.credit(ctx, order, notificationFor(order, settled),
			t.orderAuditThen(ctx, actor, internal.ActionAdminOrderClose, order, internal.StatusPaid, settled.TradeNo))
	default:
		// Either the channel closed/failed the order or it explicitly does not
		// know it: both are "no payment was collected". Cancel the provider-side
		// checkout before the local close releases the reserved stock. A channel
		// that has no cancel endpoint (ErrUnsupportedOperation) is treated as
		// "cannot cancel upstream" and the local close proceeds; any other Close
		// failure fails closed so an order the channel may have collected stays
		// pending with its stock reserved.
		if err := t.closeUpstream(ctx, order); err != nil {
			return api.PaymentOrder{}, err
		}
		// A still-pending channel answer lands here too: the locally closed order
		// can no longer be credited by a later callback, which is exactly what
		// the operator asked for.
		return t.close(ctx, order,
			t.orderAuditThen(ctx, actor, internal.ActionAdminOrderClose, order, internal.StatusClosed, ""))
	}
}

// closeUpstream cancels the provider-side checkout before the local close. A
// channel that does not offer a cancel endpoint reports ErrUnsupportedOperation,
// which the local close proceeds past; a transport/upstream failure fails closed.
func (t *T) closeUpstream(ctx context.Context, order api.PaymentOrder) error {
	if err := t.gateway.Close(ctx, order); err != nil {
		if errors.Is(err, api.ErrUnsupportedOperation) {
			return nil
		}
		return internal.GatewayUnavailable(err)
	}
	return nil
}

// adminOrder resolves the actor and the target order of an administrator write.
// It is the shared first half of both order actions: a missing order is
// ErrNotFound, and neither the actor nor the identity ever comes from a request
// field.
func (t *T) adminOrder(ctx context.Context, actorUserID, orderID string) (string, api.PaymentOrder, error) {
	actor, err := internal.ValidateActor(actorUserID)
	if err != nil {
		return "", api.PaymentOrder{}, err
	}
	orderID = strings.TrimSpace(orderID)
	if orderID == "" {
		return "", api.PaymentOrder{}, internal.Invalid("payment: order id is required")
	}
	order, err := t.payments.FindByID(ctx, orderID)
	if err != nil {
		return "", api.PaymentOrder{}, internal.StoreError(err)
	}
	if order.ID == "" {
		return "", api.PaymentOrder{}, internal.NotFound("payment: order %s does not exist", orderID)
	}
	return actor, order, nil
}

// auditThen wraps one governance entry into the transaction callback the store
// runs last inside the write that actually happened.
func (t *T) auditThen(ctx context.Context, entry auditmodel.Entry) func(tx.Tx) error {
	return func(txn tx.Tx) error { return t.audit.AppendTx(ctx, txn, entry) }
}

// orderAuditThen builds the audit callback of one administrator order action.
// The entry names the state change it rides on, so a rolled-back write leaves
// no audit row and a no-op write builds no entry at all.
func (t *T) orderAuditThen(ctx context.Context, actor, action string, order api.PaymentOrder, toStatus, tradeNo string) func(tx.Tx) error {
	extra := map[string]string{}
	if tradeNo != "" {
		extra["trade_no"] = tradeNo
	}
	entry, err := internal.AuditEntry(actor, action, internal.TargetTypeOrder, order.ID,
		fmt.Sprintf("admin %s order %s: %s -> %s", auditVerb(action), order.ID, order.Status, toStatus),
		internal.StatusMetadata(order.Status, toStatus, order.Provider, extra), t.now(), t.newID)
	if err != nil {
		// A nil callback would silently skip the audit append, so an id failure
		// must abort the write instead: the caller sees the error and nothing
		// changes.
		return func(tx.Tx) error { return err }
	}
	return t.auditThen(ctx, entry)
}

// auditVerb renders the operator-facing verb of an order audit action.
func auditVerb(action string) string {
	if action == internal.ActionAdminOrderClose {
		return "close"
	}
	return "query"
}

// notificationFor projects a provider query answer onto the callback shape the
// credit and close rules already consume, so the administrator path reuses the
// one evidence gate instead of restating it.
func notificationFor(order, settled api.PaymentOrder) api.Notification {
	return api.Notification{
		Provider:        order.Provider,
		ProviderOrderID: order.ProviderOrderID,
		TradeNo:         settled.TradeNo,
		PaidCents:       settled.PaidCents,
		Currency:        settled.Currency,
		Status:          settled.Status,
	}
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
// successful credit the affiliate commission is attempted through the
// commission seam; the commission is idempotent per order, so a retried
// callback repairs a transient commission failure as well.
//
// then is the optional governance callback of an administrator write: it runs
// inside the advance transaction after the paid row, so the audit entry of an
// administrator credit commits or rolls back with the state change. A callback
// from a trusted in-process path is nil.
func (t *T) credit(ctx context.Context, order api.PaymentOrder, parsed api.Notification, then func(tx.Tx) error) (api.PaymentOrder, error) {
	if err := internal.ValidatePaidEvidence(order, parsed); err != nil {
		return api.PaymentOrder{}, err
	}
	tradeNo := strings.TrimSpace(parsed.TradeNo)
	if order.Status == internal.StatusPaid {
		if order.TradeNo != "" && order.TradeNo != tradeNo {
			return api.PaymentOrder{}, internal.Invalid("payment: order %s is already paid under trade_no %q, refusing trade_no %q", order.ID, order.TradeNo, tradeNo)
		}
		product, err := t.productForCommission(ctx, order)
		if err != nil {
			return api.PaymentOrder{}, err
		}
		if err := t.commission(ctx, order, product.Kind); err != nil {
			return api.PaymentOrder{}, err
		}
		return order, nil
	}
	if order.Status != internal.StatusPending {
		return api.PaymentOrder{}, internal.Invalid("payment: order %s is %s and cannot be credited from a paid callback", order.ID, order.Status)
	}
	now := t.now().UTC()
	product, err := t.shop.Product(ctx, order.ProductID)
	if err != nil {
		return api.PaymentOrder{}, internal.StoreError(err)
	}
	if product.ID == "" {
		return api.PaymentOrder{}, internal.NotFound("payment: product %s does not exist", order.ProductID)
	}
	if product.Kind == internal.ProductKindStorage {
		if err := t.issueStorageGrant(ctx, order, product); err != nil {
			return api.PaymentOrder{}, err
		}
	} else {
		credit := billingapi.TopupEntry{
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
	}
	updated := order
	updated.Status = internal.StatusPaid
	updated.TradeNo = tradeNo
	updated.PaidCents = parsed.PaidCents
	updated.UpdatedAt = now
	// The paid timestamp is the reconciliation business-day key. The credit has
	// already landed in billing above (there is no separate credited status), so
	// credited_at is stamped in the same advance; a product with no credits
	// leaves credited_at empty.
	updated.PaidAt = now
	if order.CreditedMicrocredits > 0 {
		updated.CreditedAt = now
	}
	stored, err := t.payments.AdvanceThen(ctx, updated, internal.StatusPending, then)
	if err != nil {
		// A concurrent delivery may have won the transition. If the winner paid
		// this order with the same trade number, this is the idempotent replay;
		// otherwise the caller gets the classified refusal.
		if errors.Is(err, api.ErrIllegalTransition) {
			current, findErr := t.payments.Find(ctx, updated.Provider, updated.ProviderOrderID)
			if findErr == nil && current.ID != "" && current.Status == internal.StatusPaid && current.TradeNo == tradeNo {
				currentProduct, productErr := t.productForCommission(ctx, current)
				if productErr == nil {
					if commissionErr := t.commission(ctx, current, currentProduct.Kind); commissionErr != nil {
						return api.PaymentOrder{}, commissionErr
					}
				}
				return current, nil
			}
			return api.PaymentOrder{}, internal.Invalid("payment: order %s is no longer pending; the paid callback was refused", order.ID)
		}
		return api.PaymentOrder{}, internal.StoreError(err)
	}
	if err := t.commission(ctx, stored, product.Kind); err != nil {
		return api.PaymentOrder{}, err
	}
	return stored, nil
}

// productForCommission resolves the catalogue product behind an already-paid
// order so the commission gate can read its kind. A missing product is reported
// as the zero Product; the commission caller treats an unknown kind as a
// non-storage credits order rather than dropping a paid order's replay.
func (t *T) productForCommission(ctx context.Context, order api.PaymentOrder) (api.Product, error) {
	product, err := t.shop.Product(ctx, order.ProductID)
	if err != nil {
		return api.Product{}, internal.StoreError(err)
	}
	return product, nil
}

// commission hands one paid credits order to the commission seam. It runs after
// the paid state and the top-up credit are committed, so a commission failure
// never un-credits the top-up; the callback retry re-runs this idempotent step.
// A storage entitlement product earns no commission, so the call is skipped
// here; the seam itself stays kind-neutral and receives no Kind field.
func (t *T) commission(ctx context.Context, order api.PaymentOrder, kind string) error {
	if kind == internal.ProductKindStorage {
		return nil
	}
	req := affiliateapi.CommissionForOrderRequest{
		ReferredUserID:   order.UserID,
		OrderID:          order.ID,
		BaseMicrocredits: order.CreditedMicrocredits,
	}
	if err := t.commissions.RecordCommission(ctx, req); err != nil {
		if errors.Is(err, api.ErrStoreUnavailable) || errors.Is(err, api.ErrInvalidRequest) || errors.Is(err, api.ErrNotFound) {
			return err
		}
		return internal.StoreError(err)
	}
	return nil
}

// issueStorageGrant lands one storage-capacity entitlement after a paid storage
// product order. The reference key "payment:<orderID>" makes the call
// idempotent: a redelivered callback or a repair replay against the same order
// finds the already issued grant and writes nothing a second time. The grant
// ledger rule (validity window, idempotency) stays in storagequota; this seam
// only carries the payment-owned facts.
func (t *T) issueStorageGrant(ctx context.Context, order api.PaymentOrder, product api.Product) error {
	req := storagequotaapi.IssueGrantRequest{
		UserID:         order.UserID,
		Source:         storagequotaapi.GrantSourcePayment,
		PaymentOrderID: order.ID,
		ProductID:      product.ID,
		ProductName:    product.Name,
		Bytes:          product.StorageBytes,
		DurationDays:   product.StorageDays,
		ReferenceKey:   internal.ReferencePayment + order.ID,
		Note:           "payment order " + order.Provider + " " + order.ProviderOrderID,
		CreatedBy:      internal.GrantCreatedByPayment,
	}
	_, err := t.storageGrant.IssueStorageGrant(ctx, req)
	if err != nil {
		if errors.Is(err, api.ErrInvalidRequest) {
			return err
		}
		return internal.StoreError(err)
	}
	return nil
}

// close closes an unpaid order and returns its stock unit. then is the optional
// governance callback of an administrator close and rides the advance
// transaction; a trusted in-process close passes nil.
func (t *T) close(ctx context.Context, order api.PaymentOrder, then func(tx.Tx) error) (api.PaymentOrder, error) {
	if order.Status != internal.StatusPending {
		return order, nil
	}
	updated := order
	updated.Status = internal.StatusClosed
	updated.StockReserved = false
	updated.UpdatedAt = t.now().UTC()
	stored, err := t.payments.AdvanceThen(ctx, updated, internal.StatusPending, then)
	if err != nil {
		return api.PaymentOrder{}, internal.StoreError(err)
	}
	return stored, nil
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
