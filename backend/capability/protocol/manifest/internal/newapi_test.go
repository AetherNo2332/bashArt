package internal

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"bashart/backend/capability/protocol/api"
)

func loadNewAPIManifest(t *testing.T, name string) *T {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "manifests", name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	parsed, err := New(Deps{Data: raw})
	if err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}
	return parsed
}

func TestNewAPIDeclarationsExposeVendorAndCapabilities(t *testing.T) {
	cases := []struct {
		file       string
		category   api.Capability
		createPath string
	}{
		{"newapi-video-channel-1.json", api.CapabilityVideo, "/v1/videos"},
		{"newapi-video-channel-2.json", api.CapabilityVideo, "/v1/video/generations"},
		{"newapi-chat.json", api.CapabilityText, "/v1/chat/completions"},
		{"newapi-video-sora.json", api.CapabilityVideo, "/v1/videos"},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			adapter, err := loadNewAPIManifest(t, tc.file).Adapter()
			if err != nil {
				t.Fatal(err)
			}
			meta := adapter.Metadata()
			if meta.Vendor != "newapi" || len(meta.Categories) != 1 || meta.Categories[0] != tc.category {
				t.Fatalf("metadata = %+v", meta)
			}
			spec, err := adapter.BuildCreate(context.Background(), api.RequestContext{Request: api.GenerationRequest{Model: "m"}})
			if err != nil {
				t.Fatal(err)
			}
			if spec.Path != tc.createPath {
				t.Fatalf("create path = %q, want %q", spec.Path, tc.createPath)
			}
		})
	}
}

func TestNewAPIChannel1BuildsNestedMediaAndParsesResponse(t *testing.T) {
	adapter, err := loadNewAPIManifest(t, "newapi-video-channel-1.json").Adapter()
	if err != nil {
		t.Fatal(err)
	}
	request := api.GenerationRequest{
		Model: "sora-1", Prompt: "a cat", Capability: api.CapabilityVideo,
		Duration: 8, AspectRatio: "9:16", Resolution: "720P",
		Images: []api.MediaReference{{Kind: "image", Role: "first_frame", URL: "https://cdn.example/first.png"}},
		Videos: []api.MediaReference{{Kind: "video", URL: "https://cdn.example/motion.mp4"}},
		Audios: []api.MediaReference{{Kind: "audio", URL: "https://cdn.example/beat.mp3"}},
		ProviderOptions: map[string]map[string]any{
			"newapi-channel-1": {"prompt_extend": true},
		},
	}
	spec, err := adapter.BuildCreate(context.Background(), api.RequestContext{Request: request})
	if err != nil {
		t.Fatal(err)
	}
	body := spec.Body.(map[string]any)
	input := body["input"].(map[string]any)
	media := input["media"].([]any)
	if len(media) != 3 {
		t.Fatalf("media length = %d, want 3", len(media))
	}
	first := media[0].(map[string]any)
	if first["type"] != "first_frame" || first["url"] != "https://cdn.example/first.png" {
		t.Fatalf("first media = %#v", first)
	}
	parameters := body["parameters"].(map[string]any)
	if parameters["resolution"] != "720P" || parameters["ratio"] != "9:16" || parameters["duration"] != float64(8) {
		t.Fatalf("parameters = %#v", parameters)
	}
	if parameters["prompt_extend"] != true {
		t.Fatalf("prompt_extend = %v", parameters["prompt_extend"])
	}
	created, err := adapter.ParseCreate(context.Background(), []byte(`{"id":"job-1","status":"succeeded","video_url":"https://cdn.example/out.mp4"}`))
	if err != nil {
		t.Fatal(err)
	}
	if created.TaskID != "job-1" || created.Status != api.StatusSucceeded {
		t.Fatalf("created = %+v", created)
	}
	if created.Result == nil || len(created.Result.Videos) != 1 || created.Result.Videos[0].URL != "https://cdn.example/out.mp4" {
		t.Fatalf("result = %+v", created.Result)
	}
}

func TestNewAPIChannel2BuildsFlatBodyAndParsesResponse(t *testing.T) {
	adapter, err := loadNewAPIManifest(t, "newapi-video-channel-2.json").Adapter()
	if err != nil {
		t.Fatal(err)
	}
	request := api.GenerationRequest{
		Model: "seedance-1", Prompt: "a dog", Duration: 0,
		Images: []api.MediaReference{{Kind: "image", URL: "https://cdn.example/a.png"}},
		Audios: []api.MediaReference{{Kind: "audio", URL: "https://cdn.example/b.mp3"}},
	}
	spec, err := adapter.BuildCreate(context.Background(), api.RequestContext{Request: request})
	if err != nil {
		t.Fatal(err)
	}
	body := spec.Body.(map[string]any)
	if body["seconds"] != "6" || body["aspect_ratio"] != "16:9" {
		t.Fatalf("flat defaults = %#v", body)
	}
	if _, exists := body["resolution"]; exists {
		t.Fatalf("empty resolution was not omitted: %#v", body)
	}
	imageURLs := body["image_urls"].([]any)
	if len(imageURLs) != 1 || imageURLs[0] != "https://cdn.example/a.png" {
		t.Fatalf("image_urls = %#v", imageURLs)
	}
	if _, exists := body["video_urls"]; exists {
		t.Fatalf("empty video_urls was not omitted: %#v", body)
	}
	created, err := adapter.ParseCreate(context.Background(), []byte(`{"data":{"task_id":"t-2","status":"succeeded","video_url":"https://cdn.example/out.mp4"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if created.TaskID != "t-2" || created.Status != api.StatusSucceeded {
		t.Fatalf("created = %+v", created)
	}
	if created.Result == nil || len(created.Result.Videos) != 1 || created.Result.Videos[0].URL != "https://cdn.example/out.mp4" {
		t.Fatalf("result = %+v", created.Result)
	}
}

func TestNewAPIChatBuildsMessagesAndParsesResponse(t *testing.T) {
	adapter, err := loadNewAPIManifest(t, "newapi-chat.json").Adapter()
	if err != nil {
		t.Fatal(err)
	}
	spec, err := adapter.BuildCreate(context.Background(), api.RequestContext{Request: api.GenerationRequest{
		Model: "gpt-4o", Prompt: "hello", Instructions: "be brief",
	}})
	if err != nil {
		t.Fatal(err)
	}
	body := spec.Body.(map[string]any)
	messages := body["messages"].([]any)
	if len(messages) != 2 {
		t.Fatalf("messages length = %d", len(messages))
	}
	system := messages[0].(map[string]any)
	user := messages[1].(map[string]any)
	if system["content"] != "be brief" || user["content"] != "hello" {
		t.Fatalf("messages = %#v", messages)
	}
	created, err := adapter.ParseCreate(context.Background(), []byte(`{"choices":[{"message":{"content":"world"}}],"usage":{"total_tokens":5}}`))
	if err != nil {
		t.Fatal(err)
	}
	if created.Result == nil || created.Result.Text != "world" {
		t.Fatalf("text result = %+v", created.Result)
	}
	if created.Result.Usage["total_tokens"] != float64(5) {
		t.Fatalf("usage = %#v", created.Result.Usage)
	}
}

func TestNewAPISoraBuildsMultipartAndParsesResponse(t *testing.T) {
	adapter, err := loadNewAPIManifest(t, "newapi-video-sora.json").Adapter()
	if err != nil {
		t.Fatal(err)
	}
	spec, err := adapter.BuildCreate(context.Background(), api.RequestContext{Request: api.GenerationRequest{
		Model: "sora-2", Prompt: "a bird", Duration: 8, AspectRatio: "1280x720",
		Images: []api.MediaReference{{Kind: "image", URL: "https://cdn.example/ref.png"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if spec.ContentType != "multipart/form-data" {
		t.Fatalf("content type = %q", spec.ContentType)
	}
	body := spec.Body.(map[string]any)
	if body["seconds"] != "8" || body["size"] != "1280x720" {
		t.Fatalf("multipart fields = %#v", body)
	}
	reference := body["input_reference"].([]any)
	if len(reference) != 1 || reference[0] != "https://cdn.example/ref.png" {
		t.Fatalf("input_reference = %#v", reference)
	}
	created, err := adapter.ParseCreate(context.Background(), []byte(`{"id":"t-4","status":"completed","data":{"videos":[{"url":"https://cdn.example/sora.mp4"}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if created.TaskID != "t-4" || created.Status != api.StatusSucceeded {
		t.Fatalf("created = %+v", created)
	}
	if created.Result == nil || len(created.Result.Videos) != 1 || created.Result.Videos[0].URL != "https://cdn.example/sora.mp4" {
		t.Fatalf("result = %+v", created.Result)
	}
}
