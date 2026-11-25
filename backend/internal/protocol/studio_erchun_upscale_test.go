package protocol

import (
	"context"
	"testing"
)

func TestStudioErchunVideoUpscaleContract(t *testing.T) {
	const id = "studio-erchun-video-upscale"
	a := officialPackageAdapter(t, id+".yingce-plugin", id)
	if !a.Metadata().Kind.IsProcessing() {
		t.Fatal("upscale must stay out of the generation model picker")
	}
	r := GenerationRequest{Model: "视频超分", Resolution: "1080p", Duration: 2, AspectRatio: "16:9", Prompt: "must not be sent",
		Videos:          []MediaReference{{URL: "https://example.com/source.mp4", Metadata: map[string]any{MediaUploadIDKey: "private-media-id"}}},
		ProviderOptions: map[string]map[string]any{id: {"fps": 30, "bitrate_level": "high"}},
		Extra:           map[string]any{"idempotencyKey": "upscale-test"},
	}
	for _, resolution := range []string{"720p", "1080p", "2k", "4k"} {
		r.Resolution = resolution
		spec, err := a.BuildCreate(context.Background(), RequestContext{Request: r})
		if err != nil {
			t.Fatal(err)
		}
		body := manifestTestBody(t, spec)
		if spec.Path != "/v1/videos" || spec.Auth.Type != "bearer" || body["resolution"] != resolution || body["frame_rate"] != float64(30) || len(body) != 4 {
			t.Fatalf("unsupported or missing fields: %#v", body)
		}
		videos := body["input_videos"].([]any)
		if len(videos) != 1 || videos[0].(map[string]any)["media_id"] != "private-media-id" {
			t.Fatalf("private upload lost: %#v", videos)
		}
	}
	for _, mutate := range []func(*GenerationRequest){
		func(r *GenerationRequest) { r.Videos = nil },
		func(r *GenerationRequest) { r.Videos = append(r.Videos, r.Videos[0]) },
		func(r *GenerationRequest) { r.Images = []MediaReference{{URL: "https://example.com/x.jpg"}} },
		func(r *GenerationRequest) { r.Resolution = "8k" },
		func(r *GenerationRequest) { r.ProviderOptions = map[string]map[string]any{id: {"fps": 24}} },
		func(r *GenerationRequest) { r.Model = "DMC 视频超分" },
	} {
		bad := r
		mutate(&bad)
		if _, err := a.BuildCreate(context.Background(), RequestContext{Request: bad}); err == nil {
			t.Fatal("invalid upscale request accepted")
		}
	}
	created, err := a.ParseCreate(context.Background(), []byte(`{"id":"upscale-task","status":"queued"}`))
	if err != nil || created.TaskID != "upscale-task" {
		t.Fatalf("create: %#v %v", created, err)
	}
	upload := a.(MediaUploadAdapter)
	mediaID, err := upload.ParseUpload(context.Background(), []byte(`{"media_id":"private-media-id"}`))
	if err != nil || mediaID != "private-media-id" {
		t.Fatalf("upload: %s %v", mediaID, err)
	}
	if _, err := upload.ParseUpload(context.Background(), []byte(`{"url":"https://example.com/public.mp4"}`)); err == nil {
		t.Fatal("URL without private media ID accepted")
	}
	result, err := a.(ResultAdapter).BuildResult(context.Background(), PollContext{TaskID: created.TaskID})
	if err != nil || result.Path != "/v1/tasks/upscale-task/content" || result.Auth.Type != "bearer" {
		t.Fatalf("authenticated result: %#v %v", result, err)
	}
	failed, err := a.ParsePoll(context.Background(), PollContext{TaskID: "upscale-task"}, []byte(`{"id":"upscale-task","status":"failed","error":{"code":"media_invalid","message":"invalid video"}}`))
	if err != nil || failed.Status != StatusFailed || failed.Message != "invalid video" {
		t.Fatalf("failure: %#v %v", failed, err)
	}
	running, err := a.ParsePoll(context.Background(), PollContext{TaskID: "upscale-task"}, []byte(`{"id":"upscale-task","status":"in_progress"}`))
	if err != nil || running.Status != StatusProcessing || running.Stage != "视频画质增强中" {
		t.Fatalf("processing status: %#v %v", running, err)
	}
}
