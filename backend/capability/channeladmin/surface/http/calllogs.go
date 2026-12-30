package http

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"mime"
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
// non-administrators. Media and Analytics are optional read ports; a nil port
// fails closed (503) instead of opening a direct lookup. RecoveryAdmin is the
// optional recovery/query write seam; a nil seam fails closed through the
// module's ErrOutboundUnavailable.
type CallLogDeps struct {
	Reader        api.CallLogReader
	Media         api.CallLogMediaReader
	Analytics     api.CallLogAnalyticsReader
	RecoveryAdmin api.CallLogRecoveryAdmin
	Authorize     func(context.Context, *http.Request) (string, error)
}

// CallLogHandler serves the admin call-log surface: list, detail, stats, CSV
// export, the media stream, the analytics aggregate and the recovery/query write
// routes. It is kept in a separate file from the channel directory handler so
// concurrent channel-admin work can merge without a shared dispatch table.
type CallLogHandler struct {
	reader        api.CallLogReader
	media         api.CallLogMediaReader
	analytics     api.CallLogAnalyticsReader
	recoveryAdmin api.CallLogRecoveryAdmin
	authorize     func(context.Context, *http.Request) (string, error)
}

// NewCallLogHandler validates every dependency.
func NewCallLogHandler(deps CallLogDeps) (*CallLogHandler, error) {
	if deps.Reader == nil || deps.Authorize == nil {
		return nil, errors.New("channeladmin/http: Reader and Authorize are required")
	}
	return &CallLogHandler{reader: deps.Reader, media: deps.Media, analytics: deps.Analytics,
		recoveryAdmin: deps.RecoveryAdmin, authorize: deps.Authorize}, nil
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
	case path == "/admin/api-logs/analytics" && r.Method == http.MethodGet:
		h.serveAnalytics(w, r)
	case path == "/admin/api-logs/recover-batch" && r.Method == http.MethodPost:
		h.recoverBatch(w, r, actor)
	case path == "/admin/api-logs/query-task-batch" && r.Method == http.MethodPost:
		h.queryTaskBatch(w, r, actor)
	case strings.HasPrefix(path, "/admin/api-logs/") && r.Method == http.MethodPost:
		remainder := strings.TrimPrefix(path, "/admin/api-logs/")
		parts := strings.Split(remainder, "/")
		if len(parts) == 2 && parts[0] != "" && parts[1] == "recover-media" {
			h.recoverMedia(w, r, actor, parts[0])
			return
		}
		if len(parts) == 2 && parts[0] != "" && parts[1] == "recover-url" {
			h.recoverMediaByURL(w, r, actor, parts[0])
			return
		}
		if len(parts) == 2 && parts[0] != "" && parts[1] == "query-task" {
			h.queryTask(w, r, actor, parts[0])
			return
		}
		writeError(w, http.StatusNotFound, "channeladmin.not_found", "not found")
	case strings.HasPrefix(path, "/admin/api-logs/") && (r.Method == http.MethodGet || r.Method == http.MethodHead):
		remainder := strings.TrimPrefix(path, "/admin/api-logs/")
		parts := strings.Split(remainder, "/")
		if len(parts) == 2 && parts[0] != "" && parts[1] == "media" {
			h.serveMedia(w, r, parts[0])
			return
		}
		if len(parts) == 1 && parts[0] != "" && r.Method == http.MethodGet {
			h.detail(w, r, parts[0])
			return
		}
		writeError(w, http.StatusNotFound, "channeladmin.not_found", "not found")
	case path == "/admin/api-logs":
		w.Header().Set("Allow", "GET")
		writeError(w, http.StatusMethodNotAllowed, "channeladmin.method", "method not allowed")
	default:
		writeError(w, http.StatusNotFound, "channeladmin.not_found", "not found")
	}
}

func (h *CallLogHandler) list(w http.ResponseWriter, r *http.Request) {
	filter, ok := readCallLogQuery(w, r)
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
	filter, ok := readCallLogQuery(w, r)
	if !ok {
		return
	}
	stats, err := h.reader.CallLogStats(r.Context(), filter)
	writeResult(w, stats, err)
}

// serveAnalytics serves the read-only aggregate over the filtered call log.
// Page and page_size query parameters are ignored; the module owns the default
// 30-day window and validation.
func (h *CallLogHandler) serveAnalytics(w http.ResponseWriter, r *http.Request) {
	if h.analytics == nil {
		writeResult(w, api.CallLogAnalytics{}, api.ErrOutboundUnavailable)
		return
	}
	filter, ok := readCallLogQuery(w, r)
	if !ok {
		return
	}
	analytics, err := h.analytics.CallLogAnalytics(r.Context(), filter)
	writeResult(w, analytics, err)
}

// serveMedia streams the produced media attached to one call log. Range
// requests are handled by http.ServeContent; the response is never cached by a
// shared cache. A missing log, media or asset surfaces 404 through the port.
// The media body is a binary stream, not a JSON wire payload.
func (h *CallLogHandler) serveMedia(w http.ResponseWriter, r *http.Request, id string) {
	if h.media == nil {
		writeResult(w, nil, api.ErrOutboundUnavailable)
		return
	}
	meta, data, err := h.media.CallLogMedia(r.Context(), id)
	if err != nil {
		writeResult(w, nil, err)
		return
	}
	contentType := strings.TrimSpace(meta.MimeType)
	if contentType == "" {
		if ext := mediaNameExtension(meta.Name); ext != "" {
			contentType = mime.TypeByExtension(ext)
		}
	}
	if contentType == "" {
		contentType = http.DetectContentType(data)
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "private, no-store")
	filename := sanitizeMediaFileName(meta.Name)
	disposition := "inline"
	if r.URL.Query().Get("download") == "1" {
		disposition = "attachment"
	}
	w.Header().Set("Content-Disposition", disposition+"; filename="+strconv.Quote(filename))
	http.ServeContent(w, r, filename, time.Time{}, bytes.NewReader(data))
}

// mediaNameExtension returns the lowercase extension of a display name, or
// "" when the name has no usable extension.
func mediaNameExtension(name string) string {
	base := name
	if idx := strings.LastIndexAny(base, "/\\"); idx >= 0 {
		base = base[idx+1:]
	}
	if dot := strings.LastIndex(base, "."); dot >= 0 {
		ext := base[dot:]
		return strings.ToLower(ext)
	}
	return ""
}

// sanitizeMediaFileName strips path separators and quoting characters from a
// display name before it is used in a Content-Disposition header. An empty
// result falls back to "media".
func sanitizeMediaFileName(name string) string {
	cleaned := strings.Map(func(r rune) rune {
		switch r {
		case '/', '\\', '"', '\'', ';', '\n', '\r', '\t':
			return '-'
		}
		return r
	}, strings.TrimSpace(name))
	if cleaned == "" {
		return "media"
	}
	return cleaned
}

// exportCSV streams every row matching the filter, newest-first, as CSV. It is
// deliberately not a page export: any page/page_size query parameters are
// ignored so the download always covers the whole filtered result set. Rows
// are read in bounded pages and written incrementally, so memory stays bounded
// by one page and a cancelled request stops fetching further pages.
func (h *CallLogHandler) exportCSV(w http.ResponseWriter, r *http.Request) {
	filter, ok := readCallLogQuery(w, r)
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
		entry.Capability, string(entry.Operation), entry.Method, entry.EndpointPath, entry.Status,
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

// readCallLogQuery parses the admin query string into a filter. A malformed
// time / page value writes a 400 and returns ok=false.
func readCallLogQuery(w http.ResponseWriter, r *http.Request) (api.CallLogQuery, bool) {
	query := r.URL.Query()
	filter := api.CallLogQuery{
		UserID:     strings.TrimSpace(query.Get("user_id")),
		ChannelID:  strings.TrimSpace(query.Get("channel_id")),
		Model:      strings.TrimSpace(query.Get("model")),
		Capability: strings.TrimSpace(query.Get("capability")),
		Status:     strings.TrimSpace(query.Get("status")),
		Operation:  api.CallLogOperation(strings.TrimSpace(query.Get("operation"))),
		Keyword:    strings.TrimSpace(query.Get("keyword")),
		Page:       parseIntParam(query.Get("page"), 1),
		PageSize:   parseIntParam(query.Get("page_size"), 0),
	}
	if from := strings.TrimSpace(query.Get("from")); from != "" {
		parsed, err := time.Parse(time.RFC3339Nano, from)
		if err != nil {
			writeError(w, http.StatusBadRequest, "channeladmin.query", "invalid from time")
			return api.CallLogQuery{}, false
		}
		filter.From = parsed
	}
	if to := strings.TrimSpace(query.Get("to")); to != "" {
		parsed, err := time.Parse(time.RFC3339Nano, to)
		if err != nil {
			writeError(w, http.StatusBadRequest, "channeladmin.query", "invalid to time")
			return api.CallLogQuery{}, false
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
