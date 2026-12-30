package internal

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"bashart/backend/capability/protocol/api"
)

func loadBuiltinManifest(t *testing.T, name string) *T {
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

func TestOpenAIResponseBuildsInputAndParsesText(t *testing.T) {
	adapter, err := loadBuiltinManifest(t, "openai-response.json").Adapter()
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
	if body["model"] != "gpt-4o" {
		t.Fatalf("model = %v", body["model"])
	}
	input := body["input"].([]any)
	system := input[0].(map[string]any)
	user := input[1].(map[string]any)
	if system["content"] != "be brief" || user["content"] != "hello" {
		t.Fatalf("input = %#v", input)
	}
	if _, exists := body["max_output_tokens"]; exists {
		t.Fatalf("empty max_output_tokens was not omitted: %#v", body)
	}
	created, err := adapter.ParseCreate(context.Background(), []byte(`{"output_text":"hello","usage":{"total_tokens":5}}`))
	if err != nil {
		t.Fatal(err)
	}
	if created.Result == nil || created.Result.Text != "hello" {
		t.Fatalf("text result = %+v", created.Result)
	}
	if created.Result.Usage["total_tokens"] != float64(5) {
		t.Fatalf("usage = %#v", created.Result.Usage)
	}
}

func TestGeminiGenerateContentBuildsPartsAndParsesText(t *testing.T) {
	adapter, err := loadBuiltinManifest(t, "gemini-generate-content.json").Adapter()
	if err != nil {
		t.Fatal(err)
	}
	spec, err := adapter.BuildCreate(context.Background(), api.RequestContext{Request: api.GenerationRequest{
		Model: "gemini-2.5", Prompt: "hello", Instructions: "be brief",
	}})
	if err != nil {
		t.Fatal(err)
	}
	body := spec.Body.(map[string]any)
	contents := body["contents"].([]any)
	parts := contents[0].(map[string]any)["parts"].([]any)
	if parts[0].(map[string]any)["text"] != "hello" {
		t.Fatalf("prompt part = %#v", parts)
	}
	system := body["systemInstruction"].(map[string]any)
	if system["parts"].([]any)[0].(map[string]any)["text"] != "be brief" {
		t.Fatalf("system instruction = %#v", system)
	}
	created, err := adapter.ParseCreate(context.Background(), []byte(`{"candidates":[{"content":{"parts":[{"text":"hi"}]}}],"usageMetadata":{"totalTokenCount":5}}`))
	if err != nil {
		t.Fatal(err)
	}
	if created.Result == nil || created.Result.Text != "hi" {
		t.Fatalf("text result = %+v", created.Result)
	}
	if created.Result.Usage["totalTokenCount"] != float64(5) {
		t.Fatalf("usage = %#v", created.Result.Usage)
	}
}

func TestGeminiImageSplitsURLAndInlineDataParts(t *testing.T) {
	adapter, err := loadBuiltinManifest(t, "gemini-image.json").Adapter()
	if err != nil {
		t.Fatal(err)
	}
	spec, err := adapter.BuildCreate(context.Background(), api.RequestContext{Request: api.GenerationRequest{
		Model: "gemini-image", Prompt: "keep the person",
		Images: []api.MediaReference{
			{Kind: "image", Role: "reference_image", URL: "https://cdn.example/ext.png", Order: 1},
			{Kind: "image", Role: "reference_image", DataURL: "data:image/png;base64,AAAA", Order: 2},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	body := spec.Body.(map[string]any)
	parts := body["contents"].([]any)[0].(map[string]any)["parts"].([]any)
	if len(parts) != 3 {
		t.Fatalf("parts length = %d, want 3: %#v", len(parts), parts)
	}
	fileData := parts[1].(map[string]any)["fileData"].(map[string]any)
	if fileData["fileUri"] != "https://cdn.example/ext.png" {
		t.Fatalf("fileData = %#v", fileData)
	}
	inline := parts[2].(map[string]any)["inlineData"].(map[string]any)
	if inline["mimeType"] != "image/png" || inline["data"] != "AAAA" {
		t.Fatalf("inlineData = %#v", inline)
	}
	created, err := adapter.ParseCreate(context.Background(), []byte(`{"candidates":[{"content":{"parts":[{"text":"done"},{"inlineData":{"mimeType":"image/png","data":"AAAA"}}]}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if created.Result == nil || len(created.Result.Images) != 1 {
		t.Fatalf("images result = %+v", created.Result)
	}
	if created.Result.Images[0].DataURL != "data:image/png;base64,AAAA" {
		t.Fatalf("image data URL = %q", created.Result.Images[0].DataURL)
	}
	if created.Result.Text != "done" {
		t.Fatalf("text = %q", created.Result.Text)
	}
}

func TestGeminiVeoMapsDoneBooleanToStatus(t *testing.T) {
	adapter, err := loadBuiltinManifest(t, "gemini-veo.json").Adapter()
	if err != nil {
		t.Fatal(err)
	}
	done, err := adapter.ParsePoll(context.Background(), api.PollContext{TaskID: "op-1"},
		[]byte(`{"name":"operations/op-1","done":true,"response":{"generateVideoResponse":{"generatedSamples":[{"video":{"uri":"https://cdn.example/veo.mp4"}}]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if done.TaskID != "operations/op-1" || done.Status != api.StatusSucceeded {
		t.Fatalf("done poll = %+v", done)
	}
	if done.Result == nil || len(done.Result.Videos) != 1 || done.Result.Videos[0].URL != "https://cdn.example/veo.mp4" {
		t.Fatalf("videos = %+v", done.Result)
	}
	polledVideos, err := adapter.ParsePoll(context.Background(), api.PollContext{TaskID: "op-4"},
		[]byte(`{"name":"operations/op-4","done":true,"response":{"generatedVideos":[{"video":{"uri":"https://cdn.example/veo-2.mp4"}}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if polledVideos.Result == nil || len(polledVideos.Result.Videos) != 1 || polledVideos.Result.Videos[0].URL != "https://cdn.example/veo-2.mp4" {
		t.Fatalf("videos = %+v", polledVideos.Result)
	}
	pending, err := adapter.ParsePoll(context.Background(), api.PollContext{TaskID: "op-2"},
		[]byte(`{"name":"operations/op-2","done":false}`))
	if err != nil {
		t.Fatal(err)
	}
	if pending.Status != api.StatusProcessing {
		t.Fatalf("pending poll = %+v", pending)
	}
	failed, err := adapter.ParsePoll(context.Background(), api.PollContext{TaskID: "op-3"},
		[]byte(`{"error":{"message":"boom"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if failed.Message != "boom" {
		t.Fatalf("message = %q", failed.Message)
	}
}

func TestVolcengineArkVideoParsesSucceededTask(t *testing.T) {
	adapter, err := loadBuiltinManifest(t, "volcengine-ark-video.json").Adapter()
	if err != nil {
		t.Fatal(err)
	}
	spec, err := adapter.BuildCreate(context.Background(), api.RequestContext{Request: api.GenerationRequest{
		Model: "ark-1", Prompt: "a cat", Duration: 5, AspectRatio: "16:9", Resolution: "720p",
	}})
	if err != nil {
		t.Fatal(err)
	}
	body := spec.Body.(map[string]any)
	if body["ratio"] != "16:9" || body["resolution"] != "720p" || body["duration"] != float64(5) {
		t.Fatalf("body = %#v", body)
	}
	polled, err := adapter.ParsePoll(context.Background(), api.PollContext{TaskID: "t-1"},
		[]byte(`{"id":"t-1","status":"succeeded","content":{"video_url":"https://cdn.example/ark.mp4"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if polled.TaskID != "t-1" || polled.Status != api.StatusSucceeded {
		t.Fatalf("polled = %+v", polled)
	}
	if polled.Result == nil || len(polled.Result.Videos) != 1 || polled.Result.Videos[0].URL != "https://cdn.example/ark.mp4" {
		t.Fatalf("videos = %+v", polled.Result)
	}
}

func TestMinimaxTextNativeBuildsMessagesAndParsesText(t *testing.T) {
	adapter, err := loadBuiltinManifest(t, "minimax-text-native.json").Adapter()
	if err != nil {
		t.Fatal(err)
	}
	spec, err := adapter.BuildCreate(context.Background(), api.RequestContext{Request: api.GenerationRequest{
		Model: "MiniMax-M2", Prompt: "hi", Instructions: "be brief",
	}})
	if err != nil {
		t.Fatal(err)
	}
	body := spec.Body.(map[string]any)
	messages := body["messages"].([]any)
	if messages[0].(map[string]any)["content"] != "be brief" || messages[1].(map[string]any)["content"] != "hi" {
		t.Fatalf("messages = %#v", messages)
	}
	if _, exists := body["max_tokens"]; exists {
		t.Fatalf("empty max_tokens was not omitted: %#v", body)
	}
	created, err := adapter.ParseCreate(context.Background(), []byte(`{"choices":[{"message":{"content":"hi"}}],"usage":{"total_tokens":3}}`))
	if err != nil {
		t.Fatal(err)
	}
	if created.Result == nil || created.Result.Text != "hi" {
		t.Fatalf("text result = %+v", created.Result)
	}
	if created.Result.Usage["total_tokens"] != float64(3) {
		t.Fatalf("usage = %#v", created.Result.Usage)
	}
}

func TestMinimaxImageParsesReferenceData(t *testing.T) {
	adapter, err := loadBuiltinManifest(t, "minimax-image.json").Adapter()
	if err != nil {
		t.Fatal(err)
	}
	spec, err := adapter.BuildCreate(context.Background(), api.RequestContext{Request: api.GenerationRequest{
		Model: "MiniMax-Image", Prompt: "a poster",
		Images: []api.MediaReference{{Kind: "image", Role: "reference_image", URL: "https://cdn.example/mm.png"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	body := spec.Body.(map[string]any)
	images := body["images"].([]any)
	if len(images) != 1 || images[0] != "https://cdn.example/mm.png" {
		t.Fatalf("images = %#v", images)
	}
	created, err := adapter.ParseCreate(context.Background(), []byte(`{"data":[{"url":"https://cdn.example/mm.png"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if created.Result == nil || len(created.Result.Images) != 1 || created.Result.Images[0].URL != "https://cdn.example/mm.png" {
		t.Fatalf("images result = %+v", created.Result)
	}
}

func TestMinimaxVideoRatioAdaptiveRulesAndParsesPoll(t *testing.T) {
	adapter, err := loadBuiltinManifest(t, "minimax-video.json").Adapter()
	if err != nil {
		t.Fatal(err)
	}
	firstFrame := api.MediaReference{Kind: "image", Role: "first_frame", URL: "https://cdn.example/first.png"}
	reference := api.MediaReference{Kind: "image", Role: "reference_image", URL: "https://cdn.example/cast.png", Order: 1}
	cases := []struct {
		name   string
		images []api.MediaReference
		ratio  string
		want   string
	}{
		{"first frame with references keeps requested ratio", []api.MediaReference{firstFrame, reference}, "9:16", "9:16"},
		{"first frame with references and no ratio", []api.MediaReference{firstFrame, reference}, "", "adaptive"},
		{"first frame only follows the frame", []api.MediaReference{firstFrame}, "9:16", "adaptive"},
		{"references only", []api.MediaReference{reference}, "9:16", "9:16"},
		{"text only defaults to landscape", nil, "", "16:9"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spec, err := adapter.BuildCreate(context.Background(), api.RequestContext{Request: api.GenerationRequest{
				Model: "MiniMax-H3", Prompt: "test", Images: tc.images, AspectRatio: tc.ratio, Duration: 15, Resolution: "768P",
			}})
			if err != nil {
				t.Fatal(err)
			}
			if got := spec.Body.(map[string]any)["ratio"]; got != tc.want {
				t.Fatalf("ratio = %v, want %s", got, tc.want)
			}
		})
	}
	polled, err := adapter.ParsePoll(context.Background(), api.PollContext{TaskID: "t-9"},
		[]byte(`{"task":{"task_id":"t-9","status":"success","content":{"url":"https://cdn.example/mm.mp4"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if polled.TaskID != "t-9" || polled.Status != api.StatusSucceeded {
		t.Fatalf("polled = %+v", polled)
	}
	if polled.Result == nil || len(polled.Result.Videos) != 1 || polled.Result.Videos[0].URL != "https://cdn.example/mm.mp4" {
		t.Fatalf("videos = %+v", polled.Result)
	}
}

func TestGeminiVeoSplitsURLAndInlineDataImageParts(t *testing.T) {
	adapter, err := loadBuiltinManifest(t, "gemini-veo.json").Adapter()
	if err != nil {
		t.Fatal(err)
	}
	spec, err := adapter.BuildCreate(context.Background(), api.RequestContext{Request: api.GenerationRequest{
		Model: "veo-3", Prompt: "a cat",
		Images: []api.MediaReference{
			{Kind: "image", Role: "reference_image", URL: "https://cdn.example/ext.png", Order: 1},
			{Kind: "image", Role: "reference_image", DataURL: "data:image/png;base64,AAAA", Order: 2},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	body := spec.Body.(map[string]any)
	imageParts := body["instances"].([]any)[0].(map[string]any)["image"].([]any)
	if len(imageParts) != 2 {
		t.Fatalf("image parts length = %d, want 2: %#v", len(imageParts), imageParts)
	}
	fileData := imageParts[0].(map[string]any)["fileData"].(map[string]any)
	if fileData["fileUri"] != "https://cdn.example/ext.png" {
		t.Fatalf("fileData = %#v", fileData)
	}
	inline := imageParts[1].(map[string]any)["inlineData"].(map[string]any)
	if inline["mimeType"] != "image/png" || inline["data"] != "AAAA" {
		t.Fatalf("inlineData = %#v", inline)
	}
}

func TestGeminiImageMapsResolutionAndQualityToImageSize(t *testing.T) {
	adapter, err := loadBuiltinManifest(t, "gemini-image.json").Adapter()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name       string
		resolution string
		quality    string
		wantSize   string
		omit       bool
	}{
		{"quality high maps to 4K", "", "high", "4K", false},
		{"resolution 2k maps to 2K", "2k", "", "2K", false},
		{"unmatched resolution omits imageSize", "720p", "", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spec, err := adapter.BuildCreate(context.Background(), api.RequestContext{Request: api.GenerationRequest{
				Model: "gemini-image", Prompt: "poster",
				Resolution: tc.resolution, Quality: tc.quality,
			}})
			if err != nil {
				t.Fatal(err)
			}
			body := spec.Body.(map[string]any)
			imageConfig := body["generationConfig"].(map[string]any)["imageConfig"].(map[string]any)
			got, exists := imageConfig["imageSize"]
			if tc.omit {
				if exists {
					t.Fatalf("imageSize should be omitted, got %#v", got)
				}
				return
			}
			if !exists || got != tc.wantSize {
				t.Fatalf("imageSize = %#v, want %s", got, tc.wantSize)
			}
		})
	}
}
