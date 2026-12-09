package context

import (
	"encoding/json"
	"yingce/backend/internal/generation"
)

const MaxOutputBytes = 32000
const RuntimeContextMarker = "【运行状态】"
const ContextSourceKey = "agentContextSource"

// RuntimeMessage wraps facts already encoded by the owner of their typed schema.
func RuntimeMessage(facts json.RawMessage) generation.TextMessage {
	return generation.TextMessage{Role: "user", Content: RuntimeContextMarker + string(facts), AgentContextSource: "runtime"}
}
func LatestUserInstruction(messages []generation.TextMessage) string {
	for i := len(messages) - 1; i >= 0; i-- {
		m := messages[i]
		if m.Role == "user" && (m.AgentContextSource == "" || m.AgentContextSource == "user_interjection") {
			return m.Content
		}
	}
	return ""
}
