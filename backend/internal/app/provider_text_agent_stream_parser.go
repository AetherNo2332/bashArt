package app

import (
	"encoding/json"

	"yingce/backend/internal/provider/text"
)

// streamingAgentParser keeps the app-facing parser API while the SSE and
// provider event state machines live in internal/provider/text.
type streamingAgentParser struct {
	*text.AgentStreamParser
	emitReasoning func(string)
}

func newStreamingAgentParser(wire string, emit func(string)) *streamingAgentParser {
	parser := &streamingAgentParser{}
	parser.AgentStreamParser = text.NewAgentStreamParser(text.AgentStreamOptions{
		Wire:     wire,
		EmitText: emit,
		EmitReasoning: func(delta string) {
			if parser.emitReasoning != nil {
				parser.emitReasoning(delta)
			}
		},
		ValidatePayload: func(raw json.RawMessage) error {
			payload, err := text.DecodeRawPayload(raw)
			if err != nil {
				return err
			}
			return validateTextPayload(payload)
		},
		ParseCompleted: func(raw json.RawMessage) (json.RawMessage, error) {
			payload, err := text.DecodeRawPayload(raw)
			if err != nil {
				return nil, err
			}
			result, err := parseAgentToolPayload(payload, wire)
			if err != nil {
				return nil, err
			}
			return json.Marshal(result)
		},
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

func resultString(value map[string]interface{}, key string) string {
	return stringField(value, key)
}

func extractResponseReasoning(payload map[string]interface{}) string {
	return text.ExtractResponseReasoning(payload)
}

func interfaceSlice(value interface{}) []interface{} {
	return text.InterfaceSlice(value)
}

func cloneStringAnyMap(value map[string]interface{}) map[string]interface{} {
	return text.CloneStringAnyMap(value)
}

func attachProviderPiUsage(result map[string]interface{}, usage map[string]any) {
	text.AttachPiUsage(result, usage)
}
