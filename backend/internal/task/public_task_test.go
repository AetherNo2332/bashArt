package task

import (
	"encoding/json"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

// 这些用例从 internal/app/task_output_test.go 迁移而来，断言逐条保留，
// 用来证明输出整形下沉到 task 包后行为等价。

func TestPublicTaskRedactsRoutingAndSecrets(t *testing.T) {
	value := model.Task{
		InputJSON:              `{"mode":"image","metadata":{"source":"create-page"},"config":{"apiKey":"secret"},"resourceId":"resource-1"}`,
		LogicalModelRevisionID: "revision-1",
		RouteID:                "route-1",
		ChannelModelID:         "channel-model-1",
	}

	output := PublicTask(value)
	if output.LogicalModelRevisionID != "" || output.RouteID != "" || output.ChannelModelID != "" {
		t.Fatalf("internal routing fields leaked: %+v", output)
	}
	var input map[string]any
	if err := json.Unmarshal([]byte(output.InputJSON), &input); err != nil {
		t.Fatalf("public input is not valid JSON: %v", err)
	}
	if _, exists := input["config"]; exists {
		t.Fatal("provider config must not be exposed")
	}
	if input["resourceId"] != "resource-1" {
		t.Fatalf("resource identity was not preserved: %#v", input)
	}
}

func TestPublicTaskRedactsHistoricalFailure(t *testing.T) {
	value := model.Task{Error: `模型服务暂时不可用（HTTP 503）；上游：{"error":{"code":"model_not_found","message":"request id abc at https://private.example/task_abc123"}}`, ProviderCancelError: "取消失败 task_abc123"}
	output := PublicTask(value)
	if strings.Contains(output.Error, "private.example") || strings.Contains(output.Error, "request id") || strings.Contains(output.Error, "task_abc123") || !strings.Contains(output.Error, "更换模型") {
		t.Fatalf("unsafe task error: %q", output.Error)
	}
	if strings.Contains(output.ProviderCancelError, "task_abc123") {
		t.Fatalf("unsafe cancel error: %q", output.ProviderCancelError)
	}
}

func TestPublicTaskInputKeepsOnlySafeWorkbenchRestoreData(t *testing.T) {
	raw := `{"mode":"video","metadata":{"source":"workbench","workbenchKind":"video","workbenchToolId":"tool-1","workbenchPresetId":"preset-1","workbench":{"kind":"video","parameters":{"seconds":8,"ratio":"16:9","resolution":"1080p","generateAudio":true},"references":[{"resourceId":"resource-1","kind":"image","role":"first_frame","slotKey":"subject"}]}},"config":{"apiKey":"private-key","videoSeconds":"8","size":"16:9","vquality":"1080p"},"referenceImages":[{"resourceId":"resource-1","storageKey":"resource:resource-1","role":"first_frame","slotKey":"subject"}]}`
	var output map[string]any
	if err := json.Unmarshal([]byte(PublicTaskInputJSON(raw)), &output); err != nil {
		t.Fatal(err)
	}
	if _, exists := output["config"]; exists {
		t.Fatal("provider config leaked from workbench restore data")
	}
	workbench, ok := output["workbench"].(map[string]any)
	if !ok || workbench["kind"] != "video" {
		t.Fatalf("workbench restore data missing: %#v", output)
	}
	parameters, ok := workbench["parameters"].(map[string]any)
	if !ok || parameters["seconds"] != float64(8) || parameters["ratio"] != "16:9" || parameters["generateAudio"] != true {
		t.Fatalf("workbench parameters not preserved safely: %#v", workbench)
	}
	references, ok := workbench["references"].([]any)
	if !ok || len(references) != 1 {
		t.Fatalf("workbench references missing: %#v", workbench)
	}
	reference := references[0].(map[string]any)
	if reference["resourceId"] != "resource-1" || reference["kind"] != "image" || reference["role"] != "first_frame" || reference["slotKey"] != "subject" {
		t.Fatalf("safe reference fields not preserved: %#v", reference)
	}
}

func TestPublicTaskInputRestoresWorkbenchImageResolution(t *testing.T) {
	raw := `{"mode":"image","metadata":{"source":"workbench","workbenchKind":"image","workbench":{"kind":"image","parameters":{"size":"1824x1024","imageResolution":"2k","quality":"auto","count":1}}},"config":{"size":"1824x1024","imageResolution":"2k","quality":"auto","count":"1"}}`
	var output map[string]any
	if err := json.Unmarshal([]byte(PublicTaskInputJSON(raw)), &output); err != nil {
		t.Fatal(err)
	}
	workbench, ok := output["workbench"].(map[string]any)
	if !ok {
		t.Fatalf("workbench restore data missing: %#v", output)
	}
	parameters, ok := workbench["parameters"].(map[string]any)
	if !ok || parameters["imageResolution"] != "2k" {
		t.Fatalf("image resolution not preserved for restore: %#v", workbench)
	}
}

func TestPublicTaskDropsMalformedInput(t *testing.T) {
	if got := PublicTaskInputJSON("not-json"); got != "" {
		t.Fatalf("malformed input = %q, want empty", got)
	}
	if got := PublicTaskInputJSON("  "); got != "" {
		t.Fatalf("blank input = %q, want empty", got)
	}
}

func TestPublicTaskMarksRecoverableMedia(t *testing.T) {
	recoverable := PublicTask(model.Task{Status: model.TaskStatusFailed, MediaRecoveryJSON: "{}"})
	if !recoverable.CanRecoverMedia {
		t.Fatal("failed task with a recovery checkpoint must be recoverable")
	}
	succeeded := PublicTask(model.Task{Status: model.TaskStatusSucceeded, MediaRecoveryJSON: "{}"})
	if succeeded.CanRecoverMedia {
		t.Fatal("succeeded task must not advertise media recovery")
	}
}

func TestUserFacingErrorClassification(t *testing.T) {
	for _, tc := range []struct {
		name string
		raw  string
		want string
	}{
		{"empty", "", "生成失败，请稍后重试。"},
		{"moderation", "sensitive_words_detected", "内容审核未通过，本次平台积分未扣除或已退还。请修改提示词后重新生成。"},
		{"network", "dial tcp 10.0.0.1:443: connect: connection refused", "网络异常。"},
		{"unavailable", "Request failed with status code 503", "模型服务暂时不可用，请稍后再试。"},
		{"busy", "upstream returned 429", "服务当前繁忙，请稍后重试。"},
		{"auth", "provider said 401", "生成服务鉴权失败，请检查渠道配置。"},
		{"model missing", "前置检查失败；上游：{\"error\":{\"code\":\"model_not_found\"}}", "前置检查失败；当前模型暂无可用渠道，请更换模型或联系管理员。"},
		{"storage disabled", "UserDisable", "对象存储账号已停用，请检查或更换对象存储配置。"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := UserFacingError(tc.raw); got != tc.want {
				t.Fatalf("UserFacingError(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestUserFacingErrorHidesTaskIDsAndUpstreamAddresses(t *testing.T) {
	got := UserFacingError("取消失败 task_abc123 at https://private.example/x")
	if strings.Contains(got, "task_abc123") || strings.Contains(got, "private.example") {
		t.Fatalf("unsafe user error: %q", got)
	}
}

func TestUserFacingErrorTruncatesLongReadableText(t *testing.T) {
	got := UserFacingError(strings.Repeat("原", 400))
	// kernel.TruncateRunes 截到 240 个 rune 后追加 "..."，与迁移前一致。
	if len([]rune(got)) != 243 || !strings.HasSuffix(got, "...") {
		t.Fatalf("truncated length = %d, want 243 with ellipsis", len([]rune(got)))
	}
}

func TestErrorTextClassifiers(t *testing.T) {
	if !IsNetworkErrorText("connection reset by peer") {
		t.Fatal("network classifier missed a connection reset")
	}
	if IsNetworkErrorText("内容审核未通过") {
		t.Fatal("network classifier matched moderation text")
	}
	if !IsInfrastructureErrorText("POST https://private.example/v1") {
		t.Fatal("infrastructure classifier missed an upstream address")
	}
	if IsInfrastructureErrorText("参考图片过大") {
		t.Fatal("infrastructure classifier matched plain user text")
	}
}
