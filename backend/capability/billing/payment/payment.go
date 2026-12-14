// Package payment owns the top-up checkout, the provider callback accounting
// and the T+1 reconciliation. Exactly one ledger entry credits a paid top-up;
// closing an unpaid order returns its reserved stock unit.
package payment

import (
	"context"
	"errors"
	"math/big"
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
)

// payments is the payment_orders port.
type payments interface {
	Create(ctx context.Context, order api.PaymentOrder) (api.PaymentOrder, bool, error)
	Find(ctx context.Context, provider, providerOrderID string) (api.PaymentOrder, error)
	Advance(ctx context.Context, order api.PaymentOrder, expectedStatus string) (api.PaymentOrder, error)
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

// ledger is the balance-movement port.
type ledger interface {
	Apply(ctx context.Context, entry api.LedgerEntry, availableDelta, reservedDelta big.Int) (api.Account, bool, error)
}

// Deps is the payment's own dependency statement.
type Deps struct {
	Payments payments
	Shop     shop
	Gateway  gateway
	Patrol   patrol
	Ledger   ledger
	// Provider is the active provider name (config comes from the assembly
	// step, never from the environment).
	Provider string
	Now      func() time.Time
	NewID    func() (string, error)
}

// T is the payment facade.
type T struct {
	payments payments
	shop     shop
	gateway  gateway
	patrol   patrol
	ledger   ledger
	provider string
	now      func() time.Time
	newID    func() (string, error)
}

// New validates the ports and freezes them.
func New(deps Deps) (*T, error) {
	if deps.Payments == nil || deps.Shop == nil || deps.Gateway == nil || deps.Patrol == nil || deps.Ledger == nil {
		return nil, internal.Invalid("payment: Deps.Payments, Deps.Shop, Deps.Gateway, Deps.Patrol and Deps.Ledger are required")
	}
	if deps.Now == nil || deps.NewID == nil {
		return nil, internal.Invalid("payment: Deps.Now and Deps.NewID are required")
	}
	if deps.Provider == "" {
		return nil, internal.Invalid("payment: Deps.Provider is required")
	}
	return &T{
		payments: deps.Payments,
		shop:     deps.Shop,
		gateway:  deps.Gateway,
		patrol:   deps.Patrol,
		ledger:   deps.Ledger,
		provider: deps.Provider,
		now:      deps.Now,
		newID:    deps.NewID,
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
		return t.credit(ctx, order)
	case internal.StatusClosed, internal.StatusFailed:
		return t.close(ctx, order)
	default:
		return order, nil
	}
}

// Reconcile compares one day of provider settlements with the stored orders.
func (t *T) Reconcile(ctx context.Context, day string) (api.ReconcileReport, error) {
	if err := internal.ValidateDay(day); err != nil {
		return api.ReconcileReport{}, err
	}
	settlements, err := t.gateway.Settlements(ctx, day)
	if err != nil {
		return api.ReconcileReport{}, err
	}
	if len(settlements) > MaxExportRows {
		settlements = settlements[:MaxExportRows]
	}
	runID, err := t.newID()
	if err != nil {
		return api.ReconcileReport{}, err
	}
	report := api.ReconcileReport{
		Day:     day,
		RunID:   runID,
		Checked: int64(len(settlements)),
		Items:   make([]string, 0, len(settlements)),
	}
	for _, settlement := range settlements {
		order, findErr := t.payments.Find(ctx, t.provider, settlement.ProviderOrderID)
		if findErr != nil {
			report.Items = append(report.Items, internal.Item(internal.KindMissingOrder, "", settlement.ProviderOrderID+"|"+findErr.Error()))
			report.Mismatched++
			continue
		}
		item, mismatch := internal.Classify(order, settlement)
		report.Items = append(report.Items, item)
		if mismatch {
			report.Mismatched++
		}
	}
	if err := t.patrol.RecordReconciliation(ctx, report); err != nil {
		return api.ReconcileReport{}, internal.StoreError(err)
	}
	return report, nil
}

// credit writes the top-up entry once and marks the order paid.
func (t *T) credit(ctx context.Context, order api.PaymentOrder) (api.PaymentOrder, error) {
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
	zero := big.Int{}
	if _, _, err := t.ledger.Apply(ctx, entry, order.CreditedMicrocredits, zero); err != nil {
		return api.PaymentOrder{}, internal.StoreError(err)
	}
	if order.Status == internal.StatusPaid {
		return order, nil
	}
	updated := order
	updated.Status = internal.StatusPaid
	updated.UpdatedAt = now
	stored, err := t.payments.Advance(ctx, updated, internal.StatusPending)
	if err != nil {
		// A concurrent delivery may have won the transition; the credit above is
		// already idempotent, so report the stored row instead of failing a
		// duplicate callback.
		if errors.Is(err, api.ErrIllegalTransition) {
			current, findErr := t.payments.Find(ctx, updated.Provider, updated.ProviderOrderID)
			if findErr == nil && current.ID != "" && current.Status == internal.StatusPaid {
				return current, nil
			}
		}
		return api.PaymentOrder{}, internal.StoreError(err)
	}
	return stored, nil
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
