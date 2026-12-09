package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"yingce/backend/internal/generation"
	pluginapp "yingce/backend/internal/plugincenter/application"
	"yingce/backend/internal/provider/text"
	"yingce/backend/internal/service"
)

func TestStep16RunTextJSONPreservesSuppression(t *testing.T) {
	for _, suppressed := range []bool{false, true} {
		t.Run(map[bool]string{false: "execution", true: "suppressed"}[suppressed], func(t *testing.T) {
			calls := 0
			runtime := &step16GenerationRuntime{text: &text.Runner{Host: text.Host{StopReasons: text.StopReasonHooks{
				ApplyStopReason:       func(map[string]interface{}, string) {},
				ApplyStopFacts:        func(map[string]interface{}, bool, bool, bool) {},
				ResponsesStopReason:   func(string, map[string]interface{}) string { return "stop" },
				ResponsesStatusFailed: func(string) bool { return false },
			}, PostJSON: func(ctx context.Context, config generation.Config, path string, body interface{}, target interface{}) error {
				calls++
				metadata, effects, ok := generation.ExecutionFromContext(ctx)
				if !ok || effects.SuppressTransportEffects != suppressed {
					t.Errorf("suppression=%v want=%v", effects.SuppressTransportEffects, suppressed)
				}
				wantTask := "task"
				if suppressed {
					wantTask = ""
				}
				if metadata.TaskID != wantTask {
					t.Errorf("task=%q want=%q", metadata.TaskID, wantTask)
				}
				if path != "/responses" || config.Model != "model" {
					t.Errorf("request path=%q config=%+v", path, config)
				}
				if _, ok := body.(map[string]interface{}); !ok {
					t.Errorf("body type=%T", body)
				}
				return json.Unmarshal([]byte(`{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"ok"}]}]}`), target)
			}}}}
			svc := &service.Service{GenerationExecution: runtime, PluginApplication: &pluginapp.Service{}}
			ctx := generation.WithExecution(context.Background(), generation.ExecutionMetadata{TaskID: "task"}, generation.Effects{})
			if suppressed {
				ctx = generation.WithoutExecutionEffects(ctx)
			}
			raw := json.RawMessage(`{"mode":"text","prompt":"hello","config":{"model":"model"}}`)
			result, err := step16RunTextJSON(svc, ctx, raw)
			if err != nil || calls != 1 {
				t.Fatalf("result=%s calls=%d error=%v", result, calls, err)
			}
			var output struct {
				Text string `json:"text"`
			}
			if err := json.Unmarshal(result, &output); err != nil || output.Text != "ok" {
				t.Fatalf("result=%s decode=%v", result, err)
			}
		})
	}
}

func TestStep16PostProviderFormSuppressionUsesStandaloneTransport(t *testing.T) {
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		calls++
		body, err := io.ReadAll(req.Body)
		if err != nil {
			t.Error(err)
		}
		if req.Method != http.MethodPost || !strings.HasSuffix(req.URL.Path, "/upload") || string(body) != "original-form" {
			t.Errorf("request=%s %s body=%q", req.Method, req.URL.Path, body)
		}
		if req.Header.Get("Content-Type") != "application/test-form" || req.Header.Get("Authorization") != "Bearer key" {
			t.Errorf("headers=%v", req.Header)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()
	svc := &service.Service{GenerationExecution: &step16GenerationRuntime{}}
	raw, err := json.Marshal(generation.Config{BaseURL: server.URL, APIKey: "key"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := generation.WithExecution(context.Background(), generation.ExecutionMetadata{TaskID: "task", BillingOrderID: "bill"}, generation.Effects{})
	if _, err := step16PostProviderForm(svc, ctx, raw, "/upload", "application/test-form", []byte("original-form")); !errors.Is(err, generation.ErrExecutionUnavailable) || calls != 0 {
		t.Fatalf("unconfigured normal execution calls=%d error=%v", calls, err)
	}
	result, err := step16PostProviderForm(svc, generation.WithoutExecutionEffects(ctx), raw, "/upload", "application/test-form", []byte("original-form"))
	if err != nil || calls != 1 || string(result) != `{"ok":true}` {
		t.Fatalf("result=%s calls=%d error=%v", result, calls, err)
	}
}
