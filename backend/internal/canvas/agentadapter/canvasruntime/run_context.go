package canvasruntime

import (
	"encoding/json"
	agentcontext "yingce/backend/internal/agent/context"
	agentruntime "yingce/backend/internal/agent/runtime"
)

// RuntimeContextKind is the wire vocabulary for runtime messages appended to
// canonical history. Values are consumed by clients and legacy checkpoints.
type RuntimeContextKind string

const (
	RuntimeContextPlan               RuntimeContextKind = "plan_state"
	RuntimeContextCompletionBlocked  RuntimeContextKind = "completion_blocked"
	RuntimeContextEmptyOutput        RuntimeContextKind = "empty_output"
	RuntimeContextInvalidOutput      RuntimeContextKind = "invalid_output"
	RuntimeContextTruncatedArguments RuntimeContextKind = "truncated_tool_arguments"
	RuntimeContextStreamStalled      RuntimeContextKind = "stream_stalled"
	RuntimeContextCallLimits         RuntimeContextKind = "call_limits"
	RuntimeContextCanvasReferences   RuntimeContextKind = "canvas_references"
)

// RuntimeContext is the JSON body carried inside a runtime message. Tags are a
// persisted wire contract and must stay stable.
type RuntimeContext struct {
	Source              string                   `json:"source"`
	Kind                RuntimeContextKind       `json:"kind"`
	Items               []PlanItem               `json:"items,omitempty"`
	Detail              string                   `json:"detail,omitempty"`
	MaxToolCalls        int                      `json:"maxToolCalls,omitempty"`
	MaxOutputBytes      int                      `json:"maxOutputBytes,omitempty"`
	CallLimits          *agentruntime.CallLimits `json:"callLimits,omitempty"`
	ReadToolCalls       int                      `json:"readToolCalls,omitempty"`
	ReferenceCandidates []ReferenceAnchor        `json:"referenceCandidates,omitempty"`
}

// RuntimeContextMessage encodes the context as the canonical user-role message
// shape shared by every runtime transition.
func RuntimeContextMessage(context RuntimeContext) map[string]any {
	context.Source = "runtime"
	encoded, _ := json.Marshal(context)
	message := agentcontext.RuntimeMessage(encoded)
	return map[string]any{"role": message.Role, "content": message.Content, agentcontext.ContextSourceKey: message.AgentContextSource}
}

// AppendReferenceContext appends the frozen reference candidates once the
// anchor carries candidate assets; older anchors remain byte-identical.
func AppendReferenceContext(anchor CreativeAnchor, messages []map[string]any) []map[string]any {
	if anchor.Version < cloudAgentRuntimeReferenceAnchorVersion || len(anchor.ReferenceAssets) == 0 {
		return messages
	}
	return append(messages[:len(messages):len(messages)], RuntimeContextMessage(RuntimeContext{
		Kind: RuntimeContextCanvasReferences, ReferenceCandidates: anchor.ReferenceAssets,
	}))
}
