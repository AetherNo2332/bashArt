package protocol

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// Offline contracts from XC's public H3 console; these do not assert live availability.
func TestStudioXCTokensH3Requests(t *testing.T) {
	a := officialPackageAdapter(t, "studio-xctokens-prepared.yingce-plugin", "studio-xctokens-h3")
	base := GenerationRequest{Model: "MiniMax-H3", Prompt: "A slow sunrise", Duration: 5, AspectRatio: "16:9", Resolution: "768p"}
	for _, tc := range []struct{ input, output string }{{"480p", "480P"}, {"768p", "768P"}, {"1080p", "1080P"}, {"1440p", "2K"}, {"2160p", "4K"}} {
		r := base
		r.Resolution = tc.input
		spec, err := a.BuildCreate(context.Background(), RequestContext{Request: r})
		if err != nil {
			t.Fatal(err)
		}
		b := manifestTestBody(t, spec)
		if spec.Method != "POST" || spec.Path != "/v1/videos" || spec.ContentType != "application/json" || spec.Auth.Type != "bearer" {
			t.Fatalf("incorrect request transport: %#v", spec)
		}
		if b["model"] != "MiniMax-H3" || b["duration"] != float64(5) || b["ratio"] != "16:9" || b["resolution"] != tc.output || b["prompt"] != base.Prompt {
			t.Fatalf("incorrect body: %#v", b)
		}
		if b["content"] != nil || b["seconds"] != nil || b["generate_audio"] != nil || b["use_context_ir"] != false {
			t.Fatalf("unsupported or conflicting fields: %#v", b)
		}
	}
	r := base
	r.Images = []MediaReference{{URL: "https://media.example/start.jpg", Role: "first_frame"}}
	spec, err := a.BuildCreate(context.Background(), RequestContext{Request: r})
	if err != nil {
		t.Fatal(err)
	}
	b := manifestTestBody(t, spec)
	content := b["content"].([]any)
	if b["prompt"] != nil || len(content) != 2 || content[1].(map[string]any)["role"] != "first_frame" {
		t.Fatalf("first frame content: %#v", b)
	}
	r.Images[0].Role = ""
	r.Videos = []MediaReference{{URL: "https://media.example/ref.mp4"}}
	r.Audios = []MediaReference{{URL: "https://media.example/ref.mp3"}}
	spec, err = a.BuildCreate(context.Background(), RequestContext{Request: r})
	if err != nil {
		t.Fatal(err)
	}
	content = manifestTestBody(t, spec)["content"].([]any)
	if len(content) != 4 {
		t.Fatalf("references lost: %#v", content)
	}
	for i, kind := range []string{"image", "video", "audio"} {
		item := content[i+1].(map[string]any)
		if item["type"] != kind+"_url" || item["role"] != "reference_"+kind || item[kind+"_url"] == nil {
			t.Fatalf("incorrect reference: %#v", item)
		}
	}
}

func TestStudioXCTokensRejectUnsupportedInputs(t *testing.T) {
	a := officialPackageAdapter(t, "studio-xctokens-prepared.yingce-plugin", "studio-xctokens-h3")
	base := GenerationRequest{Model: "MiniMax-H3", Prompt: "test", Duration: 5, AspectRatio: "16:9", Resolution: "768p"}
	for _, mutate := range []func(*GenerationRequest){
		func(r *GenerationRequest) { r.Model = "minimax-h3" },
		func(r *GenerationRequest) { r.Duration = 30 },
		func(r *GenerationRequest) { r.AspectRatio = "2:3" },
		func(r *GenerationRequest) { r.Resolution = "720p" },
		func(r *GenerationRequest) { r.Audios = []MediaReference{{URL: "https://media.example/voice.mp3"}} },
		func(r *GenerationRequest) {
			r.Images = []MediaReference{{Role: "last_frame", URL: "https://media.example/end.jpg"}}
		},
		func(r *GenerationRequest) {
			r.Images = []MediaReference{{Role: "first_frame", URL: "https://media.example/start.jpg"}, {URL: "https://media.example/ref.jpg"}}
		},
		func(r *GenerationRequest) {
			r.Images = make([]MediaReference, 9)
			r.Videos = make([]MediaReference, 3)
			r.Audios = make([]MediaReference, 1)
		},
	} {
		r := base
		mutate(&r)
		if _, err := a.BuildCreate(context.Background(), RequestContext{Request: r}); err == nil {
			t.Fatalf("unsupported request accepted: %#v", r)
		}
	}
	pending := officialPackageAdapter(t, "studio-xctokens-prepared.yingce-plugin", "studio-xctokens-video-pending")
	for _, model := range []string{"wan3.0-video", "sd2.0-mini-480p-tejia", "sd2.0-fast-720p-tejia"} {
		r := base
		r.Model = model
		if _, err := pending.BuildCreate(context.Background(), RequestContext{Request: r}); err == nil || !strings.Contains(err.Error(), "尚未核验") {
			t.Fatalf("unverified draft was allowed to generate: %s %v", model, err)
		}
	}
}

func TestStudioXCTokensH3StatesAndDownload(t *testing.T) {
	a := officialPackageAdapter(t, "studio-xctokens-prepared.yingce-plugin", "studio-xctokens-h3")
	for _, nested := range []bool{false, true} {
		for raw, expected := range map[string]Status{"queued": StatusPending, "running": StatusProcessing, "in_progress": StatusProcessing, "completed": StatusSucceeded, "failed": StatusFailed, "cancelled": StatusCancelled} {
			body := fmt.Sprintf(`{"id":"h3-test","status":%q}`, raw)
			if nested {
				body = `{"task":` + body + `}`
			}
			result, err := a.ParsePoll(context.Background(), PollContext{TaskID: "h3-test"}, []byte(body))
			if err != nil || result.Status != expected {
				t.Fatalf("status %s nested=%v: %#v %v", raw, nested, result, err)
			}
		}
	}
	created, err := a.ParseCreate(context.Background(), []byte(`{"task":{"id":"h3-new","status":"queued"}}`))
	if err != nil || created.TaskID != "h3-new" || created.Status != StatusPending {
		t.Fatalf("create response: %#v %v", created, err)
	}
	result, err := a.(ResultAdapter).BuildResult(context.Background(), PollContext{TaskID: "h3-test"})
	if err != nil || result.Method != "GET" || result.Path != "/v1/videos/h3-test/content" || result.Auth.Type != "bearer" || result.Headers["Accept"] != "video/mp4" {
		t.Fatalf("authenticated download: %#v %v", result, err)
	}
}

func TestStudioXCTokensVideoConsoleContract(t *testing.T) {
	a := officialPackageAdapter(t, "studio-xctokens-prepared.yingce-plugin", "studio-xctokens-video-console")
	for _, tc := range []struct {
		model, resolution string
	}{
		{"wan3.0-video", "1080p"},
		{"sd2.0-mini-480p-tejia", "480p"},
		{"sd2.0-fast-720p-tejia", "720p"},
	} {
		r := GenerationRequest{Model: tc.model, Prompt: "Golden sculpture", Duration: 5, AspectRatio: "16:9", Resolution: tc.resolution}
		spec, err := a.BuildCreate(context.Background(), RequestContext{Request: r})
		if err != nil {
			t.Fatal(err)
		}
		b := manifestTestBody(t, spec)
		if b["resolution"] != strings.ToUpper(tc.resolution) || b["ratio"] != "16:9" {
			t.Fatalf("root routing fields missing: %#v", b)
		}
		if spec.Path != "/v1/videos" || spec.Auth.Type != "bearer" || b["model"] != tc.model || b["duration"] != float64(5) {
			t.Fatalf("console request mismatch: %#v", b)
		}
		for _, field := range []string{"size", "seconds", "width", "height", "content", "metadata"} {
			if _, ok := b[field]; ok {
				t.Fatalf("conflicting generic field %s: %#v", field, b)
			}
		}
		if tc.model != "wan3.0-video" && b["aspect_ratio"] != "16:9" {
			t.Fatalf("Seedance aspect ratio missing: %#v", b)
		}
		for _, bad := range []GenerationRequest{
			{Model: tc.model, Duration: 31, AspectRatio: "16:9", Resolution: tc.resolution},
			{Model: tc.model, Duration: 5, AspectRatio: "9:16", Resolution: tc.resolution},
			{Model: tc.model, Duration: 5, AspectRatio: "16:9", Resolution: tc.resolution, Images: []MediaReference{{URL: "https://media.example/ref.jpg"}}},
			{Model: "sd2.0-fast-720p-tejia", Duration: 5, AspectRatio: "16:9", Resolution: "480p"},
		} {
			if _, err := a.BuildCreate(context.Background(), RequestContext{Request: bad}); err == nil {
				t.Fatal("unsupported request accepted")
			}
		}
	}
	for _, body := range []string{`{"task_id":"xc-test","status":"queued"}`, `{"data":{"task_id":"xc-test","status":"queued"}}`, `{"data":{"data":{"id":"xc-test","status":"queued"}}}`} {
		result, err := a.ParseCreate(context.Background(), []byte(body))
		if err != nil || result.TaskID != "xc-test" || result.Status != StatusPending {
			t.Fatalf("create: %#v %v", result, err)
		}
	}
	poll, err := a.BuildPoll(context.Background(), PollContext{TaskID: "xc-test"})
	if err != nil || poll.Path != "/v1/videos/xc-test" {
		t.Fatalf("poll %#v %v", poll, err)
	}
	for _, body := range []string{`{"status":"completed","video_url":"https://media.example/out.mp4"}`, `{"data":{"data":{"status":"completed","content":{"video_url":"https://media.example/out.mp4"}}}}`, `{"status":"completed","metadata":{"url":"https://media.example/out.mp4"}}`} {
		result, err := a.ParsePoll(context.Background(), PollContext{TaskID: "xc-test"}, []byte(body))
		if err != nil || result.Status != StatusSucceeded || result.Result == nil || len(result.Result.Videos) != 1 || result.Result.Videos[0].URL != "https://media.example/out.mp4" {
			t.Fatalf("result %#v %v", result, err)
		}
	}
	result, err := a.ParsePoll(context.Background(), PollContext{TaskID: "xc-test"}, []byte(`{"data":{"status":"failed","fail_reason":"quota exhausted"}}`))
	if err != nil || result.Status != StatusFailed || !strings.Contains(fmt.Sprint(result), "quota exhausted") {
		t.Fatalf("failed result %#v %v", result, err)
	}
}
