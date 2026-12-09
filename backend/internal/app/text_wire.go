package app

// 声明式文本插件的线格式按插件声明的 create / agent 路径识别（protocol.TextWireForPath），
// 不按协议 ID：deepseek-chat、kimi-chat 等插件和 chat-completion 共用同一套流式解析、
// 思考参数、输出上限、工具选择和用量统计。线格式规则本体在 internal/provider/text。

import (
	"context"
	"yingce/backend/internal/analytics"

	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/provider/text"
)

var declaredTextWire = text.DeclaredTextWire

// textModelWire 是模型目录（PublicChannelModel.TextWire）和插件目录下发给浏览器的请求格式：
// 浏览器直连系统代理的提示词优化、编辑器助手和美术点评按它选择 /chat/completions、/responses
// 或 /messages；协议的 create 路径识别不出时为空，字段省略。
func (s *Service) textModelWire(capability string, protocolID model.ChannelInterfaceType) string {
	if analytics.NormalizeCapability(capability) != "text" {
		return ""
	}
	metadata, ok := s.protocolMetadata(string(protocolID))
	if !ok {
		return ""
	}
	return metadata.TextWire
}

var declaredAgentWire = text.DeclaredAgentWire

// streamUsageOptionRejected 判断上游是否明确拒收了宿主补上的 stream_options。
// 部分 OpenAI 兼容上游（如 Mistral、Azure AI Foundry 无服务器端点）按严格 schema 校验，
// 多出的字段直接返回 400/422；被拒的请求没有进入生成，去掉该字段重试一次不会重复计费。
var streamUsageOptionRejected = text.StreamUsageOptionRejected

// StreamUsageOptionRejectedResponse 是同一判断的响应形态，供系统代理在转发前识别。
func StreamUsageOptionRejectedResponse(statusCode int, body []byte) bool {
	return text.StreamUsageOptionRejectedResponse(statusCode, body)
}

// executeTextWireStream 执行宿主已知线格式的声明式流式请求。Chat Completions 上游明确拒收
// stream_options 时去掉该字段重试一次；body 必须就是 spec.Body 指向的同一个对象。
func executeTextWireStream(ctx context.Context, config providerConfig, spec protocol.RequestSpec, body map[string]any, wire string, newParser func() *streamingAgentParser) ([]byte, string, *streamingAgentParser, error) {
	var facade *streamingAgentParser
	data, mimeType, _, err := providerTextRunner().ExecuteTextWireStream(ctx, config, spec, body, wire, func() *text.AgentStreamParser {
		facade = newParser()
		return facade.AgentStreamParser
	})
	return data, mimeType, facade, err
}

// streamingAgentParser keeps the app-facing parser API while the SSE and
// provider event state machines live in internal/provider/text.
type streamingAgentParser struct {
	*text.AgentStreamParser
	emitReasoning func(string)
}

func newStreamingAgentParser(wire string, emit func(string)) *streamingAgentParser {
	parser := &streamingAgentParser{}
	parser.AgentStreamParser = providerTextRunner().NewAgentParser(wire, emit, func(delta string) {
		if parser.emitReasoning != nil {
			parser.emitReasoning(delta)
		}
	})
	return parser
}

func (p *streamingAgentParser) consume(mimeType string, chunk []byte) {
	if p == nil {
		return
	}
	p.AgentStreamParser.Consume(mimeType, chunk)
}

func (p *streamingAgentParser) flush() {
	if p == nil {
		return
	}
	p.AgentStreamParser.Flush()
}

func (p *streamingAgentParser) result() (map[string]interface{}, error) {
	if p == nil {
		return nil, nil
	}
	return p.AgentStreamParser.Result()
}

func ValidateThinkingLevelRequest(value string) error {
	if err := text.ValidateLevelRequest(value); err != nil {
		return thinkingBadRequest(err)
	}
	return nil
}

func normalizeTextThinkingConfig(value *TextThinkingConfig, wire string, maxOutputTokens int) (*TextThinkingConfig, error) {
	config, err := text.NormalizeConfig(value, wire, maxOutputTokens)
	if err != nil {
		return nil, thinkingBadRequest(err)
	}
	return config, nil
}

func resolveThinkingLevel(config *TextThinkingConfig, requested string) (string, error) {
	level, err := text.ResolveLevel(config, requested)
	if err != nil {
		return "", thinkingBadRequest(err)
	}
	return level, nil
}

func thinkingBadRequest(err error) error {
	validation, ok := err.(*text.ValidationError)
	if !ok {
		return err
	}
	return BadAuthRequest(validation.Message)
}

func resolveTextThinkingPlan(input canvasGenerationInput, wire string) (textThinkingPlan, error) {
	plan, err := text.ResolvePlan(input, wire)
	if err != nil {
		return textThinkingPlan{}, thinkingBadRequest(err)
	}
	return plan, nil
}
