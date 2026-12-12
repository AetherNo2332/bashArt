package bootstrap

import "yingce/backend/internal/provider/text"

type streamingAgentParser struct {
	*text.AgentStreamParser
	emitReasoning func(string)
}

func newStreamingAgentParser(wire string, emit func(string)) *streamingAgentParser {
	parser := &streamingAgentParser{}
	parser.AgentStreamParser = (text.Runner{Host: text.Host{StopReasons: text.StopReasonHooks{ApplyStopReason: cloudAgentApplyStopReason, ApplyStopFacts: cloudAgentApplyStopFacts, ResponsesStopReason: cloudAgentResponsesStopReason, ResponsesStatusFailed: cloudAgentResponsesStatusFailed}}}).NewAgentParser(wire, emit, func(delta string) {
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
