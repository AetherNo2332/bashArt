package protocol

import (
	"context"
	"testing"
)

func TestStudioXCSeedance25Contract(t *testing.T) {
	a := officialPackageAdapter(t, "studio-xc-seedance25.yingce-plugin", "studio-xc-seedance25")
	r := GenerationRequest{Model: "seedance-2.5", Prompt: "A gold sculpture", Duration: 4, AspectRatio: "16:9", Resolution: "480p"}
	r.Images = []MediaReference{{URL: "https://media.example/ref.jpg"}}
	r.Videos = []MediaReference{{URL: "https://media.example/ref.mp4"}}
	r.Audios = []MediaReference{{URL: "https://media.example/ref.mp3"}}
	spec, err := a.BuildCreate(context.Background(), RequestContext{Request: r})
	if err != nil {
		t.Fatal(err)
	}
	b := manifestTestBody(t, spec)
	if spec.Path != "/v1/videos" || spec.Auth.Type != "bearer" || b["model"] != "seedance-2.5" || b["duration"] != float64(4) || b["resolution"] != "480p" || b["aspect_ratio"] != "16:9" || b["count"] != float64(1) {
		t.Fatalf("bad request: %#v", b)
	}
	for k, want := range map[string]string{"image": "https://media.example/ref.jpg", "video": "https://media.example/ref.mp4", "audio": "https://media.example/ref.mp3"} {
		v, ok := b["reference_"+k+"_urls"].([]any)
		if !ok || len(v) != 1 || v[0] != want {
			t.Fatalf("missing reference %s: %#v", k, b)
		}
	}
	for _, mutate := range []func(*GenerationRequest){func(r *GenerationRequest) { r.Model = "sd-2.5-480p-pro" }, func(r *GenerationRequest) { r.Duration = 16 }, func(r *GenerationRequest) { r.Duration = 3 }, func(r *GenerationRequest) { r.Resolution = "720p" }, func(r *GenerationRequest) { r.Images = make([]MediaReference, 31) }} {
		bad := r
		mutate(&bad)
		if _, err := a.BuildCreate(context.Background(), RequestContext{Request: bad}); err == nil {
			t.Fatal("unsupported request accepted")
		}
	}
	parsed, err := a.ParseCreate(context.Background(), []byte(`{"data":{"task_id":"test-xc25","status":"queued"}}`))
	if err != nil || parsed.TaskID != "test-xc25" {
		t.Fatalf("create: %#v %v", parsed, err)
	}
	polled, err := a.ParsePoll(context.Background(), PollContext{TaskID: "test-xc25"}, []byte(`{"status":"completed","metadata":{"url":"https://media.example/out.mp4"}}`))
	if err != nil || polled.Status != StatusSucceeded || polled.Result == nil || len(polled.Result.Videos) != 1 {
		t.Fatalf("poll: %#v %v", polled, err)
	}
	r.Images = nil
	r.Videos = nil
	r.Audios = nil
	spec, err = a.BuildCreate(context.Background(), RequestContext{Request: r})
	if err != nil {
		t.Fatal(err)
	}
	b = manifestTestBody(t, spec)
	if b["reference_image_urls"] != nil || b["reference_video_urls"] != nil || b["content"] != nil {
		t.Fatalf("unexpected fields: %#v", b)
	}
}
