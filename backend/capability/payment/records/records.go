// axis: payment.records | root: T

// Package records is the administrator read subpackage of
// capability/payment. It validates and normalizes the paginated order /
// reconciliation / product queries, guards the reconciliation-run state of the
// item export and forwards the reads to the persistence seams; it owns no SQL
// and no accounting rule. CSV rendering lives in internal/csv.go over the single
// foundation/httpx sanitizer.
package records

import (
	"context"
	"errors"

	"bashart/backend/capability/payment/api"
	"bashart/backend/capability/payment/records/internal"
)

// queries is the narrow read seam the records facade owns: the paged list
// reads and the unbounded CSV export reads, one capability axis (administrator
// read), structurally satisfied by the payment store through the api.Payments
// port.
type queries interface {
	ListOrders(ctx context.Context, query api.OrderQuery) (api.OrderPage, error)
	ListReconciliations(ctx context.Context, query api.ReconciliationQuery) (api.ReconciliationPage, error)
	ListReconciliationItems(ctx context.Context, query api.ReconciliationItemQuery) (api.ReconciliationItemPage, error)
	FindReconciliationRun(ctx context.Context, runID string) (api.ReconciliationRun, error)
	ExportOrders(ctx context.Context, query api.OrderQuery, limit int) ([]api.PaymentOrder, error)
	ExportReconciliations(ctx context.Context, query api.ReconciliationQuery, limit int) ([]api.ReconciliationRun, error)
	ExportReconciliationItems(ctx context.Context, query api.ReconciliationItemQuery, limit int) ([]api.ReconciliationItem, error)
	// OrderPrincipalByUserIDs aggregates the collected principal of paid orders
	// grouped by buyer, for the affiliate marketing projection.
	OrderPrincipalByUserIDs(ctx context.Context, userIDs []string) (map[string]int64, error)
	// OrderPrincipalByIDs returns the collected principal of paid orders keyed by
	// order id, for the affiliate marketing projection.
	OrderPrincipalByIDs(ctx context.Context, orderIDs []string) (map[string]int64, error)
}

// products is the narrow product-catalogue read seam the records facade owns:
// one paged read of the stored top-up products, structurally satisfied by the
// payment store through the api.ShopProduct port.
type products interface {
	ListProducts(ctx context.Context, query api.ProductQuery) (api.ProductPage, error)
}

// Deps is the records facade's dependency statement.
type Deps struct {
	Queries  queries
	Products products
}

// T is the records facade. It holds no state beyond the immutable Deps.
type T struct {
	queries  queries
	products products
}

// New validates the read seams and freezes them.
func New(deps Deps) (*T, error) {
	if deps.Queries == nil {
		return nil, errors.New("payment/records: Deps.Queries is required")
	}
	if deps.Products == nil {
		return nil, errors.New("payment/records: Deps.Products is required")
	}
	return &T{queries: deps.Queries, products: deps.Products}, nil
}

// ListOrders validates the administrator order query and returns one page.
func (t *T) ListOrders(ctx context.Context, query api.OrderQuery) (api.OrderPage, error) {
	normalized, err := internal.NormalizeOrderQuery(query)
	if err != nil {
		return api.OrderPage{}, err
	}
	page, err := t.queries.ListOrders(ctx, normalized)
	if err != nil {
		return api.OrderPage{}, internal.StoreError(err)
	}
	return page, nil
}

// ListReconciliations validates the reconciliation run query and returns one page.
func (t *T) ListReconciliations(ctx context.Context, query api.ReconciliationQuery) (api.ReconciliationPage, error) {
	normalized, err := internal.NormalizeReconciliationQuery(query)
	if err != nil {
		return api.ReconciliationPage{}, err
	}
	page, err := t.queries.ListReconciliations(ctx, normalized)
	if err != nil {
		return api.ReconciliationPage{}, internal.StoreError(err)
	}
	return page, nil
}

// ListReconciliationItems validates the item query and returns one page.
func (t *T) ListReconciliationItems(ctx context.Context, query api.ReconciliationItemQuery) (api.ReconciliationItemPage, error) {
	normalized, err := internal.NormalizeReconciliationItemQuery(query)
	if err != nil {
		return api.ReconciliationItemPage{}, err
	}
	page, err := t.queries.ListReconciliationItems(ctx, normalized)
	if err != nil {
		return api.ReconciliationItemPage{}, internal.StoreError(err)
	}
	return page, nil
}

// ListProducts validates the administrator product query and returns one page
// of the stored catalogue. The rows carry the same Product DTO the write routes
// return; this facade adds no second product shape.
func (t *T) ListProducts(ctx context.Context, query api.ProductQuery) (api.ProductPage, error) {
	normalized, err := internal.NormalizeProductQuery(query)
	if err != nil {
		return api.ProductPage{}, err
	}
	page, err := t.products.ListProducts(ctx, normalized)
	if err != nil {
		return api.ProductPage{}, internal.StoreError(err)
	}
	return page, nil
}

// ExportOrdersCSV validates the order export filters (ignoring pagination),
// asks the store for MaxExportRows+1 rows and refuses an over-cap result before
// rendering the formula-injection-safe CSV.
func (t *T) ExportOrdersCSV(ctx context.Context, query api.OrderQuery) ([]byte, error) {
	normalized, err := internal.NormalizeOrderExport(query)
	if err != nil {
		return nil, err
	}
	orders, err := t.queries.ExportOrders(ctx, normalized, api.MaxExportRows+1)
	if err != nil {
		return nil, internal.StoreError(err)
	}
	if len(orders) > api.MaxExportRows {
		return nil, internal.LimitExceeded("payment: order export matches more than %d rows; narrow the filters", api.MaxExportRows)
	}
	return internal.OrdersCSV(orders), nil
}

// ExportReconciliationsCSV validates the run export filters (ignoring
// pagination), probes MaxExportRows+1 rows and renders the bounded CSV.
func (t *T) ExportReconciliationsCSV(ctx context.Context, query api.ReconciliationQuery) ([]byte, error) {
	normalized, err := internal.NormalizeReconciliationExport(query)
	if err != nil {
		return nil, err
	}
	runs, err := t.queries.ExportReconciliations(ctx, normalized, api.MaxExportRows+1)
	if err != nil {
		return nil, internal.StoreError(err)
	}
	if len(runs) > api.MaxExportRows {
		return nil, internal.LimitExceeded("payment: reconciliation run export matches more than %d rows; narrow the filters", api.MaxExportRows)
	}
	return internal.ReconciliationsCSV(runs), nil
}

// ExportReconciliationItemsCSV validates the item export query, proves the run
// exists and is done before reading its rows, probes MaxExportRows+1 rows and
// renders the bounded CSV. An unknown run is ErrNotFound, a run not in the done
// state is ErrIllegalTransition, and neither reads any item row.
func (t *T) ExportReconciliationItemsCSV(ctx context.Context, query api.ReconciliationItemQuery) ([]byte, error) {
	normalized, err := internal.NormalizeReconciliationItemExport(query)
	if err != nil {
		return nil, err
	}
	run, err := t.queries.FindReconciliationRun(ctx, normalized.RunID)
	if err != nil {
		return nil, internal.StoreError(err)
	}
	if run.ID == "" {
		return nil, internal.NotFound("payment: reconciliation run %s does not exist", normalized.RunID)
	}
	if run.Status != internal.RunStatusDone {
		return nil, internal.IllegalTransition("payment: reconciliation run %s is %s and not done", run.ID, run.Status)
	}
	items, err := t.queries.ExportReconciliationItems(ctx, normalized, api.MaxExportRows+1)
	if err != nil {
		return nil, internal.StoreError(err)
	}
	if len(items) > api.MaxExportRows {
		return nil, internal.LimitExceeded("payment: reconciliation item export matches more than %d rows; narrow the result filter", api.MaxExportRows)
	}
	return internal.ReconciliationItemsCSV(items), nil
}

// RenderReportCSV renders the rows of one reconciliation report as CSV through
// the same CSV builder the three administrator exports use. It performs no IO.
func (t *T) RenderReportCSV(report api.ReconcileReport) []byte {
	return internal.ReportCSV(report)
}

// OrderPrincipalByUserIDs aggregates the collected principal of paid orders,
// grouped by buyer. The batch size is capped by the Payments seam; an empty
// batch returns an empty map.
func (t *T) OrderPrincipalByUserIDs(ctx context.Context, userIDs []string) (map[string]int64, error) {
	if len(userIDs) == 0 {
		return map[string]int64{}, nil
	}
	principal, err := t.queries.OrderPrincipalByUserIDs(ctx, userIDs)
	if err != nil {
		return nil, internal.StoreError(err)
	}
	if principal == nil {
		return map[string]int64{}, nil
	}
	return principal, nil
}

// OrderPrincipalByIDs returns the collected principal of paid orders keyed by
// order id. An empty batch returns an empty map.
func (t *T) OrderPrincipalByIDs(ctx context.Context, orderIDs []string) (map[string]int64, error) {
	if len(orderIDs) == 0 {
		return map[string]int64{}, nil
	}
	principal, err := t.queries.OrderPrincipalByIDs(ctx, orderIDs)
	if err != nil {
		return nil, internal.StoreError(err)
	}
	if principal == nil {
		return map[string]int64{}, nil
	}
	return principal, nil
}
