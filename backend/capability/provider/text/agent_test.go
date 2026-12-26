package text

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	api "bashart/backend/capability/protocol/api"
)

const testAssetURL = "https://cdn.example.test/assets/agent/pic.png?d=sealed-token"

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
		"\u0001bashart/content/v1\u0001" + `{"parts":[]}`,
		"\u0001bashart/content/v1\u0001" + `{"parts":[{"type":"text","text":"x"}],"extra":1}`,
		"\u0001bashart/content/v1\u0001" + `{"parts":[{"type":"unknown"}]}`,
		"\u0001bashart/content/v1\u0001" + `{"parts":[{"type":"text"}]}`,
		"\u0001bashart/content/v1\u0001" + `{"parts":[{"type":"text","text":null}]}`,
		"\u0001bashart/content/v1\u0001" + `{"parts":[{"type":"text","text":"x","extra":1}]}`,
		"\u0001bashart/content/v1\u0001" + `{"parts":[{"type":"tool_call","call_id":"c1","name":"tools.echo.run"}]}`,
		"\u0001bashart/content/v1\u0001" + `{"parts":[{"type":"tool_call","call_id":"c1","name":"tools.echo.run","args":null}]}`,
		"\u0001bashart/content/v1\u0001" + `{"parts":[{"type":"tool_call","call_id":"c1","name":"tools.echo.run","args":{}}]}`,
		"\u0001bashart/content/v1\u0001" + `{"parts":[{"type":"asset","ref":null,"version":"1","kind":"image"}]}`,
		"\u0001bashart/content/v1\u0001" + `{"parts":[{"type":"asset","ref":"asset_1","version":null,"kind":"image"}]}`,
		"\u0001bashart/content/v1\u0001" + `{"parts":[{"type":"asset","ref":"asset_1","version":"1","kind":"image","mime_type":null}]}`,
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

func assetRequest(t *testing.T, messages ...map[string]any) map[string]any {
	t.Helper()
	raw := make([]any, 0, len(messages))
	for _, message := range messages {
		raw = append(raw, message)
	}
	return map[string]any{"messages": raw, "max_output_tokens": 64}
}

func canonicalAssetContent(t *testing.T, parts ...map[string]any) string {
	t.Helper()
	raw := make([]any, 0, len(parts))
	for _, part := range parts {
		raw = append(raw, part)
	}
	body, err := json.Marshal(map[string]any{"parts": raw})
	if err != nil {
		t.Fatal(err)
	}
	return "\u0001bashart/content/v1\u0001" + string(body)
}

func assetPart(ref, version, kind string) map[string]any {
	return map[string]any{"type": "asset", "ref": ref, "version": version, "kind": kind}
}

func TestChatCompletionDeliversAuthorizedImageOutsidePromptText(t *testing.T) {
	aa, ok := newAdapter(t, "chat-completion").(AssetAgentAdapter)
	if !ok {
		t.Fatal("chat-completion adapter does not implement AssetAgentAdapter")
	}
	content := canonicalAssetContent(t,
		map[string]any{"type": "text", "text": "look"},
		map[string]any{"type": "asset", "ref": "asset_01", "version": "2", "kind": "image", "mime_type": "image/png", "alt": "pic"},
		map[string]any{"type": "text", "text": "then"},
	)
	var resolvedRef, resolvedVersion, resolvedKind string
	resolve := func(_ context.Context, ref, version, kind string) (ResolvedAsset, error) {
		resolvedRef, resolvedVersion, resolvedKind = ref, version, kind
		return ResolvedAsset{URL: testAssetURL}, nil
	}
	spec, err := aa.BuildAgentWithAssets(context.Background(), api.AgentRequestContext{
		BaseURL: "http://127.0.0.1", Model: "m",
		Request: assetRequest(t, map[string]any{"role": "user", "content": content}),
	}, resolve)
	if err != nil {
		t.Fatalf("BuildAgentWithAssets: %v", err)
	}
	if resolvedRef != "asset_01" || resolvedVersion != "2" || resolvedKind != "image" {
		t.Fatalf("resolver called with (%q,%q,%q)", resolvedRef, resolvedVersion, resolvedKind)
	}
	body := spec.Body.(map[string]any)
	messages := body["messages"].([]map[string]any)
	if len(messages) != 1 || messages[0]["role"] != "user" {
		t.Fatalf("messages = %#v", messages)
	}
	blocks, ok := messages[0]["content"].([]map[string]any)
	if !ok || len(blocks) != 3 {
		t.Fatalf("image content blocks = %#v", messages[0]["content"])
	}
	if blocks[0]["type"] != "text" || blocks[0]["text"] != "look" {
		t.Fatalf("first block = %#v", blocks[0])
	}
	imageURL, _ := blocks[1]["image_url"].(map[string]any)
	if blocks[1]["type"] != "image_url" || imageURL["url"] != testAssetURL {
		t.Fatalf("image block = %#v", blocks[1])
	}
	if blocks[2]["type"] != "text" || blocks[2]["text"] != "then" {
		t.Fatalf("last block = %#v", blocks[2])
	}
	// The signed URL is carried only by the provider's image field, never in a
	// prompt text part.
	for _, block := range blocks {
		if block["type"] == "text" && strings.Contains(block["text"].(string), testAssetURL) {
			t.Fatalf("asset URL leaked into prompt text: %#v", block)
		}
	}
	serialized, _ := json.Marshal(spec.Body)
	if strings.Count(string(serialized), testAssetURL) != 1 {
		t.Fatalf("asset URL occurrences = %d, body = %s", strings.Count(string(serialized), testAssetURL), serialized)
	}
	// Plain text-only user content keeps the original string shape.
	plain, err := aa.BuildAgentWithAssets(context.Background(), api.AgentRequestContext{
		Model: "m", Request: assetRequest(t, map[string]any{"role": "user", "content": "hello"}),
	}, resolve)
	if err != nil {
		t.Fatalf("plain BuildAgentWithAssets: %v", err)
	}
	if got := plain.Body.(map[string]any)["messages"].([]map[string]any)[0]["content"]; got != "hello" {
		t.Fatalf("plain content = %#v", got)
	}
}

func TestTextAgentsUseProtocolSpecificImageParts(t *testing.T) {
	content := canonicalAssetContent(t,
		map[string]any{"type": "text", "text": "describe"},
		map[string]any{"type": "asset", "ref": "asset_01", "version": "v2", "kind": "image"},
	)
	resolve := func(_ context.Context, ref, version, kind string) (ResolvedAsset, error) {
		if ref != "asset_01" || version != "v2" || kind != "image" {
			t.Fatalf("resolver = (%q,%q,%q)", ref, version, kind)
		}
		return ResolvedAsset{URL: testAssetURL}, nil
	}
	for _, kind := range []string{"openai-response", "claude-api"} {
		t.Run(kind, func(t *testing.T) {
			aa := newAdapter(t, kind).(AssetAgentAdapter)
			spec, err := aa.BuildAgentWithAssets(context.Background(), api.AgentRequestContext{
				Model: "m", Request: assetRequest(t, map[string]any{"role": "user", "content": content}),
			}, resolve)
			if err != nil {
				t.Fatalf("BuildAgentWithAssets: %v", err)
			}
			body := spec.Body.(map[string]any)
			var blocks []map[string]any
			if kind == "openai-response" {
				items := body["input"].([]map[string]any)
				blocks, _ = items[0]["content"].([]map[string]any)
				if len(blocks) != 2 || blocks[0]["type"] != "input_text" || blocks[0]["text"] != "describe" ||
					blocks[1]["type"] != "input_image" || blocks[1]["image_url"] != testAssetURL {
					t.Fatalf("responses input content = %#v", blocks)
				}
			} else {
				messages := body["messages"].([]map[string]any)
				blocks, _ = messages[0]["content"].([]map[string]any)
				source, _ := blocks[1]["source"].(map[string]any)
				if len(blocks) != 2 || blocks[0]["type"] != "text" || blocks[0]["text"] != "describe" ||
					blocks[1]["type"] != "image" || source["type"] != "url" || source["url"] != testAssetURL {
					t.Fatalf("claude content = %#v", blocks)
				}
			}
			for _, block := range blocks {
				if text, ok := block["text"].(string); ok && strings.Contains(text, testAssetURL) {
					t.Fatalf("asset URL leaked into prompt text: %#v", block)
				}
			}
		})
	}
}

func TestTextAgentsRejectAssetsTheyCannotExpress(t *testing.T) {
	for _, kind := range []string{"chat-completion", "openai-response", "claude-api"} {
		aa := newAdapter(t, kind).(AssetAgentAdapter)
		for _, assetKind := range []string{"video", "audio", "file"} {
			for _, role := range []string{"user", "assistant", "tool"} {
				t.Run(kind+"/"+assetKind+"/"+role, func(t *testing.T) {
					resolved := 0
					resolve := func(context.Context, string, string, string) (ResolvedAsset, error) {
						resolved++
						return ResolvedAsset{URL: testAssetURL}, nil
					}
					content := canonicalAssetContent(t, map[string]any{"type": "text", "text": "x"}, assetPart("asset_01", "1", assetKind))
					message := map[string]any{"role": role, "content": content}
					if role == "tool" {
						message["tool_call_id"] = "call_1"
					}
					_, err := aa.BuildAgentWithAssets(context.Background(), api.AgentRequestContext{
						Model: "m", Request: assetRequest(t, message),
					}, resolve)
					if err == nil {
						t.Fatalf("%s accepted %s asset in %s content", kind, assetKind, role)
					}
					if resolved != 0 {
						t.Fatalf("unsupported asset kind resolved %d times before failing", resolved)
					}
				})
			}
		}
	}
	// An image in assistant/tool content is still not expressible by these
	// protocols and is refused before resolution.
	for _, kind := range []string{"chat-completion", "openai-response", "claude-api"} {
		aa := newAdapter(t, kind).(AssetAgentAdapter)
		for _, role := range []string{"assistant", "tool"} {
			resolved := 0
			resolve := func(context.Context, string, string, string) (ResolvedAsset, error) {
				resolved++
				return ResolvedAsset{URL: testAssetURL}, nil
			}
			content := canonicalAssetContent(t, assetPart("asset_01", "1", "image"))
			message := map[string]any{"role": role, "content": content}
			if role == "tool" {
				message["tool_call_id"] = "call_1"
			}
			if _, err := aa.BuildAgentWithAssets(context.Background(), api.AgentRequestContext{
				Model: "m", Request: assetRequest(t, message),
			}, resolve); err == nil {
				t.Fatalf("%s accepted image asset in %s content", kind, role)
			}
			if resolved != 0 {
				t.Fatalf("assistant/tool image resolved %d times", resolved)
			}
		}
	}
}

func TestTextAgentsRefuseUnauthorizedOrMalformedAssetsWithoutLeakingURL(t *testing.T) {
	aa := newAdapter(t, "chat-completion").(AssetAgentAdapter)
	content := canonicalAssetContent(t, assetPart("asset_01", "2", "image"))
	request := assetRequest(t, map[string]any{"role": "user", "content": content})
	secret := "https://cdn.example.test/assets/secret.png?d=super-secret-token"
	for _, resolve := range []AssetResolver{
		nil,
		func(context.Context, string, string, string) (ResolvedAsset, error) {
			return ResolvedAsset{}, &testResolverError{message: "denied for " + secret}
		},
		func(context.Context, string, string, string) (ResolvedAsset, error) {
			return ResolvedAsset{URL: ""}, nil
		},
		func(context.Context, string, string, string) (ResolvedAsset, error) {
			return ResolvedAsset{URL: "file:///etc/passwd"}, nil
		},
		func(context.Context, string, string, string) (ResolvedAsset, error) {
			return ResolvedAsset{URL: "https://user:pass@cdn.example.test/x?d=secret"}, nil
		},
	} {
		var err error
		if resolve == nil {
			_, err = aa.BuildAgentWithAssets(context.Background(), api.AgentRequestContext{Model: "m", Request: request}, nil)
		} else {
			_, err = aa.BuildAgentWithAssets(context.Background(), api.AgentRequestContext{Model: "m", Request: request}, resolve)
		}
		if err == nil {
			t.Fatal("unauthorized/invalid asset resolution was accepted")
		}
		if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "super-secret-token") ||
			strings.Contains(err.Error(), "user:pass") {
			t.Fatalf("resolver URL/credential leaked into error: %v", err)
		}
	}
	for _, bad := range []string{
		`{"type":"asset","version":"2","kind":"image"}`,
		`{"type":"asset","ref":"https://evil.example/x","version":"2","kind":"image"}`,
		`{"type":"asset","ref":"bad id","version":"2","kind":"image"}`,
		`{"type":"asset","ref":"asset_01","kind":"image"}`,
		`{"type":"asset","ref":"asset_01","version":"   ","kind":"image"}`,
		`{"type":"asset","ref":"asset_01","version":"2","kind":"document"}`,
		`{"type":"asset","ref":"asset_01","version":"2","kind":"image","url":"https://evil.example/x"}`,
	} {
		content := "\u0001bashart/content/v1\u0001" + `{"parts":[` + bad + `]}`
		resolved := 0
		_, err := aa.BuildAgentWithAssets(context.Background(), api.AgentRequestContext{
			Model: "m", Request: assetRequest(t, map[string]any{"role": "user", "content": content}),
		}, func(context.Context, string, string, string) (ResolvedAsset, error) {
			resolved++
			return ResolvedAsset{URL: testAssetURL}, nil
		})
		if err == nil {
			t.Fatalf("malformed asset part accepted: %s", bad)
		}
		if resolved != 0 {
			t.Fatalf("malformed asset part reached resolver: %s", bad)
		}
	}
}

type testResolverError struct{ message string }

func (e *testResolverError) Error() string { return e.message }

func reasoningAgentRequest(level string) map[string]any {
	req := map[string]any{
		"max_output_tokens": 128,
		"messages":          []any{map[string]any{"role": "user", "content": "hello"}},
	}
	if level != "" {
		req["reasoning"] = level
	}
	return req
}

func TestAgentAdaptersOpenAIReasoningWireShapes(t *testing.T) {
	for _, tc := range []struct {
		kind  string
		level string
		key   string
	}{
		{"chat-completion", "high", "reasoning_effort"},
		{"openai-response", "medium", "reasoning"},
	} {
		aa := newAdapter(t, tc.kind).(api.AgentAdapter)
		spec, err := aa.BuildAgent(context.Background(), api.AgentRequestContext{
			BaseURL: "http://127.0.0.1", Model: "m", Request: reasoningAgentRequest(tc.level),
		})
		if err != nil {
			t.Fatalf("%s BuildAgent: %v", tc.kind, err)
		}
		body, _ := json.Marshal(spec.Body)
		if !strings.Contains(string(body), `"`+tc.key+`"`) || !strings.Contains(string(body), tc.level) {
			t.Fatalf("%s body lacks %s=%s: %s", tc.kind, tc.key, tc.level, body)
		}
		if tc.kind == "openai-response" && !strings.Contains(string(body), `{"effort":"medium"}`) {
			t.Fatalf("openai-response reasoning shape = %s, want reasoning:{effort}", body)
		}

		// off and absent omit the provider field entirely.
		for _, off := range []string{"", "off"} {
			spec, err := aa.BuildAgent(context.Background(), api.AgentRequestContext{
				BaseURL: "http://127.0.0.1", Model: "m", Request: reasoningAgentRequest(off),
			})
			if err != nil {
				t.Fatalf("%s off BuildAgent: %v", tc.kind, err)
			}
			body, _ := json.Marshal(spec.Body)
			if strings.Contains(string(body), tc.key) {
				t.Fatalf("%s off body must omit %s: %s", tc.kind, tc.key, body)
			}
		}

		// xhigh and max pass through verbatim for both OpenAI wire shapes.
		for _, high := range []string{"xhigh", "max"} {
			spec, err := aa.BuildAgent(context.Background(), api.AgentRequestContext{
				BaseURL: "http://127.0.0.1", Model: "m", Request: reasoningAgentRequest(high),
			})
			if err != nil {
				t.Fatalf("%s %s BuildAgent: %v", tc.kind, high, err)
			}
			body, _ := json.Marshal(spec.Body)
			if !strings.Contains(string(body), `"`+high+`"`) {
				t.Fatalf("%s %s body missing effort: %s", tc.kind, high, body)
			}
		}

		// Non-canonical levels fail closed (no clamp).
		for _, bad := range []string{"balanced", "bogus"} {
			if _, err := aa.BuildAgent(context.Background(), api.AgentRequestContext{
				BaseURL: "http://127.0.0.1", Model: "m", Request: reasoningAgentRequest(bad),
			}); err == nil {
				t.Fatalf("%s accepted unsupported reasoning level %q", tc.kind, bad)
			}
		}
	}
}

func TestAgentAdapterClaudeRejectsReasoningWithoutRoundTrip(t *testing.T) {
	aa := newAdapter(t, "claude-api").(api.AgentAdapter)
	if _, err := aa.BuildAgent(context.Background(), api.AgentRequestContext{
		BaseURL: "http://127.0.0.1", Model: "m", Request: reasoningAgentRequest("low"),
	}); err == nil {
		t.Fatal("claude-api must reject a reasoning level until thinking round-trip exists")
	}
	if _, err := aa.BuildAgent(context.Background(), api.AgentRequestContext{
		BaseURL: "http://127.0.0.1", Model: "m", Request: reasoningAgentRequest("off"),
	}); err != nil {
		t.Fatalf("claude-api must still accept off/absent reasoning: %v", err)
	}
}
