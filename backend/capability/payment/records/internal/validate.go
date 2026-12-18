// Package internal holds the pure query validation of payment admin reads:
// pagination defaults and bounds, the time_field vocabulary, YYYY-MM-DD day
// validation and error classification. No port, no IO.
package internal

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/payment/api"
)

const dateLayout = "2006-01-02"

// NormalizeOrderQuery validates the order list query and fills its defaults:
// page 1, default page size, time_field "created". Every invalid combination
// is api.ErrInvalidRequest.
func NormalizeOrderQuery(query api.OrderQuery) (api.OrderQuery, error) {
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
		return api.OrderQuery{}, Invalid("payment: time_field must be created, paid or credited")
	}
	page, pageSize, err := normalizePage(query.Page, query.PageSize)
	if err != nil {
		return api.OrderQuery{}, err
	}
	query.Page, query.PageSize = page, pageSize
	from, to, err := normalizeRange(query.From, query.To)
	if err != nil {
		return api.OrderQuery{}, err
	}
	query.From, query.To = from, to
	return query, nil
}

// NormalizeReconciliationQuery validates the reconciliation run list query.
func NormalizeReconciliationQuery(query api.ReconciliationQuery) (api.ReconciliationQuery, error) {
	query.Status = strings.TrimSpace(query.Status)
	page, pageSize, err := normalizePage(query.Page, query.PageSize)
	if err != nil {
		return api.ReconciliationQuery{}, err
	}
	query.Page, query.PageSize = page, pageSize
	from, to, err := normalizeRange(query.From, query.To)
	if err != nil {
		return api.ReconciliationQuery{}, err
	}
	query.From, query.To = from, to
	return query, nil
}

// NormalizeReconciliationItemQuery validates the item list query: run_id is
// required and result is the exact kind filter (empty means all kinds).
func NormalizeReconciliationItemQuery(query api.ReconciliationItemQuery) (api.ReconciliationItemQuery, error) {
	query.RunID = strings.TrimSpace(query.RunID)
	if query.RunID == "" {
		return api.ReconciliationItemQuery{}, Invalid("payment: run_id is required")
	}
	query.Result = strings.TrimSpace(query.Result)
	page, pageSize, err := normalizePage(query.Page, query.PageSize)
	if err != nil {
		return api.ReconciliationItemQuery{}, err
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
