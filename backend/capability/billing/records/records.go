// axis: billing.records | root: T

// Package records is the administrator read subpackage of
// capability/billing. It validates and normalizes the cross-user ledger and
// redeem batch/code queries and forwards them to the persistence seams; it
// owns no SQL and no accounting rule.
package records

import (
	"context"
	"errors"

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
}

// Deps is the records facade's dependency statement: the persistence read
// seams plus the wallet's entry_type filter resolver. ResolveFilter is
// injected (wallet.ResolveEntryFilter in module.go) so the "income" aggregate
// keeps one definition and records never copies the type list.
type Deps struct {
	Ledger        ledgerQueries
	Shop          shopQueries
	Orders        orderQueries
	ResolveFilter func(entryType string) []string
}

// T is the records facade. It holds no state beyond the immutable Deps.
type T struct {
	ledger        ledgerQueries
	shop          shopQueries
	orders        orderQueries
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
	return &T{ledger: deps.Ledger, shop: deps.Shop, orders: deps.Orders, resolveFilter: deps.ResolveFilter}, nil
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
func (t *T) ListBillingOrders(ctx context.Context, query api.OrderQuery) (api.OrderPage, error) {
	normalized, err := internal.NormalizeOrderQuery(query)
	if err != nil {
		return api.OrderPage{}, err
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
		return api.OrderPage{}, internal.StoreError(err)
	}
	if orders == nil {
		orders = []api.Order{}
	}
	return api.OrderPage{
		Orders:   orders,
		Total:    total,
		Page:     normalized.Page,
		PageSize: normalized.PageSize,
	}, nil
}
