package store

// Administrator read queries of the billing store: the cross-user ledger page,
// the redeem batch list and the single-code list of one batch. Every value is
// a bound parameter; the capability's records subpackage validates the caller
// query first and this file guards the column mapping, status vocabulary and
// date bounds again so an unvalidated caller cannot reach malformed input.

import (
	"context"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/billing/api"
	"bashart/backend/capability/billing/store/internal/query"
)

// fixedUTCFormat is the fixed-width bound layout of the created_at TEXT
// columns: lexical range comparison then matches chronological order for
// variable-width RFC3339Nano stored values (same rule as the payment store).
const fixedUTCFormat = "2006-01-02T15:04:05.000000000Z"

const redeemBatchSelectSQL = `SELECT b.id, b.created_by, b.code_count, b.amount_microcredits, b.note, b.created_at,
	COALESCE(SUM(CASE WHEN c.redeemed_by <> '' THEN 1 ELSE 0 END), 0) AS redeemed_count
	FROM redeem_batches b LEFT JOIN redeem_codes c ON c.batch_id = b.id
	GROUP BY b.id, b.created_by, b.code_count, b.amount_microcredits, b.note, b.created_at`

const redeemBatchRedeemedExpr = `COALESCE(SUM(CASE WHEN c.redeemed_by <> '' THEN 1 ELSE 0 END), 0)`

// EntriesAll pages the ledger across every user newest first by created_at then
// id, filtered by user, entry types and inclusive created_at day bounds.
func (s *S) EntriesAll(ctx context.Context, filter api.LedgerFilter, limit, offset int) ([]api.LedgerEntry, int64, error) {
	limit, offset, err := normalizeAdminLimit(limit, offset)
	if err != nil {
		return nil, 0, err
	}
	conditions := make([]string, 0, 4)
	args := make([]any, 0, 8)
	if userID := strings.TrimSpace(filter.UserID); userID != "" {
		conditions = append(conditions, "user_id = ?")
		args = append(args, userID)
	}
	if len(filter.EntryTypes) > 0 {
		clause, _ := query.In("entry_type", len(filter.EntryTypes))
		conditions = append(conditions, clause)
		args = append(args, query.AnyArgs(filter.EntryTypes)...)
	}
	from := strings.TrimSpace(filter.FromDay)
	to := strings.TrimSpace(filter.ToDay)
	if from != "" || to != "" {
		if from != "" && to != "" && from > to {
			return nil, 0, fmt.Errorf("%w: from must not be after to", api.ErrInvalidRequest)
		}
		lower, lowerSet, err := s.dayBound(from)
		if err != nil {
			return nil, 0, err
		}
		if lowerSet {
			conditions = append(conditions, "created_at >= ?")
			args = append(args, lower)
		}
		if to != "" {
			upper, upperSet, err := s.dayBound(nextDay(to))
			if err != nil {
				return nil, 0, err
			}
			if upperSet {
				// Upper bound is the start of the day after `to`: half-open range.
				conditions = append(conditions, "created_at < ?")
				args = append(args, upper)
			}
		}
	}
	where := whereSQL(conditions)
	total, err := s.count(ctx, s.sql("SELECT COUNT(*) FROM credit_ledger_entries"+where), args)
	if err != nil {
		return nil, 0, err
	}
	pageArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.db.Query(ctx, s.sql(selectEntriesSQL+where+" ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?"), pageArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := make([]api.LedgerEntry, 0, limit)
	for rows.Next() {
		entry, scanErr := scanLedgerEntryRow(rows)
		if scanErr != nil {
			return nil, 0, scanErr
		}
		out = append(out, entry)
	}
	return out, total, rows.Err()
}

// ListRedeemBatches pages redeem batches newest first with the redeemed code
// count and the derived status (redeemed when redeemed == total).
func (s *S) ListRedeemBatches(ctx context.Context, status string, limit, offset int) ([]api.RedeemBatch, int64, error) {
	limit, offset, err := normalizeAdminLimit(limit, offset)
	if err != nil {
		return nil, 0, err
	}
	var having string
	switch strings.TrimSpace(status) {
	case "":
	case api.RedeemBatchRedeemed:
		having = " HAVING " + redeemBatchRedeemedExpr + " = b.code_count"
	case api.RedeemBatchActive:
		having = " HAVING " + redeemBatchRedeemedExpr + " <> b.code_count"
	default:
		return nil, 0, fmt.Errorf("%w: status must be active or redeemed", api.ErrInvalidRequest)
	}
	total, err := s.count(ctx, s.sql("SELECT COUNT(*) FROM ("+redeemBatchSelectSQL+having+") counted"), nil)
	if err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(ctx, s.sql(redeemBatchSelectSQL+having+" ORDER BY b.created_at DESC, b.id DESC LIMIT ? OFFSET ?"), limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := make([]api.RedeemBatch, 0, limit)
	for rows.Next() {
		batch, scanErr := scanRedeemBatchRow(rows)
		if scanErr != nil {
			return nil, 0, scanErr
		}
		out = append(out, batch)
	}
	return out, total, rows.Err()
}

// ListRedeemCodes pages the codes of one batch newest first; status filters on
// the derived code status (redeemed_by <> ” is redeemed).
func (s *S) ListRedeemCodes(ctx context.Context, batchID, status string, limit, offset int) ([]api.RedeemCode, int64, error) {
	limit, offset, err := normalizeAdminLimit(limit, offset)
	if err != nil {
		return nil, 0, err
	}
	batchID = strings.TrimSpace(batchID)
	if batchID == "" {
		return nil, 0, fmt.Errorf("%w: batch_id is required", api.ErrInvalidRequest)
	}
	conditions := []string{"batch_id = ?"}
	args := []any{batchID}
	switch strings.TrimSpace(status) {
	case "":
	case api.RedeemCodeRedeemed:
		conditions = append(conditions, "redeemed_by <> ''")
	case api.RedeemCodeUnredeemed:
		conditions = append(conditions, "redeemed_by = ''")
	default:
		return nil, 0, fmt.Errorf("%w: status must be redeemed or unredeemed", api.ErrInvalidRequest)
	}
	where := whereSQL(conditions)
	total, err := s.count(ctx, s.sql("SELECT COUNT(*) FROM redeem_codes"+where), args)
	if err != nil {
		return nil, 0, err
	}
	pageArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.db.Query(ctx, s.sql(`SELECT id, batch_id, code, amount_microcredits, redeemed_by, COALESCE(redeemed_at, ''), created_at
	FROM redeem_codes`+where+" ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?"), pageArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := make([]api.RedeemCode, 0, limit)
	for rows.Next() {
		code, scanErr := scanRedeemCodeRow(rows)
		if scanErr != nil {
			return nil, 0, scanErr
		}
		out = append(out, code)
	}
	return out, total, rows.Err()
}

// normalizeAdminLimit guards the port again: a page size above MaxPageSize or
// a negative offset is an invalid request, zero takes the default size.
func normalizeAdminLimit(limit, offset int) (int, int, error) {
	if limit < 0 || limit > api.MaxPageSize {
		return 0, 0, fmt.Errorf("%w: page_size must be between 1 and %d", api.ErrInvalidRequest, api.MaxPageSize)
	}
	if limit == 0 {
		limit = api.DefaultPageSize
	}
	if offset < 0 {
		return 0, 0, fmt.Errorf("%w: offset must not be negative", api.ErrInvalidRequest)
	}
	return limit, offset, nil
}

// parseDay validates one YYYY-MM-DD calendar day.
func parseDay(day string) (time.Time, error) {
	parsed, err := time.Parse("2006-01-02", day)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: date must be YYYY-MM-DD", api.ErrInvalidRequest)
	}
	return parsed, nil
}

func nextDay(day string) string {
	parsed, err := parseDay(day)
	if err != nil {
		return day
	}
	return parsed.AddDate(0, 0, 1).Format("2006-01-02")
}

// dayBound renders the fixed-width UTC lower bound of one business day in the
// store's configured Location. An empty day reports set=false.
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

func whereSQL(conditions []string) string {
	if len(conditions) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(conditions, " AND ")
}

func scanLedgerEntryRow(rows Rows) (api.LedgerEntry, error) {
	var (
		entry                    api.LedgerEntry
		amount, available, res   int64
		availableDelta, resDelta int64
		created                  string
	)
	if err := rows.Scan(&entry.ID, &entry.UserID, &entry.EntryType, &amount, &available, &res,
		&entry.ReferenceKey, &entry.OrderID, &entry.ActorUserID, &entry.Memo, &created,
		&availableDelta, &resDelta); err != nil {
		return api.LedgerEntry{}, err
	}
	entry.AmountMicrocredits = query.FromInt64(amount)
	entry.AvailableAfterMicrocredits = query.FromInt64(available)
	entry.ReservedAfterMicrocredits = query.FromInt64(res)
	entry.AvailableDeltaMicrocredits = query.FromInt64(availableDelta)
	entry.ReservedDeltaMicrocredits = query.FromInt64(resDelta)
	parsed, err := query.ParseTime(created)
	if err != nil {
		return api.LedgerEntry{}, err
	}
	entry.CreatedAt = parsed
	return entry, nil
}

func scanRedeemBatchRow(rows Rows) (api.RedeemBatch, error) {
	var (
		batch    api.RedeemBatch
		amount   int64
		created  string
		redeemed int64
	)
	if err := rows.Scan(&batch.ID, &batch.CreatedBy, &batch.Count, &amount, &batch.Note, &created, &redeemed); err != nil {
		return api.RedeemBatch{}, err
	}
	batch.Microcredits = query.FromInt64(amount)
	parsed, err := query.ParseTime(created)
	if err != nil {
		return api.RedeemBatch{}, err
	}
	batch.CreatedAt = parsed
	batch.RedeemedCount = int(redeemed)
	batch.Status = api.RedeemBatchActive
	if batch.RedeemedCount == batch.Count {
		batch.Status = api.RedeemBatchRedeemed
	}
	return batch, nil
}

func scanRedeemCodeRow(rows Rows) (api.RedeemCode, error) {
	var (
		code       api.RedeemCode
		amount     int64
		redeemedAt string
		created    string
	)
	if err := rows.Scan(&code.ID, &code.BatchID, &code.Code, &amount, &code.RedeemedBy, &redeemedAt, &created); err != nil {
		return api.RedeemCode{}, err
	}
	code.AmountMicrocredits = query.FromInt64(amount)
	parsedRedeemed, err := query.ParseTime(redeemedAt)
	if err != nil {
		return api.RedeemCode{}, err
	}
	code.RedeemedAt = parsedRedeemed
	parsedCreated, err := query.ParseTime(created)
	if err != nil {
		return api.RedeemCode{}, err
	}
	code.CreatedAt = parsedCreated
	code.Status = api.RedeemCodeUnredeemed
	if code.RedeemedBy != "" {
		code.Status = api.RedeemCodeRedeemed
	}
	return code, nil
}
