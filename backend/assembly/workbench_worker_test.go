package assembly

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"bashart/backend/capability/generation"
	generationapi "bashart/backend/capability/generation/api"
	policypolicy "bashart/backend/capability/policysettings/policy"
	"bashart/backend/capability/protocol"
	protocolapi "bashart/backend/capability/protocol/api"
	"bashart/backend/capability/provider"
	providerapi "bashart/backend/capability/provider/api"
	taskapi "bashart/backend/capability/task/api"
	"bashart/backend/foundation/errclass"
)

// workerTestFetch captures the neutral provider request and returns a scripted
// response. It exercises the real provider transport and adapter through the
// same entry point the worker uses.
type workerTestFetch func(ctx context.Context, request providerapi.FetchRequest) (providerapi.FetchResponse, error)

func (f workerTestFetch) Do(ctx context.Context, request providerapi.FetchRequest) (providerapi.FetchResponse, error) {
	return f(ctx, request)
}

// workerTestPollAdapter is a deterministic polling adapter whose execution
// fact and parse behavior are controlled per test.
type workerTestPollAdapter struct {
	execution string
	parse     func(body []byte) (protocolapi.PollResult, error)
	buildPoll func(c protocolapi.PollContext) (protocolapi.RequestSpec, error)
}

func (a *workerTestPollAdapter) Metadata() protocolapi.Metadata {
	return protocolapi.Metadata{
		ID: "test.poll", Version: "1", Name: "Test Poll", Enabled: true,
		Categories: []protocolapi.Capability{"image"}, Execution: a.execution,
	}
}

func (a *workerTestPollAdapter) BuildCreate(context.Context, protocolapi.RequestContext) (protocolapi.RequestSpec, error) {
	return protocolapi.RequestSpec{}, errors.New("create is not used in poll tests")
}

func (a *workerTestPollAdapter) ParseCreate(context.Context, []byte) (protocolapi.CreateResult, error) {
	return protocolapi.CreateResult{}, errors.New("create is not used in poll tests")
}

func (a *workerTestPollAdapter) BuildPoll(_ context.Context, c protocolapi.PollContext) (protocolapi.RequestSpec, error) {
	if a.buildPoll != nil {
		return a.buildPoll(c)
	}
	return protocolapi.RequestSpec{Method: "GET", Path: "/tasks/" + c.TaskID}, nil
}

func (a *workerTestPollAdapter) ParsePoll(_ context.Context, _ protocolapi.PollContext, body []byte) (protocolapi.PollResult, error) {
	if a.parse == nil {
		return protocolapi.PollResult{}, errors.New("no parse function configured")
	}
	return a.parse(body)
}

func (a *workerTestPollAdapter) BuildCancel(context.Context, protocolapi.PollContext) (protocolapi.RequestSpec, error) {
	return protocolapi.RequestSpec{}, errors.New("cancel is not used in poll tests")
}

type workerTestClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *workerTestClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *workerTestClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

// newWorkerTestRuntime builds a worker with the real generation and provider
// modules over a scripted transport. Tasks and assets are not needed by the
// focused generationRequest and polling tests.
func newWorkerTestRuntime(t *testing.T, fetch providerapi.Fetch, now func() time.Time, pollInterval time.Duration) *WorkerRuntime {
	t.Helper()
	providerModule, err := provider.New(providerapi.Deps{Fetch: fetch})
	if err != nil {
		t.Fatalf("provider.New: %v", err)
	}
	generationModule, err := generation.New(generationapi.Deps{})
	if err != nil {
		t.Fatalf("generation.New: %v", err)
	}
	return &WorkerRuntime{
		provider: providerModule, generation: generationModule,
		now: now, pollInterval: pollInterval,
	}
}

const workerTestImageManifest = `{
  "apiVersion": "bashart.protocol/v1",
  "id": "manifest.image",
  "version": "1",
  "name": "Manifest Image",
  "categories": ["image"],
  "create": {"method": "POST", "path": "/v1/images", "body": {"model": "{{model}}", "prompt": "{{prompt}}"}},
  "poll": {"method": "GET", "path": "/v1/tasks/{{task_id}}"},
  "response": {"taskIdPath": "id", "statusPath": "status", "imagesPath": "data.images"}
}`

func newWorkerTestManifestImageAdapter(t *testing.T) protocolapi.Adapter {
	t.Helper()
	module, err := protocol.New(protocolapi.Deps{Manifests: [][]byte{[]byte(workerTestImageManifest)}})
	if err != nil {
		t.Fatalf("protocol.New manifest: %v", err)
	}
	adapter, ok := module.Resolve("manifest.image")
	if !ok {
		t.Fatal("manifest.image adapter was not installed")
	}
	return adapter
}

func workerTestJSONBody(t *testing.T, request providerapi.FetchRequest) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(request.Body, &body); err != nil {
		t.Fatalf("decode captured request body %q: %v", request.Body, err)
	}
	return body
}

func TestWorkerGenerationRequest_AudioOptionsReachProviderRequest(t *testing.T) {
	ctx := context.Background()
	audioCases := []struct {
		name    string
		options map[string]any
		voice   string
		format  string
	}{
		{
			name:    "flat workbench options",
			options: map[string]any{"voice": "nova", "format": "wav"},
			voice:   "nova", format: "wav",
		},
		{
			name: "structured request fields",
			options: map[string]any{
				"extra":  map[string]any{"voice": "echo"},
				"output": map[string]any{"format": "flac"},
			},
			voice: "echo", format: "flac",
		},
	}
	for _, tc := range audioCases {
		t.Run(tc.name, func(t *testing.T) {
			var captured providerapi.FetchRequest
			fetch := workerTestFetch(func(_ context.Context, request providerapi.FetchRequest) (providerapi.FetchResponse, error) {
				captured = request
				return providerapi.FetchResponse{Status: 200, Body: []byte(`{"audio":"aGVsbG8="}`)}, nil
			})
			worker := newWorkerTestRuntime(t, fetch, time.Now, 0)
			providerModule, err := provider.New(providerapi.Deps{Fetch: fetch})
			if err != nil {
				t.Fatal(err)
			}
			protocolModule, err := protocol.New(protocolapi.Deps{Adapters: providerModule.Adapters()})
			if err != nil {
				t.Fatal(err)
			}
			adapter, ok := protocolModule.Resolve("audio.openai")
			if !ok {
				t.Fatal("audio.openai adapter was not installed")
			}
			plan := preparedPlan{Capability: "audio", Model: "tts-model", Operation: "text_to_audio", Protocol: "audio.openai"}
			input := preparedInput{Prompt: "hello world", Options: tc.options}
			request, err := worker.generationRequest(ctx, taskapi.Lease{}, plan, input)
			if err != nil {
				t.Fatalf("generationRequest: %v", err)
			}
			spec, err := adapter.BuildCreate(ctx, protocolapi.RequestContext{BaseURL: "https://api.example.com", Request: request})
			if err != nil {
				t.Fatalf("BuildCreate: %v", err)
			}
			if _, err := providerModule.ExecuteProtocol(ctx, "https://api.example.com", spec, nil); err != nil {
				t.Fatalf("ExecuteProtocol: %v", err)
			}
			body := workerTestJSONBody(t, captured)
			if body["voice"] != tc.voice || body["response_format"] != tc.format {
				t.Fatalf("audio request body = %#v, want voice=%q response_format=%q", body, tc.voice, tc.format)
			}
			if body["input"] != "hello world" {
				t.Fatalf("audio request lost prompt: %#v", body)
			}
		})
	}
}

func TestWorkerGenerationRequest_ImageOptionsReachGeminiProvider(t *testing.T) {
	ctx := context.Background()
	var captured providerapi.FetchRequest
	fetch := workerTestFetch(func(_ context.Context, request providerapi.FetchRequest) (providerapi.FetchResponse, error) {
		captured = request
		return providerapi.FetchResponse{Status: 200, Body: []byte(`{"candidates":[{"content":{"parts":[{"inlineData":{"mimeType":"image/png","data":"aW1n"}}]}}]}`)}, nil
	})
	worker := newWorkerTestRuntime(t, fetch, time.Now, 0)
	providerModule, err := provider.New(providerapi.Deps{Fetch: fetch})
	if err != nil {
		t.Fatal(err)
	}
	protocolModule, err := protocol.New(protocolapi.Deps{Adapters: providerModule.Adapters()})
	if err != nil {
		t.Fatal(err)
	}
	adapter, ok := protocolModule.Resolve("image.gemini")
	if !ok {
		t.Fatal("image.gemini adapter was not installed")
	}
	plan := preparedPlan{Capability: "image", Model: "gemini-image", Operation: "image_to_image", Protocol: "image.gemini"}
	input := preparedInput{
		Prompt: "describe and edit",
		Options: map[string]any{
			"images": []any{map[string]any{"url": "https://cdn.example/ref.png", "kind": "image"}},
		},
	}
	request, err := worker.generationRequest(ctx, taskapi.Lease{}, plan, input)
	if err != nil {
		t.Fatalf("generationRequest: %v", err)
	}
	if len(request.Images) != 1 || request.Images[0].URL != "https://cdn.example/ref.png" {
		t.Fatalf("request.Images = %+v, want the frozen image reference", request.Images)
	}
	spec, err := adapter.BuildCreate(ctx, protocolapi.RequestContext{BaseURL: "https://api.example.com", Request: request})
	if err != nil {
		t.Fatalf("BuildCreate: %v", err)
	}
	if _, err := providerModule.ExecuteProtocol(ctx, "https://api.example.com", spec, nil); err != nil {
		t.Fatalf("ExecuteProtocol: %v", err)
	}
	body := workerTestJSONBody(t, captured)
	config, ok := body["generationConfig"].(map[string]any)
	if !ok {
		t.Fatalf("gemini body has no generationConfig; the len(r.Images)>0 provider branch was not reached: %#v", body)
	}
	modalities, _ := config["responseModalities"].([]any)
	if len(modalities) != 1 || modalities[0] != "IMAGE" {
		t.Fatalf("gemini responseModalities = %#v, want [IMAGE]", config["responseModalities"])
	}
	contents, _ := body["contents"].([]any)
	if len(contents) != 1 {
		t.Fatalf("gemini contents = %#v", body["contents"])
	}
	parts, _ := contents[0].(map[string]any)["parts"].([]any)
	if len(parts) != 2 {
		t.Fatalf("gemini parts = %#v, want prompt and referenced image", parts)
	}
}

func TestWorkerGenerationRequest_MapsEveryExtendedField(t *testing.T) {
	ctx := context.Background()
	worker := &WorkerRuntime{}
	plan := preparedPlan{Capability: "image", Model: "model-x", Operation: "text_to_image"}
	input := preparedInput{
		Prompt: "p", Options: map[string]any{
			"ratio": "16:9", "generateAudio": true, "watermark": true, "quality": "high",
			"images":          []any{map[string]any{"url": "https://cdn.example/i.png", "kind": "image"}},
			"videos":          []any{map[string]any{"url": "https://cdn.example/v.mp4", "kind": "video"}},
			"audios":          []any{map[string]any{"url": "https://cdn.example/a.mp3", "kind": "audio"}},
			"extra":           map[string]any{"voice": "alloy", "speed": 1.25},
			"output":          map[string]any{"format": "mp3", "fps": 24, "count": 2},
			"providerOptions": map[string]any{"gemini": map[string]any{"safety": "strict"}},
			"imageParameters": map[string]any{"transparentBackground": true},
		},
	}
	request, err := worker.generationRequest(ctx, taskapi.Lease{}, plan, input)
	if err != nil {
		t.Fatalf("generationRequest: %v", err)
	}
	if request.AspectRatio != "16:9" || !request.GenerateAudio || !request.Watermark || request.Quality != "high" {
		t.Fatalf("flat generation fields = %+v", request)
	}
	if len(request.Images) != 1 || request.Images[0].URL != "https://cdn.example/i.png" {
		t.Fatalf("Images = %+v", request.Images)
	}
	if len(request.Videos) != 1 || request.Videos[0].URL != "https://cdn.example/v.mp4" {
		t.Fatalf("Videos = %+v", request.Videos)
	}
	if len(request.Audios) != 1 || request.Audios[0].URL != "https://cdn.example/a.mp3" {
		t.Fatalf("Audios = %+v", request.Audios)
	}
	if request.Extra["voice"] != "alloy" || request.Extra["speed"] != 1.25 {
		t.Fatalf("Extra = %#v", request.Extra)
	}
	if request.Output.Format != "mp3" || request.Output.FPS != 24 || request.Output.Count != 2 {
		t.Fatalf("Output = %+v", request.Output)
	}
	if request.ProviderOptions["gemini"]["safety"] != "strict" {
		t.Fatalf("ProviderOptions = %#v", request.ProviderOptions)
	}
	if request.ImageParameters["transparentBackground"] != true {
		t.Fatalf("ImageParameters = %#v", request.ImageParameters)
	}
}

func TestWorkerGenerationRequest_RejectsWrongOptionTypes(t *testing.T) {
	ctx := context.Background()
	worker := &WorkerRuntime{}
	plan := preparedPlan{Capability: "image", Model: "model-x"}
	cases := []struct {
		name    string
		options map[string]any
	}{
		{"images not array", map[string]any{"images": "https://cdn.example/one.png"}},
		{"output wrong shape", map[string]any{"output": "mp3"}},
		{"provider options wrong value", map[string]any{"providerOptions": map[string]any{"gemini": "fast"}}},
		{"image parameters wrong type", map[string]any{"imageParameters": []any{"a"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := worker.generationRequest(ctx, taskapi.Lease{}, plan, preparedInput{Options: tc.options}); err == nil {
				t.Fatalf("generationRequest accepted malformed option %#v", tc.options)
			}
		})
	}
}

func TestWorkerGenerationRequest_FallsBackToFrozenPlanOptions(t *testing.T) {
	ctx := context.Background()
	worker := &WorkerRuntime{}
	plan := preparedPlan{
		Capability: "audio", Model: "tts", Operation: "text_to_audio",
		Frozen: generationapi.FrozenSubmission{Options: map[string]any{"voice": "nova", "format": "wav"}},
	}
	request, err := worker.generationRequest(ctx, taskapi.Lease{}, plan, preparedInput{Prompt: "hello"})
	if err != nil {
		t.Fatalf("generationRequest: %v", err)
	}
	if request.Extra["voice"] != "nova" || request.Output.Format != "wav" {
		t.Fatalf("frozen plan options were not projected: extra=%#v output=%+v", request.Extra, request.Output)
	}
}

func TestIsDeclarativeAdapter_UsesAdapterExecutionFact(t *testing.T) {
	providerModule, err := provider.New(providerapi.Deps{Fetch: workerTestFetch(func(context.Context, providerapi.FetchRequest) (providerapi.FetchResponse, error) {
		return providerapi.FetchResponse{}, nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	for _, adapter := range providerModule.Adapters() {
		if isDeclarativeAdapter(adapter) {
			t.Errorf("builtin adapter %s reported declarative execution", adapter.Metadata().ID)
		}
	}
	manifest := newWorkerTestManifestImageAdapter(t)
	if !isDeclarativeAdapter(manifest) {
		t.Fatal("manifest adapter must report declarative execution")
	}
}

func TestWorkerPoll_NonVideoDeclarativeUsesStateInterval(t *testing.T) {
	ctx := context.Background()
	adapter := newWorkerTestManifestImageAdapter(t)
	var calls int32
	var firstCall, secondCall time.Time
	fetch := workerTestFetch(func(_ context.Context, request providerapi.FetchRequest) (providerapi.FetchResponse, error) {
		call := atomic.AddInt32(&calls, 1)
		if call == 1 {
			firstCall = time.Now()
			return providerapi.FetchResponse{Status: 200, Body: []byte(`{"id":"task-42","status":"processing"}`)}, nil
		}
		secondCall = time.Now()
		if call != 2 {
			t.Errorf("poll was called %d times, want 2", call)
		}
		return providerapi.FetchResponse{Status: 200, Body: []byte(`{"id":"task-42","status":"succeeded","data":{"images":["https://cdn.example/result.png"]}}`)}, nil
	})
	worker := newWorkerTestRuntime(t, fetch, time.Now, 0)
	plan := preparedPlan{Capability: "image", Model: "mock-image", Operation: "text_to_image", Protocol: "manifest.image"}
	state := worker.startPollState(adapter, plan, "task-42", time.Minute)
	if state.Interval != generationapi.NonVideoPollInterval {
		t.Fatalf("state.Interval = %s, want %s from the non-video declarative branch", state.Interval, generationapi.NonVideoPollInterval)
	}
	if state.MaxNotFoundMisses != 1 || !state.Declarative {
		t.Fatalf("state = %+v, want declarative with one not-found miss", state)
	}
	started := time.Now()
	outcome, err := worker.runPollLoop(ctx, state, func(ctx context.Context) pollAttempt {
		return worker.executePollAttempt(ctx, adapter, "https://api.example.com", "c1", "u1", "task-1", plan,
			protocolapi.GenerationRequest{Model: plan.Model}, "task-42", nil)
	})
	if err != nil {
		t.Fatalf("runPollLoop: %v", err)
	}
	if outcome.failureReason != "" {
		t.Fatalf("runPollLoop failed: %s", outcome.failureReason)
	}
	if outcome.result == nil || outcome.result.Status != protocolapi.StatusSucceeded {
		t.Fatalf("outcome result = %+v", outcome.result)
	}
	elapsed := secondCall.Sub(firstCall)
	if elapsed < generationapi.NonVideoPollInterval {
		t.Fatalf("poll interval elapsed = %s, want at least %s", elapsed, generationapi.NonVideoPollInterval)
	}
	if elapsed > 15*time.Second || time.Since(started) > 20*time.Second {
		t.Fatalf("poll interval waited too long: elapsed=%s total=%s", elapsed, time.Since(started))
	}
}

func TestWorkerPoll_ErrorClassification(t *testing.T) {
	parse := func(body []byte) (protocolapi.PollResult, error) {
		switch string(body) {
		case "bad":
			return protocolapi.PollResult{}, errors.New("malformed body")
		case "ok":
			return protocolapi.PollResult{TaskID: "task-1", Status: protocolapi.StatusSucceeded,
				Result: &protocolapi.Result{Images: []protocolapi.MediaReference{{Kind: "image", URL: "https://cdn.example/out.png"}}}}, nil
		default:
			return protocolapi.PollResult{TaskID: "task-1", Status: protocolapi.StatusProcessing}, nil
		}
	}
	cases := []struct {
		name        string
		replies     []providerapi.FetchResponse
		advance     time.Duration
		wantFailure string
		wantSuccess bool
	}{
		{
			name:        "404 is a not-found observation",
			replies:     []providerapi.FetchResponse{{Status: 404, Body: []byte(`{"error":"missing"}`)}},
			wantFailure: "provider polling did not find the task repeatedly",
		},
		{
			name: "bad 2xx body is malformed",
			replies: []providerapi.FetchResponse{
				{Status: 200, Body: []byte("bad")},
				{Status: 200, Body: []byte("bad")},
				{Status: 200, Body: []byte("bad")},
			},
			wantFailure: "provider polling returned malformed responses repeatedly",
		},
		{
			name:        "400 is terminal",
			replies:     []providerapi.FetchResponse{{Status: 400, Body: []byte(`{"error":"bad request"}`)}},
			wantFailure: "provider poll failed with upstream status 400",
		},
		{
			name: "503 then success retries",
			replies: []providerapi.FetchResponse{
				{Status: 503, Body: []byte(`{"error":"unavailable"}`)},
				{Status: 200, Body: []byte("ok")},
			},
			wantSuccess: true,
		},
		{
			name: "repeated 503 times out",
			replies: []providerapi.FetchResponse{
				{Status: 503, Body: []byte(`{"error":"unavailable"}`)},
				{Status: 503, Body: []byte(`{"error":"unavailable"}`)},
			},
			advance:     4 * time.Second,
			wantFailure: "provider polling timed out",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			clock := &workerTestClock{now: time.Unix(1_700_000_000, 0).UTC()}
			var calls int32
			fetch := workerTestFetch(func(_ context.Context, _ providerapi.FetchRequest) (providerapi.FetchResponse, error) {
				index := int(atomic.AddInt32(&calls, 1)) - 1
				if index >= len(tc.replies) {
					index = len(tc.replies) - 1
				}
				return tc.replies[index], nil
			})
			worker := newWorkerTestRuntime(t, fetch, clock.Now, time.Millisecond)
			worker.pollTimeout = 5 * time.Second
			adapter := &workerTestPollAdapter{execution: "declarative", parse: parse}
			plan := preparedPlan{Capability: "image", Model: "mock-image", Protocol: "test.poll"}
			state := worker.startPollState(adapter, plan, "task-1", 30*time.Second)
			if state.Interval != generationapi.NonVideoPollInterval || state.MaxNotFoundMisses != 1 {
				t.Fatalf("declarative state = %+v", state)
			}
			if state.Timeout != 5*time.Second {
				t.Fatalf("state.Timeout = %s, want min(PollTimeout, executionTimeout) = 5s", state.Timeout)
			}
			outcome, err := worker.runPollLoop(ctx, state, func(ctx context.Context) pollAttempt {
				if tc.advance > 0 {
					clock.Advance(tc.advance)
				}
				return worker.executePollAttempt(ctx, adapter, "https://api.example.com", "c1", "u1", "task-1", plan,
					protocolapi.GenerationRequest{Model: plan.Model}, "task-1", nil)
			})
			if err != nil {
				t.Fatalf("runPollLoop: %v", err)
			}
			if outcome.failureReason != tc.wantFailure {
				t.Fatalf("failureReason = %q, want %q", outcome.failureReason, tc.wantFailure)
			}
			if tc.wantSuccess {
				if outcome.result == nil || outcome.result.Status != protocolapi.StatusSucceeded {
					t.Fatalf("successful outcome = %+v", outcome.result)
				}
			} else if outcome.result != nil {
				t.Fatalf("failed outcome carried a result: %+v", outcome.result)
			}
		})
	}
}

func TestWorkerPoll_RetryableUnavailableThenSuccess(t *testing.T) {
	ctx := context.Background()
	clock := &workerTestClock{now: time.Unix(1_700_000_000, 0).UTC()}
	var calls int32
	fetch := workerTestFetch(func(_ context.Context, _ providerapi.FetchRequest) (providerapi.FetchResponse, error) {
		if atomic.AddInt32(&calls, 1) == 1 {
			return providerapi.FetchResponse{}, errclass.Wrap(errclass.ClassUnavailable, "outbound.transport", "upstream request failed", errors.New("connection reset"))
		}
		return providerapi.FetchResponse{Status: 200, Body: []byte("ok")}, nil
	})
	worker := newWorkerTestRuntime(t, fetch, clock.Now, time.Millisecond)
	adapter := &workerTestPollAdapter{execution: "declarative", parse: func(body []byte) (protocolapi.PollResult, error) {
		if string(body) != "ok" {
			return protocolapi.PollResult{}, errors.New("unexpected body")
		}
		return protocolapi.PollResult{TaskID: "task-1", Status: protocolapi.StatusSucceeded,
			Result: &protocolapi.Result{Images: []protocolapi.MediaReference{{Kind: "image", URL: "https://cdn.example/out.png"}}}}, nil
	}}
	plan := preparedPlan{Capability: "image", Model: "mock-image", Protocol: "test.poll"}
	state := worker.startPollState(adapter, plan, "task-1", 30*time.Second)
	outcome, err := worker.runPollLoop(ctx, state, func(ctx context.Context) pollAttempt {
		return worker.executePollAttempt(ctx, adapter, "https://api.example.com", "c1", "u1", "task-1", plan,
			protocolapi.GenerationRequest{Model: plan.Model}, "task-1", nil)
	})
	if err != nil {
		t.Fatalf("runPollLoop: %v", err)
	}
	if outcome.failureReason != "" || outcome.result == nil {
		t.Fatalf("retryable unavailable error did not recover: outcome=%+v", outcome)
	}
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Fatalf("fetch calls = %d, want 2", got)
	}
}

func TestWorkerPoll_UnsupportedPollRequestIsTerminal(t *testing.T) {
	ctx := context.Background()
	clock := &workerTestClock{now: time.Unix(1_700_000_000, 0).UTC()}
	var calls int32
	fetch := workerTestFetch(func(context.Context, providerapi.FetchRequest) (providerapi.FetchResponse, error) {
		atomic.AddInt32(&calls, 1)
		return providerapi.FetchResponse{Status: 200, Body: []byte("ok")}, nil
	})
	worker := newWorkerTestRuntime(t, fetch, clock.Now, time.Millisecond)
	adapter := &workerTestPollAdapter{
		execution: "declarative",
		buildPoll: func(protocolapi.PollContext) (protocolapi.RequestSpec, error) {
			return protocolapi.RequestSpec{}, protocolapi.ErrInvalidManifest
		},
	}
	plan := preparedPlan{Capability: "image", Model: "mock-image"}
	state := worker.startPollState(adapter, plan, "task-1", 30*time.Second)
	outcome, err := worker.runPollLoop(ctx, state, func(ctx context.Context) pollAttempt {
		return worker.executePollAttempt(ctx, adapter, "https://api.example.com", "c1", "u1", "task-1", plan,
			protocolapi.GenerationRequest{Model: plan.Model}, "task-1", nil)
	})
	if err != nil {
		t.Fatalf("runPollLoop: %v", err)
	}
	if outcome.failureReason != "provider poll request is unsupported" {
		t.Fatalf("failureReason = %q", outcome.failureReason)
	}
	if got := atomic.LoadInt32(&calls); got != 0 {
		t.Fatalf("unsupported poll request still hit the transport %d times", got)
	}
}

func TestClassifyPollExecFailure(t *testing.T) {
	cases := []struct {
		name string
		wire providerapi.ExecuteResult
		err  error
		want pollAttemptKind
	}{
		{"404 not found", providerapi.ExecuteResult{Status: 404}, providerapi.ErrUpstreamStatus, pollAttemptNotFound},
		{"408 retry", providerapi.ExecuteResult{Status: 408}, providerapi.ErrUpstreamStatus, pollAttemptRetry},
		{"429 retry", providerapi.ExecuteResult{Status: 429}, providerapi.ErrUpstreamStatus, pollAttemptRetry},
		{"500 retry", providerapi.ExecuteResult{Status: 500}, providerapi.ErrUpstreamStatus, pollAttemptRetry},
		{"503 retry", providerapi.ExecuteResult{Status: 503}, providerapi.ErrUpstreamStatus, pollAttemptRetry},
		{"400 terminal", providerapi.ExecuteResult{Status: 400}, providerapi.ErrUpstreamStatus, pollAttemptTerminal},
		{"401 terminal", providerapi.ExecuteResult{Status: 401}, providerapi.ErrUpstreamStatus, pollAttemptTerminal},
		{"403 terminal", providerapi.ExecuteResult{Status: 403}, providerapi.ErrUpstreamStatus, pollAttemptTerminal},
		{"invalid request terminal", providerapi.ExecuteResult{}, providerapi.ErrInvalidRequest, pollAttemptTerminal},
		{"response too large terminal", providerapi.ExecuteResult{}, providerapi.ErrResponseTooLarge, pollAttemptTerminal},
		{"unavailable transport retry", providerapi.ExecuteResult{}, errclass.NewError(errclass.ClassUnavailable, "outbound.transport", "down"), pollAttemptRetry},
		{"denied transport terminal", providerapi.ExecuteResult{}, errclass.NewError(errclass.ClassDenied, "outbound.private_address", "refused"), pollAttemptTerminal},
		{"invalid transport terminal", providerapi.ExecuteResult{}, errclass.NewError(errclass.ClassInvalid, "outbound.url", "bad"), pollAttemptTerminal},
		{"unclassified network retry", providerapi.ExecuteResult{}, errors.New("connection reset"), pollAttemptRetry},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyPollExecFailure(tc.wire, tc.err)
			if got.kind != tc.want {
				t.Fatalf("kind = %v, want %v (failureReason=%q)", got.kind, tc.want, got.failureReason)
			}
			if got.kind == pollAttemptTerminal && strings.TrimSpace(got.failureReason) == "" {
				t.Fatal("terminal classification must carry a failure reason")
			}
		})
	}
}

func TestWorkerPoll_EffectiveTimeoutCapsAtMinimum(t *testing.T) {
	cases := []struct {
		name             string
		pollTimeout      time.Duration
		executionTimeout time.Duration
		want             time.Duration
	}{
		{"no extra cap uses execution timeout", 0, 30 * time.Second, 30 * time.Second},
		{"poll timeout is the smaller cap", 10 * time.Second, 30 * time.Second, 10 * time.Second},
		{"execution timeout is the smaller cap", 60 * time.Second, 30 * time.Second, 30 * time.Second},
		{"zero execution timeout falls back to default", 0, 0, generationapi.DefaultPollTimeout},
		{"poll timeout applies when execution timeout is zero", 5 * time.Second, 0, 5 * time.Second},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			worker := &WorkerRuntime{pollTimeout: tc.pollTimeout}
			if got := worker.effectivePollTimeout(tc.executionTimeout); got != tc.want {
				t.Fatalf("effectivePollTimeout = %s, want %s", got, tc.want)
			}
		})
	}
}

type workerTestTasks struct {
	recordingTaskWriter
	mu               sync.Mutex
	concurrency      int
	concurrencyErr   error
	timeout          time.Duration
	timeoutErr       error
	concurrencyCalls atomic.Int32
	timeoutCalls     atomic.Int32
	lastTaskType     string
}

func (t *workerTestTasks) WorkerConcurrency(context.Context) (int, error) {
	t.concurrencyCalls.Add(1)
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.concurrencyErr != nil {
		return 0, t.concurrencyErr
	}
	return t.concurrency, nil
}

func (t *workerTestTasks) setConcurrency(limit int, err error) {
	t.mu.Lock()
	t.concurrency = limit
	t.concurrencyErr = err
	t.mu.Unlock()
}

func (t *workerTestTasks) ExecutionTimeout(_ context.Context, taskType string) (time.Duration, error) {
	t.timeoutCalls.Add(1)
	t.mu.Lock()
	t.lastTaskType = taskType
	timeout, err := t.timeout, t.timeoutErr
	t.mu.Unlock()
	if err != nil {
		return 0, err
	}
	return timeout, nil
}

func TestWorkerTaskExecutionTimeout_UsesTaskTypePolicy(t *testing.T) {
	tasks := &workerTestTasks{timeout: 5 * time.Minute}
	worker := &WorkerRuntime{tasks: tasks}
	got, err := worker.taskExecutionTimeout(context.Background(), "canvas_video")
	if err != nil || got != 5*time.Minute {
		t.Fatalf("taskExecutionTimeout = (%s, %v), want (5m, nil)", got, err)
	}
	if tasks.lastTaskType != "canvas_video" {
		t.Fatalf("task type = %q, want canvas_video", tasks.lastTaskType)
	}
}

func TestWorkerTaskExecutionTimeout_OtherErrorsAreNotSwallowed(t *testing.T) {
	readErr := errors.New("policy store unavailable")
	worker := &WorkerRuntime{tasks: &workerTestTasks{timeoutErr: readErr}}
	if _, err := worker.taskExecutionTimeout(context.Background(), "canvas_image"); !errors.Is(err, readErr) {
		t.Fatalf("taskExecutionTimeout with %v = %v, want the original error", readErr, err)
	}
	worker = &WorkerRuntime{tasks: &workerTestTasks{timeout: 0}}
	if _, err := worker.taskExecutionTimeout(context.Background(), "canvas_image"); err == nil {
		t.Fatal("non-positive task timeout was accepted")
	}
}

func TestWorkerConcurrencyLimit_ValidatesPolicy(t *testing.T) {
	ctx := context.Background()
	tasks := &workerTestTasks{concurrency: 3}
	worker := &WorkerRuntime{tasks: tasks}
	got, err := worker.concurrencyLimit(ctx)
	if err != nil || got != 3 {
		t.Fatalf("concurrencyLimit = (%d, %v), want (3, nil)", got, err)
	}
	if tasks.concurrencyCalls.Load() != 1 {
		t.Fatalf("concurrency calls = %d, want 1", tasks.concurrencyCalls.Load())
	}
	worker.tasks = &workerTestTasks{concurrency: 0}
	if _, err := worker.concurrencyLimit(ctx); err == nil {
		t.Fatal("max concurrency 0 was accepted")
	}
	worker.tasks = &workerTestTasks{concurrencyErr: errors.New("policy store unavailable")}
	if _, err := worker.concurrencyLimit(ctx); err == nil {
		t.Fatal("policy read failure was ignored")
	}
}

func TestWorkerRunExecutionController_UsesPolicyLimit(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	tasks := &workerTestTasks{concurrency: 3}
	worker := &WorkerRuntime{tasks: tasks}
	started := make(chan struct{}, 3)
	var active, peak, calls int32
	runOnce := func(ctx context.Context) (bool, error) {
		atomic.AddInt32(&calls, 1)
		current := atomic.AddInt32(&active, 1)
		for {
			previous := atomic.LoadInt32(&peak)
			if current <= previous || atomic.CompareAndSwapInt32(&peak, previous, current) {
				break
			}
		}
		started <- struct{}{}
		<-ctx.Done()
		atomic.AddInt32(&active, -1)
		return false, ctx.Err()
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		worker.runExecutionController(ctx, time.Millisecond, runOnce)
	}()
	for i := 0; i < 3; i++ {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatalf("policy limit 3 started only %d slots", i)
		}
	}
	select {
	case <-started:
		t.Fatal("execution pool started more slots than the policy limit")
	case <-time.After(40 * time.Millisecond):
	}
	if got := atomic.LoadInt32(&calls); got != 3 {
		t.Fatalf("runOnce calls = %d, want 3", got)
	}
	if tasks.concurrencyCalls.Load() < 1 {
		t.Fatalf("concurrency calls = %d, want at least one concurrency read", tasks.concurrencyCalls.Load())
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("execution controller leaked slots after cancellation")
	}
	if got := atomic.LoadInt32(&peak); got != 3 {
		t.Fatalf("peak concurrency = %d, want policy limit 3", got)
	}
}

func TestWorkerConcurrency_HotScaleUp(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	tasks := &workerTestTasks{concurrency: 1}
	worker := &WorkerRuntime{tasks: tasks}
	started := make(chan struct{}, 10)
	runOnce := func(ctx context.Context) (bool, error) {
		started <- struct{}{}
		<-ctx.Done()
		return false, ctx.Err()
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		worker.runExecutionController(ctx, 2*time.Millisecond, runOnce)
	}()

	waitForSignals(t, started, 1, "initial limit 1")
	select {
	case <-started:
		t.Fatal("controller started more than 1 slot at initial limit")
	case <-time.After(25 * time.Millisecond):
	}

	tasks.setConcurrency(3, nil)
	waitForSignals(t, started, 2, "scaled limit 3")
	select {
	case <-started:
		t.Fatal("controller started more than 3 slots after scale-up")
	case <-time.After(25 * time.Millisecond):
	}

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("execution controller leaked slots after cancellation")
	}
}

func TestWorkerConcurrency_HotScaleDownGraceful(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	tasks := &workerTestTasks{concurrency: 3}
	worker := &WorkerRuntime{tasks: tasks}

	type inflightCall struct {
		ctx     context.Context
		release chan struct{}
	}
	entered := make(chan inflightCall, 10)
	var canceledBeforeRelease atomic.Int32
	runOnce := func(ctx context.Context) (bool, error) {
		call := inflightCall{ctx: ctx, release: make(chan struct{})}
		entered <- call
		<-call.release
		if ctx.Err() != nil {
			canceledBeforeRelease.Add(1)
		}
		return false, nil
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		worker.runExecutionController(ctx, 2*time.Millisecond, runOnce)
	}()

	firstWave := make([]inflightCall, 3)
	for i := range firstWave {
		select {
		case firstWave[i] = <-entered:
		case <-time.After(2 * time.Second):
			t.Fatalf("expected 3 initial slots, got %d", i)
		}
	}

	// Lower limit to 1 while all 3 tasks are still in flight.
	tasks.setConcurrency(1, nil)
	time.Sleep(25 * time.Millisecond)

	for i, call := range firstWave {
		if call.ctx.Err() != nil {
			t.Fatalf("in-flight slot %d was canceled during hot scale-down: %v", i, call.ctx.Err())
		}
	}

	// Release all 3 in-flight tasks; only 1 surviving slot should re-enter.
	for _, call := range firstWave {
		close(call.release)
	}
	var survivor inflightCall
	select {
	case survivor = <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("surviving slot did not re-enter after scale-down")
	}
	select {
	case extra := <-entered:
		close(extra.release)
		t.Fatal("scaled-down slot started another runOnce instead of exiting")
	case <-time.After(40 * time.Millisecond):
	}
	if got := canceledBeforeRelease.Load(); got != 0 {
		t.Fatalf("in-flight calls canceled before release = %d, want 0", got)
	}

	cancel()
	close(survivor.release)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("execution controller did not drain after cancellation")
	}
}

func TestWorkerConcurrency_PolicyErrorKeepsRunningPool(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	tasks := &workerTestTasks{concurrency: 2}
	var reports atomic.Int32
	worker := &WorkerRuntime{tasks: tasks, Report: func(error) { reports.Add(1) }}

	started := make(chan struct{}, 10)
	runOnce := func(ctx context.Context) (bool, error) {
		started <- struct{}{}
		<-ctx.Done()
		return false, ctx.Err()
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		worker.runExecutionController(ctx, 2*time.Millisecond, runOnce)
	}()

	waitForSignals(t, started, 2, "initial limit 2")
	tasks.setConcurrency(0, errors.New("policy store unavailable"))

	deadline := time.Now().Add(2 * time.Second)
	for reports.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := reports.Load(); got < 2 {
		t.Fatalf("policy failure reports = %d, want repeated reports while running", got)
	}
	select {
	case <-started:
		t.Fatal("controller spawned an extra slot during policy error")
	case <-time.After(20 * time.Millisecond):
	}

	// Recovering the policy at limit 3 adds one more slot.
	tasks.setConcurrency(3, nil)
	waitForSignals(t, started, 1, "recovered limit 3")

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("execution controller did not drain after cancellation")
	}
}

func TestWorkerAcquireChannelSlot(t *testing.T) {
	ctx := context.Background()
	w := &WorkerRuntime{}
	rel, err := w.acquireChannelSlot(ctx, "ch-1")
	if err != nil {
		t.Fatalf("nil limiter acquireChannelSlot = %v", err)
	}
	rel()

	limiter := NewChannelLimiter()
	w = &WorkerRuntime{
		Limiter: limiter,
		ChannelLimit: func(_ context.Context, channelID string) (int, error) {
			if channelID == "err" {
				return 0, errors.New("lookup failed")
			}
			return 1, nil
		},
	}
	if _, err := w.acquireChannelSlot(ctx, "err"); err == nil {
		t.Fatal("expected ChannelLimit lookup error")
	}
	rel, err = w.acquireChannelSlot(ctx, "")
	if err != nil {
		t.Fatalf("empty channelID acquireChannelSlot = %v", err)
	}
	rel()

	rel1, err := w.acquireChannelSlot(ctx, "ch-1")
	if err != nil {
		t.Fatalf("first acquireChannelSlot = %v", err)
	}
	waitCtx, cancel := context.WithTimeout(ctx, 25*time.Millisecond)
	defer cancel()
	if _, err := w.acquireChannelSlot(waitCtx, "ch-1"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("second acquireChannelSlot err = %v, want context.DeadlineExceeded", err)
	}
	rel1()
	assertLimiterEmpty(t, limiter)
}

func TestRunAdditionalWorkers_HonorsConcurrencyPolicy(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	canvasReader := newBlockingClaimReader()
	dramaReader := newBlockingClaimReader()
	platform := &Platform{
		extraWorkers: []*WorkerRuntime{
			{consumerKind: "canvas", tasks: &blockingTaskPolicyReader{blockingClaimReader: canvasReader, limit: 2}},
			{consumerKind: "drama", tasks: &blockingTaskPolicyReader{blockingClaimReader: dramaReader, limit: 2}},
		},
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		platform.RunAdditionalWorkers(ctx, 2*time.Millisecond)
	}()

	waitForSignals(t, canvasReader.entered, 2, "canvas limit 2")
	waitForSignals(t, dramaReader.entered, 2, "drama limit 2")
	select {
	case <-canvasReader.entered:
		t.Fatal("canvas extra worker exceeded policy limit 2")
	case <-dramaReader.entered:
		t.Fatal("drama extra worker exceeded policy limit 2")
	case <-time.After(30 * time.Millisecond):
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("RunAdditionalWorkers did not return after cancellation")
	}
	if got := canvasReader.peak.Load(); got != 2 {
		t.Fatalf("canvas peak concurrency = %d, want 2", got)
	}
	if got := dramaReader.peak.Load(); got != 2 {
		t.Fatalf("drama peak concurrency = %d, want 2", got)
	}
}

type blockingTaskPolicyReader struct {
	*blockingClaimReader
	limit int
}

func (b *blockingTaskPolicyReader) WorkerConcurrency(context.Context) (int, error) {
	return b.limit, nil
}

func (b *blockingTaskPolicyReader) ExecutionTimeout(context.Context, string) (time.Duration, error) {
	return 30 * time.Second, nil
}

type blockingClaimReader struct {
	entered chan struct{}
	active  atomic.Int32
	peak    atomic.Int32
}

func newBlockingClaimReader() *blockingClaimReader {
	return &blockingClaimReader{entered: make(chan struct{}, 10)}
}

func (b *blockingClaimReader) DeliverPending(context.Context, string, int) (int, error) {
	return 0, nil
}

func (b *blockingClaimReader) ClaimScoped(ctx context.Context, _, _, _, _ string, _ time.Duration) (taskapi.Claim, error) {
	cur := b.active.Add(1)
	updatePeak(&b.peak, cur)
	b.entered <- struct{}{}
	<-ctx.Done()
	b.active.Add(-1)
	return taskapi.Claim{}, ctx.Err()
}

func (b *blockingClaimReader) FenceClaimed(context.Context, string, string) (taskapi.Lease, error) {
	return taskapi.Lease{}, nil
}

func (b *blockingClaimReader) RenewClaimed(context.Context, taskapi.Lease, time.Duration) (taskapi.Lease, error) {
	return taskapi.Lease{}, nil
}

func (b *blockingClaimReader) MarkAccepted(context.Context, taskapi.Lease, string) error {
	return nil
}

func (b *blockingClaimReader) CompleteClaimed(context.Context, taskapi.Lease, taskapi.Completion) error {
	return nil
}

func (b *blockingClaimReader) FailClaimed(context.Context, taskapi.Lease, string, string) error {
	return nil
}

func (b *blockingClaimReader) FailClaimedWithEvidence(context.Context, taskapi.Lease, taskapi.Completion) error {
	return nil
}

func waitForSignals(t *testing.T, ch <-chan struct{}, count int, label string) {
	t.Helper()
	for i := 0; i < count; i++ {
		select {
		case <-ch:
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for signal %d/%d (%s)", i+1, count, label)
		}
	}
}

func TestWorkerRunExecutionPool_FreeSlotKeepsClaiming(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	worker := &WorkerRuntime{}
	var calls int32
	longStarted := make(chan struct{})
	fastDone := make(chan struct{})
	var fastOnce sync.Once
	runOnce := func(ctx context.Context) (bool, error) {
		n := atomic.AddInt32(&calls, 1)
		switch {
		case n == 1:
			close(longStarted)
			<-ctx.Done()
			return false, ctx.Err()
		case n <= 5:
			// A free slot processes four tasks while the first slot is busy.
			return true, nil
		default:
			fastOnce.Do(func() { close(fastDone) })
			return false, nil
		}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		worker.runExecutionPool(ctx, 2, 2*time.Millisecond, runOnce)
	}()
	select {
	case <-longStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("long task slot never started")
	}
	select {
	case <-fastDone:
	case <-time.After(2 * time.Second):
		t.Fatal("free slot stopped claiming while the other slot was busy")
	}
	if got := atomic.LoadInt32(&calls); got < 6 {
		t.Fatalf("runOnce calls = %d, want one blocked plus at least five fast attempts", got)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("execution pool did not return after cancellation")
	}
}

func TestWorkerRunExecutionController_ReportsAndRetriesPolicyFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	tasks := &workerTestTasks{concurrencyErr: errors.New("policy store unavailable")}
	var reports atomic.Int32
	worker := &WorkerRuntime{tasks: tasks, Report: func(error) { reports.Add(1) }}
	done := make(chan struct{})
	go func() {
		defer close(done)
		worker.runExecutionController(ctx, time.Millisecond, func(context.Context) (bool, error) {
			t.Error("runOnce must not run while the concurrency limit is unreadable")
			return false, nil
		})
	}()
	time.Sleep(25 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("execution controller did not return after cancellation")
	}
	if got := tasks.concurrencyCalls.Load(); got < 2 {
		t.Fatalf("concurrency reads = %d, want retries on the idle cadence", got)
	}
	if got := reports.Load(); got < 2 {
		t.Fatalf("policy failure reports = %d, want retries reported", got)
	}
}

func TestWorkerRunMaintenanceLoop_RunsWithoutTasks(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	worker := &WorkerRuntime{}
	var runs atomic.Int32
	ran := make(chan struct{}, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		worker.runMaintenanceLoop(ctx, time.Millisecond, func(context.Context) {
			runs.Add(1)
			select {
			case ran <- struct{}{}:
			default:
			}
		})
	}()
	select {
	case <-ran:
	case <-time.After(2 * time.Second):
		t.Fatal("maintenance loop did not run")
	}
	time.Sleep(10 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("maintenance loop did not return after cancellation")
	}
	if got := runs.Load(); got < 2 {
		t.Fatalf("maintenance runs = %d, want repeated passes on the idle cadence", got)
	}
}

// recordingTaskWriter is a taskRuntime double that captures the terminal
// completion the worker persists. It lets the tests prove the user-visible
// error reason is the intercepted projection while no upstream body or call log
// entry passes through the interceptor.
type recordingTaskWriter struct {
	lastCompletion taskapi.Completion
	lastStatus     string
	lastReason     string
}

func (f *recordingTaskWriter) DeliverPending(context.Context, string, int) (int, error) {
	return 0, nil
}

func (f *recordingTaskWriter) WorkerConcurrency(context.Context) (int, error) {
	return 1, nil
}

func (f *recordingTaskWriter) ExecutionTimeout(context.Context, string) (time.Duration, error) {
	return time.Minute, nil
}

func (f *recordingTaskWriter) ClaimScoped(context.Context, string, string, string, string, time.Duration) (taskapi.Claim, error) {
	return taskapi.Claim{}, nil
}

func (f *recordingTaskWriter) FenceClaimed(context.Context, string, string) (taskapi.Lease, error) {
	return taskapi.Lease{}, nil
}

func (f *recordingTaskWriter) RenewClaimed(context.Context, taskapi.Lease, time.Duration) (taskapi.Lease, error) {
	return taskapi.Lease{}, nil
}

func (f *recordingTaskWriter) MarkAccepted(context.Context, taskapi.Lease, string) error {
	return nil
}

func (f *recordingTaskWriter) CompleteClaimed(context.Context, taskapi.Lease, taskapi.Completion) error {
	return nil
}

func (f *recordingTaskWriter) FailClaimed(_ context.Context, _ taskapi.Lease, status, reason string) error {
	f.lastStatus = status
	f.lastReason = reason
	return nil
}

func (f *recordingTaskWriter) FailClaimedWithEvidence(_ context.Context, _ taskapi.Lease, completion taskapi.Completion) error {
	f.lastCompletion = completion
	return nil
}

// scriptedInterceptor applies a fixed interception setting, or passes the text
// through when the reader reports an error.
type scriptedInterceptor struct {
	setting policypolicy.InterceptionSetting
	err     error
	seen    []string
}

func (s *scriptedInterceptor) Intercept(_ context.Context, text string) string {
	s.seen = append(s.seen, text)
	if s.err != nil {
		return text
	}
	return policypolicy.ApplyInterception(s.setting, text)
}

func TestWorkerFail_InterceptsVisibleReason(t *testing.T) {
	ctx := context.Background()
	writer := &recordingTaskWriter{}
	interceptor := &scriptedInterceptor{setting: policypolicy.InterceptionSetting{
		Enabled: true,
		Rules:   []policypolicy.InterceptionRule{{Contains: "provider create request failed", Replace: "service temporarily busy"}},
	}}
	worker := &WorkerRuntime{tasks: writer, interceptor: interceptor}

	if err := worker.fail(ctx, taskapi.Lease{}, "provider create request failed"); err != nil {
		t.Fatal(err)
	}
	if writer.lastStatus != "failed" {
		t.Fatalf("status = %q, want failed", writer.lastStatus)
	}
	if writer.lastReason != "service temporarily busy" {
		t.Fatalf("persisted reason = %q, want intercepted projection %q", writer.lastReason, "service temporarily busy")
	}
	// The interceptor saw only the visible failure reason, never an upstream body
	// or a call-log summary.
	if len(interceptor.seen) != 1 || interceptor.seen[0] != "provider create request failed" {
		t.Fatalf("interceptor inputs = %v, want only the visible reason", interceptor.seen)
	}
}

func TestWorkerFailAfterProviderSuccess_InterceptsVisibleReason(t *testing.T) {
	ctx := context.Background()
	writer := &recordingTaskWriter{}
	interceptor := &scriptedInterceptor{setting: policypolicy.InterceptionSetting{
		Enabled: true,
		Rules:   []policypolicy.InterceptionRule{{Contains: "without a result", Replace: "provider result is unavailable"}},
	}}
	worker := &WorkerRuntime{tasks: writer, interceptor: interceptor}

	if err := worker.failAfterProviderSuccess(ctx, taskapi.Lease{}, "provider returned success without a result", false); err != nil {
		t.Fatal(err)
	}
	if writer.lastCompletion.Status != "failed" {
		t.Fatalf("completion = %+v", writer.lastCompletion)
	}
	if writer.lastCompletion.Error != "provider result is unavailable" {
		t.Fatalf("persisted error = %q, want intercepted projection", writer.lastCompletion.Error)
	}
}

func TestWorkerInterceptor_NilAndReaderErrorPassRaw(t *testing.T) {
	ctx := context.Background()
	writer := &recordingTaskWriter{}

	// A nil interceptor (unwired seam) passes the reason through unchanged.
	worker := &WorkerRuntime{tasks: writer}
	if err := worker.fail(ctx, taskapi.Lease{}, "upstream error 500"); err != nil {
		t.Fatal(err)
	}
	if writer.lastReason != "upstream error 500" {
		t.Fatalf("nil interceptor reason = %q", writer.lastReason)
	}

	// A reader failure fails closed: the visible text is not rewritten.
	worker2 := &WorkerRuntime{tasks: writer, interceptor: &scriptedInterceptor{err: errors.New("policy store unavailable")}}
	if err := worker2.fail(ctx, taskapi.Lease{}, "upstream error 500"); err != nil {
		t.Fatal(err)
	}
	if writer.lastReason != "upstream error 500" {
		t.Fatalf("reader-error reason = %q", writer.lastReason)
	}
}

// failingInterceptionReader is a policyInterceptionReader double that always fails.
type failingInterceptionReader struct{}

func (f *failingInterceptionReader) Interception(context.Context) (policypolicy.InterceptionSetting, error) {
	return policypolicy.InterceptionSetting{}, errors.New("policy store unavailable")
}

func TestPolicyTextInterceptor_FailClosedOnReaderError(t *testing.T) {
	ctx := context.Background()
	adapter := policyTextInterceptor{reader: &failingInterceptionReader{}}
	if got := adapter.Intercept(ctx, "upstream error 500"); got != "upstream error 500" {
		t.Fatalf("reader failure must pass raw: %q", got)
	}
}

// scriptedPolicyReader is a policyInterceptionReader double returning a fixed
// setting.
type scriptedPolicyReader struct {
	setting policypolicy.InterceptionSetting
}

func (s *scriptedPolicyReader) Interception(context.Context) (policypolicy.InterceptionSetting, error) {
	return s.setting, nil
}

func TestPolicyTextInterceptor_AppliesEnabledRules(t *testing.T) {
	ctx := context.Background()
	reader := &scriptedPolicyReader{setting: policypolicy.InterceptionSetting{
		Enabled: true,
		Rules:   []policypolicy.InterceptionRule{{Contains: "timeout", Replace: "service busy"}},
	}}
	adapter := policyTextInterceptor{reader: reader}
	if got := adapter.Intercept(ctx, "request TIMEOUT"); got != "service busy" {
		t.Fatalf("intercepted = %q", got)
	}
}
