package protocol

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// equalJSON 按序列化结果比较模板求值产物，避免在测试里复刻 float64 与 int 的类型差异。
func equalJSON(actual, expected any) bool {
	left, leftErr := json.Marshal(actual)
	right, rightErr := json.Marshal(expected)
	return leftErr == nil && rightErr == nil && string(left) == string(right)
}

func TestComfyUILocalPluginArtifact(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "plugin-packages", "comfyui-local.yingce-plugin"))
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := ParsePluginPackage(data)
	if err != nil {
		t.Fatal(err)
	}
	adapters, err := LoadInstalledProviders(pkg.ManifestRaw, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(adapters) != 1 {
		t.Fatalf("loaded adapters = %d", len(adapters))
	}
	adapter := adapters[0]
	metadata := adapter.Metadata()
	if metadata.ID != "comfyui-local" || metadata.Execution != "declarative" {
		t.Fatalf("metadata = %#v", metadata)
	}
	if metadata.RequiresPublicMediaURLs {
		t.Fatal("local ComfyUI channel must upload reference media instead of requiring public URLs")
	}
	if !metadata.DetachedPolling {
		t.Fatal("local ComfyUI channel must release the worker while the GPU queue drains")
	}

	uploader, ok := adapter.(MediaUploadAdapter)
	if !ok || len(uploader.UploadKinds()) != 1 || uploader.UploadKinds()[0] != "image" {
		t.Fatalf("upload kinds = %#v", uploader)
	}
	upload, err := uploader.BuildUpload(context.Background(), RequestContext{BaseURL: "http://192.168.1.20:8188"}, MediaReference{
		Kind: "image", MIMEType: "image/jpeg", Order: 2, URL: "https://cdn.example/ref.png",
	})
	if err != nil {
		t.Fatal(err)
	}
	// ComfyUI 的接口在站点根上，操作必须声明 originPath，否则宿主会补 /v1 前缀。
	if upload.Method != "POST" || upload.Path != "/upload/image" || upload.ContentType != "multipart/form-data" || !upload.OriginPath {
		t.Fatalf("upload spec = %#v", upload)
	}
	if len(upload.Files) != 1 || upload.Files[0].Name != "image" || upload.Files[0].Filename != "ref-2.jpg" {
		t.Fatalf("upload files = %#v", upload.Files)
	}
	uploaded, err := uploader.ParseUpload(context.Background(), []byte(`{"name":"ref-2 (1).jpg","subfolder":"","type":"input"}`))
	if err != nil || uploaded != "ref-2 (1).jpg" {
		t.Fatalf("upload id = %q, err = %v", uploaded, err)
	}

	create, err := adapter.BuildCreate(context.Background(), RequestContext{BaseURL: "http://192.168.1.20:8188", Request: GenerationRequest{
		Model: "minimax_h3_dancai14", Prompt: "a cinematic test", Duration: 6, Resolution: "9:16 · 2.0MP",
		Images: []MediaReference{
			{Kind: "image", Order: 1, Metadata: map[string]any{MediaUploadIDKey: "ref-1.png"}},
			{Kind: "image", Order: 2, Metadata: map[string]any{MediaUploadIDKey: "ref-2.jpg"}},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if create.Method != "POST" || create.Path != "/prompt" || create.ContentType != "application/json" || !create.OriginPath {
		t.Fatalf("create spec = %#v", create)
	}
	body := object(create.Body)
	if body["client_id"] != "codeart" {
		t.Fatalf("client_id = %#v", body["client_id"])
	}
	graph := object(body["prompt"])
	if graph == nil {
		t.Fatalf("create body carries no workflow graph: %#v", create.Body)
	}
	// 六个槽位始终存在：前两张是上传后的文件名，其余沿用工作流自带的 example.png。
	slots := []struct{ node, want string }{
		{"199", "ref-1.png"},
		{"188", "ref-2.jpg"},
		{"189", "example.png"},
		{"190", "example.png"},
		{"191", "example.png"},
		{"192", "example.png"},
	}
	for _, slot := range slots {
		node := object(graph[slot.node])
		if node["class_type"] != "LoadImage" {
			t.Fatalf("slot %s = %#v", slot.node, node)
		}
		if image := object(node["inputs"])["image"]; image != slot.want {
			t.Fatalf("slot %s image = %#v, want %q", slot.node, image, slot.want)
		}
	}
	mainInputs := object(object(graph["136"])["inputs"])
	for index, wantNode := range []string{"199", "188", "189", "190", "191", "192"} {
		key := fmt.Sprintf("ref_images.ref_image_%d", index)
		if link := mainInputs[key]; !equalJSON(link, []any{wantNode, float64(0)}) {
			t.Fatalf("%s link = %#v", key, link)
		}
	}
	if object(object(graph["238"])["inputs"])["value"] != "a cinematic test" {
		t.Fatalf("prompt node = %#v", graph["238"])
	}
	if value := object(object(graph["227"])["inputs"])["value"]; !equalJSON(value, 6) {
		t.Fatalf("duration node = %#v", value)
	}
	// 一个档位拆成两个字段：前缀决定画幅，后缀决定像素预算。
	if ratio := object(object(graph["228"])["inputs"])["aspect_ratio"]; ratio != "9:16 (Portrait Widescreen)" {
		t.Fatalf("aspect_ratio = %#v", ratio)
	}
	if megapixels := object(object(graph["228"])["inputs"])["megapixels"]; !equalJSON(megapixels, 2) {
		t.Fatalf("megapixels = %#v", megapixels)
	}

	// 显存优化版在采样前插了一个卸载节点：126.conditioning 必须经过 267，而不是直连 136。
	if classType := object(graph["267"])["class_type"]; classType != "UnloadTextEncoder" {
		t.Fatalf("unload node = %#v", classType)
	}
	if link := object(object(graph["126"])["inputs"])["conditioning"]; !equalJSON(link, []any{"267", float64(0)}) {
		t.Fatalf("guider conditioning = %#v", link)
	}
	if link := object(object(graph["267"])["inputs"])["anything"]; !equalJSON(link, []any{"136", float64(0)}) {
		t.Fatalf("unload passthrough = %#v", link)
	}

	// 每次请求都换一个随机噪波种子；显式传入 seed 时以传入值为准。
	firstSeed := object(object(graph["129"])["inputs"])["noise_seed"]
	if seed, ok := firstSeed.(int64); !ok || seed <= 0 || seed > 9007199254740991 {
		t.Fatalf("random seed = %#v (%T)", firstSeed, firstSeed)
	}
	createAgain, err := adapter.BuildCreate(context.Background(), RequestContext{Request: GenerationRequest{
		Model: "minimax_h3_dancai14", Prompt: "a cinematic test",
	}})
	if err != nil {
		t.Fatal(err)
	}
	secondSeed := object(object(object(object(createAgain.Body)["prompt"])["129"])["inputs"])["noise_seed"]
	if firstSeed == secondSeed {
		t.Fatalf("two requests reused the same seed: %#v", firstSeed)
	}
	forced, err := adapter.BuildCreate(context.Background(), RequestContext{Request: GenerationRequest{
		Model: "minimax_h3_dancai14", Prompt: "a cinematic test",
		ProviderOptions: map[string]map[string]any{"comfyui-local": {"seed": 42}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if seed := object(object(object(object(forced.Body)["prompt"])["129"])["inputs"])["noise_seed"]; !equalJSON(seed, 42) {
		t.Fatalf("forced seed = %#v", seed)
	}

	// 不给参考图时六个槽位全部回落到占位图，时长与画幅走默认值。
	createNoImage, err := adapter.BuildCreate(context.Background(), RequestContext{Request: GenerationRequest{
		Model: "minimax_h3_dancai14", Prompt: "text only",
	}})
	if err != nil {
		t.Fatal(err)
	}
	graphNoImage := object(object(createNoImage.Body)["prompt"])
	for _, node := range []string{"199", "188", "189", "190", "191", "192"} {
		if image := object(object(graphNoImage[node])["inputs"])["image"]; image != "example.png" {
			t.Fatalf("text-only slot %s image = %#v", node, image)
		}
	}
	if value := object(object(graphNoImage["227"])["inputs"])["value"]; !equalJSON(value, 8) {
		t.Fatalf("duration fallback = %#v", value)
	}
	if ratio := object(object(graphNoImage["228"])["inputs"])["aspect_ratio"]; ratio != "16:9 (Widescreen)" {
		t.Fatalf("resolution fallback = %#v", ratio)
	}
	if megapixels := object(object(graphNoImage["228"])["inputs"])["megapixels"]; !equalJSON(megapixels, 1) {
		t.Fatalf("megapixels fallback = %#v", megapixels)
	}

	created, err := adapter.ParseCreate(context.Background(), []byte(`{"prompt_id":"7d1f8d2c-0f2a-4bd1-9f45-1c1d0a5a9a11","number":3,"node_errors":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	if created.TaskID != "7d1f8d2c-0f2a-4bd1-9f45-1c1d0a5a9a11" || created.Status != StatusPending {
		t.Fatalf("created = %#v", created)
	}
	poll, err := adapter.BuildPoll(context.Background(), PollContext{BaseURL: "http://192.168.1.20:8188", TaskID: created.TaskID})
	if err != nil || poll.Method != "GET" || poll.Path != "/history/7d1f8d2c-0f2a-4bd1-9f45-1c1d0a5a9a11" || !poll.OriginPath {
		t.Fatalf("poll spec = %#v, err = %v", poll, err)
	}

	// 未完成任务在 /history 里是空对象，必须保持 pending 而不是判成功。
	pending, err := adapter.ParsePoll(context.Background(), PollContext{TaskID: created.TaskID}, []byte(`{}`))
	if err != nil || pending.Status != StatusPending || pending.Result != nil {
		t.Fatalf("pending = %#v, err = %v", pending, err)
	}

	completedBody := []byte(`{
		"7d1f8d2c-0f2a-4bd1-9f45-1c1d0a5a9a11": {
			"status": {"status_str": "success", "completed": true},
			"outputs": {"148": {"gifs": [{"filename": "AnimateDiff_00001.mp4", "subfolder": "", "type": "output", "format": "video/h264-mp4"}]}}
		}
	}`)
	completed, err := adapter.ParsePoll(context.Background(), PollContext{BaseURL: "http://192.168.1.20:8188", TaskID: created.TaskID}, completedBody)
	if err != nil || completed.Status != StatusSucceeded || completed.Result == nil || len(completed.Result.Videos) != 1 {
		t.Fatalf("completed = %#v, err = %v", completed, err)
	}
	video := completed.Result.Videos[0]
	if video.URL != "http://192.168.1.20:8188/view?filename=AnimateDiff_00001.mp4&subfolder=&type=output" || !video.Ephemeral {
		t.Fatalf("video = %#v", video)
	}

	failedBody := []byte(`{
		"7d1f8d2c-0f2a-4bd1-9f45-1c1d0a5a9a11": {
			"status": {"status_str": "error", "completed": false, "messages": [["execution_error", {"exception_message": "CUDA out of memory"}]]},
			"outputs": {}
		}
	}`)
	failed, err := adapter.ParsePoll(context.Background(), PollContext{BaseURL: "http://192.168.1.20:8188", TaskID: created.TaskID}, failedBody)
	if err != nil || failed.Status != StatusFailed {
		t.Fatalf("failed = %#v, err = %v", failed, err)
	}

	cancel, err := adapter.BuildCancel(context.Background(), PollContext{TaskID: created.TaskID})
	if err != nil || cancel.Method != "POST" || cancel.Path != "/queue" || !cancel.OriginPath {
		t.Fatalf("cancel spec = %#v, err = %v", cancel, err)
	}
	if deleted := object(cancel.Body)["delete"]; !equalJSON(deleted, []any{created.TaskID}) {
		t.Fatalf("cancel body = %#v", cancel.Body)
	}
}

// resolution 的一个档位同时编码画幅与像素预算：前缀换算出 ResolutionSelector 的合法标签，
// 后缀写进 megapixels。六个档位全覆盖，避免改清单时只改了 values 却漏了 $switch 分支。
func TestComfyUILocalResolutionLabels(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "plugin-packages", "comfyui-local.yingce-plugin"))
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := ParsePluginPackage(data)
	if err != nil {
		t.Fatal(err)
	}
	adapters, err := LoadInstalledProviders(pkg.ManifestRaw, nil)
	if err != nil || len(adapters) != 1 {
		t.Fatalf("load adapters = %d, err = %v", len(adapters), err)
	}
	adapter := adapters[0]

	cases := []struct {
		label      string
		ratio      string
		megapixels float64
	}{
		{"16:9 · 1.0MP", "16:9 (Widescreen)", 1},
		{"16:9 · 2.0MP", "16:9 (Widescreen)", 2},
		{"9:16 · 1.0MP", "9:16 (Portrait Widescreen)", 1},
		{"9:16 · 2.0MP", "9:16 (Portrait Widescreen)", 2},
		{"21:9 · 1.0MP", "21:9 (Ultrawide)", 1},
		{"21:9 · 2.0MP", "21:9 (Ultrawide)", 2},
		{"", "16:9 (Widescreen)", 1},
		{"16:9 (Widescreen)", "16:9 (Widescreen)", 1},
	}
	for _, item := range cases {
		create, err := adapter.BuildCreate(context.Background(), RequestContext{Request: GenerationRequest{
			Model: "minimax_h3_dancai14", Prompt: "label check", Resolution: item.label,
		}})
		if err != nil {
			t.Fatalf("%q: %v", item.label, err)
		}
		inputs := object(object(object(create.Body)["prompt"])["228"])["inputs"]
		if ratio := object(inputs)["aspect_ratio"]; ratio != item.ratio {
			t.Fatalf("%q aspect_ratio = %#v, want %q", item.label, ratio, item.ratio)
		}
		if megapixels := object(inputs)["megapixels"]; !equalJSON(megapixels, item.megapixels) {
			t.Fatalf("%q megapixels = %#v, want %v", item.label, megapixels, item.megapixels)
		}
	}
}
