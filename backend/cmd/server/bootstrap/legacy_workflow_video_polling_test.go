package bootstrap

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/generation/polling"
	"yingce/backend/internal/model"
	"yingce/backend/internal/provider/transport"
	workflowapp "yingce/backend/internal/tools/workflow/application"
)

type workflowPollingState struct{}

func (workflowPollingState) UpdateTaskProviderState(string, string, string, *time.Time) error {
	return nil
}
func (workflowPollingState) UpdateBillingProviderRequestID(string, string) error { return nil }

type workflowPollingPlugins struct{}

func (workflowPollingPlugins) WorkflowPluginState(string, string) (workflowapp.PluginState, error) {
	return workflowapp.PluginState{PlatformAvailable: true, EffectiveEnabled: true}, nil
}
func (workflowPollingPlugins) RequirePluginForUser(string, string) error { return nil }

func TestRunningHubVideoPollRecoversFromTransientGatewayFailure(t *testing.T) {
	allowLoopbackProviderTest(t)
	pollCalls := 0
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/task/openapi/outputs":
			pollCalls++
			w.Header().Set("Content-Type", "application/json")
			if pollCalls == 1 {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			_, _ = w.Write([]byte(`{"code":0,"data":[{"fileUrl":"` + server.URL + `/result.mp4"}]}`))
		case "/result.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write([]byte("video"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	config := legacyFixtureProviderConfig{BaseURL: server.URL, APIKey: "test-key"}
	config.InterfaceType = string(model.ChannelInterfaceRunningHubVideo)
	runtime, err := workflowapp.New(workflowapp.Dependencies{
		Transport: transport.New(nil), State: workflowPollingState{}, Plugins: workflowPollingPlugins{},
		PollPolicy: func() polling.Policy { return fastVideoPollPolicy() },
		Log:        func(string, string, string, string, string) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := generation.WithExecutionMetadata(context.Background(), generation.ExecutionMetadata{ProviderRequestID: "provider-task-1"})
	raw, err := runtime.Run(ctx, generation.Input{Mode: "video", Config: config})
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]any
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	if result["mode"] != "video" || pollCalls != 2 {
		t.Fatalf("result = %#v, poll calls = %d", result, pollCalls)
	}
}
