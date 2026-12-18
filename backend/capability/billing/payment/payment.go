// Package payment owns the top-up checkout, the provider callback accounting
// and the T+1 reconciliation. Exactly one ledger entry credits a paid top-up;
// closing an unpaid order returns its reserved stock unit.
package payment

import (
	"context"
	"errors"
	"math/big"
	"strings"
	"time"

	"bashart/backend/capability/billing/api"
	"bashart/backend/capability/billing/payment/internal"
)

const (
	// MaxActiveOrdersPerUser is the per-user in-flight checkout cap.
	MaxActiveOrdersPerUser = 5
	// MaxNotifyBodyBytes is the callback body cap: anything above it is refused
	// before a signature is even checked.
	MaxNotifyBodyBytes = 1 << 20
	// MaxExportRows is the reconciliation export cap.
	MaxExportRows = 10000
	// PendingPaymentTTL is the lifetime of an unpaid checkout before the
	// maintenance close expires it and releases its stock.
	PendingPaymentTTL = internal.PendingPaymentTTL
	// StatusPending and StatusClosed are the two checkout statuses the close
	// operation moves between.
	StatusPending = internal.StatusPending
	StatusClosed  = internal.StatusClosed
)

// payments is the payment_orders port.
type payments interface {
	Create(ctx context.Context, order api.PaymentOrder) (api.PaymentOrder, bool, error)
	Find(ctx context.Context, provider, providerOrderID string) (api.PaymentOrder, error)
	Advance(ctx context.Context, order api.PaymentOrder, expectedStatus string) (api.PaymentOrder, error)
	CommitPaid(ctx context.Context, order api.PaymentOrder, expectedStatus string, entry api.LedgerEntry) (api.PaymentOrder, error)
	PaidOn(ctx context.Context, day string) ([]api.PaymentOrder, error)
}

// shop reads the top-up product.
type shop interface {
	Product(ctx context.Context, productID string) (api.Product, error)
}

// gateway is the provider ABI.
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

// topupPaid is the paid-top-up callback seam: payment never reads affiliate
// tables, it hands the credited order to the consumer injected by assembly
// (capability/affiliate), which resolves the binding and credits the commission
// through the billing public contract.
type topupPaid interface {
	TopupPaid(ctx context.Context, orderID, userID string, creditedMicrocredits big.Int) error
}

// Deps is the payment's own dependency statement.
type Deps struct {
	Payments  payments
	Shop      shop
	Gateway   gateway
	Patrol    patrol
	TopupPaid topupPaid
	// Provider is the active provider name (config comes from the assembly
	// step, never from the environment).
	Provider string
	Now      func() time.Time
	NewID    func() (string, error)
}

// T is the payment facade.
type T struct {
	payments  payments
	shop      shop
	gateway   gateway
	patrol    patrol
	topupPaid topupPaid
	provider  string
	now       func() time.Time
	newID     func() (string, error)
}

// New validates the ports and freezes them.
func New(deps Deps) (*T, error) {
	if deps.Payments == nil || deps.Shop == nil || deps.Gateway == nil || deps.Patrol == nil || deps.TopupPaid == nil {
		return nil, internal.Invalid("payment: Deps.Payments, Deps.Shop, Deps.Gateway, Deps.Patrol and Deps.TopupPaid are required")
	}
	if deps.Now == nil || deps.NewID == nil {
		return nil, internal.Invalid("payment: Deps.Now and Deps.NewID are required")
	}
	if deps.Provider == "" {
		return nil, internal.Invalid("payment: Deps.Provider is required")
	}
	return &T{
		payments:  deps.Payments,
		shop:      deps.Shop,
		gateway:   deps.Gateway,
		patrol:    deps.Patrol,
		topupPaid: deps.TopupPaid,
		provider:  deps.Provider,
		now:       deps.Now,
		newID:     deps.NewID,
	}, nil
}

// NextNotifyAttempt is the public schedule of the notification retry contract:
// after attempts failed deliveries the next retry runs 15 seconds later, and ok
// is false once the 20-attempt budget is exhausted. The payment facade keeps
// its three methods; the billing module schedules retries by calling this.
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
	// D10 keeps the product model complete (kind, storage bytes/days, per-user
	// cap), but the storage entitlement write belongs to capability/assets and
	// needs a cross-capability grant port (additive, expiring grants). Until
	// that port exists a storage product is refused before any order or stock
	// is written rather than charging the user for an entitlement nobody grants.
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
	if active >= MaxActiveOrdersPerUser {
		return api.PaymentOrder{}, internal.LimitExceeded("payment: %s already has %d orders in flight (max %d)",
			userID, active, MaxActiveOrdersPerUser)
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
	if err := internal.ValidateNotification(notification, MaxNotifyBodyBytes); err != nil {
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
	if len(settlements) > MaxExportRows {
		return api.ReconcileReport{}, internal.LimitExceeded("payment: %d provider settlements exceed the %d-row cap; narrow the day window", len(settlements), MaxExportRows)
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
			// provider row missing_order and also let the local-to-provider pass
			// flag the same order missing_local. An ErrNotFound from a custom
			// adapter is treated like the zero order (Classify reports it).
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

// credit writes the top-up entry once and marks the order paid. The paid
// callback must prove the amount, currency and trade number; the order update,
// the ledger entry and the provider-trade uniqueness commit in one transaction
// (CommitPaid). After a successful credit the injected paid-top-up hook is
// attempted (capability/affiliate via assembly): the hook is idempotent per
// order, so a retried callback repairs a transient failure.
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
	id, err := t.newID()
	if err != nil {
		return api.PaymentOrder{}, err
	}
	entry := api.LedgerEntry{
		ID:           id,
		UserID:       order.UserID,
		EntryType:    internal.EntryPaymentTopup,
		ReferenceKey: internal.ReferencePayment + order.ID,
		OrderID:      order.ID,
		Memo:         "payment " + order.Provider + " " + order.ProviderOrderID,
		CreatedAt:    now,
	}
	entry.AmountMicrocredits = order.CreditedMicrocredits
	entry.AvailableDeltaMicrocredits = order.CreditedMicrocredits
	updated := order
	updated.Status = internal.StatusPaid
	updated.TradeNo = tradeNo
	updated.PaidCents = parsed.PaidCents
	updated.UpdatedAt = now
	stored, err := t.payments.CommitPaid(ctx, updated, internal.StatusPending, entry)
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
		if errors.Is(err, api.ErrInvalidRequest) {
			return api.PaymentOrder{}, err
		}
		return api.PaymentOrder{}, internal.StoreError(err)
	}
	if err := t.commission(ctx, stored); err != nil {
		return api.PaymentOrder{}, err
	}
	return stored, nil
}

// commission hands one paid credits order to the injected paid-top-up seam. It
// runs after the paid state and the top-up ledger row are committed, so a
// consumer failure never un-credits the top-up; the callback retry re-runs this
// idempotent step.
func (t *T) commission(ctx context.Context, order api.PaymentOrder) error {
	if err := t.topupPaid.TopupPaid(ctx, order.ID, order.UserID, order.CreditedMicrocredits); err != nil {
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
