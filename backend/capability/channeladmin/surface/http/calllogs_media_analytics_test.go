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

type fakeCallLogMedia struct {
	meta api.CallLogMediaMeta
	data []byte
	err  error
	byID map[string]bool
}

func (f *fakeCallLogMedia) CallLogMedia(_ context.Context, id string) (api.CallLogMediaMeta, []byte, error) {
	if f.err != nil {
		return api.CallLogMediaMeta{}, nil, f.err
	}
	if !f.byID[id] {
		return api.CallLogMediaMeta{}, nil, api.ErrNotFound
	}
	return f.meta, f.data, nil
}

type fakeCallLogAnalytics struct {
	out   api.CallLogAnalytics
	err   error
	calls []api.CallLogQuery
}

func (f *fakeCallLogAnalytics) CallLogAnalytics(_ context.Context, filter api.CallLogQuery) (api.CallLogAnalytics, error) {
	f.calls = append(f.calls, filter)
	return f.out, f.err
}

func newCallLogMediaAnalyticsHandler(reader api.CallLogReader, media api.CallLogMediaReader, analytics api.CallLogAnalyticsReader, authorize bool) (*CallLogHandler, error) {
	auth := func(context.Context, *http.Request) (string, error) {
		if authorize {
			return "admin-1", nil
		}
		return "", errors.New("not admin")
	}
	return NewCallLogHandler(CallLogDeps{Reader: reader, Media: media, Analytics: analytics, Authorize: auth})
}

func TestCallLogMediaStreamsBytesAndHeaders(t *testing.T) {
	body := []byte("0123456789")
	media := &fakeCallLogMedia{
		meta: api.CallLogMediaMeta{Kind: "image", Name: "cat.png", MimeType: "image/png"}, data: body,
		byID: map[string]bool{"cl1": true},
	}
	h, err := newCallLogMediaAnalyticsHandler(&fakeCallLogReader{}, media, nil, true)
	if err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/api-logs/cl1/media", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "image/png" {
		t.Fatalf("content type = %q", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "private, no-store" {
		t.Fatalf("cache control = %q", got)
	}
	if got := rec.Header().Get("Content-Disposition"); got != `inline; filename="cat.png"` {
		t.Fatalf("disposition = %q", got)
	}
	if rec.Body.String() != string(body) {
		t.Fatalf("body = %q", rec.Body.String())
	}

	// download=1 switches to an attachment disposition.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/api-logs/cl1/media?download=1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("download status=%d", rec.Code)
	}
	if got := rec.Header().Get("Content-Disposition"); got != `attachment; filename="cat.png"` {
		t.Fatalf("download disposition = %q", got)
	}
}

func TestCallLogMediaSupportsRangeAndHead(t *testing.T) {
	body := []byte("0123456789")
	media := &fakeCallLogMedia{
		meta: api.CallLogMediaMeta{Kind: "video", Name: "clip.mp4", MimeType: "video/mp4"}, data: body,
		byID: map[string]bool{"cl1": true},
	}
	h, err := newCallLogMediaAnalyticsHandler(&fakeCallLogReader{}, media, nil, true)
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/admin/api-logs/cl1/media", nil)
	req.Header.Set("Range", "bytes=0-4")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusPartialContent {
		t.Fatalf("range status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != "01234" {
		t.Fatalf("range body = %q", rec.Body.String())
	}
	if got := rec.Header().Get("Content-Range"); got != "bytes 0-4/10" {
		t.Fatalf("content range = %q", got)
	}

	// HEAD carries the same headers and an empty body.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodHead, "/admin/api-logs/cl1/media", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("head status=%d", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != "video/mp4" {
		t.Fatalf("head content type = %q", got)
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("head body = %q", rec.Body.String())
	}
}

func TestCallLogMediaNotFoundAndForbidden(t *testing.T) {
	media := &fakeCallLogMedia{byID: map[string]bool{"cl1": true}}
	h, err := newCallLogMediaAnalyticsHandler(&fakeCallLogReader{}, media, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/api-logs/missing/media", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing media status=%d body=%s", rec.Code, rec.Body.String())
	}

	forbidden, err := newCallLogMediaAnalyticsHandler(&fakeCallLogReader{}, media, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	forbidden.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/api-logs/cl1/media", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("forbidden status=%d", rec.Code)
	}
}

func TestCallLogMediaNilSourceFailsClosed(t *testing.T) {
	h, err := newCallLogMediaAnalyticsHandler(&fakeCallLogReader{}, nil, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/api-logs/cl1/media", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil media status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestCallLogAnalyticsServesAggregate(t *testing.T) {
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	analytics := &fakeCallLogAnalytics{out: api.CallLogAnalytics{
		From:  now.Add(-30 * 24 * time.Hour),
		To:    now,
		KPI:   api.CallLogAnalyticsKPI{Total: 5, Succeeded: 3, Failed: 2, AvgLatencyMS: 160, UniqueUsers: 2},
		Trend: []api.CallLogTrendPoint{}, Models: []api.CallLogModelStat{},
		Users: []api.CallLogUserStat{}, Failures: []api.CallLogFailureStat{},
	}}
	h, err := newCallLogMediaAnalyticsHandler(&fakeCallLogReader{}, nil, analytics, true)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/api-logs/analytics?status=succeeded", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var out api.CallLogAnalytics
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.KPI.Total != 5 || out.KPI.Succeeded != 3 || out.KPI.Failed != 2 {
		t.Fatalf("KPI = %+v", out.KPI)
	}
	if len(analytics.calls) != 1 || analytics.calls[0].Status != "succeeded" {
		t.Fatalf("filter = %+v", analytics.calls)
	}
	// Empty aggregates serialize as [] rather than null.
	var raw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"trend", "models", "users", "failures"} {
		if raw[key] == nil {
			t.Fatalf("%s must serialize as [], got null", key)
		}
	}
}

func TestCallLogAnalyticsRejectsInvalidTimeAndForbidden(t *testing.T) {
	analytics := &fakeCallLogAnalytics{err: api.ErrInvalidCallLog}
	h, err := newCallLogMediaAnalyticsHandler(&fakeCallLogReader{}, nil, analytics, true)
	if err != nil {
		t.Fatal(err)
	}
	// Malformed query time -> 400 from the filter parser.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/api-logs/analytics?from=not-a-time", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("malformed time status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Classified invalid window -> 400.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/api-logs/analytics", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid window status=%d body=%s", rec.Code, rec.Body.String())
	}

	forbidden, err := newCallLogMediaAnalyticsHandler(&fakeCallLogReader{}, nil, analytics, false)
	if err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	forbidden.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/api-logs/analytics", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("forbidden status=%d", rec.Code)
	}
}

func TestCallLogAnalyticsNilReaderFailsClosed(t *testing.T) {
	h, err := newCallLogMediaAnalyticsHandler(&fakeCallLogReader{}, nil, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/api-logs/analytics", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil analytics status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestCallLogAnalyticsRoutePrefixedBeforeDetail(t *testing.T) {
	analytics := &fakeCallLogAnalytics{out: api.CallLogAnalytics{
		Trend: []api.CallLogTrendPoint{}, Models: []api.CallLogModelStat{},
		Users: []api.CallLogUserStat{}, Failures: []api.CallLogFailureStat{},
	}}
	h, err := newCallLogMediaAnalyticsHandler(&fakeCallLogReader{}, nil, analytics, true)
	if err != nil {
		t.Fatal(err)
	}
	// The analytics path must not be mistaken for a detail id "analytics".
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/api-logs/analytics", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("analytics status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"kpi"`) {
		t.Fatalf("body = %s", rec.Body.String())
	}
}
