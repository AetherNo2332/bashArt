// Package payment is the top-up checkout, provider callback accounting and
// T+1 reconciliation capability. Module holds one immutable checkout facade and
// implements api.Pay and api.Maintenance by forwarding, so a use case never
// reaches an internal subpackage directly.
package payment

import (
	"context"
	"time"

	"bashart/backend/capability/payment/api"
	"bashart/backend/capability/payment/checkout"
)

// Module is the payment aggregate. It implements api.Pay and api.Maintenance; the
// read seam is the Payments port the maintenance close and retry loop use.
type Module struct {
	checkout *checkout.T
}

// New is the only constructor of the payment capability. It wires the api.Deps
// ports onto the checkout facade's local narrow interfaces.
func New(deps api.Deps) (*Module, error) {
	t, err := checkout.New(checkout.Deps{
		Payments:    deps.Payments,
		Shop:        deps.Shop,
		Gateway:     deps.Gateway,
		Patrol:      deps.Patrol,
		Creditor:    deps.Creditor,
		Commissions: deps.Commissions,
		Now:         deps.Now,
		NewID:       deps.NewID,
		Provider:    deps.Provider,
	})
	if err != nil {
		return nil, err
	}
	return &Module{checkout: t}, nil
}

// CreateOrder starts one top-up checkout.
func (m *Module) CreateOrder(ctx context.Context, userID, productID, idempotencyKey string) (api.PaymentOrder, error) {
	return m.checkout.CreateOrder(ctx, userID, productID, idempotencyKey)
}

// HandleNotify credits a paid top-up exactly once. A retryable failure is also
// recorded in the durable notification inbox (or the existing row for the
// same event is updated), so the maintenance retry can replay the callback
// without the provider sending it again.
func (m *Module) HandleNotify(ctx context.Context, notification api.Notification) (api.PaymentOrder, error) {
	return m.checkout.HandleNotify(ctx, notification)
}

// Reconcile runs the T+1 comparison of one day.
func (m *Module) Reconcile(ctx context.Context, day string) (api.ReconcileReport, error) {
	return m.checkout.Reconcile(ctx, day)
}

// ExportCSV renders the reconciliation rows of one day. Every field is
// sanitized so a spreadsheet cannot evaluate it as a formula.
func (m *Module) ExportCSV(ctx context.Context, day string) ([]byte, error) {
	report, err := m.checkout.Reconcile(ctx, day)
	if err != nil {
		return nil, err
	}
	return m.checkout.RenderCSV(report), nil
}

// RetryPaymentNotifications replays the failed provider callbacks that are due
// at now, at most limit rows.
func (m *Module) RetryPaymentNotifications(ctx context.Context, now time.Time, limit int) (int, error) {
	return m.checkout.RetryPaymentNotifications(ctx, now, limit)
}

// CloseExpiredOrders closes unpaid top-up checkouts older than the payment
// window and returns their reserved stock. It returns the number closed.
func (m *Module) CloseExpiredOrders(ctx context.Context, now time.Time, limit int) (int, error) {
	return m.checkout.CloseExpiredOrders(ctx, now, limit)
}
