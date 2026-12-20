package http

import (
	"context"
	"encoding/csv"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"bashart/backend/capability/channeladmin/api"
	"bashart/backend/foundation/httpx"
)

// exportCallLogPageSize bounds how many rows the export keeps in memory at a
// time. The store clamps page_size to the same maximum (200), so a full export
// walks the matching rows page by page instead of asking for the default 20.
const exportCallLogPageSize = 200

// CallLogDeps is the surface dependency for the upstream call-log read axis.
// Authorize is supplied by the composition root from identity and must reject
// non-administrators.
type CallLogDeps struct {
	Reader    api.CallLogReader
	Authorize func(context.Context, *http.Request) (string, error)
}

// CallLogHandler serves the admin call-log read surface: list, detail, stats and
// CSV export. It is kept in a separate file from the channel directory handler
// so concurrent channel-admin work can merge without a shared dispatch table.
type CallLogHandler struct {
	reader    api.CallLogReader
	authorize func(context.Context, *http.Request) (string, error)
}

// NewCallLogHandler validates every dependency.
func NewCallLogHandler(deps CallLogDeps) (*CallLogHandler, error) {
	if deps.Reader == nil || deps.Authorize == nil {
		return nil, errors.New("channeladmin/http: Reader and Authorize are required")
	}
	return &CallLogHandler{reader: deps.Reader, authorize: deps.Authorize}, nil
}

// ServeHTTP dispatches the read-only call-log surface.
func (h *CallLogHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	actor, err := h.authorize(r.Context(), r)
	if err != nil || strings.TrimSpace(actor) == "" {
		writeError(w, http.StatusForbidden, "channeladmin.forbidden", "administrator authorization is required")
		return
	}
	path := strings.TrimSuffix(r.URL.Path, "/")
	switch {
	case path == "/admin/api-logs" && r.Method == http.MethodGet:
		h.list(w, r)
	case path == "/admin/api-logs/stats" && r.Method == http.MethodGet:
		h.stats(w, r)
	case path == "/admin/api-logs/export.csv" && r.Method == http.MethodGet:
		h.exportCSV(w, r)
	case strings.HasPrefix(path, "/admin/api-logs/") && r.Method == http.MethodGet:
		id := strings.TrimPrefix(path, "/admin/api-logs/")
		if id == "" || strings.Contains(id, "/") {
			writeError(w, http.StatusNotFound, "channeladmin.not_found", "not found")
			return
		}
		h.detail(w, r, id)
	case path == "/admin/api-logs":
		w.Header().Set("Allow", "GET")
		writeError(w, http.StatusMethodNotAllowed, "channeladmin.method", "method not allowed")
	default:
		writeError(w, http.StatusNotFound, "channeladmin.not_found", "not found")
	}
}

func (h *CallLogHandler) list(w http.ResponseWriter, r *http.Request) {
	filter, ok := readCallLogFilter(w, r)
	if !ok {
		return
	}
	page, err := h.reader.CallLogs(r.Context(), filter)
	writeResult(w, page, err)
}

func (h *CallLogHandler) detail(w http.ResponseWriter, r *http.Request, id string) {
	entry, err := h.reader.CallLogByID(r.Context(), id)
	writeResult(w, entry, err)
}

func (h *CallLogHandler) stats(w http.ResponseWriter, r *http.Request) {
	filter, ok := readCallLogFilter(w, r)
	if !ok {
		return
	}
	stats, err := h.reader.CallLogStats(r.Context(), filter)
	writeResult(w, stats, err)
}

// exportCSV streams every row matching the filter, newest-first, as CSV. It is
// deliberately not a page export: any page/page_size query parameters are
// ignored so the download always covers the whole filtered result set. Rows
// are read in bounded pages and written incrementally, so memory stays bounded
// by one page and a cancelled request stops fetching further pages.
func (h *CallLogHandler) exportCSV(w http.ResponseWriter, r *http.Request) {
	filter, ok := readCallLogFilter(w, r)
	if !ok {
		return
	}
	filter.Page = 1
	filter.PageSize = exportCallLogPageSize
	header := []string{
		"id", "created_at", "user_id", "channel_id", "model", "capability",
		"operation", "method", "endpoint_path", "status", "http_status", "latency_ms", "task_id",
		"provider_request_id", "error_summary",
	}
	ctx := r.Context()
	var (
		writer   *csv.Writer
		total    int64
		exported int64
	)
	for {
		if err := ctx.Err(); err != nil {
			if writer == nil {
				writeResult(w, nil, err)
			}
			return
		}
		page, err := h.reader.CallLogs(ctx, filter)
		if err != nil {
			if writer == nil {
				writeResult(w, nil, err)
				return
			}
			// The 200 + CSV headers are already on the wire; abort the stream
			// rather than appending a JSON error envelope to the CSV body.
			return
		}
		if writer == nil {
			total = page.Total
			w.Header().Set("Content-Type", "text/csv; charset=utf-8")
			w.Header().Set("Content-Disposition", `attachment; filename="api-call-logs.csv"`)
			w.WriteHeader(http.StatusOK)
			writer = csv.NewWriter(w)
			writeCallLogCSVRecord(writer, header)
		}
		for _, entry := range page.Items {
			writeCallLogCSVRecord(writer, callLogCSVRow(entry))
			exported++
		}
		writer.Flush()
		if err := writer.Error(); err != nil {
			return
		}
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		if len(page.Items) == 0 {
			break
		}
		if total > 0 && exported >= total {
			break
		}
		if total <= 0 && len(page.Items) < filter.PageSize {
			break
		}
		filter.Page++
	}
}

// callLogCSVRow projects one stored call log onto the export columns.
func callLogCSVRow(entry api.ApiCallLog) []string {
	return []string{
		entry.ID, entry.CreatedAt.Format(time.RFC3339Nano), entry.UserID, entry.ChannelID, entry.Model,
		entry.Capability, entry.Operation, entry.Method, entry.EndpointPath, entry.Status,
		strconv.Itoa(entry.HTTPStatus), strconv.FormatInt(entry.LatencyMS, 10), entry.TaskID,
		entry.ProviderRequestID, entry.ErrorSummary,
	}
}

// writeCallLogCSVRecord sanitizes every field through the shared CSV formula
// defense before encoding one record.
func writeCallLogCSVRecord(writer *csv.Writer, fields []string) {
	for i := range fields {
		fields[i] = httpx.SanitizeCSVField(fields[i])
	}
	_ = writer.Write(fields)
}

// readCallLogFilter parses the admin query string into a filter. A malformed
// time / page value writes a 400 and returns ok=false.
func readCallLogFilter(w http.ResponseWriter, r *http.Request) (api.CallLogFilter, bool) {
	query := r.URL.Query()
	filter := api.CallLogFilter{
		UserID:     strings.TrimSpace(query.Get("user_id")),
		ChannelID:  strings.TrimSpace(query.Get("channel_id")),
		Model:      strings.TrimSpace(query.Get("model")),
		Capability: strings.TrimSpace(query.Get("capability")),
		Status:     strings.TrimSpace(query.Get("status")),
		Keyword:    strings.TrimSpace(query.Get("keyword")),
		Page:       parseIntParam(query.Get("page"), 1),
		PageSize:   parseIntParam(query.Get("page_size"), 0),
	}
	if from := strings.TrimSpace(query.Get("from")); from != "" {
		parsed, err := time.Parse(time.RFC3339Nano, from)
		if err != nil {
			writeError(w, http.StatusBadRequest, "channeladmin.query", "invalid from time")
			return api.CallLogFilter{}, false
		}
		filter.From = parsed
	}
	if to := strings.TrimSpace(query.Get("to")); to != "" {
		parsed, err := time.Parse(time.RFC3339Nano, to)
		if err != nil {
			writeError(w, http.StatusBadRequest, "channeladmin.query", "invalid to time")
			return api.CallLogFilter{}, false
		}
		filter.To = parsed
	}
	return filter, true
}

func parseIntParam(raw string, fallback int) int {
	value := httpx.ParseIntDefault(raw, fallback)
	if value < 0 {
		return fallback
	}
	return value
}
