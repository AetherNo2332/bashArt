package text

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	api "bashart/backend/capability/protocol/api"
	perr "bashart/backend/capability/provider/api"
)

func newAdapter(t *testing.T, kind string) api.Adapter {
	t.Helper()
	a, err := New(Deps{Kind: kind})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestTextAdaptersBuildCreate(t *testing.T) {
	req := api.RequestContext{Request: api.GenerationRequest{Model: "test-model", Prompt: "hello", Instructions: "be brief",
		Messages: []api.Message{{Role: "user", Content: "hi"}}}}
	cases := []struct {
		kind, path string
	}{
		{"chat-completion", "/v1/chat/completions"},
		{"openai-response", "/v1/responses"},
		{"claude-api", "/v1/messages"},
	}
	for _, tc := range cases {
		t.Run(tc.kind, func(t *testing.T) {
			a := newAdapter(t, tc.kind)
			if a.Metadata().ID != tc.kind || len(a.Metadata().Categories) != 1 || a.Metadata().Categories[0] != api.Capability("text") {
				t.Fatalf("metadata = %+v", a.Metadata())
			}
			spec, err := a.BuildCreate(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			if spec.Method != "POST" || spec.Path != tc.path || spec.ContentType != "application/json" {
				t.Fatalf("spec = %+v", spec)
			}
			body, ok := spec.Body.(map[string]any)
			if !ok || body["model"] != "test-model" {
				t.Fatalf("body = %#v", spec.Body)
			}
			if tc.kind == "claude-api" && spec.Headers["anthropic-version"] != "2023-06-01" {
				t.Fatalf("claude version header missing: %v", spec.Headers)
			}
		})
	}
}

func TestTextAdaptersParseResponses(t *testing.T) {
	cases := []struct {
		kind string
		body string
		want string
	}{
		{"chat-completion", `{"choices":[{"message":{"content":"answer"}}],"usage":{"total_tokens":3}}`, "answer"},
		{"openai-response", `{"output":[{"content":[{"type":"output_text","text":"answer"}]}],"usage":{"total_tokens":3}}`, "answer"},
		{"claude-api", `{"content":[{"type":"text","text":"answer"}],"usage":{"input_tokens":2}}`, "answer"},
	}
	for _, tc := range cases {
		a := newAdapter(t, tc.kind)
		got, err := a.ParseCreate(context.Background(), []byte(tc.body))
		if err != nil || got.Status != api.Status("succeeded") || got.Result == nil || got.Result.Text != tc.want {
			t.Fatalf("%s parse = %+v err=%v", tc.kind, got, err)
		}
		if got.Result.Usage == nil {
			t.Fatalf("%s usage not projected: %+v", tc.kind, got.Result)
		}
	}
}

func TestTextAdaptersRejectUnknownKindMalformedBodyAndPoll(t *testing.T) {
	if _, err := New(Deps{Kind: "legacy-task-fallback"}); !errors.Is(err, perr.ErrUnsupportedKind) {
		t.Fatalf("unknown kind = %v", err)
	}
	a := newAdapter(t, "chat-completion")
	if _, err := a.ParseCreate(context.Background(), []byte(`{`)); !errors.Is(err, perr.ErrInvalidResponse) {
		t.Fatalf("malformed = %v", err)
	}
	if _, err := a.BuildPoll(context.Background(), api.PollContext{TaskID: "x"}); !errors.Is(err, perr.ErrInvalidRequest) {
		t.Fatalf("synchronous poll = %v", err)
	}
	if _, err := a.BuildCancel(context.Background(), api.PollContext{}); !errors.Is(err, perr.ErrInvalidRequest) {
		t.Fatalf("synchronous cancel = %v, want provider ErrInvalidRequest", err)
	}
	spec, _ := a.BuildCreate(context.Background(), api.RequestContext{Request: api.GenerationRequest{Model: "m", Messages: []api.Message{{Role: "user", Content: "hi"}}}})
	raw, _ := json.Marshal(spec.Body)
	if len(raw) == 0 {
		t.Fatal("body not serializable")
	}
}
