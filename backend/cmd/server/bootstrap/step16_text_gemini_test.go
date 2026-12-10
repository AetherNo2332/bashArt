package bootstrap

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/provider/text/geminicache"
	"yingce/backend/internal/provider/transport"
	"yingce/backend/internal/repository"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestPrepareOfficialGeminiAgentCacheCreatesAndReusesStablePrefix(t *testing.T) {
	t.Setenv("CANVAS_ALLOW_PRIVATE_UPSTREAMS", "true")
	var mu sync.Mutex
	cacheCreates := 0
	modelRequests := 0
	server := newIPv4TestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1beta/cachedContents":
			if r.Method != http.MethodPost {
				t.Fatalf("cache method = %s, want POST", r.Method)
			}
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("decode cache body: %v", err)
			}
			if body["systemInstruction"] == nil || body["tools"] == nil || body["toolConfig"] == nil {
				t.Fatalf("cache body lost stable prefix: %#v", body)
			}
			mu.Lock()
			cacheCreates++
			mu.Unlock()
			_, _ = w.Write([]byte(`{"name":"cachedContents/cache-1","expireTime":"2099-01-01T00:00:00Z"}`))
		case "/v1beta/models/gemini-test:generateContent":
			if r.Method != http.MethodPost {
				t.Fatalf("model method = %s, want POST", r.Method)
			}
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("decode model body: %v", err)
			}
			if body["cachedContent"] != "cachedContents/cache-1" {
				t.Errorf("cachedContent = %#v", body["cachedContent"])
			}
			if _, ok := body["systemInstruction"]; ok {
				t.Error("cached model request still contains systemInstruction")
			}
			if _, ok := body["tools"]; ok {
				t.Error("cached model request still contains tools")
			}
			if _, ok := body["toolConfig"]; ok {
				t.Error("cached model request still contains toolConfig")
			}
			mu.Lock()
			modelRequests++
			mu.Unlock()
			_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"ok"}]}}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	db, err := gorm.Open(sqlite.Open("file:gemini-cache-test?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.SystemSetting{}, &model.ApiCallLog{}, &model.CloudAgentGeminiCache{}); err != nil {
		t.Fatal(err)
	}
	runtime, err := newStep16GeminiCache(repository.New(db), nil)
	if err != nil {
		t.Fatal(err)
	}
	client := transport.New(nil)
	engine := generation.NewEngine(generation.Deps{Transport: client})
	effects := &step16GeminiTestEffects{}
	ctx := generation.WithExecution(context.Background(), generation.ExecutionMetadata{UserID: "user-1", RequestKind: "create"}, generation.Effects{Transport: effects})
	input := generation.Input{Config: generation.Config{
		InterfaceType: geminicache.OfficialInterface,
		APIFormat:     "gemini",
		BaseURL:       server.URL,
		APIKey:        "secret-key-must-not-be-persisted",
		Model:         "gemini-test",
	}}
	stableInstruction := strings.Repeat("stable system instruction ", 1000)
	spec := protocol.RequestSpec{
		Method:      http.MethodPost,
		Path:        "/v1beta/models/gemini-test:generateContent",
		ContentType: "application/json",
		Body: map[string]any{
			"systemInstruction": map[string]any{"parts": []any{map[string]any{"text": stableInstruction}}},
			"tools":             []any{map[string]any{"functionDeclarations": []any{map[string]any{"name": "canvas_get_state"}}}},
			"toolConfig":        map[string]any{"functionCallingConfig": map[string]any{"mode": "AUTO"}},
			"contents":          []any{map[string]any{"role": "user", "parts": []any{map[string]any{"text": "hello"}}}},
		},
	}
	// Build the request through the shipped plugin, so the fixture cannot
	// silently diverge from its versioned endpoint or body mapping.
	manifest, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "plugin-packages", "google-gemini-generate-content", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	adapter, err := protocol.LoadManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	agentAdapter, ok := adapter.(protocol.AgentAdapter)
	if !ok {
		t.Fatal("official Gemini plugin does not support Agent requests")
	}
	spec, err = agentAdapter.BuildAgent(ctx, protocol.AgentRequestContext{BaseURL: server.URL, Model: input.Config.Model, Request: map[string]any{"gemini": spec.Body}})
	if err != nil {
		t.Fatal(err)
	}

	raw, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	config := geminicache.Config{InterfaceType: input.Config.InterfaceType, APIFormat: input.Config.APIFormat, BaseURL: input.Config.BaseURL, APIKey: input.Config.APIKey, Model: input.Config.Model}
	ops := geminiCacheOperations(client, engine, input.Config)
	prepared, used, err := runtime.Prepare(ctx, config, raw, false, ops)
	if err != nil {
		t.Fatalf("prepareOfficialGeminiAgentCache() error = %v", err)
	}
	if !used {
		t.Fatal("prepareOfficialGeminiAgentCache() did not use cache")
	}
	var preparedSpec protocol.RequestSpec
	if err := json.Unmarshal(prepared, &preparedSpec); err != nil {
		t.Fatal(err)
	}
	preparedBody := preparedSpec.Body.(map[string]any)
	if preparedBody["cachedContent"] != "cachedContents/cache-1" {
		t.Fatalf("prepared cachedContent = %#v", preparedBody["cachedContent"])
	}
	if spec.Body.(map[string]any)["systemInstruction"] == nil {
		t.Fatal("prepare mutated the original request spec")
	}
	execute := newStep16GeminiExecution(runtime, client, engine)
	if _, err := execute(ctx, input, spec); err != nil {
		t.Fatalf("executeProtocolRequest() error = %v", err)
	}

	reused, used, err := runtime.Prepare(ctx, config, raw, false, ops)
	if err != nil {
		t.Fatalf("reuse prepare error = %v", err)
	}
	var reusedSpec protocol.RequestSpec
	if err := json.Unmarshal(reused, &reusedSpec); err != nil {
		t.Fatal(err)
	}
	if !used || reusedSpec.Body.(map[string]any)["cachedContent"] != "cachedContents/cache-1" {
		t.Fatalf("reuse result = %#v, used=%v", reusedSpec.Body, used)
	}
	mu.Lock()
	defer mu.Unlock()
	if cacheCreates != 1 {
		t.Fatalf("cache create count = %d, want 1", cacheCreates)
	}
	if modelRequests != 1 {
		t.Fatalf("model request count = %d, want 1", modelRequests)
	}
	effects.assertRequests(t)
}

type step16GeminiTestObservation struct {
	kind   string
	status int
	err    error
}

type step16GeminiTestEffects struct {
	mu                       sync.Mutex
	slots, releases, results int
	observations             []step16GeminiTestObservation
}

var _ generation.TransportEffects = (*step16GeminiTestEffects)(nil)

func (*step16GeminiTestEffects) ResponseLimit(context.Context) (int64, error) {
	return transport.MaxResponseBytes, nil
}

func (*step16GeminiTestEffects) CircuitOpen(context.Context, string) (bool, error) {
	return false, nil
}

func (e *step16GeminiTestEffects) AcquireChannelSlot(context.Context, string, string, time.Duration) (func(), int, error) {
	e.mu.Lock()
	e.slots++
	e.mu.Unlock()
	return func() {
		e.mu.Lock()
		e.releases++
		e.mu.Unlock()
	}, 1, nil
}

func (e *step16GeminiTestEffects) RecordChannelResult(context.Context, string, bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.results++
	return nil
}

func (e *step16GeminiTestEffects) RecordRequest(ctx context.Context, _ generation.ExecutionMetadata, observation generation.RequestObservation) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.observations = append(e.observations, step16GeminiTestObservation{generation.ExecutionRequestKind(ctx), observation.StatusCode, observation.Err})
}

func (e *step16GeminiTestEffects) assertRequests(t *testing.T) {
	t.Helper()
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.slots != 1 || e.releases != 1 || e.results != 1 {
		t.Fatalf("cache management affected model admission: slots=%d releases=%d results=%d", e.slots, e.releases, e.results)
	}
	if len(e.observations) != 2 {
		t.Fatalf("request observations = %d, want cache create + model request", len(e.observations))
	}
	for i, kind := range []string{"cache-create", "create"} {
		got := e.observations[i]
		if got.kind != kind || got.status != http.StatusOK || got.err != nil {
			t.Fatalf("request %d: %#v, want successful %s", i, got, kind)
		}
	}
}

func newIPv4TestServer(t *testing.T, handler http.Handler) *httptest.Server {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen tcp4: %v", err)
	}
	server := httptest.NewUnstartedServer(handler)
	server.Listener = listener
	server.Start()
	return server
}
