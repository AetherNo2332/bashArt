package text

import (
	"context"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

func DeclaredTextWire(ctx context.Context, interfaceType string) string {
	adapter, ok := generation.DeclarativeProtocolAdapterForContext(ctx, interfaceType)
	if !ok {
		return ""
	}
	return adapter.Metadata().TextWire
}

func DeclaredAgentWire(ctx context.Context, interfaceType string) string {
	adapter, ok := generation.DeclarativeProtocolAdapterForContext(ctx, interfaceType)
	if !ok {
		return ""
	}
	return adapter.Metadata().AgentWire
}

// ThinkingWire resolves the declared operation, rather than guessing a plugin's
// format from its ID. The empty legacy interface retains the Responses default.
func ThinkingWire(ctx context.Context, interfaceType string, agent bool) string {
	switch interfaceType {
	case string(model.ChannelInterfaceChatCompletion):
		return protocol.TextWireChatCompletion
	case string(model.ChannelInterfaceOpenAIResponse):
		return protocol.TextWireResponses
	case string(model.ChannelInterfaceClaudeAPI):
		return protocol.TextWireClaude
	}
	wire := DeclaredTextWire(ctx, interfaceType)
	if agent {
		wire = DeclaredAgentWire(ctx, interfaceType)
	}
	if wire != "" {
		return wire
	}
	if adapter, ok := generation.DeclarativeProtocolAdapterForContext(ctx, interfaceType); ok {
		summary := adapter.Metadata().Create
		if agent {
			summary = adapter.Metadata().Agent
		}
		if IsGeminiGenerateContentPath(protocol.OperationPath(summary)) {
			return WireGemini
		}
	}
	if interfaceType == "" {
		return protocol.TextWireResponses
	}
	return ""
}
