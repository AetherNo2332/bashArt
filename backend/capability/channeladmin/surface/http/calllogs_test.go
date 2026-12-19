package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/channeladmin/api"
)

type fakeCallLogReader struct {
	items  []api.ApiCallLog
	stats  api.CallLogStats
	byID   map[string]api.ApiCallLog
	listErr error
}

func (f *fakeCallLogReader) CallLogs(_ context.Context, filter api.CallLogFilter) (api.CallLogPage, error) {
	if f.listErr != nil {
		return api.CallLogPage{}, f.listErr
	}
	return api.CallLogPage{Items: f.items, Total: int64(len(f.items)), Page: filter.Page}, nil
}
func (f *fakeCallLogReader) CallLogByID(_ context.Context, id string) (api.ApiCallLog, error) {
	if entry, ok := f.byID[id]; ok {
		return entry, nil
	}
	return api.ApiCallLog{}, api.ErrNotFound
}
func (f *fakeCallLogReader) CallLogStats(_ context.Context, _ api.CallLogFilter) (api.CallLogStats, error) {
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
