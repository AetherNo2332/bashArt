package app

import (
	"yingce/backend/internal/generation"
	"yingce/backend/internal/provider/text"
)

// canonicalAgentRequest 契约类型归属 internal/generation。
type canonicalAgentRequest = generation.CanonicalAgentRequest

// 协议中立的 Agent 请求展开成各协议请求体，规则本体在 internal/provider/text。
func expandCanonicalAgentRequest(source *canonicalAgentRequest, config providerConfig, declarative bool) (*agentToolRequests, error) {
	return text.ExpandCanonicalAgentRequest(source, config, declarative)
}

func canonicalAgentChatBody(source *canonicalAgentRequest, claude bool) map[string]interface{} {
	return text.CanonicalAgentChatBody(source, claude)
}

func canonicalAgentResponsesBody(source *canonicalAgentRequest) map[string]interface{} {
	return text.CanonicalAgentResponsesBody(source)
}

func canonicalAgentGeminiBody(source *canonicalAgentRequest) map[string]interface{} {
	return text.CanonicalAgentGeminiBody(source)
}

func canonicalAgentToolCalls(value interface{}) []map[string]interface{} {
	return text.CanonicalAgentToolCalls(value)
}

func validateCanonicalAgentContent(content interface{}) error {
	return text.ValidateCanonicalAgentContent(content)
}
