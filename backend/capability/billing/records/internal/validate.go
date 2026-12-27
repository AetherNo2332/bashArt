// Package internal holds the pure query validation of the billing
// administrator reads: pagination defaults and bounds, the derived redeem
// status vocabulary, YYYY-MM-DD day validation and error classification. No
// port, no IO.
package internal

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/billing/api"
)

const dateLayout = "2006-01-02"

// maxOrderIDs is the hard cap on normalized order IDs in one batch read.
const maxOrderIDs = 100

// NormalizeLedgerQuery trims the filters, validates the inclusive from/to day
// range and fills the pagination defaults. Every invalid combination is
// api.ErrInvalidRequest.
func NormalizeLedgerQuery(query api.LedgerQuery) (api.LedgerQuery, error) {
	query.UserID = strings.TrimSpace(query.UserID)
	query.EntryType = strings.TrimSpace(query.EntryType)
	from, to, err := normalizeRange(query.From, query.To)
	if err != nil {
		return api.LedgerQuery{}, err
	}
	query.From, query.To = from, to
	page, pageSize, err := normalizePage(query.Page, query.PageSize)
	if err != nil {
		return api.LedgerQuery{}, err
	}
	query.Page, query.PageSize = page, pageSize
	return query, nil
}

// NormalizeRedeemBatchQuery validates the derived status filter ("active",
// "redeemed", "disabled" or "expired", empty means all) and trims the keyword
// substring, then fills the pagination defaults.
func NormalizeRedeemBatchQuery(query api.RedeemBatchQuery) (api.RedeemBatchQuery, error) {
	query.Status = strings.TrimSpace(query.Status)
	switch query.Status {
	case "", api.RedeemBatchActive, api.RedeemBatchRedeemed, api.RedeemBatchDisabled, api.RedeemBatchExpired:
	default:
		return api.RedeemBatchQuery{}, Invalid("billing: status must be active, redeemed, disabled or expired")
	}
	query.Keyword = strings.TrimSpace(query.Keyword)
	page, pageSize, err := normalizePage(query.Page, query.PageSize)
	if err != nil {
		return api.RedeemBatchQuery{}, err
	}
	query.Page, query.PageSize = page, pageSize
	return query, nil
}

// NormalizeRedeemCodeQuery validates the code status filter ("redeemed" or
// "unredeemed", empty means all), trims the keyword substring and fills the
// pagination defaults.
func NormalizeRedeemCodeQuery(query api.RedeemCodeQuery) (api.RedeemCodeQuery, error) {
	query.Status = strings.TrimSpace(query.Status)
	switch query.Status {
	case "", api.RedeemCodeRedeemed, api.RedeemCodeUnredeemed:
	default:
		return api.RedeemCodeQuery{}, Invalid("billing: status must be redeemed or unredeemed")
	}
	query.Keyword = strings.TrimSpace(query.Keyword)
	page, pageSize, err := normalizePage(query.Page, query.PageSize)
	if err != nil {
		return api.RedeemCodeQuery{}, err
	}
	query.Page, query.PageSize = page, pageSize
	return query, nil
}

// NormalizeBatchID requires the batch id path value.
func NormalizeBatchID(batchID string) (string, error) {
	trimmed := strings.TrimSpace(batchID)
	if trimmed == "" {
		return "", Invalid("billing: batch_id is required")
	}
	return trimmed, nil
}

// NormalizeOrderQuery trims the order list filters, validates the inclusive
// from/to day range and fills the pagination defaults.
func NormalizeOrderQuery(query api.BillingOrderQuery) (api.BillingOrderQuery, error) {
	query.UserID = strings.TrimSpace(query.UserID)
	query.Capability = strings.TrimSpace(query.Capability)
	query.Status = strings.TrimSpace(query.Status)
	query.Keyword = strings.TrimSpace(query.Keyword)
	from, to, err := normalizeRange(query.From, query.To)
	if err != nil {
		return api.BillingOrderQuery{}, err
	}
	query.From, query.To = from, to
	page, pageSize, err := normalizePage(query.Page, query.PageSize)
	if err != nil {
		return api.BillingOrderQuery{}, err
	}
	query.Page, query.PageSize = page, pageSize
	return query, nil
}

// NormalizeMetricsQuery trims the capability filter and validates the inclusive
// from/to day range. The metrics overview has no pagination: it aggregates the
// matched rows on read.
func NormalizeMetricsQuery(query api.OrderMetricsQuery) (api.OrderMetricsQuery, error) {
	query.Capability = strings.TrimSpace(query.Capability)
	from, to, err := normalizeRange(query.From, query.To)
	if err != nil {
		return api.OrderMetricsQuery{}, err
	}
	query.From, query.To = from, to
	return query, nil
}

// NormalizeOrderIDs trims the order IDs, drops blanks, deduplicates and caps
// them before the batch read. An oversized list is an ErrInvalidRequest.
func NormalizeOrderIDs(ids []string) ([]string, error) {
	out := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	if len(out) > maxOrderIDs {
		return nil, Invalid("billing: too many order IDs (max %d)", maxOrderIDs)
	}
	return out, nil
}

func normalizePage(page, pageSize int) (int, int, error) {
	if page < 0 {
		return 0, 0, Invalid("billing: page must be positive")
	}
	if page == 0 {
		page = 1
	}
	if pageSize < 0 || pageSize > api.MaxPageSize {
		return 0, 0, Invalid("billing: page_size must be between 1 and %d", api.MaxPageSize)
	}
	if pageSize == 0 {
		pageSize = api.DefaultPageSize
	}
	return page, pageSize, nil
}

func normalizeRange(from, to string) (string, string, error) {
	from, to = strings.TrimSpace(from), strings.TrimSpace(to)
	var fromDay, toDay time.Time
	var err error
	if from != "" {
		if fromDay, err = parseDay(from); err != nil {
			return "", "", err
		}
	}
	if to != "" {
		if toDay, err = parseDay(to); err != nil {
			return "", "", err
		}
	}
	if from != "" && to != "" && fromDay.After(toDay) {
		return "", "", Invalid("billing: from must not be after to")
	}
	return from, to, nil
}

// parseDay validates one YYYY-MM-DD calendar day.
func parseDay(day string) (time.Time, error) {
	parsed, err := time.Parse(dateLayout, day)
	if err != nil {
		return time.Time{}, Invalid("billing: date must be YYYY-MM-DD")
	}
	return parsed, nil
}

// Invalid classifies a caller mistake.
func Invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrInvalidRequest, fmt.Sprintf(format, args...))
}

// StoreError wraps a persistence failure in the capability's own sentinel so
// callers never parse SQL driver strings.
func StoreError(err error) error {
	if err == nil {
		return nil
	}
	for _, sentinel := range []error{
		api.ErrStoreUnavailable, api.ErrInvalidRequest, api.ErrLimitExceeded,
		api.ErrNotFound, api.ErrIllegalTransition, api.ErrRefundExceeds,
		api.ErrInsufficientCredits,
	} {
		if errors.Is(err, sentinel) {
			return err
		}
	}
	return fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
}
