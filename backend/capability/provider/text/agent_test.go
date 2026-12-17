package text

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	api "bashart/backend/capability/protocol/api"
)

func TestChatCompletionAgentBuildsToolsAndParsesToolCalls(t *testing.T) {
	aa, ok := newAdapter(t, "chat-completion").(api.AgentAdapter)
	if !ok {
		t.Fatal("chat-completion adapter does not implement AgentAdapter")
	}
	prefix := "\u0001bashart/content/v1\u0001"
	assistantContent := prefix + `{"parts":[{"type":"text","text":"calling"},{"type":"tool_call","call_id":"call_1","name":"tools.echo.run","args":{"x":1}}]}`
	req := map[string]any{
		"system":            "be brief",
		"max_output_tokens": 128,
		"tools":             []string{"tools.echo.run"},
		"resolved_tools": []any{map[string]any{
			"name": "tools.echo.run", "description": "echo", "input_schema": map[string]any{"type": "object"},
		}},
		"messages": []any{
			map[string]any{"role": "user", "content": "hello"},
			map[string]any{"role": "assistant", "content": assistantContent},
			map[string]any{"role": "tool", "content": "result", "tool_call_id": "call_1"},
		},
	}
	spec, err := aa.BuildAgent(context.Background(), api.AgentRequestContext{BaseURL: "http://127.0.0.1", Model: "m", Request: req})
	if err != nil {
		t.Fatalf("BuildAgent: %v", err)
	}
	if spec.Path != "/v1/chat/completions" || spec.Method != "POST" {
		t.Fatalf("spec = %+v", spec)
	}
	body, err := json.Marshal(spec.Body)
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	for _, want := range []string{`"max_tokens":128`, `"tools":[`, `"name":"tools.echo.run"`, `"tool_calls":[`,
		`"id":"call_1"`, `"arguments":"{\"x\":1}"`, `"tool_call_id":"call_1"`} {
		if !strings.Contains(text, want) {
			t.Fatalf("request body missing %s: %s", want, text)
		}
	}
	parsed, err := aa.ParseAgent(context.Background(), []byte(`{"choices":[{"message":{"content":"done","tool_calls":[{"id":"call_2","type":"function","function":{"name":"tools.echo.run","arguments":"{\"x\":2}"}}]}}],"usage":{"prompt_tokens":5,"completion_tokens":3}}`))
	if err != nil {
		t.Fatalf("ParseAgent: %v", err)
	}
	if parsed.Text != "done" || len(parsed.ToolCalls) != 1 || parsed.ToolCalls[0]["call_id"] != "call_2" ||
		parsed.ToolCalls[0]["name"] != "tools.echo.run" || parsed.Usage["prompt_tokens"].(float64) != 5 {
		t.Fatalf("parsed agent result = %+v", parsed)
	}
	if args, ok := parsed.ToolCalls[0]["args"].(map[string]any); !ok || args["x"].(float64) != 2 {
		t.Fatalf("parsed tool args = %+v", parsed.ToolCalls[0]["args"])
	}
}

func TestAgentAdapterRejectsMalformedCanonicalContent(t *testing.T) {
	aa := newAdapter(t, "chat-completion").(api.AgentAdapter)
	for _, content := range []string{
		"\u0001bashart/content/v1\u0001not-json",
		"\u0001bashart/content/v1\u0001" + `{"parts":[{"type":"asset","ref":"asset_1","version":"v1","kind":"image"}]}`,
	} {
		_, err := aa.BuildAgent(context.Background(), api.AgentRequestContext{
			Model: "m", Request: map[string]any{"messages": []any{map[string]any{"role": "user", "content": content}}},
		})
		if err == nil {
			t.Fatalf("malformed/unsupported content accepted: %q", content)
		}
	}
}
