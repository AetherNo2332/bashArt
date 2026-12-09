package text

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/protocol"
)

func (r Runner) RunDeclarativeAgentTask(ctx context.Context, input generation.Input, adapter protocol.AgentAdapter) (map[string]interface{}, error) {
	// 线格式取自插件声明的 agent 路径：Chat Completions / Responses / Messages 以外的
	// 接口（如 Gemini generateContent）由插件自己映射，宿主不往里补思考参数。
	wire := DeclaredAgentWire(ctx, input.Config.InterfaceType)
	knownWire := wire != ""
	if input.AgentRequests == nil {
		return nil, errors.New("画布 Agent 工具请求缺少协议参数")
	}
	request := map[string]any{
		"chatCompletion": input.AgentRequests.ChatCompletion,
		"responses":      input.AgentRequests.Responses,
		"claude":         input.AgentRequests.Claude,
		"gemini":         input.AgentRequests.Gemini,
	}
	spec, err := adapter.BuildAgent(ctx, protocol.AgentRequestContext{BaseURL: input.Config.BaseURL, Model: input.Config.Model, Request: request})
	if err != nil {
		return nil, err
	}
	if knownWire {
		body := bodyObject(spec.Body)
		if body == nil {
			return nil, errors.New("声明式 Agent 请求体必须是 JSON 对象")
		}
		ApplyAgentOutputLimit(body, AgentStepOutputLimit(input), wire)
		r.Host.ApplyStrictTools(body, input.TextOptions.StrictTools)
		thinking := ApplyAgentThinking(body, input, wire)
		NormalizeAgentToolChoice(body, thinking, wire)
		spec.Body = body
		if input.StreamText {
			return r.streamDeclarativeAgent(ctx, input, spec, body, wire)
		}
	}
	if thinkingWire := ThinkingWire(ctx, input.Config.InterfaceType, true); thinkingWire != "" {
		// Gemini generateContent 等插件自定义线格式：请求体由插件映射，宿主只补思考参数。
		if body := bodyObject(spec.Body); body != nil {
			ApplyAgentThinking(body, input, thinkingWire)
			spec.Body = body
		}
	}
	body, err := r.Host.ExecuteCachedAgent(ctx, input, spec)
	if err != nil {
		return nil, err
	}
	// Known protocols must preserve stop reasons and provider usage for non-stream
	// requests too. Native compaction cannot accept a truncated summary as complete.
	if knownWire {
		var payload map[string]interface{}
		if err := json.Unmarshal(body, &payload); err != nil {
			return nil, fmt.Errorf("Agent 接口返回格式无效：%w", err)
		}
		return r.ParseAgentToolPayload(payload, wire)
	}
	return parseDeclarativeAgent(ctx, adapter, body)
}

func (r Runner) streamDeclarativeAgent(ctx context.Context, input generation.Input, spec protocol.RequestSpec, body map[string]any, wire string) (map[string]interface{}, error) {
	body["stream"] = true
	if wire == protocol.TextWireChatCompletion {
		if err := EnsureChatCompletionStreamUsage(body); err != nil {
			return nil, err
		}
	}
	data, mime, parser, err := r.ExecuteTextWireStream(ctx, input.Config, spec, body, wire, func() *AgentStreamParser {
		parser := r.NewAgentParser(wire, input.OnTextDelta, input.OnReasoningDelta)
		return parser
	})
	if err != nil {
		return nil, err
	}
	if strings.Contains(strings.ToLower(mime), "event-stream") {
		parser.Flush()
		result, resultErr := parser.Result()
		if resultErr == nil {
			AttachPiUsage(result, r.ProviderPiUsageFromBody(data, wire))
		}
		return result, resultErr
	}
	var payload map[string]interface{}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("Agent 接口返回格式无效：%w", err)
	}
	return r.ParseAgentToolPayload(payload, wire)
}

func parseDeclarativeAgent(ctx context.Context, adapter protocol.AgentAdapter, body []byte) (map[string]interface{}, error) {
	parsed, err := adapter.ParseAgent(ctx, body)
	if err != nil {
		return nil, err
	}
	result := map[string]interface{}{"mode": "text", "text": parsed.Text, "toolCalls": []interface{}{}}
	if parsed.Reasoning != "" {
		result["reasoning"] = parsed.Reasoning
	}
	AttachPiUsage(result, ProjectManifestUsage(parsed.Usage))
	calls := make([]interface{}, 0, len(parsed.ToolCalls))
	for _, call := range parsed.ToolCalls {
		mapped := map[string]interface{}{
			"id":       call.ID,
			"type":     "function",
			"function": map[string]interface{}{"name": call.Name, "arguments": call.Arguments},
		}
		if call.ThoughtSignature != "" {
			mapped["thoughtSignature"] = call.ThoughtSignature
		}
		calls = append(calls, mapped)
	}
	result["toolCalls"] = calls
	if strings.TrimSpace(parsed.Text) == "" && len(calls) == 0 {
		return nil, errors.New("声明式 Agent 接口没有返回内容")
	}
	return result, nil
}

func bodyObject(value any) map[string]any {
	body, _ := value.(map[string]any)
	return body
}
