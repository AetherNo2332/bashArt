// axis: billing.records | root: T

// Package records is the administrator read subpackage of
// capability/billing. It validates and normalizes the cross-user ledger and
// redeem batch/code queries and forwards them to the persistence seams; it
// owns no SQL and no accounting rule.
package records

import (
	"context"
	"errors"
	"strings"

	"bashart/backend/capability/billing/api"
	"bashart/backend/capability/billing/records/internal"
)

// ledgerQueries is the cross-user ledger read seam, structurally satisfied by
// the billing store through the api.Ledger port.
type ledgerQueries interface {
	EntriesAll(ctx context.Context, filter api.LedgerFilter, limit, offset int) ([]api.LedgerEntry, int64, error)
}

// shopQueries is the redeem batch/code read seam, structurally satisfied by the
// billing store through the api.Shop port.
type shopQueries interface {
	ListRedeemBatches(ctx context.Context, query api.RedeemBatchQuery, limit, offset int) ([]api.RedeemBatch, int64, error)
	ListRedeemCodes(ctx context.Context, batchID string, query api.RedeemCodeQuery, limit, offset int) ([]api.RedeemCode, int64, error)
	GetRedeemCode(ctx context.Context, codeID string) (api.RedeemCode, error)
}

// orderQueries is the administrator billing order read seam, structurally
// satisfied by the billing store through the api.Orders port.
type orderQueries interface {
	ListOrders(ctx context.Context, filter api.OrderFilter, limit, offset int) ([]api.Order, int64, error)
	GetByIDs(ctx context.Context, ids []string) ([]api.Order, error)
}

// Deps is the records facade's dependency statement: the persistence read
// seams plus the wallet's entry_type filter resolver. ResolveFilter is
// injected (wallet.ResolveEntryFilter in module.go) so the "income" aggregate
// keeps one definition and records never copies the type list. ModelNames is
// the optional catalog code/name reader; a nil port leaves ModelCode/ModelName
// explicitly empty on every order projection.
type Deps struct {
	Ledger        ledgerQueries
	Shop          shopQueries
	Orders        orderQueries
	ModelNames    api.ModelNameReader
	ResolveFilter func(entryType string) []string
}

// T is the records facade. It holds no state beyond the immutable Deps.
type T struct {
	ledger        ledgerQueries
	shop          shopQueries
	orders        orderQueries
	modelNames    api.ModelNameReader
	resolveFilter func(entryType string) []string
}

// New validates the seams and freezes them.
func New(deps Deps) (*T, error) {
	if deps.Ledger == nil || deps.Shop == nil || deps.Orders == nil {
		return nil, errors.New("billing/records: Ledger, Shop and Orders are required")
	}
	if deps.ResolveFilter == nil {
		return nil, errors.New("billing/records: Deps.ResolveFilter is required")
	}
	return &T{
		ledger:        deps.Ledger,
		shop:          deps.Shop,
		orders:        deps.Orders,
		modelNames:    deps.ModelNames,
		resolveFilter: deps.ResolveFilter,
	}, nil
}

// projectModelNames fills ModelCode/ModelName on each order from the injected
// catalog reader. It batches the distinct non-empty LogicalModelIDs in one
// call (no per-row lookup); a nil port, an empty id or a missing projection
// leaves the fields explicitly empty. The persisted model/route key/id facts
// on the order are untouched.
func (t *T) projectModelNames(ctx context.Context, orders []api.Order) error {
	if t.modelNames == nil || len(orders) == 0 {
		return nil
	}
	ids := make(map[string]struct{})
	for i := range orders {
		if id := strings.TrimSpace(orders[i].LogicalModelID); id != "" {
			ids[id] = struct{}{}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	ordered := make([]string, 0, len(ids))
	for id := range ids {
		ordered = append(ordered, id)
	}
	projections, err := t.modelNames.ModelNamesByIDs(ctx, ordered)
	if err != nil {
		return internal.StoreError(err)
	}
	byID := make(map[string]api.ModelNameProjection, len(projections))
	for _, projection := range projections {
		byID[projection.ID] = projection
	}
	for i := range orders {
		projection, ok := byID[orders[i].LogicalModelID]
		if !ok {
			continue
		}
		orders[i].ModelCode = projection.Code
		orders[i].ModelName = projection.Name
	}
	return nil
}

// projectOrderCost fills the read-only Order.CostMicrocredits projection from
// the frozen snapshot and usage facts using the shared internal.OrderCost
// rules (same per-order gate as OrderMetrics). Unknown orders leave the
// projection nil; the projection never stands in for 0 or re-prices from the
// current catalog.
func projectOrderCost(orders []api.Order) error {
	for i := range orders {
		cost, known, err := internal.OrderCost(orders[i])
		if err != nil {
			return err
		}
		if !known {
			orders[i].CostMicrocredits = nil
			continue
		}
		costMicrocredits := cost
		orders[i].CostMicrocredits = &costMicrocredits
	}
	return nil
}

// AdminLedger validates the cross-user ledger query and returns one page.
func (t *T) AdminLedger(ctx context.Context, query api.LedgerQuery) (api.LedgerPage, error) {
	normalized, err := internal.NormalizeLedgerQuery(query)
	if err != nil {
		return api.LedgerPage{}, err
	}
	entries, total, err := t.ledger.EntriesAll(ctx, api.LedgerFilter{
		UserID:     normalized.UserID,
		EntryTypes: t.resolveFilter(normalized.EntryType),
		FromDay:    normalized.From,
		ToDay:      normalized.To,
	}, normalized.PageSize, (normalized.Page-1)*normalized.PageSize)
	if err != nil {
		return api.LedgerPage{}, internal.StoreError(err)
	}
	if entries == nil {
		entries = []api.LedgerEntry{}
	}
	return api.LedgerPage{
		Entries:  entries,
		Total:    total,
		Page:     normalized.Page,
		PageSize: normalized.PageSize,
	}, nil
}

// ListRedeemBatches validates the redeem batch query and returns one page.
func (t *T) ListRedeemBatches(ctx context.Context, query api.RedeemBatchQuery) (api.RedeemBatchPage, error) {
	normalized, err := internal.NormalizeRedeemBatchQuery(query)
	if err != nil {
		return api.RedeemBatchPage{}, err
	}
	batches, total, err := t.shop.ListRedeemBatches(ctx, normalized,
		normalized.PageSize, (normalized.Page-1)*normalized.PageSize)
	if err != nil {
		return api.RedeemBatchPage{}, internal.StoreError(err)
	}
	if batches == nil {
		batches = []api.RedeemBatch{}
	}
	return api.RedeemBatchPage{
		Batches:  batches,
		Total:    total,
		Page:     normalized.Page,
		PageSize: normalized.PageSize,
	}, nil
}

// ListRedeemCodes validates the batch id and code query and returns one page.
// An unknown batch yields an empty page, never fabricated rows.
func (t *T) ListRedeemCodes(ctx context.Context, batchID string, query api.RedeemCodeQuery) (api.RedeemCodePage, error) {
	id, err := internal.NormalizeBatchID(batchID)
	if err != nil {
		return api.RedeemCodePage{}, err
	}
	normalized, err := internal.NormalizeRedeemCodeQuery(query)
	if err != nil {
		return api.RedeemCodePage{}, err
	}
	codes, total, err := t.shop.ListRedeemCodes(ctx, id, normalized,
		normalized.PageSize, (normalized.Page-1)*normalized.PageSize)
	if err != nil {
		return api.RedeemCodePage{}, internal.StoreError(err)
	}
	if codes == nil {
		codes = []api.RedeemCode{}
	}
	return api.RedeemCodePage{
		Codes:    codes,
		Total:    total,
		Page:     normalized.Page,
		PageSize: normalized.PageSize,
	}, nil
}

// GetRedeemCode reads one code detail by id for the administrator surface.
func (t *T) GetRedeemCode(ctx context.Context, codeID string) (api.RedeemCode, error) {
	id, err := internal.NormalizeBatchID(codeID)
	if err != nil {
		return api.RedeemCode{}, err
	}
	code, err := t.shop.GetRedeemCode(ctx, id)
	if err != nil {
		return api.RedeemCode{}, internal.StoreError(err)
	}
	return code, nil
}

// ListBillingOrders validates the order list query and returns one page.
func (t *T) ListBillingOrders(ctx context.Context, query api.BillingOrderQuery) (api.BillingOrderPage, error) {
	normalized, err := internal.NormalizeOrderQuery(query)
	if err != nil {
		return api.BillingOrderPage{}, err
	}
	orders, total, err := t.orders.ListOrders(ctx, api.OrderFilter{
		UserID:     normalized.UserID,
		Capability: normalized.Capability,
		Status:     normalized.Status,
		Keyword:    normalized.Keyword,
		FromDay:    normalized.From,
		ToDay:      normalized.To,
	}, normalized.PageSize, (normalized.Page-1)*normalized.PageSize)
	if err != nil {
		return api.BillingOrderPage{}, internal.StoreError(err)
	}
	if orders == nil {
		orders = []api.Order{}
	}
	if err := t.projectModelNames(ctx, orders); err != nil {
		return api.BillingOrderPage{}, err
	}
	if err := projectOrderCost(orders); err != nil {
		return api.BillingOrderPage{}, err
	}
	return api.BillingOrderPage{
		Orders:   orders,
		Total:    total,
		Page:     normalized.Page,
		PageSize: normalized.PageSize,
	}, nil
}

// OrdersByIDs reads the orders for the normalized IDs. Unknown IDs are omitted:
// no zero-value row is fabricated and no missing ID is padded; the caller
// aligns the returned rows to the requested IDs.
func (t *T) OrdersByIDs(ctx context.Context, ids []string) ([]api.Order, error) {
	normalized, err := internal.NormalizeOrderIDs(ids)
	if err != nil {
		return nil, err
	}
	if len(normalized) == 0 {
		return []api.Order{}, nil
	}
	orders, err := t.orders.GetByIDs(ctx, normalized)
	if err != nil {
		return nil, internal.StoreError(err)
	}
	if orders == nil {
		orders = []api.Order{}
	}
	if err := t.projectModelNames(ctx, orders); err != nil {
		return nil, err
	}
	if err := projectOrderCost(orders); err != nil {
		return nil, err
	}
	return orders, nil
}

// metricsPageSize is the per-page size reused for the metrics overview read.
// The store clamps a page size above MaxPageSize; walking at the cap keeps
// every page a full one until the tail.
const metricsPageSize = api.MaxPageSize

// OrderMetrics aggregates the frozen cost/profit metrics over the orders
// matching the query. The overview reads every matched row through the order
// read seam (paged at the admin page-size cap) and aggregates on read; there is
// no persisted totals table and no catalog lookup.
func (t *T) OrderMetrics(ctx context.Context, query api.OrderMetricsQuery) (api.OrderMetricsResult, error) {
	normalized, err := internal.NormalizeMetricsQuery(query)
	if err != nil {
		return api.OrderMetricsResult{}, err
	}
	filter := api.OrderFilter{
		Capability: normalized.Capability,
		FromDay:    normalized.From,
		ToDay:      normalized.To,
	}
	var all []api.Order
	for offset := 0; ; offset += metricsPageSize {
		page, _, err := t.orders.ListOrders(ctx, filter, metricsPageSize, offset)
		if err != nil {
			return api.OrderMetricsResult{}, internal.StoreError(err)
		}
		all = append(all, page...)
		if len(page) < metricsPageSize {
			break
		}
	}
	if err := t.projectModelNames(ctx, all); err != nil {
		return api.OrderMetricsResult{}, err
	}
	return internal.AggregateMetrics(all)
}
