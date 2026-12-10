package workflow

import (
	"strings"
	"testing"

	"yingce/backend/internal/generation"
)

func TestRunningHubOutputURLsExtractsNestedAndDedupes(t *testing.T) {
	payload := map[string]interface{}{
		"data": map[string]interface{}{
			"images": []interface{}{
				"https://cdn.example.com/a.png",
				"output/b.webp",
				"/relative/c.mp4",
				"not-a-url",
			},
			"audio": map[string]interface{}{"output": "https://cdn.example.com/a.png"},
		},
	}
	urls := RunningHubOutputURLs(payload)
	want := map[string]bool{"https://cdn.example.com/a.png": true, "output/b.webp": true, "/relative/c.mp4": true}
	if len(urls) != len(want) {
		t.Fatalf("urls = %v", urls)
	}
	for _, item := range urls {
		if !want[item] {
			t.Fatalf("unexpected url %q in %v", item, urls)
		}
		delete(want, item)
	}
	if len(want) != 0 {
		t.Fatalf("missing urls %v", want)
	}
}

func TestRunningHubOutputURLsRejectsTraversal(t *testing.T) {
	urls := RunningHubOutputURLs(map[string]interface{}{"url": "../etc/passwd"})
	if len(urls) != 0 {
		t.Fatalf("urls = %v, want none", urls)
	}
}

func TestResolveRunningHubOutputURL(t *testing.T) {
	root := "https://www.runninghub.cn"
	cases := map[string]string{
		"/output/a.png":                 root + "/output/a.png",
		"output/a.png":                  root + "/output/a.png",
		"https://cdn.example.com/a.png": "https://cdn.example.com/a.png",
		"//cdn.example.com/a.png":       "https://cdn.example.com/a.png",
		"data:image/png;base64,AAAA":    "data:image/png;base64,AAAA",
	}
	for raw, expected := range cases {
		if got := ResolveRunningHubOutputURL(root, raw); got != expected {
			t.Fatalf("Resolve(%q) = %q, want %q", raw, got, expected)
		}
	}
}

func TestRunningHubOutputMimeTypeFallsBackToExtension(t *testing.T) {
	if got := RunningHubOutputMimeType("https://cdn.example.com/a.mp4?token=1", ""); got != "video/mp4" {
		t.Fatalf("mime = %q", got)
	}
	if got := RunningHubOutputMimeType("https://cdn.example.com/a.bin", "image/png"); got != "image/png" {
		t.Fatalf("mime = %q", got)
	}
}

func TestWorkflowOutputValueRejectsEmptyPayload(t *testing.T) {
	if item := WorkflowOutputValue("image/png", nil); item != nil {
		t.Fatalf("item = %v, want nil", item)
	}
	item := WorkflowOutputValue("video/mp4", []byte("data"))
	if item == nil || item["mimeType"] != "video/mp4" || !strings.HasPrefix(item["dataUrl"].(string), "data:video/mp4;base64,") {
		t.Fatalf("item = %v", item)
	}
}

func TestWorkflowOutputResultRejectsNoArtifacts(t *testing.T) {
	if _, err := WorkflowOutputResult(nil, nil, nil); err == nil || !strings.Contains(err.Error(), "不受支持") {
		t.Fatalf("err = %v", err)
	}
	result, err := WorkflowOutputResult([]map[string]any{{"dataUrl": "data:image/png;base64,AA"}}, nil, nil)
	if err != nil || result["mode"] != "image" {
		t.Fatalf("result = %v, err = %v", result, err)
	}
	video := map[string]any{"dataUrl": "data:video/mp4;base64,AA"}
	result, err = WorkflowOutputResult(nil, video, nil)
	if err != nil || result["mode"] != "video" || result["video"] == nil {
		t.Fatalf("result = %v, err = %v", result, err)
	}
}

func TestRunningHubPayloadCodePrefersNestedTaskStatus(t *testing.T) {
	payload := map[string]interface{}{"code": 0, "data": map[string]interface{}{"status": "running"}}
	code, valid := RunningHubPayloadCode(payload)
	if !valid || code != 804 {
		t.Fatalf("code = %d, valid = %v", code, valid)
	}
	code, valid = RunningHubPayloadCode(map[string]interface{}{"code": 813})
	if !valid || code != 813 {
		t.Fatalf("code = %d, valid = %v", code, valid)
	}
	if _, valid := RunningHubPayloadCode(nil); valid {
		t.Fatal("nil payload must be invalid")
	}
}

func TestValidateRunningHubSubmit(t *testing.T) {
	if _, err := ValidateRunningHubSubmit(map[string]interface{}{"code": 805, "msg": "queue full"}); err == nil || !strings.Contains(err.Error(), "queue full") {
		t.Fatalf("err = %v", err)
	}
	if _, err := ValidateRunningHubSubmit(map[string]interface{}{"code": 0}); err == nil || !strings.Contains(err.Error(), "未返回 taskId") {
		t.Fatalf("err = %v", err)
	}
	taskID, err := ValidateRunningHubSubmit(map[string]interface{}{"data": map[string]interface{}{"taskId": "task-1"}})
	if err != nil || taskID != "task-1" {
		t.Fatalf("taskID = %q, err = %v", taskID, err)
	}
}

func TestValidateRunningHubUpload(t *testing.T) {
	if _, err := ValidateRunningHubUpload(map[string]interface{}{"code": 805, "msg": "bad key"}); err == nil || !strings.Contains(err.Error(), "bad key") {
		t.Fatalf("err = %v", err)
	}
	name, err := ValidateRunningHubUpload(map[string]interface{}{"data": map[string]interface{}{"fileName": "f.png"}})
	if err != nil || name != "f.png" {
		t.Fatalf("name = %q, err = %v", name, err)
	}
}

func TestRunningHubSubmitRequestChoosesEndpoint(t *testing.T) {
	config := generation.Config{APIKey: "key"}
	path, body := RunningHubSubmitRequest(config, "wf", "", nil)
	if path != "/task/openapi/create" || body["workflowId"] != "wf" {
		t.Fatalf("path = %q, body = %v", path, body)
	}
	path, body = RunningHubSubmitRequest(config, "wf", "app", []map[string]any{{"nodeId": "1"}})
	if path != "/task/openapi/ai-app/run" || body["webappId"] != "app" || body["nodeInfoList"] == nil {
		t.Fatalf("path = %q, body = %v", path, body)
	}
}

func TestRunningHubRootURLStripsOpenAPIPrefix(t *testing.T) {
	cases := map[string]string{
		"":                                     "https://www.runninghub.cn",
		"https://www.runninghub.cn/":           "https://www.runninghub.cn",
		"https://www.runninghub.cn/openapi/v2": "https://www.runninghub.cn",
		"https://example.com/openapi":          "https://example.com",
	}
	for raw, want := range cases {
		if got := RunningHubRootURL(raw); got != want {
			t.Fatalf("RunningHubRootURL(%q) = %q, want %q", raw, got, want)
		}
	}
}
