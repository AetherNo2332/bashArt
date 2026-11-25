package protocol

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// These are offline contract checks, not evidence of paid upstream generation.
func TestStudioLxmoneVideoContracts(t *testing.T) {
	for _, tc := range []struct{ variant, path, duration, ratio, images, videos, audios string }{
		{"duration", "/v1/videos", "duration", "aspect_ratio", "reference_images", "reference_videos", "reference_audios"},
		{"seconds", "/v1/videos", "seconds", "aspect_ratio", "reference_images", "reference_videos", "reference_audios"},
		{"hc", "/v1/videos/generations", "duration_seconds", "aspect_ratio", "reference_images", "reference_videos", "reference_audios"},
		{"h3", "/v1/videos/generations", "duration_seconds", "aspect_ratio", "reference_images", "", "reference_audios"},
		{"yuxi", "/v1/videos", "seconds", "ratio", "reference_images", "videos", "audios"},
		{"url", "/v1/videos", "seconds", "ratio", "image_urls", "video_urls", "audio_urls"},
		{"grok", "/v1/videos/generations", "seconds", "aspect_ratio", "reference_images", "", ""},
		{"grok-first", "/v1/videos/generations", "seconds", "aspect_ratio", "reference_images", "", ""},
	} {
		t.Run(tc.variant, func(t *testing.T) {
			a := officialPackageAdapter(t, "studio-lxmone-reviewed.yingce-plugin", "studio-lxmone-"+tc.variant)
			for _, audio := range []bool{false, true} {
				spec, err := a.BuildCreate(context.Background(), RequestContext{Request: GenerationRequest{
					Model: "test-model", Prompt: "test", Duration: 12, AspectRatio: "16:9", Resolution: "720p", GenerateAudio: audio,
					Images: []MediaReference{{URL: "https://media.example/ref.png"}},
					Videos: []MediaReference{{URL: "https://media.example/ref.mp4"}},
					Audios: []MediaReference{{URL: "https://media.example/ref.mp3"}},
				}})
				if err != nil {
					t.Fatal(err)
				}
				b := manifestTestBody(t, spec)
				if spec.Method != "POST" || spec.Path != tc.path || b[tc.duration] != float64(12) || b[tc.ratio] != "16:9" {
					t.Fatalf("wrong request: %#v %#v", spec, b)
				}
				for _, key := range []string{"seconds", "duration", "duration_seconds"} {
					if key != tc.duration && b[key] != nil {
						t.Fatalf("duplicate duration key %s", key)
					}
				}
				if tc.variant == "hc" {
					if b["generate_audio"] != audio {
						t.Fatalf("audio switch lost: %#v", b)
					}
				} else if b["generate_audio"] != nil {
					t.Fatal("unsupported audio flag")
				}
				if tc.variant == "yuxi" || tc.variant == "url" {
					if b["resolution"] != nil {
						t.Fatal("unsupported resolution field")
					}
				}
				if tc.variant == "h3" && b["mode"] != "高质模式" {
					t.Fatal("wrong H3 mode")
				}
				for _, key := range []string{tc.images, tc.videos, tc.audios} {
					if key == "" {
						continue
					}
					items, ok := b[key].([]any)
					if !ok || len(items) != 1 {
						t.Fatalf("reference dropped %s: %#v", key, b)
					}
					if strings.HasPrefix(tc.variant, "grok") {
						role := "reference_image"
						if tc.variant == "grok-first" {
							role = "first_frame"
						}
						if items[0].(map[string]any)["role"] != role || b["size"] != "1280x720" {
							t.Fatal("wrong Grok references")
						}
					} else if _, ok := items[0].(string); !ok {
						t.Fatal("expected flat media URL")
					}
				}
			}
			poll, err := a.BuildPoll(context.Background(), PollContext{TaskID: "task-test"})
			if err != nil || poll.Method != "GET" || poll.Path != "/v1/videos/task-test" {
				t.Fatalf("wrong polling request: %#v %v", poll, err)
			}
			for upstream, expected := range map[string]Status{"queued": StatusPending, "unverified": StatusPending, "in_progress": StatusProcessing, "failed": StatusFailed} {
				p, err := a.ParsePoll(context.Background(), PollContext{TaskID: "task-test"}, []byte(`{"id":"task-test","status":"`+upstream+`"}`))
				if err != nil || p.Status != expected {
					t.Fatalf("status %s: %#v %v", upstream, p, err)
				}
			}
			p, err := a.ParsePoll(context.Background(), PollContext{TaskID: "task-test"}, []byte(`{"id":"task-test","status":"completed","metadata":{"url":"/v1/videos/task-test/content","direct_url":"https://media.example/done.mp4"}}`))
			if err != nil || p.Status != StatusSucceeded || p.Result == nil || len(p.Result.Videos) != 1 || p.Result.Videos[0].URL != "https://media.example/done.mp4" {
				t.Fatalf("lost downloadable result: %#v %v", p, err)
			}
		})
	}
}

func TestStudioLxmoneSingleImage(t *testing.T) {
	a := officialPackageAdapter(t, "studio-lxmone-reviewed.yingce-plugin", "studio-lxmone-image")
	spec, err := a.BuildCreate(context.Background(), RequestContext{Request: GenerationRequest{Model: "gpt-image-2a", Prompt: "test", AspectRatio: "3840x2160", ImageCount: 1}})
	if err != nil {
		t.Fatal(err)
	}
	b := manifestTestBody(t, spec)
	if spec.Path != "/v1/images/generations" || b["size"] != "3840x2160" || b["n"] != float64(1) || b["response_format"] != "url" || len(b) != 5 {
		t.Fatalf("wrong image request: %#v", b)
	}
	data, _ := json.Marshal(map[string]any{"data": []any{map[string]any{"url": "https://media.example/image.png"}}})
	p, err := a.ParseCreate(context.Background(), data)
	if err != nil || p.Result == nil || len(p.Result.Images) != 1 || p.Result.Images[0].URL != "https://media.example/image.png" {
		t.Fatalf("image result: %#v %v", p, err)
	}
}

func TestStudioLxmoneH3CanonicalResolution(t *testing.T) {
	a := officialPackageAdapter(t, "studio-lxmone-reviewed.yingce-plugin", "studio-lxmone-h3")
	for _, value := range []string{"1440p", "2k", "2K"} {
		spec, err := a.BuildCreate(context.Background(), RequestContext{Request: GenerationRequest{Model: "minimax-h3-b", Prompt: "test", Duration: 5, Resolution: value}})
		if err != nil {
			t.Fatal(err)
		}
		if manifestTestBody(t, spec)["resolution"] != "2K" {
			t.Fatalf("wrong upstream resolution for %s", value)
		}
	}
}
