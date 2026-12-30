package store

import (
	"context"
	"strings"

	"bashart/backend/capability/channeladmin/api"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
)

const (
	callLogDefaultPageSize = 20
	callLogMaxPageSize     = 200
)

// callLogSelect is the projection shared by list / detail reads. It never
// touches request or response bodies: those are not persisted.
const callLogSelect = `SELECT id, user_id, trace_id, request_id, channel_id, task_id,
	provider_request_id, capability, protocol, model, operation, method, endpoint_path,
	status, http_status, latency_ms, error_summary, billing_order_id, created_at
	FROM api_call_logs`

// callLogFilter accumulates the WHERE predicates and bound args shared by the
// list, count and stats queries.
type callLogFilter struct {
	where []string
	args  []any
}

func (f *callLogFilter) add(cond string, arg any) {
	f.where = append(f.where, cond)
	f.args = append(f.args, arg)
}

// buildCallLogQuery translates the public query into portable WHERE clauses.
// Keyword matches the identity / routing / error text columns, never secrets.
func buildCallLogQuery(in api.CallLogQuery) callLogFilter {
	f := callLogFilter{}
	if strings.TrimSpace(in.UserID) != "" {
		f.add("user_id = ?", strings.TrimSpace(in.UserID))
	}
	if strings.TrimSpace(in.ChannelID) != "" {
		f.add("channel_id = ?", strings.TrimSpace(in.ChannelID))
	}
	if strings.TrimSpace(in.Model) != "" {
		f.add("model = ?", strings.TrimSpace(in.Model))
	}
	if strings.TrimSpace(in.Capability) != "" {
		f.add("capability = ?", strings.TrimSpace(in.Capability))
	}
	if strings.TrimSpace(in.Status) != "" {
		f.add("status = ?", strings.TrimSpace(in.Status))
	}
	if strings.TrimSpace(string(in.Operation)) != "" {
		f.add("operation = ?", in.Operation)
	}
	if !in.From.IsZero() {
		f.add("created_at >= ?", ts(in.From))
	}
	if !in.To.IsZero() {
		f.add("created_at <= ?", ts(in.To))
	}
	if keyword := strings.TrimSpace(in.Keyword); keyword != "" {
		like := "%" + sqldb.EscapeLike(keyword) + "%"
		f.where = append(f.where, `(user_id LIKE ? ESCAPE '\' OR channel_id LIKE ? ESCAPE '\' OR model LIKE ? ESCAPE '\' OR request_id LIKE ? ESCAPE '\' OR task_id LIKE ? ESCAPE '\' OR provider_request_id LIKE ? ESCAPE '\' OR endpoint_path LIKE ? ESCAPE '\' OR error_summary LIKE ? ESCAPE '\')`)
		f.args = append(f.args, like, like, like, like, like, like, like, like)
	}
	return f
}

func (f callLogFilter) clause() string {
	if len(f.where) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(f.where, " AND ")
}

// CallLogs returns one filtered page of call logs, newest-first, with the
// total filtered row count.
func (s *S) CallLogs(ctx context.Context, filter api.CallLogQuery) ([]api.ApiCallLog, int64, error) {
	f := buildCallLogQuery(filter)
	page, pageSize := normalizePage(filter.Page, filter.PageSize)

	countRow, err := s.query(ctx, `SELECT COUNT(*)`+callLogFrom()+f.clause(), f.args...)
	if err != nil {
		return nil, 0, err
	}
	total, err := scanCount(countRow)
	if err != nil {
		return nil, 0, err
	}

	statement := callLogSelect + f.clause() + ` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`
	offset := (page - 1) * pageSize
	rows, err := s.query(ctx, statement, append(f.args, pageSize, offset)...)
	if err != nil {
		return nil, 0, err
	}
	items, err := scanCallLogs(rows)
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// CallLogByID returns one call log by id. Absent rows surface ErrNotFound.
func (s *S) CallLogByID(ctx context.Context, id string) (api.ApiCallLog, error) {
	if strings.TrimSpace(id) == "" {
		return api.ApiCallLog{}, api.ErrNotFound
	}
	rows, err := s.query(ctx, callLogSelect+` WHERE id=?`, id)
	if err != nil {
		return api.ApiCallLog{}, err
	}
	items, err := scanCallLogs(rows)
	if err != nil {
		return api.ApiCallLog{}, err
	}
	if len(items) == 0 {
		return api.ApiCallLog{}, api.ErrNotFound
	}
	return items[0], nil
}

// CallLogStats aggregates the filtered call log: total, succeeded, failed and
// average latency. Empty groups read back as zero.
func (s *S) CallLogStats(ctx context.Context, filter api.CallLogQuery) (api.CallLogStats, error) {
	f := buildCallLogQuery(filter)
	statement := `SELECT COUNT(*),
		COALESCE(SUM(CASE WHEN status='succeeded' THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN status='failed' THEN 1 ELSE 0 END), 0),
		COALESCE(AVG(latency_ms), 0)` + callLogFrom() + f.clause()
	rows, err := s.query(ctx, statement, f.args...)
	if err != nil {
		return api.CallLogStats{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		return api.CallLogStats{}, rows.Err()
	}
	var stats api.CallLogStats
	var avg sqldb.NullFloat64
	if err := rows.Scan(&stats.Total, &stats.Succeeded, &stats.Failed, &avg); err != nil {
		return api.CallLogStats{}, err
	}
	stats.AvgLatencyMS = int64(avg.Float64)
	return stats, rows.Err()
}

func callLogFrom() string { return " FROM api_call_logs" }

func normalizePage(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = callLogDefaultPageSize
	}
	if pageSize > callLogMaxPageSize {
		pageSize = callLogMaxPageSize
	}
	return page, pageSize
}

func scanCount(rows tx.Rows) (int64, error) {
	defer rows.Close()
	if !rows.Next() {
		return 0, rows.Err()
	}
	var total int64
	if err := rows.Scan(&total); err != nil {
		return 0, err
	}
	return total, rows.Err()
}

func scanCallLogs(rows tx.Rows) ([]api.ApiCallLog, error) {
	defer rows.Close()
	out := make([]api.ApiCallLog, 0)
	for rows.Next() {
		var (
			log       api.ApiCallLog
			createdAt string
			operation string
		)
		if err := rows.Scan(
			&log.ID, &log.UserID, &log.TraceID, &log.RequestID, &log.ChannelID, &log.TaskID,
			&log.ProviderRequestID, &log.Capability, &log.Protocol, &log.Model, &operation,
			&log.Method, &log.EndpointPath, &log.Status, &log.HTTPStatus, &log.LatencyMS,
			&log.ErrorSummary, &log.BillingOrderID, &createdAt,
		); err != nil {
			return nil, err
		}
		log.Operation = api.CallLogOperation(operation)
		log.CreatedAt = parseTS(createdAt)
		out = append(out, log)
	}
	return out, rows.Err()
}
