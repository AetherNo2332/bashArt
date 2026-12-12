package canvasruntime

import (
	"strings"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/kernel"
)

type RequestContextValidation struct {
	ReasoningMode              string
	FocusNodeIDs, ContextScope []string
	MaxCredits                 float64
	ReasoningModeValid         bool
}

func ValidateCloudAgentRequestFocus(req *RequestContextValidation) error {
	if req.ReasoningMode != "" && !req.ReasoningModeValid {
		return kernel.BadAuthRequest("无效的 Agent 推理模式")
	}
	if len(req.FocusNodeIDs) > 8 {
		return kernel.BadAuthRequest("画布焦点节点最多 8 个")
	}
	seenFocus := make(map[string]bool, len(req.FocusNodeIDs))
	for i, id := range req.FocusNodeIDs {
		id = strings.TrimSpace(id)
		if err := agentruntime.ValidateIdentifier(id, "画布焦点节点 ID", 80); err != nil || seenFocus[id] {
			return kernel.BadAuthRequest("画布焦点节点 ID 无效或重复")
		}
		req.FocusNodeIDs[i] = id
		seenFocus[id] = true
	}
	return nil
}

func ValidateCloudAgentRequestScope(req *RequestContextValidation) error {
	if len(req.ContextScope) > 1 || (len(req.ContextScope) == 1 && req.ContextScope[0] != "canvas") {
		return kernel.BadAuthRequest("当前仅支持已保存画布摘要，其他上下文尚未开放")
	}
	if len(req.ContextScope) == 1 && req.ContextScope[0] == "canvas" {
		req.ContextScope[0] = "canvas"
	}
	return agentruntime.ValidateRequestCredits(req.MaxCredits)
}
