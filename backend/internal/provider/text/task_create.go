package text

import (
	"context"
	"errors"
	"strings"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/protocol"
)

// ExecuteProtocolTextCreate adapts the text runner to the generation protocol port.
func (r Runner) ExecuteProtocolTextCreate(ctx context.Context, input generation.Input, spec protocol.RequestSpec) ([]byte, *protocol.Result, error) {
	return r.ExecuteProtocolCreateRequest(ctx, input, spec)
}

func (r Runner) ExecuteProtocolCreateRequest(ctx context.Context, input generation.Input, spec protocol.RequestSpec) ([]byte, *protocol.Result, error) {
	wire := ""
	if input.Mode == "text" {
		wire = DeclaredTextWire(ctx, input.Config.InterfaceType)
	}
	thinkingWire := ""
	if input.Mode == "text" {
		thinkingWire = ThinkingWire(ctx, input.Config.InterfaceType, false)
	}
	if wire == "" {
		// 插件自定义线格式（如 Gemini generateContent）的请求和响应仍由插件映射，宿主只补思考参数。
		if thinkingWire != "" {
			if body := bodyObject(spec.Body); body != nil {
				ApplyThinking(body, input, thinkingWire)
				spec.Body = body
			}
		}
		data, err := r.Host.ExecuteProtocol(ctx, input.Config, spec)
		return data, nil, err
	}
	body := bodyObject(spec.Body)
	if body == nil {
		return nil, nil, errors.New("声明式文本请求体必须是 JSON 对象")
	}
	ApplyThinking(body, input, wire)
	spec.Body = body
	if !input.StreamText {
		data, err := r.Host.ExecuteProtocol(ctx, input.Config, spec)
		return data, nil, err
	}
	body["stream"] = true
	if wire == protocol.TextWireChatCompletion {
		if err := EnsureChatCompletionStreamUsage(body); err != nil {
			return nil, nil, err
		}
	}
	data, mimeType, parser, err := r.ExecuteTextWireStream(ctx, input.Config, spec, body, wire, func() *AgentStreamParser {
		parser := r.NewAgentParser(wire, input.OnTextDelta, input.OnReasoningDelta)
		return parser
	})
	if err != nil || !strings.Contains(strings.ToLower(mimeType), "event-stream") {
		return data, nil, err
	}
	parser.Flush()
	parsed, err := parser.Result()
	if err != nil {
		return nil, nil, err
	}
	text := stringField(parsed, "text")
	if text == "" {
		return nil, nil, errors.New("流式文本接口没有返回内容")
	}
	return data, &protocol.Result{Text: text, Reasoning: stringField(parsed, "reasoning"), Usage: ProviderResultUsage(parsed)}, nil
}
