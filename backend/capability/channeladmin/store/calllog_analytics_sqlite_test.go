package store

import (
	"context"
	"fmt"
	"testing"
	"time"

	"bashart/backend/capability/channeladmin/api"
)

func seedAnalyticsLogs(t *testing.T, s *S, base time.Time) {
	t.Helper()
	ctx := context.Background()
	day1 := base
	day2 := base.Add(-24 * time.Hour)
	seed := []api.ApiCallLog{
		{ID: "al1", UserID: "u1", ChannelID: "c1", Model: "model-a", Capability: "image",
			Status: "succeeded", HTTPStatus: 200, LatencyMS: 100, CreatedAt: day1},
		{ID: "al2", UserID: "u1", ChannelID: "c1", Model: "model-a", Capability: "image",
			Status: "succeeded", HTTPStatus: 200, LatencyMS: 200, CreatedAt: day1.Add(time.Minute)},
		{ID: "al3", UserID: "u1", ChannelID: "c1", Model: "model-a", Capability: "image",
			Status: "failed", HTTPStatus: 500, LatencyMS: 300, ErrorSummary: "boom", CreatedAt: day1.Add(2 * time.Minute)},
		{ID: "al4", UserID: "u2", ChannelID: "c1", Model: "model-b", Capability: "video",
			Status: "succeeded", HTTPStatus: 200, LatencyMS: 150, CreatedAt: day2},
		{ID: "al5", UserID: "u2", ChannelID: "c2", Model: "model-b", Capability: "video",
			Status: "failed", HTTPStatus: 503, LatencyMS: 50, ErrorSummary: "down", CreatedAt: day2.Add(time.Minute)},
	}
	for _, entry := range seed {
		if err := s.InsertCallLog(ctx, entry); err != nil {
			t.Fatal(err)
		}
	}
}

func TestStore_CallLogAnalyticsAggregate(t *testing.T) {
	ctx := context.Background()
	s := newStore(t, openSQLite(t))
	base := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	seedAnalyticsLogs(t, s, base)

	out, err := s.CallLogAnalytics(ctx, api.CallLogFilter{From: base.Add(-48 * time.Hour), To: base.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}

	// KPI: 5 requests, 3 succeeded, 2 failed, rate 0.6, avg 160, 2 users.
	if out.KPI.Total != 5 || out.KPI.Succeeded != 3 || out.KPI.Failed != 2 {
		t.Fatalf("KPI counts = %+v", out.KPI)
	}
	if out.KPI.SuccessRate == nil || *out.KPI.SuccessRate != 3.0/5.0 {
		t.Fatalf("success rate = %v", out.KPI.SuccessRate)
	}
	if out.KPI.AvgLatencyMS != 160 {
		t.Fatalf("avg latency = %d, want 160", out.KPI.AvgLatencyMS)
	}
	if out.KPI.UniqueUsers != 2 {
		t.Fatalf("unique users = %d, want 2", out.KPI.UniqueUsers)
	}
	// Sorted [50,100,150,200,300]; offset=(5-1)*95/100=3 -> 200.
	if out.KPI.P95LatencyMS != 200 {
		t.Fatalf("p95 = %d, want 200", out.KPI.P95LatencyMS)
	}

	// Trend: two UTC days, ascending.
	if len(out.Trend) != 2 {
		t.Fatalf("trend = %+v", out.Trend)
	}
	if out.Trend[0].Day != "2026-12-18" || out.Trend[1].Day != "2026-12-19" {
		t.Fatalf("trend days = %+v", out.Trend)
	}
	if out.Trend[1].Requests != 3 || out.Trend[1].Succeeded != 2 || out.Trend[1].Failed != 1 {
		t.Fatalf("trend day19 = %+v", out.Trend[1])
	}

	// Models: model-a/image 3, model-b/video 2.
	if len(out.Models) != 2 {
		t.Fatalf("models = %+v", out.Models)
	}
	if out.Models[0].Model != "model-a" || out.Models[0].Requests != 3 || out.Models[0].UniqueUsers != 1 {
		t.Fatalf("model-a = %+v", out.Models[0])
	}
	if out.Models[1].Model != "model-b" || out.Models[1].Requests != 2 {
		t.Fatalf("model-b = %+v", out.Models[1])
	}

	// Users: u1 3, u2 2, ordered by count desc.
	if len(out.Users) != 2 || out.Users[0].UserID != "u1" || out.Users[1].UserID != "u2" {
		t.Fatalf("users = %+v", out.Users)
	}
	if out.Users[0].Requests != 3 || out.Users[1].Requests != 2 {
		t.Fatalf("user counts = %+v", out.Users)
	}
	if out.Users[0].LastSeenAt.IsZero() {
		t.Fatal("user last_seen_at missing")
	}

	// Failures: two distinct (model, capability, summary) buckets.
	if len(out.Failures) != 2 {
		t.Fatalf("failures = %+v", out.Failures)
	}
	bySummary := map[string]int64{}
	for _, f := range out.Failures {
		bySummary[f.ErrorSummary] = f.Count
	}
	if bySummary["boom"] != 1 || bySummary["down"] != 1 {
		t.Fatalf("failure counts = %+v", bySummary)
	}
}

func TestStore_CallLogAnalyticsFilters(t *testing.T) {
	ctx := context.Background()
	s := newStore(t, openSQLite(t))
	base := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	seedAnalyticsLogs(t, s, base)

	cases := []struct {
		name     string
		filter   api.CallLogFilter
		total    int64
		models   int
		failures int
	}{
		{"user", api.CallLogFilter{UserID: "u1"}, 3, 1, 1},
		{"model", api.CallLogFilter{Model: "model-b"}, 2, 1, 1},
		{"capability", api.CallLogFilter{Capability: "video"}, 2, 1, 1},
		{"status", api.CallLogFilter{Status: "failed"}, 2, 2, 2},
		{"keyword", api.CallLogFilter{Keyword: "boom"}, 1, 1, 1},
		{"channel", api.CallLogFilter{ChannelID: "c2"}, 1, 1, 1},
		{
			"time window",
			api.CallLogFilter{From: base.Add(-time.Hour), To: base.Add(time.Hour)},
			3, 1, 1,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := s.CallLogAnalytics(ctx, tc.filter)
			if err != nil {
				t.Fatal(err)
			}
			if out.KPI.Total != tc.total {
				t.Fatalf("total = %d, want %d (%+v)", out.KPI.Total, tc.total, out.KPI)
			}
			if len(out.Models) != tc.models {
				t.Fatalf("models = %d, want %d (%+v)", len(out.Models), tc.models, out.Models)
			}
			if len(out.Failures) != tc.failures {
				t.Fatalf("failures = %d, want %d (%+v)", len(out.Failures), tc.failures, out.Failures)
			}
		})
	}
}

func TestStore_CallLogAnalyticsEmptyTable(t *testing.T) {
	ctx := context.Background()
	s := newStore(t, openSQLite(t))
	out, err := s.CallLogAnalytics(ctx, api.CallLogFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if out.KPI.Total != 0 || out.KPI.SuccessRate != nil || out.KPI.AvgLatencyMS != 0 || out.KPI.P95LatencyMS != 0 {
		t.Fatalf("empty KPI = %+v", out.KPI)
	}
	if out.Trend == nil || len(out.Trend) != 0 {
		t.Fatalf("trend must be empty slice, got %+v", out.Trend)
	}
	if out.Models == nil || len(out.Models) != 0 {
		t.Fatalf("models must be empty slice, got %+v", out.Models)
	}
	if out.Users == nil || len(out.Users) != 0 {
		t.Fatalf("users must be empty slice, got %+v", out.Users)
	}
	if out.Failures == nil || len(out.Failures) != 0 {
		t.Fatalf("failures must be empty slice, got %+v", out.Failures)
	}
}

func TestStore_CallLogAnalyticsP95(t *testing.T) {
	ctx := context.Background()
	s := newStore(t, openSQLite(t))
	base := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	// 100 rows with latency 1..100; sorted P95 index (100-1)*95/100=94 -> value 95.
	for i := 1; i <= 100; i++ {
		if err := s.InsertCallLog(ctx, api.ApiCallLog{
			ID: fmt.Sprintf("p%03d", i), UserID: "u1", Model: "m1", Capability: "image",
			Status: "succeeded", HTTPStatus: 200, LatencyMS: int64(i), CreatedAt: base.Add(time.Duration(i) * time.Second),
		}); err != nil {
			t.Fatal(err)
		}
	}
	out, err := s.CallLogAnalytics(ctx, api.CallLogFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if out.KPI.P95LatencyMS != 95 {
		t.Fatalf("p95 = %d, want 95", out.KPI.P95LatencyMS)
	}
}

func TestStore_CallLogAnalyticsModelLimit(t *testing.T) {
	ctx := context.Background()
	s := newStore(t, openSQLite(t))
	base := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	for i := 0; i < 55; i++ {
		if err := s.InsertCallLog(ctx, api.ApiCallLog{
			ID:     fmt.Sprintf("g%02d", i),
			UserID: "u1",
			Model:  fmt.Sprintf("model-%02d", i), Capability: "image",
			Status: "succeeded", HTTPStatus: 200, LatencyMS: 10, CreatedAt: base,
		}); err != nil {
			t.Fatal(err)
		}
	}
	out, err := s.CallLogAnalytics(ctx, api.CallLogFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Models) != analyticsGroupLimit {
		t.Fatalf("models = %d, want limit %d", len(out.Models), analyticsGroupLimit)
	}
}

func TestStore_CallLogAnalyticsModelPercentiles(t *testing.T) {
	ctx := context.Background()
	s := newStore(t, openSQLite(t))
	base := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	// model-a/image: latencies 10..50 (5 rows). Sorted: [10,20,30,40,50].
	// P50 offset (5-1)*50/100=2 -> 30; P95 offset (5-1)*95/100=3 -> 40.
	for i, latency := range []int64{10, 20, 30, 40, 50} {
		if err := s.InsertCallLog(ctx, api.ApiCallLog{
			ID: fmt.Sprintf("pa%d", i), UserID: "u1", Model: "model-a", Capability: "image",
			Status: "succeeded", HTTPStatus: 200, LatencyMS: latency, CreatedAt: base.Add(time.Duration(i) * time.Minute),
		}); err != nil {
			t.Fatal(err)
		}
	}
	// model-b/video: latencies 100,200 (2 rows). Offsets (2-1)*p/100=0 -> 100.
	for i, latency := range []int64{100, 200} {
		if err := s.InsertCallLog(ctx, api.ApiCallLog{
			ID: fmt.Sprintf("pb%d", i), UserID: "u2", Model: "model-b", Capability: "video",
			Status: "succeeded", HTTPStatus: 200, LatencyMS: latency, CreatedAt: base.Add(time.Duration(i) * time.Minute),
		}); err != nil {
			t.Fatal(err)
		}
	}

	out, err := s.CallLogAnalytics(ctx, api.CallLogFilter{})
	if err != nil {
		t.Fatal(err)
	}
	byModel := map[string]api.CallLogModelStat{}
	for _, m := range out.Models {
		byModel[m.Model] = m
	}
	a := byModel["model-a"]
	if a.P50LatencyMS != 30 || a.P95LatencyMS != 40 {
		t.Fatalf("model-a percentiles = p50=%d p95=%d, want 30/40", a.P50LatencyMS, a.P95LatencyMS)
	}
	b := byModel["model-b"]
	if b.P50LatencyMS != 100 || b.P95LatencyMS != 100 {
		t.Fatalf("model-b percentiles = p50=%d p95=%d, want 100/100", b.P50LatencyMS, b.P95LatencyMS)
	}
}

func TestStore_CallLogAnalyticsErrorTypes(t *testing.T) {
	ctx := context.Background()
	s := newStore(t, openSQLite(t))
	base := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	seed := []api.ApiCallLog{
		{ID: "e1", UserID: "u1", Model: "model-a", Capability: "image", Status: "failed", HTTPStatus: 500, ErrorSummary: "Request Timeout", CreatedAt: base},
		{ID: "e2", UserID: "u1", Model: "model-a", Capability: "image", Status: "failed", HTTPStatus: 500, ErrorSummary: "context deadline exceeded", CreatedAt: base.Add(time.Minute)},
		{ID: "e3", UserID: "u2", Model: "model-b", Capability: "video", Status: "failed", HTTPStatus: 504, ErrorSummary: "504 Gateway Time-out", CreatedAt: base.Add(2 * time.Minute)},
		{ID: "e4", UserID: "u2", Model: "model-c", Capability: "text", Status: "failed", HTTPStatus: 500, ErrorSummary: "internal boom", CreatedAt: base.Add(3 * time.Minute)},
		{ID: "e5", UserID: "u3", Model: "model-d", Capability: "text", Status: "failed", HTTPStatus: 500, ErrorSummary: "", CreatedAt: base.Add(4 * time.Minute)},
		{ID: "e6", UserID: "u3", Model: "model-e", Capability: "text", Status: "failed", HTTPStatus: 500, ErrorSummary: "   ", CreatedAt: base.Add(5 * time.Minute)},
	}
	for _, entry := range seed {
		if err := s.InsertCallLog(ctx, entry); err != nil {
			t.Fatal(err)
		}
	}

	out, err := s.CallLogAnalytics(ctx, api.CallLogFilter{})
	if err != nil {
		t.Fatal(err)
	}
	bySummary := map[string]api.CallLogFailureStat{}
	for _, f := range out.Failures {
		bySummary[f.ErrorSummary] = f
	}
	wantTimeout := map[string]bool{"Request Timeout": true, "context deadline exceeded": true, "504 Gateway Time-out": true}
	for summary := range wantTimeout {
		if got := bySummary[summary]; got.ErrorType != api.ErrorTypeTimeout {
			t.Fatalf("summary %q errorType = %q, want timeout", summary, got.ErrorType)
		}
	}
	for _, summary := range []string{"internal boom", "", "   "} {
		if got := bySummary[summary]; got.ErrorType != api.ErrorTypeOther {
			t.Fatalf("summary %q errorType = %q, want other", summary, got.ErrorType)
		}
	}
	if len(bySummary) != 6 {
		t.Fatalf("failure buckets = %d, want 6: %+v", len(bySummary), out.Failures)
	}
}

func TestStore_CallLogAnalyticsTopModels(t *testing.T) {
	ctx := context.Background()
	s := newStore(t, openSQLite(t))
	base := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	// u1: model-a x3, model-b x2, model-c x1, model-d x1 (c/d tie -> c asc).
	u1Models := []string{"model-a", "model-a", "model-a", "model-b", "model-b", "model-c", "model-d"}
	for i, model := range u1Models {
		if err := s.InsertCallLog(ctx, api.ApiCallLog{
			ID: fmt.Sprintf("tu1-%d", i), UserID: "u1", Model: model, Capability: "image",
			Status: "succeeded", HTTPStatus: 200, LatencyMS: 10, CreatedAt: base.Add(time.Duration(i) * time.Minute),
		}); err != nil {
			t.Fatal(err)
		}
	}
	// u2: model-a x1, model-b x1 (tie -> a asc).
	for i, model := range []string{"model-a", "model-b"} {
		if err := s.InsertCallLog(ctx, api.ApiCallLog{
			ID: fmt.Sprintf("tu2-%d", i), UserID: "u2", Model: model, Capability: "image",
			Status: "succeeded", HTTPStatus: 200, LatencyMS: 10, CreatedAt: base.Add(time.Duration(i) * time.Minute),
		}); err != nil {
			t.Fatal(err)
		}
	}

	out, err := s.CallLogAnalytics(ctx, api.CallLogFilter{})
	if err != nil {
		t.Fatal(err)
	}
	byUser := map[string]api.CallLogUserStat{}
	for _, u := range out.Users {
		byUser[u.UserID] = u
	}
	u1 := byUser["u1"]
	wantU1 := []string{"model-a", "model-b", "model-c"}
	if len(u1.TopModels) != len(wantU1) {
		t.Fatalf("u1 top models = %v, want %v", u1.TopModels, wantU1)
	}
	for i := range wantU1 {
		if u1.TopModels[i] != wantU1[i] {
			t.Fatalf("u1 top models = %v, want %v", u1.TopModels, wantU1)
		}
	}
	u2 := byUser["u2"]
	wantU2 := []string{"model-a", "model-b"}
	if len(u2.TopModels) != len(wantU2) {
		t.Fatalf("u2 top models = %v, want %v", u2.TopModels, wantU2)
	}
	for i := range wantU2 {
		if u2.TopModels[i] != wantU2[i] {
			t.Fatalf("u2 top models = %v, want %v", u2.TopModels, wantU2)
		}
	}
}

func TestDeriveErrorType(t *testing.T) {
	cases := []struct {
		summary string
		want    string
	}{
		{"Timeout", api.ErrorTypeTimeout},
		{"Request Timeout", api.ErrorTypeTimeout},
		{"timed out", api.ErrorTypeTimeout},
		{"context deadline exceeded", api.ErrorTypeTimeout},
		{"DEADLINE EXCEEDED", api.ErrorTypeTimeout},
		{"upstream 504", api.ErrorTypeTimeout},
		{"504 Gateway Time-out", api.ErrorTypeTimeout},
		{"internal boom", api.ErrorTypeOther},
		{"500 Internal Server Error", api.ErrorTypeOther},
		{"", api.ErrorTypeOther},
		{"   ", api.ErrorTypeOther},
	}
	for _, tc := range cases {
		if got := deriveErrorType(tc.summary); got != tc.want {
			t.Fatalf("deriveErrorType(%q) = %q, want %q", tc.summary, got, tc.want)
		}
	}
}
