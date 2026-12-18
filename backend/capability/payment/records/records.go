// Package records is the administrator read invariant subpackage of
// capability/payment. It validates and normalizes the paginated order /
// reconciliation queries and forwards them to the persistence seam; it owns no
// SQL and no accounting rule.
package records

import (
	"context"
	"errors"

	"bashart/backend/capability/payment/api"
	"bashart/backend/capability/payment/records/internal"
)

// queries is the narrow read seam the records facade owns: three list reads,
// one capability axis (administrator read), structurally satisfied by the
// payment store through the api.Payments port.
type queries interface {
	ListOrders(ctx context.Context, query api.OrderQuery) (api.OrderPage, error)
	ListReconciliations(ctx context.Context, query api.ReconciliationQuery) (api.ReconciliationPage, error)
	ListReconciliationItems(ctx context.Context, query api.ReconciliationItemQuery) (api.ReconciliationItemPage, error)
}

// Deps is the records facade's dependency statement.
type Deps struct {
	Queries queries
}

// T is the records facade. It holds no state beyond the immutable Deps.
type T struct {
	queries queries
}

// New validates the read seam and freezes it.
func New(deps Deps) (*T, error) {
	if deps.Queries == nil {
		return nil, errors.New("payment/records: Deps.Queries is required")
	}
	return &T{queries: deps.Queries}, nil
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
