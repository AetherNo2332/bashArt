package main

import (
	"fmt"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"net/http"
	"strings"
	"testing"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
)

// Exercise the real composition and Raw/UseNumber semantic adapter. Enrichment
// does not query the DB, but the fixture supplies a real, owned store instance.
func step14AnalyticsEnrichmentTestRuntime(t *testing.T) *analytics.Application {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	app, err := newStep14AnalyticsRuntime(repository.New(db), &service.Service{})
	if err != nil {
		t.Fatal(err)
	}
	return app
}

func TestEnrichAPICallLogReadsArkVideoUsage(t *testing.T) {
	log := &model.ApiCallLog{Capability: "video", Path: "/api/v3/contents/generations/tasks/cgt-test"}
	step14AnalyticsEnrichmentTestRuntime(t).EnrichAPICallLog(log, []byte(`{"id":"cgt-test","status":"succeeded","usage":{"completion_tokens":108900,"total_tokens":108900}}`))
	if !log.UsageAvailable || log.InputTokens != 0 || log.OutputTokens != 108900 {
		t.Fatalf("EnrichAPICallLog() = %#v", log)
	}

	fallback := &model.ApiCallLog{Capability: "video", Path: "/api/v3/contents/generations/tasks/cgt-test"}
	step14AnalyticsEnrichmentTestRuntime(t).EnrichAPICallLog(fallback, []byte(`{"usage":{"total_tokens":35800}}`))
	if !fallback.UsageAvailable || fallback.OutputTokens != 35800 {
		t.Fatalf("EnrichAPICallLog() total_tokens fallback = %#v", fallback)
	}

	missing := &model.ApiCallLog{Capability: "video", Path: "/api/v3/contents/generations/tasks/cgt-test"}
	step14AnalyticsEnrichmentTestRuntime(t).EnrichAPICallLog(missing, []byte(`{"usage":{}}`))
	if missing.UsageAvailable {
		t.Fatalf("EnrichAPICallLog() accepted empty Ark usage: %#v", missing)
	}
}

func TestEnrichAPICallLogPrefersNewAPIChannel2NestedTaskID(t *testing.T) {
	tests := []struct {
		name    string
		payload string
	}{
		{name: "snake case", payload: `{"id":"wrapper-id","data":{"task_id":"task-snake"}}`},
		{name: "camel case", payload: `{"id":"wrapper-id","data":{"taskId":"task-camel"}}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			log := &model.ApiCallLog{Capability: "video", Path: "/v1/video/generations"}
			step14AnalyticsEnrichmentTestRuntime(t).EnrichAPICallLog(log, []byte(test.payload))
			if !strings.HasPrefix(log.ProviderRequestID, "task-") {
				t.Fatalf("ProviderRequestID = %q, want nested upstream task ID", log.ProviderRequestID)
			}
		})
	}
}

func TestEnrichAPICallLogKeepsUserFacingAndUpstreamFailureDetails(t *testing.T) {
	log := &model.ApiCallLog{
		Status:     model.ApiCallStatusFailed,
		StatusCode: 400,
		Error:      "上游 HTTP 400",
	}
	step14AnalyticsEnrichmentTestRuntime(t).EnrichAPICallLog(log, []byte(`{"error":{"code":"invalid_request","message":"invalid parameter: size"}}`))
	if !strings.Contains(log.Error, "模型服务拒绝了请求，请检查模型和参数") {
		t.Fatalf("EnrichAPICallLog() missing user-facing category: %q", log.Error)
	}
	if !strings.Contains(log.Error, "invalid parameter: size") {
		t.Fatalf("EnrichAPICallLog() missing upstream detail: %q", log.Error)
	}
	if log.ErrorCode != "invalid_request" {
		t.Fatalf("EnrichAPICallLog() error code = %q", log.ErrorCode)
	}
}

func TestEnrichAPICallLogReadsChatCompletionStreamUsage(t *testing.T) {
	log := &model.ApiCallLog{Capability: "text", Path: "/v1/chat/completions"}
	stream := []byte("data: {\"id\":\"chatcmpl-test\",\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\n" +
		"data: {\"id\":\"chatcmpl-test\",\"choices\":[],\"usage\":{\"prompt_tokens\":23,\"completion_tokens\":7,\"prompt_tokens_details\":{\"cached_tokens\":5}}}\n\n" +
		"data: [DONE]\n\n")
	step14AnalyticsEnrichmentTestRuntime(t).EnrichAPICallLog(log, stream)
	if !log.UsageAvailable || log.InputTokens != 23 || log.OutputTokens != 7 || log.CachedTokens != 5 {
		t.Fatalf("EnrichAPICallLog() = %#v", log)
	}
}

func TestEnrichAPICallLogReadsResponsesStreamUsage(t *testing.T) {
	log := &model.ApiCallLog{Capability: "text", Path: "/v1/responses"}
	stream := []byte("event: response.output_text.delta\n" +
		"data: {\"type\":\"response.output_text.delta\",\"delta\":\"ok\"}\n\n" +
		"event: response.completed\n" +
		"data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp-test\",\"status\":\"completed\",\"usage\":{\"input_tokens\":31,\"output_tokens\":11,\"input_tokens_details\":{\"cached_tokens\":9}}}}\n\n")
	step14AnalyticsEnrichmentTestRuntime(t).EnrichAPICallLog(log, stream)
	if !log.UsageAvailable || log.InputTokens != 31 || log.OutputTokens != 11 || log.CachedTokens != 9 || log.ProviderRequestID != "resp-test" {
		t.Fatalf("EnrichAPICallLog() = %#v", log)
	}
}

func TestEnrichAPICallLogNormalizesCacheWriteUsage(t *testing.T) {
	// 归一口径：InputTokens 含缓存命中与缓存写入。
	for _, test := range []struct {
		name                              string
		body                              string
		input, output, cached, cacheWrite int64
	}{
		{
			// Anthropic 原生 input_tokens 不含缓存命中和缓存写入。
			name:  "anthropic message",
			body:  `{"id":"msg-1","type":"message","usage":{"input_tokens":20,"cache_creation_input_tokens":1000,"cache_read_input_tokens":300,"output_tokens":40}}`,
			input: 1320, output: 40, cached: 300, cacheWrite: 1000,
		},
		{
			name: "anthropic stream",
			body: "event: message_start\n" +
				"data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg-2\",\"usage\":{\"input_tokens\":12,\"cache_creation_input_tokens\":500,\"cache_read_input_tokens\":0,\"output_tokens\":1}}}\n\n" +
				"event: message_delta\n" +
				"data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":30}}\n\n",
			input: 512, output: 30, cached: 0, cacheWrite: 500,
		},
		{
			// 百炼显式缓存：prompt_tokens 已含创建和命中的缓存。
			name:  "dashscope explicit cache",
			body:  `{"usage":{"prompt_tokens":2174,"completion_tokens":20,"prompt_tokens_details":{"cached_tokens":0,"cache_creation_input_tokens":2156,"cache_type":"ephemeral"}}}`,
			input: 2174, output: 20, cached: 0, cacheWrite: 2156,
		},
		{
			name:  "openrouter cache write",
			body:  `{"usage":{"prompt_tokens":900,"completion_tokens":10,"prompt_tokens_details":{"cached_tokens":100,"cache_write_tokens":700}}}`,
			input: 900, output: 10, cached: 100, cacheWrite: 700,
		},
		{
			name:  "openai cached only",
			body:  `{"usage":{"prompt_tokens":64,"completion_tokens":8,"prompt_tokens_details":{"cached_tokens":32}}}`,
			input: 64, output: 8, cached: 32,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			log := &model.ApiCallLog{Capability: "text"}
			step14AnalyticsEnrichmentTestRuntime(t).EnrichAPICallLog(log, []byte(test.body))
			if !log.UsageAvailable || log.InputTokens != test.input || log.OutputTokens != test.output || log.CachedTokens != test.cached || log.CacheWriteTokens != test.cacheWrite {
				t.Fatalf("usage = input %d output %d cached %d write %d, want %d %d %d %d", log.InputTokens, log.OutputTokens, log.CachedTokens, log.CacheWriteTokens, test.input, test.output, test.cached, test.cacheWrite)
			}
		})
	}
}

func TestEnrichAPICallLogRejectsEmptyTextUsage(t *testing.T) {
	log := &model.ApiCallLog{Capability: "text", Path: "/v1/chat/completions"}
	step14AnalyticsEnrichmentTestRuntime(t).EnrichAPICallLog(log, []byte(`{"usage":{}}`))
	if log.UsageAvailable {
		t.Fatalf("EnrichAPICallLog() accepted empty text usage: %#v", log)
	}
}

func TestEnrichAPICallLogUsesSharedTerminalStatusVocabulary(t *testing.T) {
	for _, status := range []string{"FAILURE", "failed", "error", "expired", "canceled", "cancelled", "aborted", "TASK_STATUS_FAILED"} {
		t.Run(status, func(t *testing.T) {
			log := model.ApiCallLog{Capability: "video", RequestKind: "poll", Status: model.ApiCallStatusSucceeded, StatusCode: http.StatusOK}
			step14AnalyticsEnrichmentTestRuntime(t).EnrichAPICallLog(&log, []byte(`{"code":"success","message":"","data":{"task_id":"provider-task-1","status":"`+status+`","fail_reason":"上游失败"}}`))
			// 外层 code=success 是信封成功码，不能被记成失败日志的错误码。
			if log.Status != model.ApiCallStatusFailed || log.Error != "上游失败" || log.ErrorCode != "" {
				t.Fatalf("status %q produced log status %q code %q error %q, want failed with upstream reason", status, log.Status, log.ErrorCode, log.Error)
			}
		})
	}
	log := model.ApiCallLog{Capability: "video", RequestKind: "poll", Status: model.ApiCallStatusSucceeded, StatusCode: http.StatusOK}
	step14AnalyticsEnrichmentTestRuntime(t).EnrichAPICallLog(&log, []byte(`{"code":"success","data":{"task_id":"provider-task-1","status":"IN_PROGRESS"}}`))
	if log.Status != model.ApiCallStatusSucceeded {
		t.Fatalf("in-progress poll marked %q", log.Status)
	}
}

func TestArkVideoUsageRequiresValidFinalCompletionTokens(t *testing.T) {
	for _, path := range []string{"/api/v3/contents/generations/tasks/video-1", "/api/plan/v3/contents/generations/tasks/video-1"} {
		for _, test := range []struct {
			name    string
			payload string
			want    int64
		}{
			{name: "completion", payload: `{"status":"succeeded","usage":{"completion_tokens":108900}}`, want: 108900},
			{name: "completion precedes output and total", payload: `{"usage":{"completion_tokens":108900,"output_tokens":900000,"total_tokens":200000}}`, want: 108900},
			{name: "total when completion missing", payload: `{"usage":{"total_tokens":35800}}`, want: 35800},
			{name: "total precedes output alias", payload: `{"usage":{"output_tokens":900000,"total_tokens":35800}}`, want: 35800},
			{name: "nested response", payload: `{"data":{"status":"succeeded","usage":{"completion_tokens":35800}}}`, want: 35800},
			{name: "integer beyond float precision", payload: `{"usage":{"completion_tokens":9007199254740993}}`, want: 9007199254740993},
			{name: "largest int64", payload: `{"usage":{"completion_tokens":9223372036854775807}}`, want: 9223372036854775807},
			{name: "processing", payload: `{"status":"running","usage":{"completion_tokens":108900}}`},
			{name: "queued", payload: `{"status":"queued","usage":{"completion_tokens":108900}}`},
			{name: "failed", payload: `{"status":"failed","usage":{"completion_tokens":108900}}`},
			{name: "invalid status", payload: `{"status":true,"usage":{"completion_tokens":108900}}`},
			{name: "missing usage", payload: `{"status":"succeeded"}`},
			{name: "empty usage", payload: `{"status":"succeeded","usage":{}}`},
			{name: "output alias only", payload: `{"usage":{"output_tokens":108900}}`},
			{name: "unrelated usage metadata", payload: `{"usageMetadata":{"promptTokenCount":1,"candidatesTokenCount":108900,"cachedContentTokenCount":1}}`},
		} {
			t.Run(path+"/"+test.name, func(t *testing.T) {
				log := &model.ApiCallLog{Capability: "video", Path: path, InputTokens: 1, CachedTokens: 1, OutputTokens: 1, UsageAvailable: true}
				step14AnalyticsEnrichmentTestRuntime(t).EnrichAPICallLog(log, []byte(test.payload))
				if log.InputTokens != 0 || log.CachedTokens != 0 || log.OutputTokens != test.want || log.UsageAvailable != (test.want > 0) {
					t.Fatalf("usage = input:%d cached:%d output:%d available:%v, want output:%d", log.InputTokens, log.CachedTokens, log.OutputTokens, log.UsageAvailable, test.want)
				}
			})
		}
	}
}

func TestArkVideoUsageDoesNotMaskMalformedCompletionWithTotal(t *testing.T) {
	for _, invalid := range []string{"0", "-1", "1.5", "1.0", `"108900"`, "9223372036854775808", "1e100", "null", "true", "{}"} {
		for _, field := range []string{"completion_tokens", "total_tokens"} {
			t.Run(field+"/"+invalid, func(t *testing.T) {
				usage := fmt.Sprintf(`{"%s":%s}`, field, invalid)
				if field == "completion_tokens" {
					usage = fmt.Sprintf(`{"completion_tokens":%s,"total_tokens":108900}`, invalid)
				}
				log := &model.ApiCallLog{Capability: "video", Path: "/api/v3/contents/generations/tasks/video-1"}
				step14AnalyticsEnrichmentTestRuntime(t).EnrichAPICallLog(log, []byte(`{"status":"succeeded","usage":`+usage+`}`))
				if log.UsageAvailable || log.OutputTokens != 0 {
					t.Fatalf("accepted invalid usage %s: output:%d available:%v", usage, log.OutputTokens, log.UsageAvailable)
				}
			})
		}
	}
}

func TestArkVideoUsageNeverAddsInputOrCachedTokens(t *testing.T) {
	log := &model.ApiCallLog{Capability: "video", Path: "/api/v3/contents/generations/tasks/video-1"}
	step14AnalyticsEnrichmentTestRuntime(t).EnrichAPICallLog(log, []byte(`{"status":"succeeded","usage":{"completion_tokens":108900,"input_tokens":999,"cached_tokens":50,"prompt_tokens_details":{"cached_tokens":100}},"usageMetadata":{"promptTokenCount":888,"candidatesTokenCount":777,"cachedContentTokenCount":200}}`))
	if !log.UsageAvailable || log.InputTokens != 0 || log.CachedTokens != 0 || log.OutputTokens != 108900 {
		t.Fatalf("video usage was contaminated by text usage: %#v", log)
	}
}

func TestGenericVideoUsageRequiresPositiveFinalIntegerTokens(t *testing.T) {
	for _, test := range []struct {
		payload string
		want    int64
	}{
		{`{"data":{"status":"completed","usage":{"completion_tokens":108000}}}`, 108000},
		{`{"status":"SUCCESS","usage":{"output_tokens":100000,"input_tokens":20}}`, 100000},
		{`{"status":"succeeded","usage":{"total_tokens":90000}}`, 90000},
		{`{"status":"running","usage":{"completion_tokens":108000}}`, 0},
		{`{"status":"failed","usage":{"output_tokens":108000}}`, 0},
		{`{"usage":{"completion_tokens":1.5,"total_tokens":108000}}`, 0},
		{`{"usage":{"output_tokens":-1,"total_tokens":108000}}`, 0},
		{`{"usage":{"input_tokens":108000}}`, 0},
	} {
		log := &model.ApiCallLog{Capability: "video", Path: "/v1/video/generations/task-1"}
		step14AnalyticsEnrichmentTestRuntime(t).EnrichAPICallLog(log, []byte(test.payload))
		if log.OutputTokens != test.want || log.UsageAvailable != (test.want > 0) || log.InputTokens != 0 || log.CachedTokens != 0 {
			t.Fatalf("payload=%s log=%#v", test.payload, log)
		}
	}
}
