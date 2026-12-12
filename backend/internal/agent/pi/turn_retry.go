package pi

import agentruntime "yingce/backend/internal/agent/runtime"

type TurnDecision struct {
	Status string `json:"status"`
	Nudge  string `json:"nudge,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// FailureRetry is the retry ladder's owned state, not a full run checkpoint.
type FailureRetry struct {
	EmptyNudged      int
	EmptyEscalated   int
	StallRetried     int
	ForceThinkingOff bool
	BoostOutput      bool
}
type FailureFacts struct {
	ContextOverflow    bool
	TruncatedArguments bool
	EmptyOutput        bool
	StreamStalled      bool
	TruncatedNudge     string
	EmptyNudge         string
	StallNudge         string
}

func RecoverModelFailure(state FailureRetry, facts FailureFacts) (FailureRetry, TurnDecision) {
	decision := TurnDecision{}
	switch {
	case facts.ContextOverflow:
		decision.Reason = "context_overflow"
	case facts.TruncatedArguments:
		decision.Nudge, decision.Reason = facts.TruncatedNudge, "truncated_arguments_retried"
	case facts.EmptyOutput && state.EmptyNudged < agentruntime.MaxEmptyOutputNudges:
		state.EmptyNudged++
		decision.Nudge, decision.Reason = facts.EmptyNudge, "empty_output_retried"
	case facts.EmptyOutput && state.EmptyEscalated < agentruntime.MaxEmptyOutputEscalations:
		state.EmptyEscalated++
		state.ForceThinkingOff, state.BoostOutput = true, true
		decision.Nudge, decision.Reason = "上游连续返回空内容；已关闭思考并放大输出预算。请继续处理原请求并返回有效正文或工具调用。", "empty_output_escalated"
	case facts.StreamStalled && state.StallRetried < agentruntime.MaxStreamStallRetries:
		state.StallRetried++
		decision.Nudge, decision.Reason = facts.StallNudge, "stream_stalled_retried"
	}
	if decision.Nudge != "" || decision.Reason == "context_overflow" {
		decision.Status = "continue"
	} else {
		decision.Status = "failed"
	}
	return state, decision
}
