package http

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/channeladmin/api"
)

type fakeCallLogReader struct {
	items    []api.ApiCallLog
	stats    api.CallLogStats
	byID     map[string]api.ApiCallLog
	listErr  error
	statsErr error
	calls    []api.CallLogFilter
	onCall   func(api.CallLogFilter)
}

func (f *fakeCallLogReader) CallLogs(_ context.Context, filter api.CallLogFilter) (api.CallLogPage, error) {
	f.calls = append(f.calls, filter)
	if f.onCall != nil {
		f.onCall(filter)
	}
	if f.listErr != nil {
		return api.CallLogPage{}, f.listErr
	}
	matched := make([]api.ApiCallLog, 0, len(f.items))
	for _, entry := range f.items {
		if !callLogMatchesFakeFilter(entry, filter) {
			continue
		}
		matched = append(matched, entry)
	}
	page, pageSize := filter.Page, filter.PageSize
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	total := int64(len(matched))
	start := (page - 1) * pageSize
	if start > len(matched) {
		start = len(matched)
	}
	end := start + pageSize
	if end > len(matched) {
		end = len(matched)
	}
	return api.CallLogPage{Items: matched[start:end], Total: total, Page: page}, nil
}

// callLogMatchesFakeFilter mirrors the store's equality, time-window and
// keyword predicates closely enough for the export surface tests.
func callLogMatchesFakeFilter(entry api.ApiCallLog, filter api.CallLogFilter) bool {
	switch {
	case filter.UserID != "" && entry.UserID != filter.UserID:
		return false
	case filter.ChannelID != "" && entry.ChannelID != filter.ChannelID:
		return false
	case filter.Model != "" && entry.Model != filter.Model:
		return false
	case filter.Capability != "" && entry.Capability != filter.Capability:
		return false
	case filter.Status != "" && entry.Status != filter.Status:
		return false
	case filter.Operation != "" && entry.Operation != filter.Operation:
		return false
	case !filter.From.IsZero() && entry.CreatedAt.Before(filter.From):
		return false
	case !filter.To.IsZero() && entry.CreatedAt.After(filter.To):
		return false
	}
	if keyword := strings.ToLower(filter.Keyword); keyword != "" {
		haystack := strings.ToLower(strings.Join([]string{
			entry.ID, entry.UserID, entry.ChannelID, entry.Model, entry.RequestID,
			entry.TaskID, entry.ProviderRequestID, entry.EndpointPath, entry.ErrorSummary,
		}, "\x00"))
		if !strings.Contains(haystack, keyword) {
			return false
		}
	}
	return true
}
func (f *fakeCallLogReader) CallLogByID(_ context.Context, id string) (api.ApiCallLog, error) {
	if entry, ok := f.byID[id]; ok {
		return entry, nil
	}
	return api.ApiCallLog{}, api.ErrNotFound
}
func (f *fakeCallLogReader) CallLogStats(_ context.Context, _ api.CallLogFilter) (api.CallLogStats, error) {
	if f.statsErr != nil {
		return api.CallLogStats{}, f.statsErr
	}
	return f.stats, nil
}

func newCallLogTestHandler(reader api.CallLogReader, authorize bool) (*CallLogHandler, error) {
	auth := func(context.Context, *http.Request) (string, error) {
		if authorize {
			return "admin-1", nil
		}
		return "", errors.New("not admin")
	}
	return NewCallLogHandler(CallLogDeps{Reader: reader, Authorize: auth})
}

func TestCallLogRejectsUnauthorized(t *testing.T) {
	h, err := newCallLogTestHandler(&fakeCallLogReader{}, false)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/api-logs", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestCallLogListDetailStatsCSV(t *testing.T) {
	entry := api.ApiCallLog{
		ID: "cl1", UserID: "u1", ChannelID: "c1", Model: "model-a", Capability: "image",
		Operation: "create", Status: "succeeded", HTTPStatus: 200, LatencyMS: 120,
		CreatedAt: time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC),
	}
	reader := &fakeCallLogReader{
		items: []api.ApiCallLog{entry},
		stats: api.CallLogStats{Total: 1, Succeeded: 1, AvgLatencyMS: 120},
		byID:  map[string]api.ApiCallLog{"cl1": entry},
	}
	h, err := newCallLogTestHandler(reader, true)
	if err != nil {
		t.Fatal(err)
	}

	// List.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/api-logs", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("list status=%d body=%s", rec.Code, rec.Body.String())
	}
	var page api.CallLogPage
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].Model != "model-a" {
		t.Fatalf("page = %+v", page)
	}

	// Detail.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/api-logs/cl1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("detail status=%d body=%s", rec.Code, rec.Body.String())
	}
	var detail api.ApiCallLog
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.ID != "cl1" {
		t.Fatalf("detail = %+v", detail)
	}

	// Missing detail.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/api-logs/missing", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing status=%d", rec.Code)
	}

	// Stats.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/api-logs/stats", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("stats status=%d body=%s", rec.Code, rec.Body.String())
	}
	var stats api.CallLogStats
	if err := json.Unmarshal(rec.Body.Bytes(), &stats); err != nil {
		t.Fatal(err)
	}
	if stats.Total != 1 || stats.Succeeded != 1 {
		t.Fatalf("stats = %+v", stats)
	}

	// CSV export.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/api-logs/export.csv", nil))
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/csv") {
		t.Fatalf("csv status=%d type=%s", rec.Code, rec.Header().Get("Content-Type"))
	}
	if !strings.Contains(rec.Body.String(), "model-a") {
		t.Fatalf("csv body=%s", rec.Body.String())
	}
}

// TestCallLogListDetailWireModelProjection pins the P8 read-time catalog
// projection fields onto the list and detail wire shape.
func TestCallLogListDetailWireModelProjection(t *testing.T) {
	entry := api.ApiCallLog{
		ID: "cl1", Model: "model-a", ModelName: "Alpha", ModelCode: "code-a",
		Capability: "image", Operation: "create", Status: "succeeded", HTTPStatus: 200, LatencyMS: 120,
		CreatedAt: time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC),
	}
	reader := &fakeCallLogReader{items: []api.ApiCallLog{entry}, byID: map[string]api.ApiCallLog{"cl1": entry}}
	h, err := newCallLogTestHandler(reader, true)
	if err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/api-logs", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("list status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"model_name":"Alpha"`) || !strings.Contains(rec.Body.String(), `"model_code":"code-a"`) {
		t.Fatalf("list wire missing model projection: %s", rec.Body.String())
	}
	var page api.CallLogPage
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].ModelName != "Alpha" || page.Items[0].ModelCode != "code-a" {
		t.Fatalf("page = %+v", page.Items)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/api-logs/cl1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("detail status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"model_name":"Alpha"`) || !strings.Contains(rec.Body.String(), `"model_code":"code-a"`) {
		t.Fatalf("detail wire missing model projection: %s", rec.Body.String())
	}
	var detail api.ApiCallLog
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.ModelName != "Alpha" || detail.ModelCode != "code-a" {
		t.Fatalf("detail = %+v", detail)
	}
}

func TestCallLogOperationFilterParsed(t *testing.T) {
	entries := []api.ApiCallLog{
		{ID: "c1", Operation: "create", Status: "succeeded", CreatedAt: time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)},
		{ID: "p1", Operation: "poll", Status: "failed", CreatedAt: time.Date(2026, 12, 19, 10, 1, 0, 0, time.UTC)},
	}
	reader := &fakeCallLogReader{items: entries}
	h, err := newCallLogTestHandler(reader, true)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/api-logs?operation=create", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if len(reader.calls) != 1 || reader.calls[0].Operation != "create" {
		t.Fatalf("filter = %+v", reader.calls)
	}
	var page api.CallLogPage
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].ID != "c1" {
		t.Fatalf("page = %+v", page.Items)
	}
}

func TestCallLogInvalidWindowReturns400(t *testing.T) {
	reader := &fakeCallLogReader{listErr: api.ErrInvalidCallLog, statsErr: api.ErrInvalidCallLog}
	h, err := newCallLogTestHandler(reader, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/admin/api-logs", "/admin/api-logs/stats"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s status=%d body=%s", path, rec.Code, rec.Body.String())
		}
	}
}

func TestCallLogRejectsMalformedTimeFilter(t *testing.T) {
	h, err := newCallLogTestHandler(&fakeCallLogReader{}, true)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/api-logs?from=not-a-time", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

// TestCallLogCSVExportSanitizesFormulaFields pins the CSV injection fix: fields
// whose first surviving character is = + - @, or that carry a tab / carriage
// return / line feed, are prefixed with an apostrophe so spreadsheets cannot
// evaluate them; ordinary fields pass through unchanged.
func TestCallLogCSVExportSanitizesFormulaFields(t *testing.T) {
	entries := []api.ApiCallLog{
		{ID: "cl1", Model: "model-a", Status: "succeeded", HTTPStatus: 200, LatencyMS: 120,
			CreatedAt: time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)},
		{ID: "=cmd", UserID: "+1", ChannelID: "-1", Model: "@x",
			EndpointPath: "a\tb", ErrorSummary: "x\ry", HTTPStatus: 500, LatencyMS: 3,
			CreatedAt: time.Date(2026, 12, 19, 10, 0, 1, 0, time.UTC)},
	}
	h, err := newCallLogTestHandler(&fakeCallLogReader{items: entries}, true)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/api-logs/export.csv", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	rows, err := csv.NewReader(bytes.NewReader(rec.Body.Bytes())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows=%d body=%s", len(rows), rec.Body.String())
	}
	// Normal field unchanged.
	if rows[1][4] != "model-a" {
		t.Fatalf("normal model = %q", rows[1][4])
	}
	// Formula-leading and control-char fields are neutralized with a leading apostrophe.
	want := map[int]string{0: "'=cmd", 2: "'+1", 3: "'-1", 4: "'@x", 8: "'a\tb", 14: "'x\ry"}
	for col, want := range want {
		if rows[2][col] != want {
			t.Fatalf("col %d = %q, want %q", col, rows[2][col], want)
		}
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/csv") {
		t.Fatalf("content type = %q", got)
	}
	if got := rec.Header().Get("Content-Disposition"); got != `attachment; filename="api-call-logs.csv"` {
		t.Fatalf("disposition = %q", got)
	}
}

// seedCallLogs builds n call logs in slice order; callers pass the prefix so
// multiple seeds never share ids.
func seedCallLogs(prefix string, n int, model string) []api.ApiCallLog {
	base := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	out := make([]api.ApiCallLog, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, api.ApiCallLog{
			ID: fmt.Sprintf("%s-%03d", prefix, i+1), UserID: "u1", ChannelID: "c1",
			Model: model, Capability: "image", Operation: "create", Status: "succeeded",
			HTTPStatus: 200, LatencyMS: int64(i + 1),
			CreatedAt: base.Add(time.Duration(n-1-i) * time.Second),
		})
	}
	return out
}

func readExportedCSV(t *testing.T, rec *httptest.ResponseRecorder) [][]string {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	rows, err := csv.NewReader(bytes.NewReader(rec.Body.Bytes())).ReadAll()
	if err != nil {
		t.Fatalf("parse csv: %v body=%s", err, rec.Body.String())
	}
	return rows
}

// TestCallLogCSVExportCoversAllMatchingRows pins the export bug: 45 matching
// rows must all reach the CSV even though the list endpoint defaults to 20,
// and page/page_size query parameters must not page the export.
func TestCallLogCSVExportCoversAllMatchingRows(t *testing.T) {
	reader := &fakeCallLogReader{items: seedCallLogs("cl", 45, "model-a")}
	h, err := newCallLogTestHandler(reader, true)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet,
		"/admin/api-logs/export.csv?page=3&page_size=5", nil))
	rows := readExportedCSV(t, rec)
	if len(rows) != 46 {
		t.Fatalf("csv rows = %d, want 46 (header + 45)", len(rows))
	}
	seen := map[string]bool{}
	for _, row := range rows[1:] {
		if seen[row[0]] {
			t.Fatalf("duplicate exported id %q", row[0])
		}
		seen[row[0]] = true
	}
	if len(seen) != 45 || !seen["cl-001"] || !seen["cl-045"] {
		t.Fatalf("exported %d unique ids, missing first/last rows", len(seen))
	}
	if len(reader.calls) != 1 {
		t.Fatalf("reader calls = %d, want 1 bounded page for 45 rows", len(reader.calls))
	}
	if reader.calls[0].Page != 1 || reader.calls[0].PageSize != exportCallLogPageSize {
		t.Fatalf("export filter = %+v, want page 1 with bounded export page size", reader.calls[0])
	}
}

// TestCallLogCSVExportWalksAllPages exercises the multi-page loop: 450 rows
// span three bounded reads (200 + 200 + 50) and every row lands in the CSV.
func TestCallLogCSVExportWalksAllPages(t *testing.T) {
	reader := &fakeCallLogReader{items: seedCallLogs("cl", 450, "model-a")}
	h, err := newCallLogTestHandler(reader, true)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/api-logs/export.csv", nil))
	rows := readExportedCSV(t, rec)
	if len(rows) != 451 {
		t.Fatalf("csv rows = %d, want 451 (header + 450)", len(rows))
	}
	seen := map[string]bool{}
	for _, row := range rows[1:] {
		seen[row[0]] = true
	}
	if len(seen) != 450 {
		t.Fatalf("exported %d unique ids, want 450", len(seen))
	}
	if len(reader.calls) != 3 {
		t.Fatalf("reader calls = %d, want 3 pages", len(reader.calls))
	}
	for i, call := range reader.calls {
		if call.Page != i+1 || call.PageSize != exportCallLogPageSize {
			t.Fatalf("call %d filter = %+v", i, call)
		}
	}
}

func TestCallLogCSVExportWithFilterOnlyMatchingRows(t *testing.T) {
	items := append(seedCallLogs("a", 30, "model-a"), seedCallLogs("b", 15, "model-b")...)
	reader := &fakeCallLogReader{items: items}
	h, err := newCallLogTestHandler(reader, true)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet,
		"/admin/api-logs/export.csv?model=model-a&status=succeeded", nil))
	rows := readExportedCSV(t, rec)
	if len(rows) != 31 {
		t.Fatalf("csv rows = %d, want 31 (header + 30 matching rows)", len(rows))
	}
	for _, row := range rows[1:] {
		if row[4] != "model-a" || row[9] != "succeeded" {
			t.Fatalf("non-matching row exported: %v", row)
		}
	}
}

// TestCallLogCSVExportStopsWhenContextCanceled proves cancellation stops the
// page loop after the current page instead of walking every remaining page.
func TestCallLogCSVExportStopsWhenContextCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	reader := &fakeCallLogReader{
		items: seedCallLogs("cl", 450, "model-a"),
		onCall: func(filter api.CallLogFilter) {
			if filter.Page == 1 {
				cancel()
			}
		},
	}
	h, err := newCallLogTestHandler(reader, true)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/admin/api-logs/export.csv", nil).WithContext(ctx)
	h.ServeHTTP(rec, request)
	rows := readExportedCSV(t, rec)
	if len(rows) != 1+exportCallLogPageSize {
		t.Fatalf("csv rows = %d, want %d (only the first page before cancellation)", len(rows), 1+exportCallLogPageSize)
	}
	if len(reader.calls) != 1 {
		t.Fatalf("reader calls = %d, want 1 (cancelled context must stop paging)", len(reader.calls))
	}
}

func TestCallLogCSVExportFirstPageErrorReturnsJSON(t *testing.T) {
	reader := &fakeCallLogReader{listErr: errors.New("boom")}
	h, err := newCallLogTestHandler(reader, true)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/api-logs/export.csv", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500 (body=%s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"code":"channeladmin.error"`) {
		t.Fatalf("body = %s", rec.Body.String())
	}
}
