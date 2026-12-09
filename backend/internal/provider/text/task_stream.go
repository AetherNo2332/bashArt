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

func (r Runner) RequestTextProvider(ctx context.Context, config generation.Config, path string, body map[string]interface{}, protocol string, stream bool, onDelta func(string)) (TextResult, error) {
	if stream {
		return r.PostStreamingTextResult(ctx, config, path, body, protocol, onDelta)
	}
	var payload map[string]interface{}
	if err := r.Host.PostJSON(ctx, config, path, body, &payload); err != nil {
		return TextResult{}, err
	}
	parsed, err := r.ParseAgentToolPayload(payload, protocol)
	if err != nil {
		return TextResult{}, err
	}
	result := TextResult{Text: stringField(parsed, "text"), Reasoning: stringField(parsed, "reasoning"), Usage: ProviderResultUsage(parsed)}
	if result.Text == "" {
		return TextResult{}, errors.New("文本接口没有返回内容")
	}
	return result, nil
}

func (r Runner) PostStreamingText(ctx context.Context, config generation.Config, path string, body map[string]interface{}, protocol string, onDelta func(string)) (string, error) {
	result, err := r.PostStreamingTextResult(ctx, config, path, body, protocol, onDelta)
	return result.Text, err
}

func (r Runner) PostStreamingTextResult(ctx context.Context, config generation.Config, path string, body map[string]interface{}, protocol string, onDelta func(string)) (TextResult, error) {
	// 文本创作与 Agent 共用同一套 SSE 解析，确保正文、推理摘要和供应商错误语义一致。
	parsed, err := r.PostStreamingAgent(ctx, config, path, body, protocol, onDelta)
	if err != nil {
		return TextResult{}, err
	}
	result := TextResult{Text: stringField(parsed, "text"), Reasoning: stringField(parsed, "reasoning"), Usage: ProviderResultUsage(parsed)}
	if result.Text == "" {
		return TextResult{}, errors.New("流式文本接口没有返回内容")
	}
	return result, nil
}

func (r Runner) PostStreamingAgent(ctx context.Context, config generation.Config, path string, body map[string]interface{}, protocol string, onDelta func(string), onReasoning ...func(string)) (map[string]interface{}, error) {
	body["stream"] = true
	if protocol == "chat-completion" {
		if err := EnsureChatCompletionStreamUsage(body); err != nil {
			return nil, err
		}
	}
	var reasoning func(string)
	if len(onReasoning) > 0 {
		reasoning = onReasoning[0]
	}
	parser := r.NewAgentParser(protocol, onDelta, reasoning)
	data, mimeType, err := r.Host.PostStream(ctx, config, path, body, parser.Consume)
	if err != nil {
		return nil, err
	}
	if !strings.Contains(strings.ToLower(mimeType), "event-stream") {
		var payload map[string]interface{}
		if err := json.Unmarshal(data, &payload); err != nil {
			return nil, fmt.Errorf("Agent 接口返回格式无效：%w", err)
		}
		return r.ParseAgentToolPayload(payload, protocol)
	}
	parser.Flush()
	result, resultErr := parser.Result()
	if resultErr == nil {
		AttachPiUsage(result, r.ProviderPiUsageFromBody(data, protocol))
	}
	return result, resultErr
}

func (r Runner) ExecuteTextWireStream(ctx context.Context, config generation.Config, spec protocol.RequestSpec, body map[string]any, wire string, newParser func() *AgentStreamParser) ([]byte, string, *AgentStreamParser, error) {
	parser := newParser()
	data, mimeType, err := r.Host.ExecuteStream(ctx, config, spec, parser.Consume)
	if err == nil || wire != protocol.TextWireChatCompletion || !StreamUsageOptionRejected(err) {
		return data, mimeType, parser, err
	}
	delete(body, "stream_options")
	parser = newParser()
	data, mimeType, err = r.Host.ExecuteStream(ctx, config, spec, parser.Consume)
	return data, mimeType, parser, err
}

func StreamUsageOptionRejected(err error) bool {
	var httpErr generation.HTTPError
	if !errors.As(err, &httpErr) {
		return false
	}
	return StreamUsageOptionRejectedResponse(httpErr.StatusCode, []byte(httpErr.Body))
}
