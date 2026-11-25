package protocol

import (
	"context"
	"encoding/base64"
	"image"
	_ "image/png"
	"os"
	"strings"
	"testing"
)

func TestStudioMJProxyContract(t *testing.T) {
	a := officialPackageAdapter(t, "studio-mj-proxy.yingce-plugin", "studio-mj-proxy")
	req := GenerationRequest{Model: "Midjourney-v8.2", Prompt: "a red apple", AspectRatio: "3:2", ImageCount: 1,
		Extra:  map[string]interface{}{"idempotencyKey": "test-idempotency-123"},
		Images: []MediaReference{{URL: "https://example.com/b.png", Order: 2}, {URL: "https://example.com/a.png", Order: 1}}}
	spec, err := a.BuildCreate(context.Background(), RequestContext{Request: req})
	if err != nil {
		t.Fatal(err)
	}
	body := manifestTestBody(t, spec)
	if spec.Headers["X-Idempotency-Key"] != "test-idempotency-123" {
		t.Fatalf("missing idempotency key: %#v", spec.Headers)
	}
	if !spec.OriginPath || spec.Path != "/mj/submit/imagine" || body["prompt"] != "a red apple --v 8.2 --ar 3:2" || body["base64Array"].([]any)[0] != "https://example.com/a.png" {
		t.Fatalf("incorrect create: %#v %#v", spec, body)
	}
	for _, payload := range []string{`{"code":1,"result":"job-1"}`, `{"code":22,"result":"job-1"}`} {
		got, err := a.ParseCreate(context.Background(), []byte(payload))
		if err != nil || got.TaskID != "job-1" || got.Status != StatusPending {
			t.Fatalf("create %#v %v", got, err)
		}
	}
	for _, payload := range []string{`{"code":9,"description":"queue full"}`, `{"code":1}`, `{"code":21,"result":"job-1"}`} {
		got, err := a.ParseCreate(context.Background(), []byte(payload))
		if err == nil && got.Status != StatusFailed {
			t.Fatalf("invalid create accepted: %#v", got)
		}
	}
	poll, err := a.BuildPoll(context.Background(), PollContext{TaskID: "job-1"})
	if err != nil || !poll.OriginPath || poll.Path != "/mj/task/job-1/fetch" {
		t.Fatalf("poll %#v %v", poll, err)
	}
	for _, tc := range []struct {
		payload string
		status  Status
		count   int
	}{
		{`{"status":"IN_PROGRESS"}`, StatusProcessing, 0},
		{`{"status":"FAILURE","failReason":"account unavailable"}`, StatusFailed, 0},
		{`{"status":"CANCEL"}`, StatusFailed, 0},
		{`{"status":"MODAL"}`, StatusFailed, 0},
		{`{"status":"SUCCESS","imageUrl":"https://example.com/grid.png"}`, StatusSucceeded, 1},
		{`{"status":"SUCCESS","imageUrls":[{"url":"https://example.com/1.png"},{"url":"https://example.com/2.png"}]}`, StatusSucceeded, 2},
		{`{"status":"SUCCESS","imageUrls":[{"dataUrl":"data:image/png;base64,aW1hZ2U="}]}`, StatusSucceeded, 1},
	} {
		got, err := a.ParsePoll(context.Background(), PollContext{TaskID: "job-1"}, []byte(tc.payload))
		if err != nil || got.Status != tc.status {
			t.Fatalf("poll result %#v %v", got, err)
		}
		if tc.count > 0 && (got.Result == nil || len(got.Result.Images) != tc.count) {
			t.Fatalf("images lost: %#v", got)
		}
	}
	req.Prompt = "apple --repeat 10"
	if _, err := a.BuildCreate(context.Background(), RequestContext{Request: req}); err == nil {
		t.Fatal("unpriced repeated request accepted")
	}
}

func TestStudioMJProxyExistingResultReplay(t *testing.T) {
	path := os.Getenv("MJ_REPLAY_RESPONSE_FILE")
	if path == "" {
		t.Skip("optional existing-task replay fixture")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	a := officialPackageAdapter(t, "studio-mj-proxy.yingce-plugin", "studio-mj-proxy")
	got, err := a.ParsePoll(context.Background(), PollContext{TaskID: "1794749939933255"}, raw)
	if err != nil || got.Status != StatusSucceeded || got.Result == nil || len(got.Result.Images) != 4 {
		t.Fatalf("replay did not produce four images: %v", err)
	}
	for _, media := range got.Result.Images {
		if media.URL != "" || !strings.HasPrefix(media.DataURL, "data:image/png;base64,") {
			t.Fatal("image must use inline PNG data")
		}
		data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(media.DataURL, "data:image/png;base64,"))
		if err != nil {
			t.Fatal(err)
		}
		cfg, format, err := image.DecodeConfig(strings.NewReader(string(data)))
		if err != nil || format != "png" || cfg.Width != 1024 || cfg.Height != 1024 {
			t.Fatal("invalid replay image")
		}
	}
}
