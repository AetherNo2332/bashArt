package text

import (
	"context"
	"encoding/json"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/protocol"
)

// Host supplies transport and application-owned policy effects. Input and Config
// stay typed: their runtime callbacks and private transport settings must not be
// serialized while crossing this boundary.
type Host struct {
	PostJSON                      func(context.Context, generation.Config, string, interface{}, interface{}) error
	PostStream                    func(context.Context, generation.Config, string, interface{}, func(string, []byte)) ([]byte, string, error)
	ExecuteProtocol               func(context.Context, generation.Config, protocol.RequestSpec) ([]byte, error)
	ExecuteStream                 func(context.Context, generation.Config, protocol.RequestSpec, func(string, []byte)) ([]byte, string, error)
	DeclarativeTask               func(context.Context, generation.Input) (map[string]interface{}, error)
	ExecuteCachedAgent            func(context.Context, generation.Input, protocol.RequestSpec) ([]byte, error)
	ImageInputURL                 func(generation.Media) (string, error)
	VideoInputURL                 func(generation.Media) (string, error)
	ResponsePayloads              func([]byte) []map[string]any
	ApplyStrictTools              func(map[string]interface{}, bool)
	StripStrictTools              func(map[string]interface{}) bool
	StrictToolsCompatibilityError func(error) bool
	RememberStrictToolsRejected   func(string, string)
	StopReasons                   StopReasonHooks
}

// Runner composes the existing wire rules with the host's transport and effects.
// It owns no repositories, model routing, canvas state, or Agent runtime.
type Runner struct {
	Host Host
}

func (r Runner) ParseAgentToolPayload(payload map[string]interface{}, wire string) (map[string]interface{}, error) {
	return ParseAgentPayload(payload, wire, r.Host.StopReasons)
}

func (r Runner) ProviderPiUsageFromBody(body []byte, wire string) map[string]any {
	return ProjectPiUsage(r.Host.ResponsePayloads(body), wire)
}

func (r Runner) NewAgentParser(wire string, emit, emitReasoning func(string)) *AgentStreamParser {
	return NewAgentStreamParser(AgentStreamOptions{
		Wire: wire, EmitText: emit, EmitReasoning: emitReasoning,
		ValidatePayload: func(raw json.RawMessage) error {
			payload, err := DecodeRawPayload(raw)
			if err != nil {
				return err
			}
			return ValidatePayload(payload)
		},
		ParseCompleted: r.completedPayload(wire),
	})
}

func (r Runner) completedPayload(wire string) func(json.RawMessage) (json.RawMessage, error) {
	return func(raw json.RawMessage) (json.RawMessage, error) {
		payload, err := DecodeRawPayload(raw)
		if err != nil {
			return nil, err
		}
		result, err := r.ParseAgentToolPayload(payload, wire)
		if err != nil {
			return nil, err
		}
		return json.Marshal(result)
	}
}
