// Package internal holds the pure query validation of payment admin reads and
// exports: pagination defaults and bounds, the time_field vocabulary,
// YYYY-MM-DD day validation, export normalization and error classification. No
// port, no IO.
package internal

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/payment/api"
)

const dateLayout = "2006-01-02"

// RunStatusDone is the terminal status a run must hold before its item rows are
// exported. A running or failed run keeps its rows unreadable through the
// item export, which returns IllegalTransition.
const RunStatusDone = api.ReconciliationStatusDone

// NormalizeOrderQuery validates the order list query and fills its defaults:
// page 1, default page size, time_field "created". Every invalid combination
// is api.ErrInvalidRequest.
func NormalizeOrderQuery(query api.PaymentOrderQuery) (api.PaymentOrderQuery, error) {
	query, err := normalizeOrderFilters(query)
	if err != nil {
		return api.PaymentOrderQuery{}, err
	}
	page, pageSize, err := normalizePage(query.Page, query.PageSize)
	if err != nil {
		return api.PaymentOrderQuery{}, err
	}
	query.Page, query.PageSize = page, pageSize
	return query, nil
}

// NormalizeOrderExport validates the order export query with the same filters
// as the list but without pagination: page and page_size are ignored, never
// validated or forwarded.
func NormalizeOrderExport(query api.PaymentOrderQuery) (api.PaymentOrderQuery, error) {
	query, err := normalizeOrderFilters(query)
	if err != nil {
		return api.PaymentOrderQuery{}, err
	}
	query.Page, query.PageSize = 0, 0
	return query, nil
}

// normalizeOrderFilters is the one validation of the order filter fields shared
// by the paged list and the export.
func normalizeOrderFilters(query api.PaymentOrderQuery) (api.PaymentOrderQuery, error) {
	query.Status = strings.TrimSpace(query.Status)
	query.Keyword = strings.TrimSpace(query.Keyword)
	query.Provider = strings.TrimSpace(query.Provider)
	query.TimeField = strings.TrimSpace(query.TimeField)
	if query.TimeField == "" {
		query.TimeField = "created"
	}
	switch query.TimeField {
	case "created", "paid", "credited":
	default:
		return api.PaymentOrderQuery{}, Invalid("payment: time_field must be created, paid or credited")
	}
	from, to, err := normalizeRange(query.From, query.To)
	if err != nil {
		return api.PaymentOrderQuery{}, err
	}
	query.From, query.To = from, to
	return query, nil
}

// NormalizeReconciliationQuery validates the reconciliation run list query.
func NormalizeReconciliationQuery(query api.ReconciliationQuery) (api.ReconciliationQuery, error) {
	query, err := normalizeReconciliationFilters(query)
	if err != nil {
		return api.ReconciliationQuery{}, err
	}
	page, pageSize, err := normalizePage(query.Page, query.PageSize)
	if err != nil {
		return api.ReconciliationQuery{}, err
	}
	query.Page, query.PageSize = page, pageSize
	return query, nil
}

// NormalizeReconciliationExport validates the reconciliation run export query:
// the list filters without pagination, so page and page_size are ignored.
func NormalizeReconciliationExport(query api.ReconciliationQuery) (api.ReconciliationQuery, error) {
	query, err := normalizeReconciliationFilters(query)
	if err != nil {
		return api.ReconciliationQuery{}, err
	}
	query.Page, query.PageSize = 0, 0
	return query, nil
}

// normalizeReconciliationFilters is the one validation of the run filter fields
// shared by the paged list and the export.
func normalizeReconciliationFilters(query api.ReconciliationQuery) (api.ReconciliationQuery, error) {
	query.Status = strings.TrimSpace(query.Status)
	if query.Status != "" && !knownReconciliationStatus(query.Status) {
		return api.ReconciliationQuery{}, Invalid("payment: status must be running, done or failed")
	}
	query.Provider = strings.TrimSpace(query.Provider)
	from, to, err := normalizeRange(query.From, query.To)
	if err != nil {
		return api.ReconciliationQuery{}, err
	}
	query.From, query.To = from, to
	return query, nil
}

// knownReconciliationStatus reports whether v is one of the persisted run
// statuses. The empty string is unknown: an empty filter means every status at
// the query layer, but an empty status is not a vocabulary entry. The api
// constants stay the single source of truth; this membership check is read-side
// validation that lives with the records facade.
func knownReconciliationStatus(v string) bool {
	for _, status := range []string{
		api.ReconciliationStatusRunning, api.ReconciliationStatusDone, api.ReconciliationStatusFailed,
	} {
		if status == v {
			return true
		}
	}
	return false
}

// knownResultKind reports whether v is one of the persisted reconciliation
// kinds. The empty string is unknown: an empty filter means all kinds at the
// query layer, but an empty item kind is not a vocabulary entry.
func knownResultKind(v string) bool {
	for _, kind := range []api.ResultKind{
		api.ResultKindMatched,
		api.ResultKindMissingOrder,
		api.ResultKindMissingLocal,
		api.ResultKindMissingCredit,
		api.ResultKindAmountMismatch,
		api.ResultKindCurrencyMismatch,
		api.ResultKindTradeNoMismatch,
		api.ResultKindStatusMismatch,
	} {
		if string(kind) == v {
			return true
		}
	}
	return false
}

// NormalizeReconciliationItemQuery validates the item list query: run_id is
// required and result is the exact kind filter (empty means all kinds).
func NormalizeReconciliationItemQuery(query api.ReconciliationItemQuery) (api.ReconciliationItemQuery, error) {
	query, err := normalizeItemFilters(query)
	if err != nil {
		return api.ReconciliationItemQuery{}, err
	}
	page, pageSize, err := normalizePage(query.Page, query.PageSize)
	if err != nil {
		return api.ReconciliationItemQuery{}, err
	}
	query.Page, query.PageSize = page, pageSize
	return query, nil
}

// NormalizeReconciliationItemExport validates the item export query: run_id is
// required, result is the exact kind filter and pagination is ignored. The
// result kind is passed through exactly; no second kind vocabulary lives here.
func NormalizeReconciliationItemExport(query api.ReconciliationItemQuery) (api.ReconciliationItemQuery, error) {
	query, err := normalizeItemFilters(query)
	if err != nil {
		return api.ReconciliationItemQuery{}, err
	}
	query.Page, query.PageSize = 0, 0
	return query, nil
}

// normalizeItemFilters is the one validation of the item filter fields shared
// by the paged list and the export.
func normalizeItemFilters(query api.ReconciliationItemQuery) (api.ReconciliationItemQuery, error) {
	query.RunID = strings.TrimSpace(query.RunID)
	if query.RunID == "" {
		return api.ReconciliationItemQuery{}, Invalid("payment: run_id is required")
	}
	result := strings.TrimSpace(query.Result)
	if result != "" && !knownResultKind(result) {
		return api.ReconciliationItemQuery{}, Invalid("payment: result must be a known reconciliation kind")
	}
	query.Result = result
	return query, nil
}

// NormalizeProductQuery validates the administrator product list query: the
// keyword is trimmed and the pagination defaults and bounds are applied.
func NormalizeProductQuery(query api.ProductQuery) (api.ProductQuery, error) {
	query.Keyword = strings.TrimSpace(query.Keyword)
	page, pageSize, err := normalizePage(query.Page, query.PageSize)
	if err != nil {
		return api.ProductQuery{}, err
	}
	query.Page, query.PageSize = page, pageSize
	return query, nil
}

func normalizePage(page, pageSize int) (int, int, error) {
	if page < 0 {
		return 0, 0, Invalid("payment: page must be positive")
	}
	if page == 0 {
		page = 1
	}
	if pageSize < 0 || pageSize > api.MaxPageSize {
		return 0, 0, Invalid("payment: page_size must be between 1 and %d", api.MaxPageSize)
	}
	if pageSize == 0 {
		pageSize = api.DefaultPageSize
	}
	return page, pageSize, nil
}

func normalizeRange(from, to string) (string, string, error) {
	from = strings.TrimSpace(from)
	to = strings.TrimSpace(to)
	if from != "" {
		if err := validateDay(from); err != nil {
			return "", "", err
		}
	}
	if to != "" {
		if err := validateDay(to); err != nil {
			return "", "", err
		}
	}
	if from != "" && to != "" && from > to {
		return "", "", Invalid("payment: from must not be after to")
	}
	return from, to, nil
}

func validateDay(day string) error {
	parsed, err := time.Parse(dateLayout, day)
	if err != nil || parsed.IsZero() {
		return Invalid("payment: date must be YYYY-MM-DD")
	}
	return nil
}

// Invalid classifies a caller mistake.
func Invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrInvalidRequest, fmt.Sprintf(format, args...))
}

// LimitExceeded classifies an export that matches more than MaxExportRows.
func LimitExceeded(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrLimitExceeded, fmt.Sprintf(format, args...))
}

// NotFound classifies an unknown object named by an export request.
func NotFound(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrNotFound, fmt.Sprintf(format, args...))
}

// IllegalTransition classifies an object whose stored state refuses the read
// (a reconciliation run that is not done).
func IllegalTransition(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrIllegalTransition, fmt.Sprintf(format, args...))
}

// StoreError wraps a persistence failure in the capability's own sentinel;
// an error that already carries a classified payment sentinel is returned as is.
func StoreError(err error) error {
	if err == nil {
		return nil
	}
	for _, sentinel := range []error{
		api.ErrStoreUnavailable, api.ErrInvalidRequest, api.ErrLimitExceeded,
		api.ErrNotFound, api.ErrIllegalTransition, api.ErrSignatureInvalid,
	} {
		if errors.Is(err, sentinel) {
			return err
		}
	}
	return fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
}
