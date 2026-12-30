package provider

import (
	"context"
	"errors"
	"strings"
	"testing"

	protocolapi "bashart/backend/capability/protocol/api"
	providerapi "bashart/backend/capability/provider/api"
	"bashart/backend/capability/provider/api/contracttest"
	"bashart/backend/capability/provider/policy"
	"bashart/backend/capability/provider/transport"
)

// queryFetch is a neutral Fetch that records every call and answers one fixed
// response. QueryTask must issue exactly one request; the call count is an
// explicit assertion in every test below.
type queryFetch struct {
	calls    int
	status   int
	body     []byte
	headers  map[string]string
	captured providerapi.FetchRequest
}

func (f *queryFetch) Do(_ context.Context, request providerapi.FetchRequest) (providerapi.FetchResponse, error) {
	f.calls++
	f.captured = request
	return providerapi.FetchResponse{Status: f.status, Headers: f.headers, Body: f.body}, nil
}

func newQueryModule(t *testing.T, fetch *queryFetch) *Module {
	t.Helper()
	module, err := New(contracttest.DepsWithFetch(fetch))
	if err != nil {
		t.Fatal(err)
	}
	return module
}

// stubQueryAdapter is a minimal protocol adapter for the QueryTask unit
// scenarios the built-in adapters cannot express (unknown status, poll
// refusal). It lives only in this test package.
type stubQueryAdapter struct {
	meta         protocolapi.Metadata
	buildPollErr error
	pollResult   protocolapi.PollResult
	pollErr      error
}

func (s stubQueryAdapter) Metadata() protocolapi.Metadata { return s.meta }

func (s stubQueryAdapter) BuildCreate(context.Context, protocolapi.RequestContext) (protocolapi.RequestSpec, error) {
	return protocolapi.RequestSpec{}, nil
}

func (s stubQueryAdapter) ParseCreate(context.Context, []byte) (protocolapi.CreateResult, error) {
	return protocolapi.CreateResult{}, nil
}

func (s stubQueryAdapter) BuildPoll(_ context.Context, c protocolapi.PollContext) (protocolapi.RequestSpec, error) {
	if s.buildPollErr != nil {
		return protocolapi.RequestSpec{}, s.buildPollErr
	}
	return protocolapi.RequestSpec{Method: "GET", Path: "/tasks/" + c.TaskID}, nil
}

func (s stubQueryAdapter) ParsePoll(_ context.Context, _ protocolapi.PollContext, _ []byte) (protocolapi.PollResult, error) {
	if s.pollErr != nil {
		return protocolapi.PollResult{}, s.pollErr
	}
	return s.pollResult, nil
}

func (s stubQueryAdapter) BuildCancel(context.Context, protocolapi.PollContext) (protocolapi.RequestSpec, error) {
	return protocolapi.RequestSpec{}, nil
}

func TestQueryTaskSucceededReturnsMediaAndNormalizedStatus(t *testing.T) {
	fetch := &queryFetch{status: 200, body: []byte(`{"id":"task-1","status":"completed","content":{"video_url":"https://cdn.example/ark.mp4"}}`)}
	module := newQueryModule(t, fetch)

	result, err := module.QueryTask(context.Background(), providerapi.QueryTaskRequest{
		Protocol:       "video.ark",
		BaseURL:        "https://api.example.com",
		Model:          "m1",
		Capability:     "video",
		ProviderTaskID: "task-1",
		Headers:        map[string]string{"Authorization": "Bearer test-secret"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != providerapi.StatusSucceeded {
		t.Fatalf("status = %q", result.Status)
	}
	if len(result.Media) != 1 {
		t.Fatalf("media = %+v", result.Media)
	}
	media := result.Media[0]
	if media.URL != "https://cdn.example/ark.mp4" || media.Kind != "video" {
		t.Fatalf("media = %+v", media)
	}
	if media.DataURL != "" || media.Weight != 0 || media.Metadata != nil {
		t.Fatalf("non-credential projection leaked: %+v", media)
	}
	if fetch.calls != 1 {
		t.Fatalf("fetch calls = %d, want exactly 1", fetch.calls)
	}
	if fetch.captured.Headers["Authorization"] != "Bearer test-secret" {
		t.Fatalf("headers = %#v", fetch.captured.Headers)
	}
	if !strings.Contains(fetch.captured.URL, "/tasks/") && !strings.Contains(fetch.captured.URL, "task-1") {
		t.Fatalf("url = %s", fetch.captured.URL)
	}
}

func TestQueryTaskProcessingReturnsEmptyMedia(t *testing.T) {
	fetch := &queryFetch{status: 200, body: []byte(`{"id":"task-1","status":"running"}`)}
	module := newQueryModule(t, fetch)

	result, err := module.QueryTask(context.Background(), providerapi.QueryTaskRequest{
		Protocol:       "video.ark",
		BaseURL:        "https://api.example.com",
		ProviderTaskID: "task-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != providerapi.StatusProcessing {
		t.Fatalf("status = %q", result.Status)
	}
	if len(result.Media) != 0 {
		t.Fatalf("media = %+v, want empty", result.Media)
	}
	if fetch.calls != 1 {
		t.Fatalf("fetch calls = %d, want exactly 1", fetch.calls)
	}
}

func TestQueryTaskNotFoundMaps404(t *testing.T) {
	body := []byte(`{"error":"task record vanished upstream"}`)
	fetch := &queryFetch{status: 404, body: body}
	module := newQueryModule(t, fetch)

	_, err := module.QueryTask(context.Background(), providerapi.QueryTaskRequest{
		Protocol:       "video.ark",
		BaseURL:        "https://api.example.com",
		ProviderTaskID: "task-1",
	})
	if !errors.Is(err, providerapi.ErrTaskNotFound) {
		t.Fatalf("err = %v, want ErrTaskNotFound", err)
	}
	if strings.Contains(err.Error(), "vanished upstream") {
		t.Fatalf("upstream response body leaked into error text: %v", err)
	}
	if fetch.calls != 1 {
		t.Fatalf("fetch calls = %d, want exactly 1", fetch.calls)
	}
}

func TestQueryTaskOtherStatusDoesNotLeakBody(t *testing.T) {
	body := []byte(`{"error":"internal boom secret"}`)
	fetch := &queryFetch{status: 500, body: body}
	module := newQueryModule(t, fetch)

	_, err := module.QueryTask(context.Background(), providerapi.QueryTaskRequest{
		Protocol:       "video.ark",
		BaseURL:        "https://api.example.com",
		ProviderTaskID: "task-1",
	})
	if !errors.Is(err, providerapi.ErrUpstreamStatus) {
		t.Fatalf("err = %v, want ErrUpstreamStatus", err)
	}
	if strings.Contains(err.Error(), "internal boom secret") {
		t.Fatalf("upstream response body leaked into error text: %v", err)
	}
	if fetch.calls != 1 {
		t.Fatalf("fetch calls = %d, want exactly 1", fetch.calls)
	}
}

func TestQueryTaskUnknownProtocolRejected(t *testing.T) {
	fetch := &queryFetch{status: 200, body: []byte(`{}`)}
	module := newQueryModule(t, fetch)

	_, err := module.QueryTask(context.Background(), providerapi.QueryTaskRequest{
		Protocol:       "video.nope",
		BaseURL:        "https://api.example.com",
		ProviderTaskID: "task-1",
	})
	if !errors.Is(err, providerapi.ErrUnsupportedKind) {
		t.Fatalf("err = %v, want ErrUnsupportedKind", err)
	}
	if fetch.calls != 0 {
		t.Fatalf("fetch calls = %d, want 0 before any request", fetch.calls)
	}
}

func TestQueryTaskMissingTaskIDRejected(t *testing.T) {
	fetch := &queryFetch{status: 200, body: []byte(`{}`)}
	module := newQueryModule(t, fetch)

	_, err := module.QueryTask(context.Background(), providerapi.QueryTaskRequest{
		Protocol: "video.ark",
		BaseURL:  "https://api.example.com",
	})
	if !errors.Is(err, providerapi.ErrInvalidRequest) {
		t.Fatalf("err = %v, want ErrInvalidRequest", err)
	}
	if fetch.calls != 0 {
		t.Fatalf("fetch calls = %d, want 0", fetch.calls)
	}
}

func TestQueryTaskUnknownStatusIsInvalidResponse(t *testing.T) {
	stub := stubQueryAdapter{
		meta:       protocolapi.Metadata{ID: "stub.async", Enabled: true},
		pollResult: protocolapi.PollResult{TaskID: "task-1", Status: "weird-state"},
	}
	fetch := &queryFetch{status: 200, body: []byte(`{}`)}
	module := &Module{adapters: []protocolapi.Adapter{stub}, transport: mustQueryTransport(t, fetch), policy: mustQueryPolicy(t)}

	_, err := module.QueryTask(context.Background(), providerapi.QueryTaskRequest{
		Protocol:       "stub.async",
		BaseURL:        "https://api.example.com",
		ProviderTaskID: "task-1",
	})
	if !errors.Is(err, providerapi.ErrInvalidResponse) {
		t.Fatalf("err = %v, want ErrInvalidResponse", err)
	}
}

func TestQueryTaskPollUnsupportedPropagatesClassification(t *testing.T) {
	stub := stubQueryAdapter{
		meta:         protocolapi.Metadata{ID: "stub.sync", Enabled: true},
		buildPollErr: providerapi.ErrInvalidRequest,
	}
	fetch := &queryFetch{status: 200, body: []byte(`{}`)}
	module := &Module{adapters: []protocolapi.Adapter{stub}, transport: mustQueryTransport(t, fetch), policy: mustQueryPolicy(t)}

	_, err := module.QueryTask(context.Background(), providerapi.QueryTaskRequest{
		Protocol:       "stub.sync",
		BaseURL:        "https://api.example.com",
		ProviderTaskID: "task-1",
	})
	if !errors.Is(err, providerapi.ErrInvalidRequest) {
		t.Fatalf("err = %v, want ErrInvalidRequest", err)
	}
}

func TestQueryTaskMediaDropsDataURLAndTruncatesMessage(t *testing.T) {
	longMessage := strings.Repeat("x", maxQueryMessageRunes+64)
	stub := stubQueryAdapter{
		meta: protocolapi.Metadata{ID: "stub.async", Enabled: true},
		pollResult: protocolapi.PollResult{
			TaskID:  "task-1",
			Status:  providerapi.StatusSucceeded,
			Message: longMessage,
			Result: &protocolapi.Result{
				Videos: []protocolapi.MediaReference{{
					ID:       "asset-1",
					URL:      "https://cdn.example/out.mp4",
					DataURL:  "data:video/mp4;base64,AAAA",
					Kind:     "video",
					Role:     "result",
					MIMEType: "video/mp4",
					Name:     "out.mp4",
					Order:    1,
					Weight:   0.5,
					Metadata: map[string]any{"note": "incidental"},
				}},
			},
		},
	}
	fetch := &queryFetch{status: 200, body: []byte(`{}`)}
	module := &Module{adapters: []protocolapi.Adapter{stub}, transport: mustQueryTransport(t, fetch), policy: mustQueryPolicy(t)}

	result, err := module.QueryTask(context.Background(), providerapi.QueryTaskRequest{
		Protocol:       "stub.async",
		BaseURL:        "https://api.example.com",
		ProviderTaskID: "task-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Media) != 1 {
		t.Fatalf("media = %+v", result.Media)
	}
	media := result.Media[0]
	if media.DataURL != "" || media.Weight != 0 || media.Metadata != nil {
		t.Fatalf("restricted projection leaked: %+v", media)
	}
	if media.ID != "asset-1" || media.URL != "https://cdn.example/out.mp4" || media.Name != "out.mp4" || media.Order != 1 {
		t.Fatalf("kept fields = %+v", media)
	}
	if len([]rune(result.Message)) != maxQueryMessageRunes {
		t.Fatalf("message runes = %d, want %d", len([]rune(result.Message)), maxQueryMessageRunes)
	}
	if fetch.calls != 1 {
		t.Fatalf("fetch calls = %d, want exactly 1", fetch.calls)
	}
}

// mustQueryTransport builds a neutral transport around the recorded fake. The
// poll-refusal tests never reach it.
func mustQueryTransport(t *testing.T, fetch *queryFetch) *transport.T {
	t.Helper()
	exec, err := transport.New(transport.Deps{Fetch: fetch})
	if err != nil {
		t.Fatal(err)
	}
	return exec
}

func mustQueryPolicy(t *testing.T) *policy.T {
	t.Helper()
	p, err := policy.New(policy.Deps{Store: nil})
	if err != nil {
		t.Fatal(err)
	}
	return p
}
