package payment

import (
	"context"
	"errors"
	"strings"
	"time"

	"bashart/backend/capability/payment/api"
	"bashart/backend/capability/payment/internal"
)

// T is the payment facade: the top-up checkout, the provider callback
// accounting and the T+1 reconciliation. Exactly one ledger entry credits a
// paid top-up; closing an unpaid order returns its reserved stock unit.
//
// The ledger landing goes through the injected Creditor (the billing ledger),
// not a shared transaction with the payment store: the credit is idempotent on
// the reference key payment:<orderID>, and the order is advanced to paid
// through Payments.Advance. A callback retry or a reconciliation repair can
// re-run that sequence without double-crediting.
type T struct {
	payments   api.Payments
	shop       api.ShopProduct
	gateway    api.Gateway
	patrol     api.Patrol
	creditor   api.Creditor
	commissions api.CommissionSink
	provider   string
	now        func() time.Time
	newID      func() (string, error)
}

// newT validates the ports and freezes them. It is the private constructor of
// the root package; New (Module.New) is the only exported constructor.
func newT(deps api.Deps) (*T, error) {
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

// NextNotifyAttempt is the public schedule of the notification retry contract:
// after attempts failed deliveries the next retry runs 15 seconds later, and ok
// is false once the 20-attempt budget is exhausted.
func NextNotifyAttempt(attempts int, now time.Time) (time.Time, bool) {
	return internal.NextNotifyAttempt(attempts, now)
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

// HandleNotify credits a paid top-up exactly once and closes an unpaid one.
func (t *T) HandleNotify(ctx context.Context, notification api.Notification) (api.PaymentOrder, error) {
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
		UserID:            order.UserID,
		OrderID:           order.ID,
		ReferenceKey:      internal.ReferencePayment + order.ID,
		AmountMicrocredits: order.CreditedMicrocredits,
		Memo:              "payment " + order.Provider + " " + order.ProviderOrderID,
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

