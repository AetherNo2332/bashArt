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
	records "bashart/backend/capability/payment/records"
)

// Module is the payment aggregate. It implements api.Pay, api.Maintenance,
// api.AdminRead and api.AdminWrite; the write/accounting path (including the
// audited administrator writes) is the checkout facade, the administrator read
// path is the records facade.
type Module struct {
	checkout *checkout.T
	records  *records.T
}

// Compile-time alignment: the module root is the single implementation of the
// public contracts.
var (
	_ api.Pay         = (*Module)(nil)
	_ api.Maintenance = (*Module)(nil)
	_ api.AdminRead   = (*Module)(nil)
	_ api.AdminWrite  = (*Module)(nil)
	_ api.AdminExport = (*Module)(nil)
)

// New is the only constructor of the payment capability. It wires the api.Deps
// ports onto the checkout and records facades' local narrow interfaces.
func New(deps api.Deps) (*Module, error) {
	t, err := checkout.New(checkout.Deps{
		Payments:    deps.Payments,
		Shop:        deps.Shop,
		Gateway:     deps.Gateway,
		Patrol:      deps.Patrol,
		Creditor:    deps.Creditor,
		Commissions: deps.Commissions,
		StorageGrant: deps.StorageGrant,
		Audit:       deps.Audit,
		Now:         deps.Now,
		NewID:       deps.NewID,
		Provider:    deps.Provider,
	})
	if err != nil {
		return nil, err
	}
	reads, err := records.New(records.Deps{Queries: deps.Payments})
	if err != nil {
		return nil, err
	}
	return &Module{checkout: t, records: reads}, nil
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

// ExportCSV renders the reconciliation rows of one day. The reconciliation
// rules run in checkout and the CSV rows are rendered by the records facade's
// one CSV builder, so the capability keeps a single encoder and sanitizer.
func (m *Module) ExportCSV(ctx context.Context, day string) ([]byte, error) {
	report, err := m.checkout.Reconcile(ctx, day)
	if err != nil {
		return nil, err
	}
	return m.records.RenderReportCSV(report), nil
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

// ListOrders returns one page of payment orders for the administrator read.
func (m *Module) ListOrders(ctx context.Context, query api.OrderQuery) (api.OrderPage, error) {
	return m.records.ListOrders(ctx, query)
}

// ListReconciliations returns one page of reconciliation runs.
func (m *Module) ListReconciliations(ctx context.Context, query api.ReconciliationQuery) (api.ReconciliationPage, error) {
	return m.records.ListReconciliations(ctx, query)
}

// ListReconciliationItems returns one page of the item rows of one run.
func (m *Module) ListReconciliationItems(ctx context.Context, query api.ReconciliationItemQuery) (api.ReconciliationItemPage, error) {
	return m.records.ListReconciliationItems(ctx, query)
}

// ExportOrdersCSV renders the matching payment orders as CSV for export.
func (m *Module) ExportOrdersCSV(ctx context.Context, query api.OrderQuery) ([]byte, error) {
	return m.records.ExportOrdersCSV(ctx, query)
}

// ExportReconciliationsCSV renders the matching reconciliation runs as CSV.
func (m *Module) ExportReconciliationsCSV(ctx context.Context, query api.ReconciliationQuery) ([]byte, error) {
	return m.records.ExportReconciliationsCSV(ctx, query)
}

// ExportReconciliationItemsCSV renders the matching reconciliation item rows as CSV.
func (m *Module) ExportReconciliationItemsCSV(ctx context.Context, query api.ReconciliationItemQuery) ([]byte, error) {
	return m.records.ExportReconciliationItemsCSV(ctx, query)
}

// RunReconciliation is the audited administrator reconciliation of one day.
func (m *Module) RunReconciliation(ctx context.Context, actorUserID, day string) (api.ReconcileReport, error) {
	return m.checkout.AdminRunReconciliation(ctx, actorUserID, day)
}

// QueryOrder asks the provider for one order's current state and applies the
// callback rules to what it reports.
func (m *Module) QueryOrder(ctx context.Context, actorUserID, orderID string) (api.PaymentOrder, error) {
	return m.checkout.AdminQueryOrder(ctx, actorUserID, orderID)
}

// CloseOrder closes one unpaid order after confirming its channel state.
func (m *Module) CloseOrder(ctx context.Context, actorUserID, orderID string) (api.PaymentOrder, error) {
	return m.checkout.AdminCloseOrder(ctx, actorUserID, orderID)
}
