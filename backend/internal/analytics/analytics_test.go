package analytics

import (
	"encoding/csv"
	"errors"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestNormalizeFilterDefaultsAndClampsRanges(t *testing.T) {
	now := time.Now().UTC()
	defaults := NormalizeFilter(Query{})
	if got := defaults.To.Sub(defaults.From); got != 30*24*time.Hour {
		t.Fatalf("default window = %v, want 30d", got)
	}
	if defaults.To.Hour() != 0 || defaults.To.Minute() != 0 || defaults.To.Second() != 0 {
		t.Fatalf("default to must be UTC midnight: %v", defaults.To)
	}
	if defaults.From.After(now) {
		t.Fatalf("default from = %v is in the future", defaults.From)
	}

	dayOnly := NormalizeFilter(Query{From: "2026-01-01", To: "2026-01-02"})
	if !dayOnly.From.Equal(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("day-only from = %v", dayOnly.From)
	}
	if !dayOnly.To.Equal(time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("day-only to must be exclusive next day: %v", dayOnly.To)
	}

	clamped := NormalizeFilter(Query{From: "2026-01-01T00:00:00Z", To: "2027-06-01T00:00:00Z"})
	if got := clamped.To.Sub(clamped.From); got < 365*24*time.Hour || got > 366*24*time.Hour {
		t.Fatalf("clamped window = %v, want at most 366d", got)
	}

	reversed := NormalizeFilter(Query{From: "2026-05-02", To: "2026-05-01"})
	if !reversed.To.After(reversed.From) {
		t.Fatalf("reversed range not repaired: %v..%v", reversed.From, reversed.To)
	}

	dimension := NormalizeFilter(Query{UserID: " u1 ", Model: " m1 ", ChannelID: " c1 ", Capability: " IMAGE "})
	if dimension.UserID != "u1" || dimension.Model != "m1" || dimension.ChannelID != "c1" || dimension.Capability != "image" {
		t.Fatalf("dimension filter = %+v", dimension)
	}
	if NormalizeCapability("unknown") != "" || NormalizeCapability(" text ") != "text" {
		t.Fatal("capability normalization changed")
	}
}

func TestBuildOverviewEmptyRangeKeepsZeroValues(t *testing.T) {
	filter := Filter{From: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)}
	overview := BuildOverview(filter, OverviewSnapshot{})
	if overview.KPI != (KPI{}) {
		t.Fatalf("empty KPI = %+v", overview.KPI)
	}
	if len(overview.Trend) != 3 {
		t.Fatalf("empty trend length = %d, want 3", len(overview.Trend))
	}
	for _, point := range overview.Trend {
		if point.Tasks != 0 || point.Requests != 0 || point.ActiveUsers != 0 || point.RequestSuccessRate != nil || point.ConsumedMicrocredits != 0 {
			t.Fatalf("empty trend point = %+v", point)
		}
	}
	if overview.Models == nil || overview.Users == nil || overview.Failures == nil {
		t.Fatal("empty overview must keep non-nil slices")
	}
	if len(overview.Models)+len(overview.Users)+len(overview.Failures) != 0 {
		t.Fatalf("empty overview rows = %+v", overview)
	}
	if overview.KPI.Finance.ProfitMicrocredits != nil || overview.KPI.Finance.ProfitMargin != nil {
		t.Fatal("empty finance must not fabricate profit")
	}
}

func TestBuildOverviewAggregatesTaskRequestAndUserViews(t *testing.T) {
	day1 := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	day2 := time.Date(2026, 3, 2, 10, 0, 0, 0, time.UTC)
	day3 := time.Date(2026, 3, 3, 10, 0, 0, 0, time.UTC)
	filter := Filter{From: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)}
	snapshot := OverviewSnapshot{
		Tasks: []TaskFact{
			{ID: "t1", UserID: "u1", Model: "m1", Capability: "text", Status: model.TaskStatusSucceeded, CreatedAt: day1},
			{ID: "t2", UserID: "u2", Model: "m1", Capability: "image", Status: model.TaskStatusFailed, CreatedAt: day1},
			{ID: "t3", UserID: "u1", Model: "m1", Capability: "text", Status: model.TaskStatusCancelled, CreatedAt: day2},
		},
		RollingTasks: []TaskFact{
			{ID: "t1", UserID: "u1", Model: "m1", Capability: "text", Status: model.TaskStatusSucceeded, CreatedAt: day1},
		},
		Logs: []model.ApiCallLog{
			{ID: "l1", UserID: "u1", Model: "m1", Capability: "text", Status: model.ApiCallStatusSucceeded, RequestKind: "create", CreatedAt: day1, DurationMs: 100, UsageAvailable: true, InputTokens: 10, OutputTokens: 20, CachedTokens: 2},
			{ID: "l2", UserID: "u2", Model: "m1", Capability: "image", Status: model.ApiCallStatusFailed, StatusCode: 429, RequestKind: "create", CreatedAt: day1, DurationMs: 300, ErrorCode: "rate_limit", Error: "rate limit exceeded"},
			{ID: "l3", UserID: "u2", Model: "m1", Capability: "image", Status: model.ApiCallStatusSucceeded, RequestKind: "poll", CreatedAt: day1, DurationMs: 500},
			{ID: "l4", UserID: "u1", Model: "m1", Capability: "text", Status: model.ApiCallStatusSucceeded, RequestKind: "create", CreatedAt: day2, DurationMs: 200},
		},
		Activities: []model.UserDailyActivity{
			{Day: day1, UserID: "u1", TaskCount: 1},
			{Day: day1, UserID: "u3", AgentMessageCount: 2},
			{Day: day3, UserID: "u4"},
		},
		Users: []model.User{{ID: "u1", Username: "creator", DisplayName: "创作者"}},
	}
	overview := BuildOverview(filter, snapshot)
	if overview.KPI.GenerationTasks != 3 || overview.KPI.UpstreamRequests != 3 {
		t.Fatalf("KPI counts = %+v", overview.KPI)
	}
	if overview.KPI.SuccessRate < 66.6 || overview.KPI.SuccessRate > 66.7 {
		t.Fatalf("success rate = %v, want 66.6..66.7", overview.KPI.SuccessRate)
	}
	if overview.KPI.ActiveUsers != 3 {
		t.Fatalf("active users = %d, want 3 (u1,u2,u3; zero activity ignored)", overview.KPI.ActiveUsers)
	}
	if overview.KPI.P95DurationMs != 300 {
		t.Fatalf("p95 = %d, want 300 (poll excluded)", overview.KPI.P95DurationMs)
	}
	if overview.KPI.DAU != 0 || overview.KPI.WAU != 2 || overview.KPI.MAU != 2 {
		t.Fatalf("rolling users = dau:%d wau:%d mau:%d", overview.KPI.DAU, overview.KPI.WAU, overview.KPI.MAU)
	}

	trend := map[string]TrendPoint{}
	for _, point := range overview.Trend {
		trend[point.Day] = point
	}
	if trend["2026-03-01"].Tasks != 2 || trend["2026-03-01"].Requests != 2 || trend["2026-03-01"].ActiveUsers != 3 {
		t.Fatalf("day1 trend = %+v", trend["2026-03-01"])
	}
	if rate := trend["2026-03-01"].RequestSuccessRate; rate == nil || *rate != 50 {
		t.Fatalf("day1 request success rate = %v, want 50", rate)
	}
	if trend["2026-03-02"].Tasks != 1 || trend["2026-03-02"].Requests != 1 || trend["2026-03-02"].ActiveUsers != 1 {
		t.Fatalf("day2 trend = %+v", trend["2026-03-02"])
	}
	if trend["2026-03-03"].RequestSuccessRate != nil || trend["2026-03-03"].Tasks != 0 {
		t.Fatalf("day3 trend must stay empty: %+v", trend["2026-03-03"])
	}

	models := map[string]ModelRow{}
	for _, row := range overview.Models {
		models[row.Model+"/"+row.Capability] = row
	}
	if row := models["m1/text"]; row.Tasks != 2 || row.Requests != 2 || row.UniqueUsers != 1 || row.TaskSuccessRate == nil || *row.TaskSuccessRate != 100 || row.InputTokens != 10 || !row.UsageAvailable {
		t.Fatalf("m1/text row = %+v", row)
	}
	if row := models["m1/image"]; row.Tasks != 1 || row.Requests != 1 || row.TaskSuccessRate == nil || *row.TaskSuccessRate != 0 {
		t.Fatalf("m1/image row = %+v", row)
	}

	users := map[string]UserRow{}
	for _, row := range overview.Users {
		users[row.UserID] = row
	}
	if row := users["u1"]; row.Name != "创作者" || row.Tasks != 2 || row.ActiveDays != 1 || row.CommonModel != "m1" {
		t.Fatalf("u1 row = %+v", row)
	}
	if len(overview.Failures) != 1 || overview.Failures[0].Type != "限流" || overview.Failures[0].Count != 1 || overview.Failures[0].LastError != "rate limit exceeded" {
		t.Fatalf("failures = %+v", overview.Failures)
	}
}

func TestBuildOverviewCreationDimensionSkipsActivityRollup(t *testing.T) {
	day := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	filter := Filter{From: day.Add(-time.Hour), To: day.Add(24 * time.Hour), Model: "m1"}
	snapshot := OverviewSnapshot{
		Tasks:      []TaskFact{{ID: "t1", UserID: "u1", Model: "m1", Capability: "text", Status: model.TaskStatusSucceeded, CreatedAt: day}},
		Activities: []model.UserDailyActivity{{Day: day, UserID: "u9", AgentMessageCount: 1}},
		Logs:       []model.ApiCallLog{{ID: "l1", UserID: "u1", Model: "m1", Capability: "text", Status: model.ApiCallStatusSucceeded, RequestKind: "create", CreatedAt: day}},
	}
	overview := BuildOverview(filter, snapshot)
	if overview.KPI.ActiveUsers != 1 {
		t.Fatalf("dimension filter must not count activity-only users: %+v", overview.KPI)
	}
	for _, row := range overview.Users {
		if row.UserID == "u9" {
			t.Fatalf("dimension filter must not create activity-only user rows: %+v", row)
		}
	}
}

func TestFinancialRecordsDeduplicatesAndSkipsAuxiliaryStages(t *testing.T) {
	now := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	costOrder := model.BillingOrder{
		ID: "paid", UserID: "u1", ChannelID: "c1", Status: model.BillingStatusSettled, ActualAmountMicrocredits: 900_000,
		BillingCostSnapshot: model.BillingCostSnapshot{CostBillingMode: "fixed_request", CostQuantity: 1, CostPricing: model.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 300_000}},
	}
	orders := map[string]model.BillingOrder{
		"paid":     costOrder,
		"unknown":  {ID: "unknown", UserID: "u1", ChannelID: "c1", Status: model.BillingStatusSettled, ActualAmountMicrocredits: 400_000},
		"reserved": {ID: "reserved", UserID: "u1", ChannelID: "c1", Status: model.BillingStatusReserved, ReservedAmountMicrocredits: 1_000_000},
		"other":    {ID: "other", UserID: "u2", ChannelID: "c1", Status: model.BillingStatusSettled, ActualAmountMicrocredits: 500_000},
	}
	base := model.ApiCallLog{UserID: "u1", ChannelID: "c1", Billable: true, Model: "m1", Capability: "text", Status: model.ApiCallStatusSucceeded}
	first := base
	first.ID, first.BillingOrderID, first.RequestKind, first.CreatedAt = "paid-first", "paid", "create", now
	retry := base
	retry.ID, retry.BillingOrderID, retry.RequestKind, retry.CreatedAt = "paid-retry", "paid", "create", now.Add(time.Second)
	poll := base
	poll.ID, poll.BillingOrderID, poll.RequestKind, poll.CreatedAt = "paid-poll", "paid", "poll", now.Add(-time.Second)
	unknown := base
	unknown.ID, unknown.BillingOrderID, unknown.RequestKind, unknown.CreatedAt = "unknown", "unknown", "create", now
	reserved := base
	reserved.ID, reserved.BillingOrderID, reserved.RequestKind, reserved.CreatedAt = "reserved", "reserved", "create", now
	other := base
	other.ID, other.BillingOrderID, other.RequestKind, other.CreatedAt = "other", "other", "create", now
	logs := []model.ApiCallLog{first, retry, poll, unknown, reserved, other}

	records, err := FinancialRecords(logs, orders, Dependencies{CreditCost: testCreditCost})
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 {
		t.Fatalf("records = %+v, want only first paid + unknown", records)
	}
	if _, exists := records["paid-first"]; !exists {
		t.Fatalf("earliest billable create not selected: %+v", records)
	}
	if record := records["paid-first"]; record.Revenue != 900_000 || record.Cost == nil || *record.Cost != 300_000 {
		t.Fatalf("paid record = %+v", record)
	}
	if record := records["unknown"]; record.Revenue != 400_000 || record.Cost != nil {
		t.Fatalf("unknown cost record = %+v", record)
	}
}

func TestApplyFinanceKeepsProfitUnknownUntilEveryOrderHasCost(t *testing.T) {
	filter := Filter{From: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2026, 3, 3, 0, 0, 0, 0, time.UTC)}
	overview := BuildOverview(filter, OverviewSnapshot{})
	cost := int64(300_000)
	records := map[string]FinancialRecord{
		"a": {Log: model.ApiCallLog{ID: "a", Model: "m1", Capability: "text", CreatedAt: time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)}, Revenue: 900_000, Cost: &cost},
		"b": {Log: model.ApiCallLog{ID: "b", Model: "m1", Capability: "text", CreatedAt: time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)}, Revenue: 400_000},
	}
	ApplyFinance(overview, records)
	if overview.KPI.Finance.SettledOrders != 2 || overview.KPI.Finance.CostedOrders != 1 || overview.KPI.Finance.RevenueMicrocredits != 1_300_000 {
		t.Fatalf("finance = %+v", overview.KPI.Finance)
	}
	if overview.KPI.Finance.ProfitMicrocredits != nil || overview.KPI.Finance.ProfitMargin != nil {
		t.Fatalf("partial cost must keep profit unknown: %+v", overview.KPI.Finance)
	}
	var consumed int64
	for _, point := range overview.Trend {
		consumed += point.ConsumedMicrocredits
	}
	if consumed != 1_300_000 {
		t.Fatalf("trend consumed = %d", consumed)
	}

	complete := BuildOverview(filter, OverviewSnapshot{})
	ApplyFinance(complete, map[string]FinancialRecord{"a": {Revenue: 900_000, Cost: &cost}})
	if complete.KPI.Finance.ProfitMicrocredits == nil || *complete.KPI.Finance.ProfitMicrocredits != 600_000 {
		t.Fatalf("complete finance profit = %+v", complete.KPI.Finance)
	}
	if complete.KPI.Finance.ProfitMargin == nil || *complete.KPI.Finance.ProfitMargin < 66.6 || *complete.KPI.Finance.ProfitMargin > 66.7 {
		t.Fatalf("complete finance margin = %v", complete.KPI.Finance.ProfitMargin)
	}
}

func TestDecorateLogsBillingTaskAndChannelFallbacks(t *testing.T) {
	settled := model.BillingOrder{
		ID: "order", UserID: "u1", ChannelID: "c1", Status: model.BillingStatusSettled,
		ReservedAmountMicrocredits: 1_000_000, ActualAmountMicrocredits: 780_000,
		BillingCostSnapshot: model.BillingCostSnapshot{CostBillingMode: "fixed_request", CostQuantity: 1, CostPricing: model.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 456_789}},
	}
	logs := []model.ApiCallLog{
		{ID: "settled", UserID: "u1", ChannelID: "c1", BillingOrderID: "order", Billable: true, TaskID: "task-image", Capability: "image", CreatedAt: time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)},
		{ID: "deleted", UserID: "u1", ChannelID: "gone", BillingOrderID: "order", Billable: true, TaskID: "task-other"},
		{ID: "custom", UserID: "u2", Capability: "text"},
		{ID: "video", UserID: "u1", TaskID: "task-video", Capability: "video"},
	}
	decoration := Decoration{
		ChannelNames: map[string]string{"c1": "供应渠道"},
		Users:        map[string]UserRef{"u1": {DisplayName: "创作者", Username: "creator"}},
		Tasks: map[string]TaskRef{
			"task-image": {UserID: "u1", Status: model.TaskStatusSucceeded, MediaStage: "ready", PreviewURL: "/api/resources/res-1/file", PreviewKind: "image"},
			"task-other": {UserID: "u2", PreviewURL: "https://cdn.example.com/a.png", PreviewKind: "image"},
			"task-video": {UserID: "u1", Status: model.TaskStatusRunning, MediaStage: "polling", PreviewURL: "https://cdn.example.com/a.mp4", PreviewKind: "video"},
		},
		Orders: map[string]model.BillingOrder{"order": settled},
	}
	if err := DecorateLogs(logs, decoration, Dependencies{CreditCost: testCreditCost}); err != nil {
		t.Fatal(err)
	}
	if logs[0].ChannelName != "供应渠道" || logs[0].UserDisplayName != "创作者" || logs[0].UserAccount != "creator" {
		t.Fatalf("display decoration = %+v", logs[0])
	}
	if !logs[0].BillingAvailable || logs[0].BillingStatus != model.BillingStatusSettled || logs[0].BillingReservedAmount != 1_000_000 || logs[0].BillingSettledAmount == nil || *logs[0].BillingSettledAmount != 780_000 {
		t.Fatalf("billing snapshot = %+v", logs[0])
	}
	if !logs[0].CreditCostConfigured || logs[0].CreditCostMicrocredits == nil || *logs[0].CreditCostMicrocredits != 456_789 {
		t.Fatalf("cost snapshot = %+v", logs[0])
	}
	if !logs[0].StartedAt.Equal(logs[0].CreatedAt) {
		t.Fatalf("started at fallback = %v, want %v", logs[0].StartedAt, logs[0].CreatedAt)
	}
	if logs[0].TaskStatus != model.TaskStatusSucceeded || logs[0].MediaPreviewURL != "/api/admin/api-logs/settled/media" || logs[0].MediaPreviewKind != "image" {
		t.Fatalf("internal media preview = %+v", logs[0])
	}
	if logs[1].ChannelName != "已删除渠道" || logs[1].MediaPreviewURL != "" {
		t.Fatalf("deleted channel / cross-user task = %+v", logs[1])
	}
	if logs[2].ChannelName != "自定义渠道" || logs[2].BillingAvailable || logs[2].CreditCostMicrocredits != nil {
		t.Fatalf("custom channel decoration = %+v", logs[2])
	}
	if logs[3].MediaPreviewURL != "https://cdn.example.com/a.mp4" || logs[3].MediaPreviewKind != "video" {
		t.Fatalf("external media preview = %+v", logs[3])
	}
}

func TestStripLogBodiesDoesNotLeakUpstreamSecrets(t *testing.T) {
	secret := "sk-live-super-secret"
	logs := []model.ApiCallLog{
		{ID: "a", RequestBody: `{"headers":{"Authorization":"Bearer ` + secret + `"}}`, ResponseBody: `{"api_key":"` + secret + `"}`, Error: "upstream failed"},
	}
	if !strings.Contains(logs[0].RequestBody, secret) {
		t.Fatal("fixture must carry the secret before stripping")
	}
	StripLogBodies(logs)
	if logs[0].RequestBody != "" || logs[0].ResponseBody != "" {
		t.Fatalf("bodies not stripped: %+v", logs[0])
	}
	data, err := APICallLogsCSV(logs)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), secret) {
		t.Fatalf("csv leaked upstream secret: %s", data)
	}
}

func TestEnrichLogReadsUsageAndKeepsErrorsRedacted(t *testing.T) {
	semantics := Dependencies{
		FailureDetails: func(payload map[string]any) (string, string) {
			if payload["error"] == nil {
				return "", ""
			}
			return "invalid_request", "invalid parameter: size"
		},
		UserFacingError: func(statusCode int, body string) string {
			if strings.Contains(body, "sk-live") {
				return "模型服务拒绝了请求，请检查模型和参数"
			}
			return "上游请求失败"
		},
	}

	video := &model.ApiCallLog{Capability: "video", Path: "/api/v3/contents/generations/tasks/cgt-test"}
	EnrichLog(video, []byte(`{"id":"cgt-test","status":"succeeded","usage":{"completion_tokens":108900,"total_tokens":108900}}`), semantics)
	if !video.UsageAvailable || video.InputTokens != 0 || video.OutputTokens != 108900 || video.ProviderRequestID != "cgt-test" {
		t.Fatalf("video enrichment = %+v", video)
	}

	text := &model.ApiCallLog{Capability: "text", Path: "/v1/chat/completions"}
	stream := []byte("data: {\"id\":\"chatcmpl-test\",\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\n" +
		"data: {\"id\":\"chatcmpl-test\",\"choices\":[],\"usage\":{\"prompt_tokens\":23,\"completion_tokens\":7,\"prompt_tokens_details\":{\"cached_tokens\":5}}}\n\n" +
		"data: [DONE]\n\n")
	EnrichLog(text, stream, semantics)
	if !text.UsageAvailable || text.InputTokens != 23 || text.OutputTokens != 7 || text.CachedTokens != 5 {
		t.Fatalf("text stream enrichment = %+v", text)
	}

	failed := &model.ApiCallLog{Capability: "text", Status: model.ApiCallStatusFailed, StatusCode: 400, Error: "上游 HTTP 400"}
	EnrichLog(failed, []byte(`{"error":{"code":"invalid_request","message":"invalid parameter: size"},"api_key":"sk-live-super-secret"}`), semantics)
	if failed.ErrorCode != "invalid_request" {
		t.Fatalf("failure error code = %q", failed.ErrorCode)
	}
	if !strings.Contains(failed.Error, "模型服务拒绝了请求") || !strings.Contains(failed.Error, "invalid parameter: size") {
		t.Fatalf("failure summary = %q", failed.Error)
	}
	if strings.Contains(failed.Error, "sk-live-super-secret") {
		t.Fatalf("raw upstream secret leaked into Error: %q", failed.Error)
	}
}

func TestAnalyticsCSVKeepsOrderFinanceOnFirstBillableCallOnly(t *testing.T) {
	cost := int64(300_000)
	records := map[string]FinancialRecord{"paid": {Revenue: 900_000, Cost: &cost}}
	logs := []model.ApiCallLog{
		{ID: "paid", Model: "m1", Capability: "text", RequestKind: "create", Status: model.ApiCallStatusSucceeded, CreatedAt: time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)},
		{ID: "aux", Model: "auxiliary", Capability: "text", RequestKind: "poll", Status: model.ApiCallStatusSucceeded, CreatedAt: time.Date(2026, 3, 1, 9, 1, 0, 0, time.UTC)},
	}
	data, err := AnalyticsCSV(logs, records)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(data), "\xEF\xBB\xBF"))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[1][15] != "900000" || rows[1][16] != "300000" || rows[1][17] != "600000" {
		t.Fatalf("paid csv row = %v", rows[1])
	}
	if rows[2][15] != "" || rows[2][16] != "" || rows[2][17] != "" {
		t.Fatalf("auxiliary csv row must not carry order finance: %v", rows[2])
	}
}

func TestLogReferencesDeduplicatesBillingAndMediaIDs(t *testing.T) {
	orderIDs, taskIDs := LogReferences([]model.ApiCallLog{
		{ID: "a", Billable: true, BillingOrderID: "o1", Capability: "image", TaskID: "t1"},
		{ID: "b", Billable: true, BillingOrderID: "o1", Capability: "image", TaskID: "t1"},
		{ID: "c", Billable: true, BillingOrderID: "o2", Capability: "text", TaskID: "t2"},
		{ID: "d", Billable: false, BillingOrderID: "o3", Capability: "video", TaskID: "t3"},
	})
	if len(orderIDs) != 2 || orderIDs[0] != "o1" || orderIDs[1] != "o2" {
		t.Fatalf("order ids = %v", orderIDs)
	}
	if len(taskIDs) != 2 || taskIDs[0] != "t1" || taskIDs[1] != "t3" {
		t.Fatalf("task ids = %v", taskIDs)
	}
}

func TestClassifyAPICallErrorCategories(t *testing.T) {
	for _, test := range []struct {
		log  model.ApiCallLog
		want string
	}{
		{model.ApiCallLog{ErrorCode: contentModerationErrorCode}, "内容审核"},
		{model.ApiCallLog{StatusCode: 524}, "超时"},
		{model.ApiCallLog{Error: "upstream timeout"}, "超时"},
		{model.ApiCallLog{StatusCode: 403}, "鉴权失败"},
		{model.ApiCallLog{StatusCode: 429}, "限流"},
		{model.ApiCallLog{StatusCode: 400}, "请求参数"},
		{model.ApiCallLog{StatusCode: 502}, "上游服务"},
		{model.ApiCallLog{Error: "network unreachable"}, "网络或客户端"},
		{model.ApiCallLog{}, "未知错误"},
	} {
		if got := classifyAPICallError(test.log); got != test.want {
			t.Fatalf("classify(%+v) = %q, want %q", test.log, got, test.want)
		}
	}
}

// testCreditCost 模拟 billing.BillingCreditCost 的冻结快照口径：未配置成本返回
// nil，已配置返回快照单价；测试不 import billing。
func testCreditCost(order model.BillingOrder) (*int64, error) {
	if !order.CostPricing.Configured {
		return nil, nil
	}
	cost := order.CostPricing.UnitPriceMicrocredits
	return &cost, nil
}

func TestCreditCostPortIsRequiredAndInvoked(t *testing.T) {
	order := model.BillingOrder{
		ID: "order", UserID: "u1", ChannelID: "c1", Status: model.BillingStatusSettled, ActualAmountMicrocredits: 900_000,
		BillingCostSnapshot: model.BillingCostSnapshot{CostBillingMode: "fixed_request", CostQuantity: 1, CostPricing: model.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 456_789}},
	}
	logs := []model.ApiCallLog{{ID: "log", UserID: "u1", ChannelID: "c1", BillingOrderID: "order", Billable: true, Capability: "text"}}
	orders := map[string]model.BillingOrder{"order": order}

	if _, err := FinancialRecords(logs, orders, Dependencies{}); !errors.Is(err, ErrCreditCostPortMissing) {
		t.Fatalf("FinancialRecords without port = %v, want ErrCreditCostPortMissing", err)
	}
	if err := DecorateLogs(append([]model.ApiCallLog(nil), logs...), Decoration{Orders: orders}, Dependencies{}); !errors.Is(err, ErrCreditCostPortMissing) {
		t.Fatalf("DecorateLogs without port = %v, want ErrCreditCostPortMissing", err)
	}

	calls := 0
	dependencies := Dependencies{CreditCost: func(order model.BillingOrder) (*int64, error) {
		calls++
		cost := int64(42)
		return &cost, nil
	}}
	records, err := FinancialRecords(logs, orders, dependencies)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || records["log"].Cost == nil || *records["log"].Cost != 42 {
		t.Fatalf("injected cost not used: calls=%d records=%+v", calls, records)
	}

	decorated := append([]model.ApiCallLog(nil), logs...)
	if err := DecorateLogs(decorated, Decoration{Orders: orders}, dependencies); err != nil {
		t.Fatal(err)
	}
	if decorated[0].CreditCostMicrocredits == nil || *decorated[0].CreditCostMicrocredits != 42 {
		t.Fatalf("decorated injected cost = %+v", decorated[0].CreditCostMicrocredits)
	}
	if calls != 2 {
		t.Fatalf("credit cost port calls = %d, want 2", calls)
	}
}
