// Package records is the administrator read invariant subpackage of
// capability/payment. It validates and normalizes the paginated order /
// reconciliation queries and forwards them to the persistence seam; it owns no
// SQL and no accounting rule.
package records

import (
	"context"
	"encoding/csv"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode"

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
	ExportOrders(ctx context.Context, query api.OrderQuery) ([]api.PaymentOrder, error)
	ExportReconciliations(ctx context.Context, query api.ReconciliationQuery) ([]api.ReconciliationRun, error)
	ExportItems(ctx context.Context, query api.ReconciliationItemQuery) ([]api.ReconciliationItem, error)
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

// ExportOrdersCSV validates the order query and renders the matching orders as
// a formula-injection-safe CSV, bounded by MaxExportRows.
func (t *T) ExportOrdersCSV(ctx context.Context, query api.OrderQuery) ([]byte, error) {
	normalized, err := internal.NormalizeOrderQuery(query)
	if err != nil {
		return nil, err
	}
	orders, err := t.queries.ExportOrders(ctx, normalized)
	if err != nil {
		return nil, internal.StoreError(err)
	}
	rows := make([][]string, 0, len(orders)+1)
	rows = append(rows, []string{"id", "user_id", "product_id", "provider", "provider_order_id", "trade_no", "amount_cents", "paid_cents", "currency", "status", "credited_microcredits", "created_at", "paid_at", "credited_at"})
	for _, order := range orders {
		rows = append(rows, []string{
			order.ID, order.UserID, order.ProductID, order.Provider, order.ProviderOrderID, order.TradeNo,
			strconv.FormatInt(order.AmountCents, 10), strconv.FormatInt(order.PaidCents, 10), order.Currency,
			order.Status, order.CreditedMicrocredits.String(),
			formatTime(order.CreatedAt), formatTime(order.PaidAt), formatTime(order.CreditedAt),
		})
	}
	return renderCSV(rows), nil
}

// ExportReconciliationsCSV renders the matching reconciliation runs as CSV.
func (t *T) ExportReconciliationsCSV(ctx context.Context, query api.ReconciliationQuery) ([]byte, error) {
	normalized, err := internal.NormalizeReconciliationQuery(query)
	if err != nil {
		return nil, err
	}
	runs, err := t.queries.ExportReconciliations(ctx, normalized)
	if err != nil {
		return nil, internal.StoreError(err)
	}
	rows := make([][]string, 0, len(runs)+1)
	rows = append(rows, []string{"id", "day", "status", "checked", "mismatched", "created_at"})
	for _, run := range runs {
		rows = append(rows, []string{
			run.ID, run.Day, run.Status,
			strconv.FormatInt(run.Checked, 10), strconv.FormatInt(run.Mismatched, 10), formatTime(run.CreatedAt),
		})
	}
	return renderCSV(rows), nil
}

// ExportItemsCSV renders the matching reconciliation item rows as CSV.
func (t *T) ExportItemsCSV(ctx context.Context, query api.ReconciliationItemQuery) ([]byte, error) {
	normalized, err := internal.NormalizeReconciliationItemQuery(query)
	if err != nil {
		return nil, err
	}
	items, err := t.queries.ExportItems(ctx, normalized)
	if err != nil {
		return nil, internal.StoreError(err)
	}
	rows := make([][]string, 0, len(items)+1)
	rows = append(rows, []string{"id", "run_id", "payment_order_id", "kind", "detail", "created_at"})
	for _, item := range items {
		rows = append(rows, []string{
			item.ID, item.RunID, item.PaymentOrderID, item.Kind, item.Detail, formatTime(item.CreatedAt),
		})
	}
	return renderCSV(rows), nil
}

// renderCSV writes sanitized rows: every field is neutralized so a spreadsheet
// cannot evaluate it as a formula.
func renderCSV(rows [][]string) []byte {
	var builder strings.Builder
	writer := csv.NewWriter(&builder)
	for _, row := range rows {
		for i := range row {
			row[i] = csvField(row[i])
		}
		_ = writer.Write(row)
	}
	writer.Flush()
	return []byte(builder.String())
}

// formatTime renders a stored timestamp as RFC3339; a zero time renders empty.
func formatTime(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return at.UTC().Format(time.RFC3339Nano)
}

// csvField neutralizes leading characters a spreadsheet would treat as a
// formula (=, +, -, @, tab, carriage return). Leading whitespace, BOM and
// control characters are stripped before the decision; a field carrying a
// tab/CR/LF anywhere is quoted as well.
func csvField(value string) string {
	if value == "" {
		return value
	}
	candidate := strings.TrimLeftFunc(value, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r) || r == '\ufeff'
	})
	if candidate == "" {
		return value
	}
	switch candidate[0] {
	case '=', '+', '-', '@':
		return "'" + value
	}
	if strings.ContainsAny(value, "\t\r\n") {
		return "'" + value
	}
	return value
}
