package store

// Administrator read queries of the payment store: the paginated order list,
// the reconciliation run list and the item rows of one run. The SQL stays here
// with parameterized placeholders; rebinding belongs to the injected
// foundation/sqldb handle. The capability's records subpackage validates the
// caller query and this file guards the column mapping and date bounds again so
// an unvalidated caller cannot inject a column name or a malformed date.

import (
	"context"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/payment/api"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/sqltext"
)

// fixedUTCFormat is the fixed-width bound layout of the paid/created/credited
// TEXT columns: lexical range comparison then matches chronological order for
// variable-width RFC3339Nano stored values (see PaidOn).
const fixedUTCFormat = "2006-01-02T15:04:05.000000000Z"

// ListOrders returns one page of payment orders matching the query. The status
// and provider filters are exact, the keyword is a literal substring over id /
// trade_no / provider_order_id / user_id, and the time field selects which
// timestamp the inclusive from/to day range compares against.
func (s *S) ListOrders(ctx context.Context, q api.PaymentOrderQuery) (api.PaymentOrderPage, error) {
	page, pageSize, err := pagination(q.Page, q.PageSize)
	if err != nil {
		return api.PaymentOrderPage{}, err
	}
	where, args, err := s.ordersWhere(q)
	if err != nil {
		return api.PaymentOrderPage{}, err
	}
	total, err := s.count(ctx, s.sql("SELECT COUNT(*) FROM payment_orders"+whereClause(where)), args)
	if err != nil {
		return api.PaymentOrderPage{}, err
	}
	offset := (page - 1) * pageSize
	dataArgs := append(append([]any{}, args...), pageSize, offset)
	rows, err := s.db.Query(ctx, s.sql(selectPaymentOrderSQL+whereClause(where)+" ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?"), dataArgs...)
	if err != nil {
		return api.PaymentOrderPage{}, err
	}
	defer rows.Close()
	orders := make([]api.PaymentOrder, 0, pageSize)
	for rows.Next() {
		order, scanErr := scanPaymentOrderRow(rows)
		if scanErr != nil {
			return api.PaymentOrderPage{}, scanErr
		}
		orders = append(orders, order)
	}
	if err := rows.Err(); err != nil {
		return api.PaymentOrderPage{}, err
	}
	return api.PaymentOrderPage{Orders: orders, Total: total, Page: page, PageSize: pageSize}, nil
}

// ordersWhere builds the shared payment-order WHERE clause and bound args used
// by both the paged list and the unbounded export.
func (s *S) ordersWhere(q api.PaymentOrderQuery) ([]string, []any, error) {
	where := make([]string, 0, 8)
	args := make([]any, 0, 10)
	if status := strings.TrimSpace(q.Status); status != "" {
		where = append(where, "status = ?")
		args = append(args, status)
	}
	if provider := strings.TrimSpace(q.Provider); provider != "" {
		where = append(where, "provider = ?")
		args = append(args, provider)
	}
	if keyword := strings.TrimSpace(q.Keyword); keyword != "" {
		pattern := "%" + sqldb.EscapeLike(keyword) + "%"
		where = append(where, `(id LIKE ? ESCAPE '\' OR trade_no LIKE ? ESCAPE '\' OR provider_order_id LIKE ? ESCAPE '\' OR user_id LIKE ? ESCAPE '\')`)
		args = append(args, pattern, pattern, pattern, pattern)
	}
	timeField := strings.TrimSpace(q.TimeField)
	if timeField == "" {
		timeField = "created"
	}
	var column string
	switch timeField {
	case "created":
		column = "created_at"
	case "paid":
		column = "paid_at"
	case "credited":
		column = "credited_at"
	default:
		return nil, nil, fmt.Errorf("%w: time_field must be created, paid or credited", api.ErrInvalidRequest)
	}
	from := strings.TrimSpace(q.From)
	to := strings.TrimSpace(q.To)
	if from != "" || to != "" {
		if from != "" && to != "" && from > to {
			return nil, nil, fmt.Errorf("%w: from must not be after to", api.ErrInvalidRequest)
		}
		lower, lowerSet, err := s.dayBound(from)
		if err != nil {
			return nil, nil, err
		}
		var upper string
		upperSet := false
		if to != "" {
			parsedTo, parseErr := parseDay(to)
			if parseErr != nil {
				return nil, nil, parseErr
			}
			upper, upperSet, err = s.dayBound(parsedTo.AddDate(0, 0, 1).Format("2006-01-02"))
			if err != nil {
				return nil, nil, err
			}
		}
		if column != "created_at" {
			// A row without a paid/credited timestamp has no time to range-match.
			where = append(where, column+" <> ''")
		}
		if lowerSet {
			where = append(where, column+" >= ?")
			args = append(args, lower)
		}
		if upperSet {
			// Upper bound is the start of the day after `to`: half-open range.
			where = append(where, column+" < ?")
			args = append(args, upper)
		}
	}
	return where, args, nil
}

// productsWhere builds the product filter shared by the paged list: an exact
// active flag when the caller set one and a literal substring over id / name.
func (s *S) productsWhere(q api.ProductQuery) ([]string, []any) {
	where := make([]string, 0, 2)
	args := make([]any, 0, 3)
	if q.Active != nil {
		where = append(where, "active = ?")
		args = append(args, sqldb.BoolArg(*q.Active, sqldb.DialectOf(s.db)))
	}
	if keyword := strings.TrimSpace(q.Keyword); keyword != "" {
		pattern := "%" + sqldb.EscapeLike(keyword) + "%"
		where = append(where, `(id LIKE ? ESCAPE '\' OR name LIKE ? ESCAPE '\')`)
		args = append(args, pattern, pattern)
	}
	return where, args
}

// ListProducts returns one page of the stored top-up products in a stable
// name-then-id order, with the filtered row count. The list reads the same
// column set and Product DTO as the single-product read and the write routes.
func (s *S) ListProducts(ctx context.Context, q api.ProductQuery) (api.ProductPage, error) {
	page, pageSize, err := pagination(q.Page, q.PageSize)
	if err != nil {
		return api.ProductPage{}, err
	}
	where, args := s.productsWhere(q)
	total, err := s.count(ctx, s.sql("SELECT COUNT(*) FROM topup_products"+whereClause(where)), args)
	if err != nil {
		return api.ProductPage{}, err
	}
	offset := (page - 1) * pageSize
	dataArgs := append(append([]any{}, args...), pageSize, offset)
	rows, err := s.db.Query(ctx, s.sql(selectProductListSQL+whereClause(where)+" ORDER BY name ASC, id ASC LIMIT ? OFFSET ?"), dataArgs...)
	if err != nil {
		return api.ProductPage{}, err
	}
	defer rows.Close()
	products := make([]api.Product, 0, pageSize)
	for rows.Next() {
		product, scanErr := scanProduct(rows)
		if scanErr != nil {
			return api.ProductPage{}, scanErr
		}
		products = append(products, product)
	}
	if err := rows.Err(); err != nil {
		return api.ProductPage{}, err
	}
	return api.ProductPage{Products: products, Total: total, Page: page, PageSize: pageSize}, nil
}

// exportLimit bounds one export query. A non-positive limit asks for the
// probe window (MaxExportRows+1): the extra row lets the records facade refuse
// an over-cap export instead of silently truncating it.
func exportLimit(limit int) int {
	if limit <= 0 {
		return api.MaxExportRows + 1
	}
	return limit
}

// ExportOrders returns at most limit matching orders for CSV export, newest
// first by created_at then id. It shares the paged list's WHERE construction
// and column scan.
func (s *S) ExportOrders(ctx context.Context, q api.PaymentOrderQuery, limit int) ([]api.PaymentOrder, error) {
	where, args, err := s.ordersWhere(q)
	if err != nil {
		return nil, err
	}
	limit = exportLimit(limit)
	rows, err := s.db.Query(ctx, s.sql(selectPaymentOrderSQL+whereClause(where)+" ORDER BY created_at DESC, id DESC LIMIT ?"), append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	orders := make([]api.PaymentOrder, 0)
	for rows.Next() {
		order, scanErr := scanPaymentOrderRow(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		orders = append(orders, order)
	}
	return orders, rows.Err()
}

// reconciliationsWhere builds the run filter shared by the paged list and the
// export: exact status, exact provider, inclusive YYYY-MM-DD day bounds.
func (s *S) reconciliationsWhere(q api.ReconciliationQuery) ([]string, []any, error) {
	where := make([]string, 0, 4)
	args := make([]any, 0, 4)
	if status := strings.TrimSpace(q.Status); status != "" {
		where = append(where, "status = ?")
		args = append(args, status)
	}
	if provider := strings.TrimSpace(q.Provider); provider != "" {
		where = append(where, "provider = ?")
		args = append(args, provider)
	}
	from := strings.TrimSpace(q.From)
	to := strings.TrimSpace(q.To)
	if from != "" {
		if _, err := parseDay(from); err != nil {
			return nil, nil, err
		}
		where = append(where, "day >= ?")
		args = append(args, from)
	}
	if to != "" {
		if _, err := parseDay(to); err != nil {
			return nil, nil, err
		}
		where = append(where, "day <= ?")
		args = append(args, to)
	}
	if from != "" && to != "" && from > to {
		return nil, nil, fmt.Errorf("%w: from must not be after to", api.ErrInvalidRequest)
	}
	return where, args, nil
}

// ListReconciliations returns one page of reconciliation runs, newest day
// first. From/to are inclusive YYYY-MM-DD bounds on the run day.
func (s *S) ListReconciliations(ctx context.Context, q api.ReconciliationQuery) (api.ReconciliationPage, error) {
	page, pageSize, err := pagination(q.Page, q.PageSize)
	if err != nil {
		return api.ReconciliationPage{}, err
	}
	where, args, err := s.reconciliationsWhere(q)
	if err != nil {
		return api.ReconciliationPage{}, err
	}
	total, err := s.count(ctx, s.sql("SELECT COUNT(*) FROM payment_reconciliation_runs"+whereClause(where)), args)
	if err != nil {
		return api.ReconciliationPage{}, err
	}
	offset := (page - 1) * pageSize
	dataArgs := append(append([]any{}, args...), pageSize, offset)
	rows, err := s.db.Query(ctx, s.sql(selectReconciliationRunSQL+whereClause(where)+" ORDER BY day DESC, id DESC LIMIT ? OFFSET ?"), dataArgs...)
	if err != nil {
		return api.ReconciliationPage{}, err
	}
	defer rows.Close()
	runs := make([]api.ReconciliationRun, 0, pageSize)
	for rows.Next() {
		run, scanErr := scanReconciliationRunRow(rows)
		if scanErr != nil {
			return api.ReconciliationPage{}, scanErr
		}
		runs = append(runs, run)
	}
	if err := rows.Err(); err != nil {
		return api.ReconciliationPage{}, err
	}
	return api.ReconciliationPage{Runs: runs, Total: total, Page: page, PageSize: pageSize}, nil
}

// itemsWhere builds the item filter shared by the paged list and the export:
// run_id is required and result is an exact kind filter (empty means all).
func (s *S) itemsWhere(q api.ReconciliationItemQuery) (string, []any, error) {
	runID := strings.TrimSpace(q.RunID)
	if runID == "" {
		return "", nil, fmt.Errorf("%w: run_id is required", api.ErrInvalidRequest)
	}
	where := []string{"run_id = ?"}
	args := []any{runID}
	if result := strings.TrimSpace(q.Result); result != "" {
		where = append(where, "kind = ?")
		args = append(args, result)
	}
	return whereClause(where), args, nil
}

// ListReconciliationItems returns one page of the item rows of one run. Result
// is an exact kind filter (empty means every kind).
func (s *S) ListReconciliationItems(ctx context.Context, q api.ReconciliationItemQuery) (api.ReconciliationItemPage, error) {
	page, pageSize, err := pagination(q.Page, q.PageSize)
	if err != nil {
		return api.ReconciliationItemPage{}, err
	}
	where, args, err := s.itemsWhere(q)
	if err != nil {
		return api.ReconciliationItemPage{}, err
	}
	total, err := s.count(ctx, s.sql("SELECT COUNT(*) FROM payment_reconciliation_items"+where), args)
	if err != nil {
		return api.ReconciliationItemPage{}, err
	}
	offset := (page - 1) * pageSize
	dataArgs := append(append([]any{}, args...), pageSize, offset)
	rows, err := s.db.Query(ctx, s.sql(selectReconciliationItemSQL+where+" ORDER BY created_at ASC, id ASC LIMIT ? OFFSET ?"), dataArgs...)
	if err != nil {
		return api.ReconciliationItemPage{}, err
	}
	defer rows.Close()
	items := make([]api.ReconciliationItem, 0, pageSize)
	for rows.Next() {
		item, scanErr := scanReconciliationItemRow(rows)
		if scanErr != nil {
			return api.ReconciliationItemPage{}, scanErr
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return api.ReconciliationItemPage{}, err
	}
	return api.ReconciliationItemPage{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

// FindReconciliationRun resolves one run header by identity. A missing row is
// the zero ReconciliationRun, so an empty ID tells the caller it does not exist.
func (s *S) FindReconciliationRun(ctx context.Context, runID string) (api.ReconciliationRun, error) {
	rows, err := s.db.Query(ctx, s.sql(selectReconciliationRunSQL+" WHERE id = ?"), strings.TrimSpace(runID))
	if err != nil {
		return api.ReconciliationRun{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		return api.ReconciliationRun{}, rows.Err()
	}
	run, err := scanReconciliationRunRow(rows)
	if err != nil {
		return api.ReconciliationRun{}, err
	}
	return run, rows.Err()
}

// ExportReconciliations returns at most limit matching runs for CSV export,
// newest day first, reusing the paged list's WHERE construction.
func (s *S) ExportReconciliations(ctx context.Context, q api.ReconciliationQuery, limit int) ([]api.ReconciliationRun, error) {
	where, args, err := s.reconciliationsWhere(q)
	if err != nil {
		return nil, err
	}
	limit = exportLimit(limit)
	rows, err := s.db.Query(ctx, s.sql(selectReconciliationRunSQL+whereClause(where)+" ORDER BY day DESC, id DESC LIMIT ?"), append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	runs := make([]api.ReconciliationRun, 0)
	for rows.Next() {
		run, scanErr := scanReconciliationRunRow(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		runs = append(runs, run)
	}
	return runs, rows.Err()
}

// ExportReconciliationItems returns at most limit matching item rows for CSV
// export, in the stored run order, reusing the paged list's WHERE construction.
func (s *S) ExportReconciliationItems(ctx context.Context, q api.ReconciliationItemQuery, limit int) ([]api.ReconciliationItem, error) {
	where, args, err := s.itemsWhere(q)
	if err != nil {
		return nil, err
	}
	limit = exportLimit(limit)
	rows, err := s.db.Query(ctx, s.sql(selectReconciliationItemSQL+where+" ORDER BY created_at ASC, id ASC LIMIT ?"), append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]api.ReconciliationItem, 0)
	for rows.Next() {
		item, scanErr := scanReconciliationItemRow(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// principalIDs trims and de-duplicates the IN lookup batch and refuses a batch
// above the cap instead of building an unbounded statement.
func principalIDs(ids []string) ([]string, error) {
	trimmed := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		trimmed = append(trimmed, id)
	}
	if len(trimmed) > api.MaxPrincipalLookupIDs {
		return nil, fmt.Errorf("%w: principal lookup accepts at most %d ids", api.ErrLimitExceeded, api.MaxPrincipalLookupIDs)
	}
	return trimmed, nil
}

// stringArgs converts a trimmed id batch into the neutral query argument slice.
func stringArgs(ids []string) []any {
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	return args
}

// OrderPrincipalByUserIDs aggregates the collected principal (paid_cents) of
// paid orders grouped by buyer. A buyer with no paid order has no entry; an
// empty batch returns an empty map.
func (s *S) OrderPrincipalByUserIDs(ctx context.Context, userIDs []string) (map[string]int64, error) {
	ids, err := principalIDs(userIDs)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return map[string]int64{}, nil
	}
	rows, err := s.db.Query(ctx, s.sql(
		`SELECT user_id, COALESCE(SUM(paid_cents), 0) FROM payment_orders
		 WHERE status = 'paid' AND user_id IN (`+sqltext.Placeholders(len(ids))+`)
		 GROUP BY user_id`), stringArgs(ids)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]int64, len(ids))
	for rows.Next() {
		var userID string
		var principal int64
		if err := rows.Scan(&userID, &principal); err != nil {
			return nil, err
		}
		out[userID] = principal
	}
	return out, rows.Err()
}

// OrderPrincipalByIDs returns the collected principal (paid_cents) of paid
// orders keyed by order id. An unknown or unpaid order has no entry; an empty
// batch returns an empty map.
func (s *S) OrderPrincipalByIDs(ctx context.Context, orderIDs []string) (map[string]int64, error) {
	ids, err := principalIDs(orderIDs)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return map[string]int64{}, nil
	}
	rows, err := s.db.Query(ctx, s.sql(
		`SELECT id, paid_cents FROM payment_orders
		 WHERE status = 'paid' AND id IN (`+sqltext.Placeholders(len(ids))+`)`), stringArgs(ids)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]int64, len(ids))
	for rows.Next() {
		var orderID string
		var principal int64
		if err := rows.Scan(&orderID, &principal); err != nil {
			return nil, err
		}
		out[orderID] = principal
	}
	return out, rows.Err()
}

const (
	selectReconciliationRunSQL = `SELECT id, day, provider, status, checked, mismatched, attempt_count,
	started_at, lease_expires_at, finished_at, failure_code, failure_summary, created_at
	FROM payment_reconciliation_runs`

	selectReconciliationItemSQL = `SELECT id, run_id, payment_order_id, kind, detail, created_at
	FROM payment_reconciliation_items`
)

func scanReconciliationRunRow(rows Rows) (api.ReconciliationRun, error) {
	var (
		run                       api.ReconciliationRun
		startedAt, leaseExpiresAt string
		finishedAt, createdAt     string
	)
	if err := rows.Scan(&run.ID, &run.Day, &run.Provider, &run.Status, &run.Checked, &run.Mismatched,
		&run.AttemptCount, &startedAt, &leaseExpiresAt, &finishedAt, &run.FailureCode, &run.FailureSummary, &createdAt); err != nil {
		return api.ReconciliationRun{}, err
	}
	var err error
	if run.StartedAt, err = sqldb.ParseTimeText(startedAt); err != nil {
		return api.ReconciliationRun{}, err
	}
	if run.LeaseExpiresAt, err = sqldb.ParseTimeText(leaseExpiresAt); err != nil {
		return api.ReconciliationRun{}, err
	}
	if run.FinishedAt, err = sqldb.ParseTimeText(finishedAt); err != nil {
		return api.ReconciliationRun{}, err
	}
	if run.CreatedAt, err = sqldb.ParseTimeText(createdAt); err != nil {
		return api.ReconciliationRun{}, err
	}
	return run, nil
}

func scanReconciliationItemRow(rows Rows) (api.ReconciliationItem, error) {
	var (
		item            api.ReconciliationItem
		createdAtString string
	)
	if err := rows.Scan(&item.ID, &item.RunID, &item.PaymentOrderID, &item.Kind, &item.Detail, &createdAtString); err != nil {
		return api.ReconciliationItem{}, err
	}
	createdAt, err := sqldb.ParseTimeText(createdAtString)
	if err != nil {
		return api.ReconciliationItem{}, err
	}
	item.CreatedAt = createdAt
	return item, nil
}

// pagination normalizes a page/page_size pair and rejects out-of-range values
// with ErrInvalidRequest.
func pagination(page, pageSize int) (int, int, error) {
	if page < 0 {
		return 0, 0, fmt.Errorf("%w: page must be positive", api.ErrInvalidRequest)
	}
	if page == 0 {
		page = 1
	}
	if pageSize < 0 || pageSize > api.MaxPageSize {
		return 0, 0, fmt.Errorf("%w: page_size must be between 1 and %d", api.ErrInvalidRequest, api.MaxPageSize)
	}
	if pageSize == 0 {
		pageSize = api.DefaultPageSize
	}
	return page, pageSize, nil
}

// parseDay validates one YYYY-MM-DD calendar day.
func parseDay(day string) (time.Time, error) {
	parsed, err := time.Parse("2006-01-02", day)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: date must be YYYY-MM-DD", api.ErrInvalidRequest)
	}
	return parsed, nil
}

// dayBound renders the fixed-width UTC lower bound of one business day in the
// store's configured Location (the day after `to` for the upper bound callers
// shift themselves). An empty day reports set=false.
func (s *S) dayBound(day string) (bound string, set bool, err error) {
	if day == "" {
		return "", false, nil
	}
	if _, err := parseDay(day); err != nil {
		return "", false, err
	}
	location := s.location
	if location == nil {
		location = time.UTC
	}
	parsed, err := time.ParseInLocation("2006-01-02", day, location)
	if err != nil {
		return "", false, fmt.Errorf("%w: date must be YYYY-MM-DD", api.ErrInvalidRequest)
	}
	return parsed.UTC().Format(fixedUTCFormat), true, nil
}

func whereClause(conditions []string) string {
	if len(conditions) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(conditions, " AND ")
}
